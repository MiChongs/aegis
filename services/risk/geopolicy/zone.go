// Package geopolicy 地理风控的定义与判定：区域、访问策略、登录地理画像与异常信号。
//
// 一份地理策略（Policy）在 risk-admin 里编辑、发布到 etcd（/aegis/risk/release/geo），
// 三处读同一份发布、用同一段代码判定：
//
//   - 主服务防火墙：每个请求按访问策略放行或拦截（Program.Access），覆盖全部接口
//   - risk-decision：表达式变量 geo.*（落点、所在区域、与上次登录和常住地的距离、异常信号）
//   - risk-ingest：登录成功后更新画像（Profile.Observe），发现异常发 geo.anomaly 并提醒本人
//
// 位置一律来自 netgeo 的离线数据：属地与代表坐标，坐标带精度（城市 / 省份 / 国家），
// 区域与距离判断按精度扣除不确定半径，不会把「同省另一个城市」当成几百公里的移动。
package geopolicy

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"

	"aegis/services/risk/netgeo"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/geo"
	"github.com/paulmach/orb/geojson"
	"github.com/paulmach/orb/planar"
)

// 区域的画法
const (
	ZonePolygon = "polygon" // GeoJSON Polygon / MultiPolygon
	ZoneCircle  = "circle"  // 圆心 + 半径
	ZoneRegions = "regions" // 行政区：国家、省份、城市的集合
)

// Region 一个行政区：只填国家 = 整个国家；填到省份 = 整个省；填到城市 = 这座城市。
// 名称与 netgeo 一致：国家是 ISO 两位代码（港澳台为 HK / MO / TW），国内省市是中文全称，境外是英文
type Region struct {
	Country  string `json:"country"`
	Province string `json:"province,omitempty"`
	City     string `json:"city,omitempty"`
}

// Label 给人看的写法
func (r Region) Label() string {
	parts := []string{r.Country}
	if r.Province != "" {
		parts = append(parts, r.Province)
	}
	if r.City != "" {
		parts = append(parts, r.City)
	}
	return strings.Join(parts, " / ")
}

// Contains 地点在不在这个行政区里
func (r Region) Contains(p Place) bool {
	if r.Country == "" || !strings.EqualFold(r.Country, p.Country) {
		return false
	}
	if r.Province != "" && !strings.EqualFold(r.Province, p.Province) {
		return false
	}
	return r.City == "" || strings.EqualFold(r.City, p.City)
}

// Zone 地理区域：访问策略与表达式按键引用（"cn_core" in geo.zones）
type Zone struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Geometry polygon 的 GeoJSON（Polygon / MultiPolygon 几何对象，坐标 WGS-84 [经度, 纬度]）
	Geometry json.RawMessage `json:"geometry,omitempty"`
	// CenterLat、CenterLng、RadiusKM circle 的圆心与半径
	CenterLat float64 `json:"centerLat,omitempty"`
	CenterLng float64 `json:"centerLng,omitempty"`
	RadiusKM  float64 `json:"radiusKm,omitempty"`
	// Regions regions 的行政区
	Regions []Region `json:"regions,omitempty"`
	// MinPrecision polygon 与 circle 只对精度不低于它的落点判定（默认 city）：
	// 只认到省份的地址，代表点是省会，拿它判断在不在一个城市级的多边形里没有意义
	MinPrecision string `json:"minPrecision,omitempty"`
	Note         string `json:"note,omitempty"`
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

// ValidKey 区域键：小写字母开头，字母数字下划线，2–40 位（表达式里当字符串用）
func ValidKey(k string) bool { return keyPattern.MatchString(k) }

// PrecisionRank 精度的高低：城市 3、省份 2、国家 1、没有坐标 0
func PrecisionRank(p string) int {
	switch p {
	case netgeo.PrecisionCity:
		return 3
	case netgeo.PrecisionProvince:
		return 2
	case netgeo.PrecisionCountry:
		return 1
	}
	return 0
}

// Place 一个地址的属地与代表坐标（netgeo.Info 里地理风控用到的部分）
type Place struct {
	Country   string  `json:"country,omitempty"`
	Province  string  `json:"province,omitempty"`
	City      string  `json:"city,omitempty"`
	ISP       string  `json:"isp,omitempty"`
	ASN       int64   `json:"asn,omitempty"`
	ASName    string  `json:"asName,omitempty"`
	Lat       float64 `json:"lat,omitempty"`
	Lng       float64 `json:"lng,omitempty"`
	Precision string  `json:"precision,omitempty"`
}

// PlaceOf netgeo 查询结果转 Place
func PlaceOf(i netgeo.Info) Place {
	return Place{Country: i.Country, Province: i.Province, City: i.City, ISP: i.ISP, ASN: i.ASN, ASName: i.ASName, Lat: i.Lat, Lng: i.Lng, Precision: i.Precision}
}

// Locate 地址的属地与坐标（离线）
func Locate(ip string) Place { return PlaceOf(netgeo.LookupIP(ip)) }

// Known 认得出国家
func (p Place) Known() bool { return p.Country != "" }

// HasPoint 有代表坐标
func (p Place) HasPoint() bool { return p.Precision != "" }

// DistanceKM 两点的球面距离（公里）
func DistanceKM(lat1, lng1, lat2, lng2 float64) float64 {
	return geo.DistanceHaversine(orb.Point{lng1, lat1}, orb.Point{lng2, lat2}) / 1000
}

// compiledZone 编译后的区域（判定路径只读）
type compiledZone struct {
	Zone
	shape   orb.MultiPolygon
	bound   orb.Bound
	minRank int
}

func (z *compiledZone) contains(p Place) bool {
	switch z.Kind {
	case ZoneRegions:
		for _, r := range z.Regions {
			if r.Contains(p) {
				return true
			}
		}
		return false
	case ZoneCircle:
		if PrecisionRank(p.Precision) < z.minRank {
			return false
		}
		return DistanceKM(z.CenterLat, z.CenterLng, p.Lat, p.Lng) <= z.RadiusKM
	case ZonePolygon:
		if PrecisionRank(p.Precision) < z.minRank {
			return false
		}
		pt := orb.Point{p.Lng, p.Lat}
		return z.bound.Contains(pt) && planar.MultiPolygonContains(z.shape, pt)
	}
	return false
}

// compileZone 校验并编译一个区域
func compileZone(z Zone) (*compiledZone, error) {
	z.Key = strings.TrimSpace(z.Key)
	z.Name = strings.TrimSpace(z.Name)
	if !ValidKey(z.Key) {
		return nil, fmt.Errorf("区域键 %q 无效：小写字母开头，只用小写字母、数字、下划线，2–40 位", z.Key)
	}
	if z.Name == "" {
		return nil, fmt.Errorf("区域 %s 缺少名称", z.Key)
	}
	if z.MinPrecision == "" {
		z.MinPrecision = netgeo.PrecisionCity
	}
	c := &compiledZone{Zone: z, minRank: PrecisionRank(z.MinPrecision)}
	if c.minRank == 0 {
		return nil, fmt.Errorf("区域 %s 的最低精度 %q 无效", z.Key, z.MinPrecision)
	}
	switch z.Kind {
	case ZoneRegions:
		if len(z.Regions) == 0 {
			return nil, fmt.Errorf("区域 %s 没有选择行政区", z.Key)
		}
		for i, r := range z.Regions {
			if len(r.Country) != 2 {
				return nil, fmt.Errorf("区域 %s 第 %d 个行政区的国家代码 %q 无效", z.Key, i+1, r.Country)
			}
			if r.City != "" && r.Province == "" {
				return nil, fmt.Errorf("区域 %s 第 %d 个行政区填了城市却没有省份", z.Key, i+1)
			}
			c.Regions[i].Country = strings.ToUpper(r.Country)
		}
	case ZoneCircle:
		if z.CenterLat < -90 || z.CenterLat > 90 || z.CenterLng < -180 || z.CenterLng > 180 {
			return nil, fmt.Errorf("区域 %s 的圆心坐标超出范围", z.Key)
		}
		if !(z.RadiusKM > 0 && z.RadiusKM <= 5000) {
			return nil, fmt.Errorf("区域 %s 的半径要在 0–5000 公里之间", z.Key)
		}
	case ZonePolygon:
		mp, err := ParseGeometry(z.Geometry)
		if err != nil {
			return nil, fmt.Errorf("区域 %s：%w", z.Key, err)
		}
		c.shape, c.bound = mp, mp.Bound()
	default:
		return nil, fmt.Errorf("区域 %s 的画法 %q 无效", z.Key, z.Kind)
	}
	return c, nil
}

// ParseGeometry 解析并校验多边形：Polygon 或 MultiPolygon，环闭合、至少三个顶点、坐标在范围内、不跨 180° 经线
// （平面包含判定在 180° 经线两侧不成立）
func ParseGeometry(raw json.RawMessage) (orb.MultiPolygon, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("缺少多边形")
	}
	g, err := geojson.UnmarshalGeometry(raw)
	if err != nil {
		return nil, fmt.Errorf("多边形不是合法的 GeoJSON：%w", err)
	}
	var mp orb.MultiPolygon
	switch t := g.Geometry().(type) {
	case orb.Polygon:
		mp = orb.MultiPolygon{t}
	case orb.MultiPolygon:
		mp = t
	default:
		return nil, fmt.Errorf("只支持 Polygon 与 MultiPolygon，收到 %s", g.Type)
	}
	if len(mp) == 0 {
		return nil, fmt.Errorf("多边形为空")
	}
	for pi, poly := range mp {
		if len(poly) == 0 {
			return nil, fmt.Errorf("第 %d 个多边形没有外环", pi+1)
		}
		for ri, ring := range poly {
			if len(ring) < 4 || !ring.Closed() {
				return nil, fmt.Errorf("第 %d 个多边形的第 %d 个环未闭合或顶点少于 3 个", pi+1, ri+1)
			}
			for _, pt := range ring {
				if math.IsNaN(pt[0]) || math.IsNaN(pt[1]) || pt[0] < -180 || pt[0] > 180 || pt[1] < -90 || pt[1] > 90 {
					return nil, fmt.Errorf("第 %d 个多边形有坐标超出范围", pi+1)
				}
			}
			if b := ring.Bound(); b.Max[0]-b.Min[0] > 180 {
				return nil, fmt.Errorf("第 %d 个多边形跨过 180° 经线，请分成两个", pi+1)
			}
		}
	}
	return mp, nil
}
