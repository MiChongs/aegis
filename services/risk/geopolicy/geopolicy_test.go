package geopolicy

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"aegis/services/risk/netgeo"
)

var (
	beijing  = Place{Country: "CN", Province: "北京市", City: "北京市", Lat: 39.9075, Lng: 116.3972, Precision: netgeo.PrecisionCity}
	shanghai = Place{Country: "CN", Province: "上海市", City: "上海市", Lat: 31.2222, Lng: 121.4581, Precision: netgeo.PrecisionCity}
	tianjin  = Place{Country: "CN", Province: "天津市", City: "天津市", Lat: 39.1422, Lng: 117.1767, Precision: netgeo.PrecisionCity}
	tokyo    = Place{Country: "JP", Province: "Tokyo", City: "Tokyo", Lat: 35.6895, Lng: 139.6917, Precision: netgeo.PrecisionCity}
	// 只认到省份的地址：代表点是省会
	shandongOnly = Place{Country: "CN", Province: "山东省", Lat: 36.6683, Lng: 116.9972, Precision: netgeo.PrecisionProvince}
)

// 北京六环附近的一个方框
const beijingBox = `{"type":"Polygon","coordinates":[[[116.0,39.6],[116.8,39.6],[116.8,40.2],[116.0,40.2],[116.0,39.6]]]}`

func mustCompile(t *testing.T, p Policy) *Program {
	t.Helper()
	prog, err := Compile(p)
	if err != nil {
		t.Fatalf("编译失败：%v", err)
	}
	return prog
}

func TestZoneShapes(t *testing.T) {
	prog := mustCompile(t, Policy{Zones: []Zone{
		{Key: "bj_box", Name: "北京方框", Kind: ZonePolygon, Geometry: json.RawMessage(beijingBox)},
		{Key: "bj_200", Name: "北京 200 公里", Kind: ZoneCircle, CenterLat: 39.9, CenterLng: 116.4, RadiusKM: 200},
		{Key: "north", Name: "京津", Kind: ZoneRegions, Regions: []Region{{Country: "CN", Province: "北京市"}, {Country: "cn", Province: "天津市", City: "天津市"}}},
		{Key: "shandong_coarse", Name: "山东（省级可判）", Kind: ZoneCircle, CenterLat: 36.67, CenterLng: 117.0, RadiusKM: 50, MinPrecision: netgeo.PrecisionProvince},
		{Key: "shandong_fine", Name: "山东（只认城市）", Kind: ZoneCircle, CenterLat: 36.67, CenterLng: 117.0, RadiusKM: 50},
	}})
	cases := []struct {
		name string
		p    Place
		want []string
	}{
		{"北京", beijing, []string{"bj_box", "bj_200", "north"}},
		{"天津在圆内、方框外", tianjin, []string{"bj_200", "north"}},
		{"上海都不在", shanghai, nil},
		{"省级精度只对允许省级的区域判定", shandongOnly, []string{"shandong_coarse"}},
		{"认不出国家", Place{}, nil},
	}
	for _, c := range cases {
		got := prog.ZonesOf(c.p)
		if len(got) != len(c.want) {
			t.Errorf("%s：%v，应为 %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s：%v，应为 %v", c.name, got, c.want)
			}
		}
	}
}

func TestParseGeometryRejects(t *testing.T) {
	bad := map[string]string{
		"不是 JSON":   `{"type":`,
		"点":         `{"type":"Point","coordinates":[1,2]}`,
		"未闭合":       `{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1]]]}`,
		"跨 180° 经线": `{"type":"Polygon","coordinates":[[[170,0],[-170,0],[-170,10],[170,10],[170,0]]]}`,
		"坐标越界":      `{"type":"Polygon","coordinates":[[[0,0],[200,0],[200,1],[0,1],[0,0]]]}`,
	}
	for name, raw := range bad {
		if _, err := ParseGeometry(json.RawMessage(raw)); err == nil {
			t.Errorf("%s 应报错", name)
		}
	}
}

func TestCompileCollectsAllIssues(t *testing.T) {
	_, err := Compile(Policy{
		Zones: []Zone{{Key: "Bad Key", Name: "x", Kind: ZoneCircle, RadiusKM: 1}, {Key: "ok_zone", Name: "", Kind: ZoneRegions}},
		Rules: []AccessRule{
			{ID: "r1", Target: TargetZone, Zones: []string{"missing"}, Action: ActionBlock, Enabled: true},
			{ID: "r2", Target: TargetASN, Action: "drop", Enabled: true},
		},
		Anomaly: Anomaly{MaxSpeedKMH: 10},
	})
	var ce *CompileError
	if !errors.As(err, &ce) || len(ce.Issues) != 5 {
		t.Fatalf("应一次给出 5 个问题，得到 %v", err)
	}
}

func TestAccessOrderAndAllowList(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	prog := mustCompile(t, Policy{
		Zones: []Zone{{Key: "north", Name: "京津", Kind: ZoneRegions, Regions: []Region{{Country: "CN", Province: "北京市"}, {Country: "CN", Province: "天津市"}}}},
		Rules: []AccessRule{
			{ID: "allow_cn", Name: "只允许国内", Target: TargetRegion, Regions: []Region{{Country: "CN"}}, Action: ActionAllow, Priority: 10, Enabled: true},
			{ID: "block_north", Name: "封京津", Target: TargetZone, Zones: []string{"north"}, Action: ActionBlock, Mode: "tarpit", Priority: 20, Enabled: true},
			{ID: "watch_isp", Name: "看移动", Target: TargetISP, ISPs: []string{"移动"}, Action: ActionMonitor, Priority: 30, Enabled: true},
			{ID: "expired", Name: "过期的封上海", Target: TargetRegion, Regions: []Region{{Country: "CN", Province: "上海市"}}, Action: ActionBlock, Priority: 99, Enabled: true, ExpiresAt: &past},
			{ID: "disabled", Name: "停用的封日本", Target: TargetRegion, Regions: []Region{{Country: "JP"}}, Action: ActionAllow, Priority: 99, Enabled: false},
		},
	})
	bj := beijing
	bj.ISP = "移动"
	v := prog.Access(bj, now)
	if !v.Blocked || v.Rule == nil || v.Rule.ID != "block_north" || v.Mode != "tarpit" || len(v.Monitors) != 1 {
		t.Fatalf("北京应被高优先级的京津规则拦截并记下观察：%+v", v)
	}
	if v := prog.Access(shanghai, now); v.Blocked || v.Rule == nil || v.Rule.ID != "allow_cn" {
		t.Fatalf("上海命中放行（过期规则不算）：%+v", v)
	}
	if v := prog.Access(tokyo, now); !v.Blocked || !v.Outside || v.Reason != ReasonOutside {
		t.Fatalf("东京不在允许名单里应被拦（停用规则不算）：%+v", v)
	}
	if v := prog.Access(Place{}, now); v.Blocked {
		t.Fatalf("认不出国家的地址放行：%+v", v)
	}
}

func TestAccessASN(t *testing.T) {
	prog := mustCompile(t, Policy{Rules: []AccessRule{{ID: "a", Target: TargetASN, ASNs: []int64{4134}, Action: ActionBlock, Enabled: true}}})
	if v := prog.Access(Place{Country: "CN", ASN: 4134}, time.Now()); !v.Blocked {
		t.Fatal("ASN 4134 应被拦")
	}
	if v := prog.Access(Place{Country: "CN", ASN: 4837}, time.Now()); v.Blocked {
		t.Fatal("ASN 4837 不该被拦")
	}
}

func TestChecksumIgnoresPublishInfo(t *testing.T) {
	p := Policy{Zones: []Zone{{Key: "a1", Name: "a", Kind: ZoneCircle, RadiusKM: 1}}}
	q := p
	q.Version, q.PublishedBy, q.Note, q.PublishedAt = "v2", "me", "改备注", time.Now()
	if p.ComputeChecksum() != q.ComputeChecksum() {
		t.Fatal("发布信息不该影响摘要")
	}
	q.Zones = []Zone{{Key: "a1", Name: "b", Kind: ZoneCircle, RadiusKM: 1}}
	if p.ComputeChecksum() == q.ComputeChecksum() {
		t.Fatal("内容变了摘要应变")
	}
}

func visit(p Place, at time.Time) Visit { return VisitOf(p, "", at) }

func TestImpossibleTravel(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	var prof Profile
	prof.Observe(visit(beijing, t0))
	a := DefaultAnomaly()
	// 北京 → 上海约 1070 公里，30 分钟
	s := Assess(&prof, visit(shanghai, t0.Add(30*time.Minute)), a, t0.Add(30*time.Minute))
	if !s.ImpossibleTravel || s.SpeedKMH < 1500 {
		t.Fatalf("北京到上海 30 分钟应是不可能旅行：%+v", s)
	}
	// 北京 → 天津约 110 公里，扣掉两端各 50 公里只剩约 10 公里，不判速度
	if s := Assess(&prof, visit(tianjin, t0.Add(5*time.Minute)), a, t0); s.ImpossibleTravel {
		t.Fatalf("相邻城市不算不可能旅行：%+v", s)
	}
	// 间隔超过 24 小时不判速度
	if s := Assess(&prof, visit(tokyo, t0.Add(25*time.Hour)), a, t0); s.ImpossibleTravel || s.SpeedKMH != 0 {
		t.Fatalf("间隔过长不判速度：%+v", s)
	}
}

func TestNewPlacesNeedHistory(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	var prof Profile
	prof.Observe(visit(beijing, t0))
	a := DefaultAnomaly()
	at := t0.Add(48 * time.Hour)
	if s := Assess(&prof, visit(tokyo, at), a, at); s.NewCountry {
		t.Fatal("登录次数不够时不判新国家")
	}
	prof.Observe(visit(beijing, t0.Add(time.Hour)))
	prof.Observe(visit(beijing, t0.Add(2*time.Hour)))
	s := Assess(&prof, visit(tokyo, at), a, at)
	if !s.NewCountry || s.NewProvince || !s.FarFromHome || s.Home == nil || s.Home.City != "北京市" {
		t.Fatalf("三次北京之后从东京登录：新国家、远离常住地：%+v", s)
	}
	if s := Assess(&prof, visit(shanghai, at), a, at); s.NewCountry || !s.NewProvince || !s.FarFromHome {
		t.Fatalf("上海：新省份、远离常住地（1070 公里 > 500）：%+v", s)
	}
	if s := Assess(&prof, visit(tianjin, at), a, at); !s.NewProvince || s.FarFromHome {
		t.Fatalf("天津：新省份、不算远离：%+v", s)
	}
	if !a.ShouldNotify(Signals{NewCountry: true}) || a.ShouldNotify(Signals{NewProvince: true}) {
		t.Fatal("默认只提醒不可能旅行与新国家")
	}
}

func TestProfileBoundsAndReplay(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var prof Profile
	for i := 0; i < 100; i++ {
		p := Place{Country: "CN", Province: "P", City: string(rune('A' + i%60)), Lat: 30, Lng: 110, Precision: netgeo.PrecisionCity}
		prof.Observe(visit(p, t0.Add(time.Duration(i)*time.Hour)))
	}
	if len(prof.Places) != maxPlaces || prof.Logins != 100 {
		t.Fatalf("地点按最近保留 %d 个：%d，登录 %d", maxPlaces, len(prof.Places), prof.Logins)
	}
	last := prof.Last.At
	prof.Observe(visit(beijing, t0)) // 更早的事件
	if prof.Last.At != last {
		t.Fatal("乱序的旧事件不改「上一次」")
	}
}
