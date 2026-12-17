package geopolicy

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"aegis/services/risk/netgeo"
)

// Anomaly 异地登录的判定阈值（发布在地理策略里；分值在规则里，见风控模板「地理异常」）
type Anomaly struct {
	// MaxSpeedKMH 两次登录之间的移动速度超过它算「不可能旅行」，默认 900（民航巡航速度附近）
	MaxSpeedKMH float64 `json:"maxSpeedKmh"`
	// MinTravelKM 扣掉定位不确定半径后至少移动这么远才判速度，默认 100
	MinTravelKM float64 `json:"minTravelKm"`
	// MaxGapHours 两次登录间隔超过它不判速度，默认 24
	MaxGapHours float64 `json:"maxGapHours"`
	// MinLogins 画像里至少有这么多次登录，才判新国家、新省份、新城市与远离常住地，默认 3
	MinLogins int `json:"minLogins"`
	// HomeMinKM 远离常住地的最小距离，默认 500
	HomeMinKM float64 `json:"homeMinKm"`
	// HomeRadiusFactor 远离常住地：超过常住范围半径的几倍，默认 3
	HomeRadiusFactor float64 `json:"homeRadiusFactor"`
	// HomeHalfLifeDays 常住地按登录次数加权，权重随时间减半的天数，默认 30
	HomeHalfLifeDays float64 `json:"homeHalfLifeDays"`
	// Notify 登录成功后发现这些信号时给本人发「异常登录提醒」站内信
	Notify []string `json:"notify"`
}

// 异常信号（Signals 里的布尔字段，也是 Notify 的取值）
const (
	SignalImpossibleTravel = "impossible_travel"
	SignalNewCountry       = "new_country"
	SignalNewProvince      = "new_province"
	SignalNewCity          = "new_city"
	SignalFarFromHome      = "far_from_home"
)

// AllSignals 全部异常信号（控制台的提醒勾选项）
func AllSignals() []string {
	return []string{SignalImpossibleTravel, SignalNewCountry, SignalNewProvince, SignalNewCity, SignalFarFromHome}
}

// DefaultAnomaly 默认阈值
func DefaultAnomaly() Anomaly {
	return Anomaly{MaxSpeedKMH: 900, MinTravelKM: 100, MaxGapHours: 24, MinLogins: 3, HomeMinKM: 500, HomeRadiusFactor: 3, HomeHalfLifeDays: 30,
		Notify: []string{SignalImpossibleTravel, SignalNewCountry}}
}

// WithDefaults 零值项用默认值
func (a Anomaly) WithDefaults() Anomaly {
	d := DefaultAnomaly()
	if a.MaxSpeedKMH <= 0 {
		a.MaxSpeedKMH = d.MaxSpeedKMH
	}
	if a.MinTravelKM <= 0 {
		a.MinTravelKM = d.MinTravelKM
	}
	if a.MaxGapHours <= 0 {
		a.MaxGapHours = d.MaxGapHours
	}
	if a.MinLogins <= 0 {
		a.MinLogins = d.MinLogins
	}
	if a.HomeMinKM <= 0 {
		a.HomeMinKM = d.HomeMinKM
	}
	if a.HomeRadiusFactor <= 0 {
		a.HomeRadiusFactor = d.HomeRadiusFactor
	}
	if a.HomeHalfLifeDays <= 0 {
		a.HomeHalfLifeDays = d.HomeHalfLifeDays
	}
	if a.Notify == nil {
		a.Notify = []string{}
	}
	return a
}

// Validate 阈值范围
func (a Anomaly) Validate() error {
	a = a.WithDefaults()
	switch {
	case a.MaxSpeedKMH < 100 || a.MaxSpeedKMH > 5000:
		return fmt.Errorf("不可能旅行的速度阈值要在 100–5000 km/h 之间")
	case a.MinTravelKM > 5000:
		return fmt.Errorf("最小移动距离不能超过 5000 公里")
	case a.MaxGapHours > 168:
		return fmt.Errorf("判速度的最长间隔不能超过 168 小时")
	case a.MinLogins > 100:
		return fmt.Errorf("最少登录次数不能超过 100")
	case a.HomeMinKM > 20000:
		return fmt.Errorf("远离常住地的最小距离不能超过 20000 公里")
	case a.HomeRadiusFactor > 50:
		return fmt.Errorf("常住范围倍数不能超过 50")
	case a.HomeHalfLifeDays > 365:
		return fmt.Errorf("常住地半衰期不能超过 365 天")
	}
	for _, s := range a.Notify {
		if !slices.Contains(AllSignals(), s) {
			return fmt.Errorf("提醒信号 %q 无效", s)
		}
	}
	return nil
}

// Visit 一次登录的落点
type Visit struct {
	Country   string  `json:"c"`
	Province  string  `json:"p,omitempty"`
	City      string  `json:"t,omitempty"`
	Lat       float64 `json:"la,omitempty"`
	Lng       float64 `json:"lo,omitempty"`
	Precision string  `json:"pr,omitempty"`
	IP        string  `json:"ip,omitempty"`
	At        int64   `json:"at"` // 毫秒
}

// VisitOf 地点 + 时刻
func VisitOf(p Place, ip string, at time.Time) Visit {
	return Visit{Country: p.Country, Province: p.Province, City: p.City, Lat: p.Lat, Lng: p.Lng, Precision: p.Precision, IP: ip, At: at.UnixMilli()}
}

func (v Visit) hasPoint() bool { return v.Precision != "" }

// PlaceStat 画像里的一个常去地点（按城市归并）
type PlaceStat struct {
	Country   string  `json:"c"`
	Province  string  `json:"p,omitempty"`
	City      string  `json:"t,omitempty"`
	Lat       float64 `json:"la,omitempty"`
	Lng       float64 `json:"lo,omitempty"`
	Precision string  `json:"pr,omitempty"`
	Count     int     `json:"n"`
	FirstAt   int64   `json:"f"`
	LastAt    int64   `json:"l"`
}

// 画像的容量：地点按最近使用保留，国家与省份按最近出现保留
const (
	maxPlaces    = 32
	maxCountries = 64
	maxProvinces = 128
)

// Profile 一个账号的登录地理画像（Redis Cluster，risk-ingest 写、risk-decision 读）
type Profile struct {
	Logins    int              `json:"n"`
	Last      *Visit           `json:"last,omitempty"`
	LastEvent string           `json:"ev,omitempty"` // 最后处理的登录事件 ID（重投不重复计）
	Places    []PlaceStat      `json:"places,omitempty"`
	Countries map[string]int64 `json:"countries,omitempty"` // 国家 → 最近出现（毫秒）
	Provinces map[string]int64 `json:"provinces,omitempty"` // 国家/省份 → 最近出现
}

func provinceKey(country, province string) string { return country + "/" + province }

// Observe 记一次登录。比画像里最后一次更早的（乱序重投）只计入地点统计，不改「上一次」
func (p *Profile) Observe(v Visit) {
	if v.Country == "" {
		return
	}
	p.Logins++
	if p.Countries == nil {
		p.Countries = map[string]int64{}
	}
	if p.Provinces == nil {
		p.Provinces = map[string]int64{}
	}
	p.Countries[v.Country] = max(p.Countries[v.Country], v.At)
	if v.Province != "" {
		k := provinceKey(v.Country, v.Province)
		p.Provinces[k] = max(p.Provinces[k], v.At)
	}
	found := false
	for i := range p.Places {
		s := &p.Places[i]
		if s.Country == v.Country && s.Province == v.Province && s.City == v.City {
			s.Count++
			s.LastAt = max(s.LastAt, v.At)
			found = true
			break
		}
	}
	if !found {
		p.Places = append(p.Places, PlaceStat{Country: v.Country, Province: v.Province, City: v.City, Lat: v.Lat, Lng: v.Lng,
			Precision: v.Precision, Count: 1, FirstAt: v.At, LastAt: v.At})
	}
	if p.Last == nil || v.At >= p.Last.At {
		last := v
		p.Last = &last
	}
	p.trim()
}

func (p *Profile) trim() {
	if len(p.Places) > maxPlaces {
		sort.SliceStable(p.Places, func(i, j int) bool { return p.Places[i].LastAt > p.Places[j].LastAt })
		p.Places = p.Places[:maxPlaces]
	}
	trimMap(p.Countries, maxCountries)
	trimMap(p.Provinces, maxProvinces)
}

func trimMap(m map[string]int64, limit int) {
	if len(m) <= limit {
		return
	}
	type kv struct {
		k string
		v int64
	}
	all := make([]kv, 0, len(m))
	for k, v := range m {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v || (all[i].v == all[j].v && all[i].k < all[j].k) })
	for _, e := range all[limit:] {
		delete(m, e.k)
	}
}

// Home 常住地与常住范围半径：地点按「登录次数 × 时间衰减」加权，权重最大的是常住地；
// 半径是其余地点到它的加权 90 分位距离（不小于常住地本身的定位不确定半径）
func (p *Profile) Home(now time.Time, halfLifeDays float64) (home PlaceStat, radiusKM float64, ok bool) {
	if p == nil || len(p.Places) == 0 {
		return PlaceStat{}, 0, false
	}
	if halfLifeDays <= 0 {
		halfLifeDays = DefaultAnomaly().HomeHalfLifeDays
	}
	weight := func(s PlaceStat) float64 {
		ageDays := float64(now.UnixMilli()-s.LastAt) / 86400000
		if ageDays < 0 {
			ageDays = 0
		}
		return float64(s.Count) * math.Pow(0.5, ageDays/halfLifeDays)
	}
	best, bestW := -1, -1.0
	for i, s := range p.Places {
		if s.Precision == "" {
			continue
		}
		if w := weight(s); w > bestW {
			best, bestW = i, w
		}
	}
	if best < 0 {
		return PlaceStat{}, 0, false
	}
	home = p.Places[best]
	type dw struct{ d, w float64 }
	var ds []dw
	total := 0.0
	for _, s := range p.Places {
		if s.Precision == "" {
			continue
		}
		w := weight(s)
		ds = append(ds, dw{DistanceKM(home.Lat, home.Lng, s.Lat, s.Lng), w})
		total += w
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i].d < ds[j].d })
	acc := 0.0
	for _, e := range ds {
		acc += e.w
		if acc >= total*0.9 {
			radiusKM = e.d
			break
		}
	}
	return home, max(radiusKM, netgeo.PrecisionRadiusKM(home.Precision)), true
}

// Signals 一次登录相对画像的地理事实（表达式里的 geo.*）
type Signals struct {
	Profiled         bool    `json:"profiled"` // 画像里有过登录
	Logins           int     `json:"logins"`
	KnownCountries   int     `json:"knownCountries"`
	TravelKM         float64 `json:"travelKm"`   // 与上次登录的距离，已扣除两端的定位不确定半径
	GapMinutes       float64 `json:"gapMinutes"` // 距上次登录的分钟数
	SpeedKMH         float64 `json:"speedKmh"`   // 间隔不超过 MaxGapHours 时的移动速度
	HomeKM           float64 `json:"homeKm"`     // 与常住地的距离（未扣半径）
	HomeRadiusKM     float64 `json:"homeRadiusKm"`
	ImpossibleTravel bool    `json:"impossibleTravel"`
	NewCountry       bool    `json:"newCountry"`
	NewProvince      bool    `json:"newProvince"`
	NewCity          bool    `json:"newCity"`
	FarFromHome      bool    `json:"farFromHome"`
	Last             *Visit  `json:"last,omitempty"`
	Home             *Visit  `json:"home,omitempty"`
}

// Names 命中的异常信号名
func (s Signals) Names() []string {
	var out []string
	for _, e := range []struct {
		on   bool
		name string
	}{{s.ImpossibleTravel, SignalImpossibleTravel}, {s.NewCountry, SignalNewCountry}, {s.NewProvince, SignalNewProvince},
		{s.NewCity, SignalNewCity}, {s.FarFromHome, SignalFarFromHome}} {
		if e.on {
			out = append(out, e.name)
		}
	}
	return out
}

// Any 命中任一信号
func (s Signals) Any() bool { return len(s.Names()) > 0 }

// Describe 给人看的一句话（geo.anomaly 事件与提醒）
func (s Signals) Describe(v Visit) string {
	var parts []string
	if s.ImpossibleTravel {
		parts = append(parts, fmt.Sprintf("%.0f 分钟内移动约 %.0f 公里（%.0f km/h）", s.GapMinutes, s.TravelKM, s.SpeedKMH))
	}
	if s.NewCountry {
		parts = append(parts, "首次从 "+v.Country+" 登录")
	} else if s.NewProvince {
		parts = append(parts, "首次从 "+v.Province+" 登录")
	} else if s.NewCity {
		parts = append(parts, "首次从 "+v.City+" 登录")
	}
	if s.FarFromHome {
		parts = append(parts, fmt.Sprintf("距常住地约 %.0f 公里", s.HomeKM))
	}
	return strings.Join(parts, "；")
}

// Assess 判定一次登录（v）相对画像（p，登录之前的状态）的地理信号
func Assess(p *Profile, v Visit, a Anomaly, now time.Time) Signals {
	a = a.WithDefaults()
	var s Signals
	if p == nil || p.Logins == 0 || v.Country == "" {
		return s
	}
	s.Profiled, s.Logins, s.KnownCountries = true, p.Logins, len(p.Countries)
	if last := p.Last; last != nil {
		l := *last
		s.Last = &l
		s.GapMinutes = math.Max(0, float64(v.At-last.At)/60000)
		if v.hasPoint() && last.hasPoint() {
			d := DistanceKM(last.Lat, last.Lng, v.Lat, v.Lng) - netgeo.PrecisionRadiusKM(last.Precision) - netgeo.PrecisionRadiusKM(v.Precision)
			s.TravelKM = math.Max(0, d)
			if s.GapMinutes <= a.MaxGapHours*60 && s.TravelKM > 0 {
				// 同一分钟内的两次登录按一分钟算，免得速度无穷大
				s.SpeedKMH = s.TravelKM / (math.Max(s.GapMinutes, 1) / 60)
				s.ImpossibleTravel = s.TravelKM >= a.MinTravelKM && s.SpeedKMH > a.MaxSpeedKMH
			}
		}
	}
	if p.Logins >= a.MinLogins {
		_, knownCountry := p.Countries[v.Country]
		s.NewCountry = !knownCountry
		if knownCountry && v.Province != "" {
			_, knownProvince := p.Provinces[provinceKey(v.Country, v.Province)]
			s.NewProvince = !knownProvince
			if knownProvince && v.City != "" {
				s.NewCity = !slices.ContainsFunc(p.Places, func(ps PlaceStat) bool {
					return ps.Country == v.Country && ps.Province == v.Province && ps.City == v.City
				})
			}
		}
	}
	if home, radius, ok := p.Home(now, a.HomeHalfLifeDays); ok {
		hv := Visit{Country: home.Country, Province: home.Province, City: home.City, Lat: home.Lat, Lng: home.Lng, Precision: home.Precision, At: home.LastAt}
		s.Home, s.HomeRadiusKM = &hv, radius
		if v.hasPoint() {
			s.HomeKM = DistanceKM(home.Lat, home.Lng, v.Lat, v.Lng)
			s.FarFromHome = p.Logins >= a.MinLogins && s.HomeKM > math.Max(a.HomeMinKM, radius*a.HomeRadiusFactor)
		}
	}
	return s
}

// ShouldNotify 这次的信号里有没有设置为要提醒本人的
func (a Anomaly) ShouldNotify(s Signals) bool {
	for _, n := range s.Names() {
		if slices.Contains(a.Notify, n) {
			return true
		}
	}
	return false
}
