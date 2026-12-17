package netgeo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"strconv"
	"strings"
	"sync"

	_ "embed"
)

// 属地的代表坐标。ip2region 只到城市、不带坐标，coords.tsv.gz 由 gen 按 GeoNames（CC BY 4.0）给每个出现过的属地
// 配一个代表点：城市取城市本身，城市认不出时取省会，省份也认不出时取首都。精度记在每一行，
// 地理围栏与距离判断据此决定可信程度（同城两次登录相距 0 公里不代表在同一条街上）。

//go:embed db/coords.tsv.gz
var coordsData []byte

// 坐标精度
const (
	PrecisionCity     = "city"
	PrecisionProvince = "province"
	PrecisionCountry  = "country"
)

// PrecisionRadiusKM 各精度的不确定半径：同一精度下两个点距离在它以内视为同一处
func PrecisionRadiusKM(precision string) float64 {
	switch precision {
	case PrecisionCity:
		return 50
	case PrecisionProvince:
		return 300
	case PrecisionCountry:
		return 1000
	}
	return 0
}

type coord struct {
	lat, lng  float64
	precision string
}

type coordTable struct {
	areas    []Area
	exact    map[string]coord // 国家|省份|城市
	province map[string]coord // 国家|省份（省级或更粗的那一行）
	country  map[string]coord
}

var coordsTable = sync.OnceValue(func() *coordTable {
	t, err := parseCoords(coordsData)
	if err != nil {
		panic(fmt.Sprintf("netgeo: 读取 coords：%v", err))
	}
	return t
})

// parseCoords 每行「国家 \t 省份 \t 城市 \t 纬度 \t 经度 \t 精度」
func parseCoords(data []byte) (*coordTable, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	t := &coordTable{exact: map[string]coord{}, province: map[string]coord{}, country: map[string]coord{}}
	sc := bufio.NewScanner(gz)
	for line := 1; sc.Scan(); line++ {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 6 {
			return nil, fmt.Errorf("第 %d 行字段数 %d", line, len(f))
		}
		lat, err1 := strconv.ParseFloat(f[3], 64)
		lng, err2 := strconv.ParseFloat(f[4], 64)
		if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			return nil, fmt.Errorf("第 %d 行坐标无效", line)
		}
		c := coord{lat: lat, lng: lng, precision: f[5]}
		switch c.precision {
		case PrecisionCity, PrecisionProvince, PrecisionCountry:
		default:
			return nil, fmt.Errorf("第 %d 行精度 %q 无效", line, f[5])
		}
		t.exact[f[0]+"|"+f[1]+"|"+f[2]] = c
		t.areas = append(t.areas, Area{Country: f[0], Province: f[1], City: f[2], Lat: lat, Lng: lng, Precision: c.precision})
		if c.precision != PrecisionCity && f[1] != "" {
			t.province[f[0]+"|"+f[1]] = c
		}
		if c.precision == PrecisionCountry {
			t.country[f[0]] = c
		}
	}
	return t, sc.Err()
}

// Area 属地目录里的一项：netgeo 可能给出的一个（国家、省份、城市）组合与它的代表坐标
type Area struct {
	Country   string  `json:"country"`
	Province  string  `json:"province,omitempty"`
	City      string  `json:"city,omitempty"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	Precision string  `json:"precision"`
}

// Areas 属地目录（按国家、省份、城市排序，只读，调用方不要改）：控制台选地区、旧规则换算地名用
func Areas() []Area { return coordsTable().areas }

// PointOf 属地的代表坐标；查不到时 precision 为空。
// 精确属地没有时依次退到同省份、同国家已有的代表点
func PointOf(country, province, city string) (lat, lng float64, precision string) {
	if country == "" {
		return 0, 0, ""
	}
	t := coordsTable()
	if c, ok := t.exact[country+"|"+province+"|"+city]; ok {
		return c.lat, c.lng, c.precision
	}
	if c, ok := t.exact[country+"|"+province+"|"]; ok {
		return c.lat, c.lng, c.precision
	}
	if c, ok := t.province[country+"|"+province]; ok {
		return c.lat, c.lng, c.precision
	}
	if c, ok := t.country[country]; ok {
		return c.lat, c.lng, PrecisionCountry
	}
	return 0, 0, ""
}
