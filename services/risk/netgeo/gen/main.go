// gen 生成 netgeo/db/coords.tsv.gz：ip2region 里出现过的每个属地（国家、省份、城市）对应的代表坐标。
//
//	go run ./services/risk/netgeo/gen -region4 ipv4_source.txt -region6 ipv6_source.txt \
//	  -cities cities1000.zip -divisions CN.zip -admin1 admin1CodesASCII.txt -countries countryInfo.txt \
//	  -out services/risk/netgeo/db/coords.tsv.gz
//
// 输入：ip2region 的原始数据（https://github.com/lionsoul2014/ip2region ，Apache-2.0 / MIT）；
// GeoNames 的 cities1000、admin1CodesASCII、countryInfo 与按国家的全量数据（如 CN.zip，只取其中的一到三级行政区，
// 国内的自治州、盟、地区多数不在 cities1000 里）（https://www.geonames.org ，CC BY 4.0）。
// 由 scripts/update-network-data.sh 下载后调用，输入有任何一行格式不对就终止，不生成半份数据。
//
// 匹配顺序：城市名（国内按中文别名，去掉「市」「地区」「自治州」等后缀再试一次）在所属省份里找人口最多的同名地点；
// 找不到城市时用省会（省份里的一级行政中心），省份也认不出时用首都。每一行记下坐标来自哪一级，
// 地理围栏与距离判断据此决定可信程度。
package main

import (
	"archive/zip"
	"bufio"
	"compress/gzip"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"aegis/services/risk/netgeo"
)

func main() {
	region4 := flag.String("region4", "", "ip2region ipv4_source.txt")
	region6 := flag.String("region6", "", "ip2region ipv6_source.txt")
	citiesPath := flag.String("cities", "", "GeoNames cities1000.zip")
	divisionsPath := flag.String("divisions", "", "GeoNames 按国家的全量数据，逗号分隔（如 CN.zip），只读行政区")
	admin1Path := flag.String("admin1", "", "GeoNames admin1CodesASCII.txt")
	countriesPath := flag.String("countries", "", "GeoNames countryInfo.txt")
	out := flag.String("out", "", "输出的 coords.tsv.gz")
	flag.Parse()
	if *region4 == "" || *region6 == "" || *citiesPath == "" || *admin1Path == "" || *countriesPath == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	places := map[place]int{}
	for _, p := range []string{*region4, *region6} {
		if err := readRegions(p, places); err != nil {
			log.Fatal(err)
		}
	}
	var divisions []string
	if *divisionsPath != "" {
		divisions = strings.Split(*divisionsPath, ",")
	}
	g, err := loadGazetteer(*citiesPath, divisions, *admin1Path, *countriesPath)
	if err != nil {
		log.Fatal(err)
	}
	rows, stats := g.resolve(places)
	if err := write(*out, rows); err != nil {
		log.Fatal(err)
	}
	log.Printf("属地 %d 个：城市级 %d、省级 %d、国家级 %d、无坐标 %d；按地址段计城市级占 %.1f%%",
		len(places), stats.levels[netgeo.PrecisionCity], stats.levels[netgeo.PrecisionProvince], stats.levels[netgeo.PrecisionCountry],
		stats.missing, 100*float64(stats.cityRanges)/float64(max(stats.ranges, 1)))
}

// place netgeo.Lookup 给出的属地（已按 ParseRegion 规范化）
type place struct{ country, province, city string }

// readRegions 每行「起始地址|结束地址|国家|省份|城市|运营商|国家代码」，统计每个属地出现的地址段数
func readRegions(path string, places map[place]int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimRight(sc.Text(), "\r")
		if text == "" {
			continue
		}
		fields := strings.Split(text, "|")
		if len(fields) != 7 {
			return fmt.Errorf("%s 第 %d 行字段数 %d：%q", path, line, len(fields), text)
		}
		info := netgeo.ParseRegion(strings.Join(fields[2:], "|"))
		if info.Country == "" {
			continue
		}
		places[place{info.Country, info.Province, info.City}]++
	}
	return sc.Err()
}

type city struct {
	lat, lng   float64
	country    string
	admin1     string
	fcode      string
	population int64
}

type gazetteer struct {
	cities []city
	// byName 国家 → 规范化名称 → 城市下标（名称、ASCII 名与全部别名都建索引）
	byName map[string]map[string][]int
	// admin1ByName 国家 → 规范化的一级行政区名 → 代码
	admin1ByName map[string]map[string]string
	capital      map[string]string // 国家 → 首都名
}

// divisionCodes 从按国家的全量数据里收的行政区（地级、县级的代表点）
var divisionCodes = map[string]bool{"ADM1": true, "ADM2": true, "ADM3": true}

func loadGazetteer(citiesPath string, divisionPaths []string, admin1Path, countriesPath string) (*gazetteer, error) {
	g := &gazetteer{byName: map[string]map[string][]int{}, admin1ByName: map[string]map[string]string{}, capital: map[string]string{}}
	if err := g.readZip(citiesPath, nil); err != nil {
		return nil, err
	}
	for _, p := range divisionPaths {
		if err := g.readZip(p, func(rec []string) bool { return rec[6] == "A" && divisionCodes[rec[7]] }); err != nil {
			return nil, err
		}
	}
	if err := g.readAdmin(admin1Path, countriesPath); err != nil {
		return nil, err
	}
	return g, nil
}

// readZip 读 GeoNames 压缩包里与包同名的 .txt；keep 为空时全收
func (g *gazetteer) readZip(path string, keep func(rec []string) bool) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer zr.Close()
	want := strings.TrimSuffix(filepath.Base(path), ".zip") + ".txt"
	var entry *zip.File
	for _, f := range zr.File {
		if f.Name == want {
			entry = f
		}
	}
	if entry == nil {
		return fmt.Errorf("%s 里没有 %s", path, want)
	}
	rc, err := entry.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return readTSV(rc, 19, func(line int, rec []string) error {
		if keep != nil && !keep(rec) {
			return nil
		}
		lat, err1 := strconv.ParseFloat(rec[4], 64)
		lng, err2 := strconv.ParseFloat(rec[5], 64)
		pop, err3 := strconv.ParseInt(rec[14], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			return fmt.Errorf("%s 第 %d 行坐标或人口无效", want, line)
		}
		idx := len(g.cities)
		g.cities = append(g.cities, city{lat: lat, lng: lng, country: rec[8], admin1: rec[10], fcode: rec[7], population: pop})
		names := g.byName[rec[8]]
		if names == nil {
			names = map[string][]int{}
			g.byName[rec[8]] = names
		}
		seen := map[string]bool{}
		add := func(name string) {
			if k := normalize(name); k != "" && !seen[k] {
				seen[k] = true
				names[k] = append(names[k], idx)
			}
		}
		add(rec[1])
		add(rec[2])
		for _, alt := range strings.Split(rec[3], ",") {
			add(alt)
		}
		return nil
	})
}

func (g *gazetteer) readAdmin(admin1Path, countriesPath string) error {
	af, err := os.Open(admin1Path)
	if err != nil {
		return err
	}
	defer af.Close()
	err = readTSV(af, 4, func(line int, rec []string) error {
		cc, code, ok := strings.Cut(rec[0], ".")
		if !ok {
			return fmt.Errorf("admin1CodesASCII 第 %d 行代码 %q 无效", line, rec[0])
		}
		m := g.admin1ByName[cc]
		if m == nil {
			m = map[string]string{}
			g.admin1ByName[cc] = m
		}
		for _, name := range []string{rec[1], rec[2]} {
			for _, k := range adminVariants(name) {
				if _, dup := m[k]; !dup {
					m[k] = code
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	cf, err := os.Open(countriesPath)
	if err != nil {
		return err
	}
	defer cf.Close()
	sc := bufio.NewScanner(cf)
	for sc.Scan() {
		text := sc.Text()
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		rec := strings.Split(text, "\t")
		if len(rec) < 6 {
			return fmt.Errorf("countryInfo 行 %q 字段不足", text)
		}
		g.capital[rec[0]] = rec[5]
	}
	return sc.Err()
}

// readTSV GeoNames 的制表符文件（字段里可能有引号，按原样读）
func readTSV(r io.Reader, fields int, fn func(line int, rec []string) error) error {
	cr := csv.NewReader(r)
	cr.Comma, cr.LazyQuotes, cr.FieldsPerRecord, cr.Comment = '\t', true, fields, '#'
	cr.ReuseRecord = true
	for line := 1; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := fn(line, rec); err != nil {
			return err
		}
	}
}

// normalize 名称比较键：小写，只留字母与数字（中文保留）
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// 中文地名的行政后缀，长的在前
var cnSuffixes = []string{"特别行政区", "维吾尔自治区", "壮族自治区", "回族自治区", "自治区", "自治州", "自治县", "地区", "林区", "省", "市", "盟", "县", "区"}

// 英文地名常见的行政后缀（日本的 -shi、韩国的 -si 等）
var enSuffixes = []string{"prefecture", "province", "region", "county", "district", "city", "state", "shi", "gun", "ku", "si", "do"}

// cityVariants 城市名依次尝试的比较键
func cityVariants(name string) []string {
	k := normalize(name)
	if k == "" {
		return nil
	}
	out := []string{k}
	for _, s := range cnSuffixes {
		if t, ok := strings.CutSuffix(k, s); ok && t != "" && len([]rune(t)) >= 2 {
			out = append(out, t)
			break
		}
	}
	for _, s := range enSuffixes {
		if t, ok := strings.CutSuffix(k, s); ok && len(t) >= 3 {
			out = append(out, t)
		}
	}
	return out
}

// adminVariants 一级行政区名的比较键
func adminVariants(name string) []string {
	out := cityVariants(name)
	k := normalize(name)
	for _, p := range []string{"stateof", "provinceof", "cityof"} {
		if t, ok := strings.CutPrefix(k, p); ok && t != "" {
			out = append(out, t)
		}
	}
	return out
}

func fcodeRank(fcode string) int {
	switch fcode {
	case "PPLC":
		return 5
	case "PPLA":
		return 4
	case "PPLA2":
		return 3
	case "PPLA3", "PPLA4", "ADM2":
		return 2
	case "ADM3":
		return 1
	}
	return 1
}

// best 候选里优先级最高的：行政级别高的在前，同级人口多的在前
func (g *gazetteer) best(cands []int, admin1 string) int {
	out := -1
	for _, i := range cands {
		c := g.cities[i]
		if admin1 != "" && c.admin1 != admin1 {
			continue
		}
		if out < 0 {
			out = i
			continue
		}
		o := g.cities[out]
		if c.population > o.population*4 || (c.population*4 >= o.population && fcodeRank(c.fcode) > fcodeRank(o.fcode)) {
			out = i
		}
	}
	return out
}

func (g *gazetteer) findCity(cc, name, admin1 string) int {
	names := g.byName[cc]
	for _, k := range cityVariants(name) {
		if i := g.best(names[k], admin1); i >= 0 {
			return i
		}
	}
	return -1
}

// admin1Seat 一级行政区的代表点：区内的一级行政中心，没有时取人口最多的地点
func (g *gazetteer) admin1Seat(cc, admin1 string) int {
	out := -1
	for i, c := range g.cities {
		if c.country != cc || c.admin1 != admin1 {
			continue
		}
		if out < 0 || fcodeRank(c.fcode) > fcodeRank(g.cities[out].fcode) ||
			(fcodeRank(c.fcode) == fcodeRank(g.cities[out].fcode) && c.population > g.cities[out].population) {
			out = i
		}
	}
	return out
}

func (g *gazetteer) countrySeat(cc string) int {
	if name := g.capital[cc]; name != "" {
		if i := g.findCity(cc, name, ""); i >= 0 {
			return i
		}
	}
	out := -1
	for i, c := range g.cities {
		if c.country == cc && (out < 0 || c.population > g.cities[out].population) {
			out = i
		}
	}
	return out
}

type row struct {
	place
	lat, lng float64
	level    string
}

type resolveStats struct {
	levels             map[string]int
	missing            int
	ranges, cityRanges int
}

// resolve 先认省份，再认城市。国内省份名是中文、GeoNames 的一级行政区只有英文名，
// 所以中文省份由它下面能唯一认出的城市投票决定属于哪个一级行政区
func (g *gazetteer) resolve(places map[place]int) ([]row, resolveStats) {
	type provKey struct{ country, province string }
	admin1 := map[provKey]string{}
	votes := map[provKey]map[string]int{}
	for p := range places {
		if p.province == "" {
			continue
		}
		k := provKey{p.country, p.province}
		if _, done := admin1[k]; done {
			continue
		}
		for _, v := range adminVariants(p.province) {
			if code, ok := g.admin1ByName[p.country][v]; ok {
				admin1[k] = code
				break
			}
		}
		if _, done := admin1[k]; done {
			continue
		}
		// 省份名本身是城市名（直辖市、港澳台常见），或者城市名能唯一认出所属一级行政区，都算一票
		for _, name := range []string{p.city, p.province} {
			if name == "" {
				continue
			}
			for _, v := range cityVariants(name) {
				cands := g.byName[p.country][v]
				codes := map[string]bool{}
				for _, i := range cands {
					codes[g.cities[i].admin1] = true
				}
				if len(codes) == 1 {
					if votes[k] == nil {
						votes[k] = map[string]int{}
					}
					for code := range codes {
						votes[k][code] += places[p]
					}
					break
				}
			}
		}
	}
	for k, vs := range votes {
		if _, done := admin1[k]; done {
			continue
		}
		best, n := "", 0
		for code, c := range vs {
			if c > n || (c == n && code < best) {
				best, n = code, c
			}
		}
		admin1[k] = best
	}

	stats := resolveStats{levels: map[string]int{}}
	seats := map[provKey]int{}
	countries := map[string]int{}
	var rows []row
	for p, n := range places {
		stats.ranges += n
		code := admin1[provKey{p.country, p.province}]
		i, level := -1, ""
		if p.city != "" {
			i, level = g.findCity(p.country, p.city, code), netgeo.PrecisionCity
		}
		if i < 0 && code != "" {
			k := provKey{p.country, p.province}
			s, ok := seats[k]
			if !ok {
				s = g.admin1Seat(p.country, code)
				seats[k] = s
			}
			i, level = s, netgeo.PrecisionProvince
		}
		if i < 0 {
			s, ok := countries[p.country]
			if !ok {
				s = g.countrySeat(p.country)
				countries[p.country] = s
			}
			i, level = s, netgeo.PrecisionCountry
		}
		if i < 0 {
			stats.missing++
			continue
		}
		stats.levels[level]++
		if level == netgeo.PrecisionCity {
			stats.cityRanges += n
		}
		rows = append(rows, row{place: p, lat: g.cities[i].lat, lng: g.cities[i].lng, level: level})
	}
	slices.SortFunc(rows, func(a, b row) int {
		return strings.Compare(a.country+"|"+a.province+"|"+a.city, b.country+"|"+b.province+"|"+b.city)
	})
	return rows, stats
}

// write 每行「国家 \t 省份 \t 城市 \t 纬度 \t 经度 \t 精度」，先写临时文件再改名
func write(path string, rows []row) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	w := bufio.NewWriter(gz)
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%.4f\t%.4f\t%s\n", r.country, r.province, r.city, r.lat, r.lng, r.level)
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
