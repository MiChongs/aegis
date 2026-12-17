// Package netgeo 地址的属地与 ASN，全部离线查，不依赖外部接口。
//
//   - 属地与运营商名：ip2region（Apache-2.0 / MIT，https://github.com/lionsoul2014/ip2region ）的 xdb，IPv4 与 IPv6 都到城市级，
//     国内地址是中文（「中国|山东省|威海市|移动」），境外是英文。xdb 文件随代码嵌入，查询直接用嵌入的字节，不另占堆内存
//   - ASN 与机构名：IPtoASN（PDDL，https://iptoasn.com ）的 ip2asn-combined，按 BGP 宣告
//
// 数据用 scripts/update-network-data.sh 刷新，来源与许可见 db/NOTICE.md。
//
// 风控决策、关系图、回灌都用这里给出的属地与 ASN，同一个地址在各处是同一个结果。
// 主服务按自己的接口链（宝塔、UAPIs）查的属地只用于主服务自己的业务，不再传给风控。
package netgeo

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"

	_ "embed"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

//go:embed db/ip2region_v4.xdb
var regionV4 []byte

//go:embed db/ip2region_v6.xdb
var regionV6 []byte

//go:embed db/ip2asn-combined.tsv.gz
var asnData []byte

// Info 一个地址的属地与 ASN；查不到的字段为空
type Info struct {
	// Country ISO 3166 两位代码。香港、澳门、台湾分别是 HK、MO、TW（ip2region 原样写作中国的省级单位）
	Country  string `json:"country,omitempty"`
	Province string `json:"province,omitempty"` // 国内是全称（广西壮族自治区），境外是英文
	City     string `json:"city,omitempty"`
	ISP      string `json:"isp,omitempty"` // 国内是中文简称（移动、联通、电信、阿里……）
	ASN      int64  `json:"asn,omitempty"`
	ASName   string `json:"asName,omitempty"` // 机构名（IPtoASN 的描述）
	// Lat、Lng 属地的代表坐标（WGS-84，见 coords.go）；Precision 为空表示没有坐标
	Lat       float64 `json:"lat,omitempty"`
	Lng       float64 `json:"lng,omitempty"`
	Precision string  `json:"precision,omitempty"`
}

// HasPoint 有代表坐标
func (i Info) HasPoint() bool { return i.Precision != "" }

// Lookup 地址的属地与 ASN；无效地址返回零值
func Lookup(addr netip.Addr) Info {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return Info{}
	}
	info := region(addr)
	info.ASN, info.ASName = asnOf(addr)
	info.Lat, info.Lng, info.Precision = PointOf(info.Country, info.Province, info.City)
	return info
}

// LookupIP 同 Lookup，接受字符串（IPv6 的 /64 网段写法按网段的首地址查）；解析不了的返回零值
func LookupIP(ip string) Info {
	ip = strings.TrimSpace(ip)
	if p, err := netip.ParsePrefix(ip); err == nil {
		return Lookup(p.Addr())
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return Info{}
	}
	return Lookup(addr)
}

// Warm 把 ASN 表读进内存。服务启动时调用，第一个请求不用等解压（约一秒）
func Warm() { asnTable() }

/* ───────────────────── 属地（ip2region） ───────────────────── */

// 每个 Searcher 带自己的读计数，不能并发共用；内容缓冲区是嵌入的只读字节，所有 Searcher 共用一份
var (
	searchersV4 = sync.Pool{New: func() any { return mustSearcher(xdb.IPv4, regionV4) }}
	searchersV6 = sync.Pool{New: func() any { return mustSearcher(xdb.IPv6, regionV6) }}
)

func mustSearcher(v *xdb.Version, buf []byte) *xdb.Searcher {
	s, err := xdb.NewWithBuffer(v, buf)
	if err != nil {
		panic(fmt.Sprintf("netgeo: 打开 %s xdb：%v", v.Name, err))
	}
	return s
}

// shortProvinces ip2region 里用简称的省级单位
var shortProvinces = map[string]string{
	"广西": "广西壮族自治区", "新疆": "新疆维吾尔自治区", "内蒙古": "内蒙古自治区", "宁夏": "宁夏回族自治区", "西藏": "西藏自治区",
}

// regionsOutsideMainland ip2region 写在「中国」下的港澳台
var regionsOutsideMainland = map[string]string{"香港特别行政区": "HK", "澳门特别行政区": "MO", "台湾省": "TW"}

func region(addr netip.Addr) Info {
	pool, key := &searchersV4, []byte(nil)
	if addr.Is4() {
		b := addr.As4()
		key = b[:]
	} else {
		pool = &searchersV6
		b := addr.As16()
		key = b[:]
	}
	s := pool.Get().(*xdb.Searcher)
	raw, err := s.Search(key)
	pool.Put(s)
	if err != nil {
		panic(fmt.Sprintf("netgeo: 查 %s：%v", addr, err)) // key 长度与 xdb 版本一致，出错只可能是数据损坏
	}
	if raw == "" {
		return Info{}
	}
	return ParseRegion(raw)
}

// ParseRegion ip2region 的区域串「国家|省份|城市|运营商|国家代码」，0 表示未知
func ParseRegion(raw string) Info {
	f := strings.Split(raw, "|")
	if len(f) != 5 {
		panic(fmt.Sprintf("netgeo: ip2region 区域格式变了：%q", raw))
	}
	if f[0] == "Reserved" {
		return Info{}
	}
	for i := range f {
		if f[i] == "0" {
			f[i] = ""
		}
	}
	info := Info{Country: strings.ToUpper(f[4]), Province: f[1], City: f[2], ISP: f[3]}
	if cc, ok := regionsOutsideMainland[info.Province]; ok {
		info.Country = cc
	}
	if full, ok := shortProvinces[info.Province]; ok {
		info.Province = full
	}
	return info
}

/* ───────────────────── ASN（IPtoASN） ───────────────────── */

type rangeV4 struct {
	from, to uint32
	as       int32
}

type rangeV6 struct {
	from, to [16]byte
	as       int32
}

type asInfo struct {
	asn  int64
	name string
}

type asnTables struct {
	v4   []rangeV4
	v6   []rangeV6
	ases []asInfo
}

var asnTable = sync.OnceValue(func() *asnTables {
	t, err := parseASN(bytes.NewReader(asnData))
	if err != nil {
		panic(fmt.Sprintf("netgeo: 读取 ip2asn：%v", err))
	}
	return t
})

// parseASN 每行「起始地址 \t 结束地址 \t ASN \t 国家 \t 描述」，按起始地址升序；ASN 0 表示没有宣告，不收
func parseASN(r io.Reader) (*asnTables, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	cr := csv.NewReader(gz)
	cr.Comma, cr.LazyQuotes, cr.FieldsPerRecord, cr.ReuseRecord = '\t', true, 5, true
	t := &asnTables{}
	index := map[int64]int32{}
	for line := 1; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		asn, err := strconv.ParseInt(rec[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("第 %d 行 ASN %q：%w", line, rec[2], err)
		}
		if asn == 0 {
			continue
		}
		from, err := netip.ParseAddr(rec[0])
		if err != nil {
			return nil, fmt.Errorf("第 %d 行：%w", line, err)
		}
		to, err := netip.ParseAddr(rec[1])
		if err != nil {
			return nil, fmt.Errorf("第 %d 行：%w", line, err)
		}
		if from.Is4() != to.Is4() || to.Less(from) {
			return nil, fmt.Errorf("第 %d 行：区间 %s-%s 无效", line, from, to)
		}
		as, ok := index[asn]
		if !ok {
			as = int32(len(t.ases))
			index[asn] = as
			t.ases = append(t.ases, asInfo{asn: asn, name: strings.Clone(rec[4])})
		}
		if from.Is4() {
			t.v4 = append(t.v4, rangeV4{from: v4num(from), to: v4num(to), as: as})
		} else {
			t.v6 = append(t.v6, rangeV6{from: from.As16(), to: to.As16(), as: as})
		}
	}
	if !slices.IsSortedFunc(t.v4, func(a, b rangeV4) int { return cmpU32(a.from, b.from) }) ||
		!slices.IsSortedFunc(t.v6, func(a, b rangeV6) int { return bytes.Compare(a.from[:], b.from[:]) }) {
		return nil, fmt.Errorf("区间没有按起始地址排序")
	}
	return t, nil
}

func asnOf(addr netip.Addr) (int64, string) {
	t := asnTable()
	as := int32(-1)
	if addr.Is4() {
		x := v4num(addr)
		// 第一个起始地址大于 x 的区间的前一个
		i, _ := slices.BinarySearchFunc(t.v4, x, func(r rangeV4, x uint32) int {
			if r.from <= x {
				return -1
			}
			return 1
		})
		if i > 0 && t.v4[i-1].to >= x {
			as = t.v4[i-1].as
		}
	} else {
		x := addr.As16()
		i, _ := slices.BinarySearchFunc(t.v6, x, func(r rangeV6, x [16]byte) int {
			if bytes.Compare(r.from[:], x[:]) <= 0 {
				return -1
			}
			return 1
		})
		if i > 0 && bytes.Compare(t.v6[i-1].to[:], x[:]) >= 0 {
			as = t.v6[i-1].as
		}
	}
	if as < 0 {
		return 0, ""
	}
	return t.ases[as].asn, t.ases[as].name
}

func v4num(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}

func cmpU32(a, b uint32) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
