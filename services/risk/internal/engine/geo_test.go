package engine

import (
	"context"
	"testing"
	"time"

	"aegis/services/risk/geopolicy"
	"aegis/services/risk/internal/bundle"
	"aegis/services/risk/netgeo"
)

func geoBundle() bundle.Bundle {
	return bundle.Bundle{
		Version: "g1",
		Scene:   bundle.Scene{Key: "login", Name: "登录", TimeoutMS: 200, FailMode: "open"},
		Rules: []bundle.Rule{
			{Key: "geo_travel", Name: "不可能旅行", Dimension: bundle.DimGeo, Expr: "geo.impossible_travel", Score: 60, Mode: bundle.ModeEnforce,
				Reason: "{{geo.gap_minutes}} 分钟移动 {{geo.travel_km}} 公里"},
			{Key: "geo_zone", Name: "在核心区域", Dimension: bundle.DimGeo, Expr: `"bj" in geo.zones`, Score: 5, Mode: bundle.ModeEnforce},
		},
	}
}

// 模拟器给了坐标：落点按城市精度用它，区域按它判定；画像只在账号确认存在时读，信号进 geo.*
func TestGeoSignalsInEnv(t *testing.T) {
	p := compileTest(t, geoBundle())
	geo, err := geopolicy.Compile(geopolicy.Policy{Zones: []geopolicy.Zone{
		{Key: "bj", Name: "北京", Kind: geopolicy.ZoneCircle, CenterLat: 39.9, CenterLng: 116.4, RadiusKM: 100},
	}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	var prof geopolicy.Profile
	prof.Observe(geopolicy.Visit{Country: "CN", Province: "上海市", City: "上海市", Lat: 31.2222, Lng: 121.4581, Precision: netgeo.PrecisionCity, At: now.Add(-30 * time.Minute).UnixMilli()})

	req := Request{Scene: "login", AppID: 1, UserID: 42, IP: "8.8.8.8", Now: now, Geo: Geo{Country: "CN", Province: "北京市", City: "北京市", Lat: 39.9075, Lng: 116.3972}}
	res, err := p.Evaluate(context.Background(), req, FixedSources{Profile: &prof}, Options{Geo: geo})
	if err != nil {
		t.Fatal(err)
	}
	g := res.Env.Geo
	if !g.Located || g.Precision != netgeo.PrecisionCity || len(g.Zones) != 1 || g.Zones[0] != "bj" {
		t.Fatalf("落点与区域：%+v", g)
	}
	if !g.Profiled || !g.ImpossibleTravel || g.SpeedKMH < 1500 {
		t.Fatalf("上海 30 分钟后在北京应是不可能旅行：%+v", g)
	}
	if res.Score != 65 || len(res.Hits) != 2 {
		t.Fatalf("两条地理规则都应命中：score=%d hits=%+v", res.Score, res.Hits)
	}

	// 没登录、也没认出账号：不读画像
	req.UserID = 0
	res, err = p.Evaluate(context.Background(), req, FixedSources{Profile: &prof}, Options{Geo: geo})
	if err != nil {
		t.Fatal(err)
	}
	if res.Env.Geo.Profiled || res.Score != 5 {
		t.Fatalf("未确认账号不读画像：%+v score=%d", res.Env.Geo, res.Score)
	}
}

// 没给坐标时按属地取代表点（netgeo）
func TestGeoPointFromNetgeo(t *testing.T) {
	env := BuildEnv(Request{Scene: "login", IP: "223.104.196.131", Now: time.Now()})
	if !env.Geo.Located || env.Geo.Precision != netgeo.PrecisionCity || env.Geo.Lat < 37 || env.Geo.Lat > 38 {
		t.Fatalf("威海的地址应有城市级坐标：%+v", env.Geo)
	}
	if env := BuildEnv(Request{Scene: "login", IP: "10.0.0.1", Now: time.Now()}); env.Geo.Located {
		t.Fatalf("内网地址没有坐标：%+v", env.Geo)
	}
}
