package ingest

import (
	"context"
	"testing"
	"time"

	"aegis/services/risk/events"
	"aegis/services/risk/internal/sources"
	"aegis/services/risk/netgeo"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// 主服务的业务事件只带 IP：属地与代表坐标由 ingest 按 netgeo 补齐；决策事件自带的不动
func TestFillGeo(t *testing.T) {
	e := events.Event{IP: "223.104.196.131"}
	fillGeo(&e)
	if e.Country != "CN" || e.City != "威海市" || e.GeoPrecision != netgeo.PrecisionCity || e.Lat < 37 || e.Lat > 38 {
		t.Fatalf("应补齐威海的属地与坐标：%+v", e)
	}
	d := events.Event{IP: "223.104.196.131", Country: "JP", Lat: 35.6, Lng: 139.7, GeoPrecision: netgeo.PrecisionCity}
	fillGeo(&d)
	if d.Country != "JP" || d.Lat != 35.6 {
		t.Fatalf("已带坐标的事件不动：%+v", d)
	}
}

// 登录成功事件更新画像：重投与更早的事件不重复计入
func TestObserveLogins(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	profiles := sources.NewGeoProfiles(rdb)
	w := &Worker{GeoProfiles: profiles}
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

	login := func(id, ip string, at time.Time) events.Event {
		e := events.Event{ID: id, Type: events.TypeLoginSuccess, AppID: 7, UserID: 42, IP: ip, TS: at.UnixMilli()}
		fillGeo(&e)
		return e
	}
	first := login("e1", "223.104.196.131", t0)               // 威海
	second := login("e2", "218.26.81.223", t0.Add(time.Hour)) // 太原
	early := login("e0", "218.26.81.223", t0.Add(-time.Hour)) // 比已记的更早
	other := events.Event{ID: "x", Type: events.TypeLoginFail, AppID: 7, UserID: 42, IP: "218.26.81.223", TS: t0.UnixMilli()}
	if err := w.observeLogins(ctx, []events.Event{first, second, other}); err != nil {
		t.Fatal(err)
	}
	if err := w.observeLogins(ctx, []events.Event{second, early}); err != nil {
		t.Fatal(err)
	}
	p, err := profiles.Get(ctx, 7, 42)
	if err != nil || p == nil {
		t.Fatalf("画像：%v %v", p, err)
	}
	if p.Logins != 2 || p.Last == nil || p.Last.City != "太原市" || len(p.Places) != 2 || p.LastEvent != "e2" {
		t.Fatalf("两次登录各计一次，重投与更早的事件跳过：%+v", p)
	}
	if err := profiles.Delete(ctx, 7, 42); err != nil {
		t.Fatal(err)
	}
	if p, _ := profiles.Get(ctx, 7, 42); p != nil {
		t.Fatal("删号后画像应删除")
	}
}
