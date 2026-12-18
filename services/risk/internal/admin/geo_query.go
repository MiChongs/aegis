package admin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"aegis/services/risk/events"
	"aegis/services/risk/geopolicy"
	"aegis/services/risk/internal/bundle"
	"aegis/services/risk/internal/sources"
	riskv1 "aegis/services/risk/kitex_gen/aegis/risk/v1"
	"aegis/services/risk/netgeo"

	"github.com/cloudwego/hertz/pkg/app"
)

// 地理态势与查询，数据都在 ClickHouse：
//   - geo_access_minute：主服务防火墙按地理访问规则的命中（按分钟汇总，见 events.TypeGeoAccess）
//   - events：login.success（登录位置）、geo.anomaly（登录后判出的异常）
//   - decisions：风控决策的位置与结论
//
// 位置是属地的代表坐标（netgeo），同一城市的请求都在同一个点上，所以热力按属地聚合，不再按经纬度网格切分。

var errNoCH = errors.New("ClickHouse 未接入")

// geoRuleHits 各访问规则一段时间内的命中次数
func (s *Server) geoRuleHits(ctx context.Context, window time.Duration) map[string]int64 {
	out := map[string]int64{}
	if s.CH == nil {
		return out
	}
	var rows []struct {
		Rule string `ch:"rule_id"`
		N    uint64 `ch:"n"`
	}
	if err := s.CH.Conn().Select(ctx, &rows, "SELECT rule_id, sum(n) AS n FROM geo_access_minute WHERE minute >= ? GROUP BY rule_id",
		time.Now().Add(-window).UTC()); err != nil {
		return out
	}
	for _, r := range rows {
		out[r.Rule] = int64(r.N)
	}
	return out
}

// geoRuleKeys 场景里地理维度的规则键（决策流水里按它们数命中）
func (s *Server) geoRuleKeys(ctx context.Context) []string {
	rules, err := s.Store.ListRules(ctx, "")
	if err != nil {
		return nil
	}
	var keys []string
	for _, r := range rules {
		if r.Dimension == bundle.DimGeo && r.Enabled {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

func (s *Server) geoOverview(ctx context.Context, c *app.RequestContext) (any, error) {
	out := map[string]any{}
	live, st, err := s.liveGeo(ctx)
	if err != nil {
		return nil, err
	}
	if live != nil {
		out["live"] = map[string]any{"id": live.ID, "version": live.Version, "publishedAt": live.PublishedAt, "publishedBy": live.PublishedBy, "note": live.Note}
	}
	out["state"] = st
	draft, err := s.Store.BuildGeoPolicy(ctx)
	if err != nil {
		return nil, err
	}
	issues := 0
	if _, err := geopolicy.Compile(draft); err != nil {
		var ce *geopolicy.CompileError
		if errors.As(err, &ce) {
			issues = len(ce.Issues)
		}
	}
	var lp *geopolicy.Policy
	if live != nil {
		lp = &live.Policy
	}
	out["changes"] = geoChanges(draft, lp)
	out["issues"] = issues
	now := time.Now()
	active := map[string]int{}
	for _, r := range draft.Rules {
		if r.Active(now) {
			active[r.Action]++
		}
	}
	out["counts"] = map[string]any{"zones": len(draft.Zones), "rules": len(draft.Rules), "active": active}

	// 决策实例实际加载的版本（经 Kitex 负载均衡问到的那一个实例）
	if s.Decision != nil {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if resp, err := s.Decision.Status(cctx, &riskv1.StatusRequest{}); err == nil {
			out["decisionLoaded"] = map[string]any{"instance": resp.GetInstance(), "geoPolicy": resp.GetDependencies()["geo_policy"]}
		}
		cancel()
	}
	if s.CH == nil {
		out["analytics"] = "ClickHouse 未接入"
		return out, nil
	}

	since := now.Add(-24 * time.Hour).UTC()
	app := qapp(c)
	appCond, appArgs := "", []any{}
	if app != nil {
		appCond, appArgs = " AND app_id = ?", []any{*app}
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	run := func(name string, fn func() (any, error)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := fn()
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("%s：%w", name, err)
			}
			out[name] = v
		}()
	}
	conn := s.CH.Conn()
	run("access24h", func() (any, error) {
		var rows []struct {
			Action  string `ch:"action"`
			Outside uint8  `ch:"outside"`
			N       uint64 `ch:"n"`
		}
		err := conn.Select(ctx, &rows, "SELECT action, toUInt8(rule_id = '') AS outside, sum(n) AS n FROM geo_access_minute WHERE minute >= ? GROUP BY action, outside", since)
		res := map[string]uint64{"block": 0, "allow": 0, "monitor": 0, "outside": 0}
		for _, r := range rows {
			res[r.Action] += r.N
			if r.Outside == 1 && r.Action == geopolicy.ActionBlock {
				res["outside"] += r.N
			}
		}
		return res, err
	})
	run("anomalies24h", func() (any, error) {
		var n uint64
		err := conn.QueryRow(ctx, "SELECT count() FROM events WHERE type = ? AND ts >= ?"+appCond, append([]any{events.TypeGeoAnomaly, since}, appArgs...)...).Scan(&n)
		return n, err
	})
	run("ruleDecisions24h", func() (any, error) {
		keys := s.geoRuleKeys(ctx)
		if len(keys) == 0 {
			return uint64(0), nil
		}
		var n uint64
		err := conn.QueryRow(ctx, "SELECT sum(n) FROM rule_hits_hour WHERE hour >= ? AND has(?, rule)"+appCond, append([]any{since, keys}, appArgs...)...).Scan(&n)
		return n, err
	})
	run("trend", func() (any, error) {
		type point struct {
			Hour    time.Time `ch:"hour" json:"hour"`
			Block   uint64    `ch:"block" json:"block"`
			Monitor uint64    `ch:"monitor" json:"monitor"`
		}
		var access []point
		if err := conn.Select(ctx, &access, `SELECT toStartOfHour(minute) AS hour, sumIf(n, action = 'block') AS block, sumIf(n, action = 'monitor') AS monitor
			FROM geo_access_minute WHERE minute >= ? GROUP BY hour ORDER BY hour`, since); err != nil {
			return nil, err
		}
		var anomalies []struct {
			Hour time.Time `ch:"hour"`
			N    uint64    `ch:"n"`
		}
		if err := conn.Select(ctx, &anomalies, "SELECT toStartOfHour(ts) AS hour, count() AS n FROM events WHERE type = ? AND ts >= ?"+appCond+" GROUP BY hour",
			append([]any{events.TypeGeoAnomaly, since}, appArgs...)...); err != nil {
			return nil, err
		}
		byHour := map[int64]map[string]any{}
		start := since.Truncate(time.Hour)
		var series []map[string]any
		for h := start; !h.After(now); h = h.Add(time.Hour) {
			p := map[string]any{"hour": h, "block": uint64(0), "monitor": uint64(0), "anomaly": uint64(0)}
			byHour[h.Unix()] = p
			series = append(series, p)
		}
		for _, a := range access {
			if p := byHour[a.Hour.Unix()]; p != nil {
				p["block"], p["monitor"] = a.Block, a.Monitor
			}
		}
		for _, a := range anomalies {
			if p := byHour[a.Hour.Unix()]; p != nil {
				p["anomaly"] = a.N
			}
		}
		return series, nil
	})
	run("topBlocked", func() (any, error) {
		type row struct {
			Country  string  `ch:"country" json:"country"`
			Province string  `ch:"province" json:"province"`
			City     string  `ch:"city" json:"city"`
			Lat      float32 `ch:"lat" json:"lat"`
			Lng      float32 `ch:"lng" json:"lng"`
			N        uint64  `ch:"n" json:"count"`
		}
		var rows []row
		err := conn.Select(ctx, &rows, `SELECT country, province, city, any(lat) AS lat, any(lng) AS lng, sum(n) AS n FROM geo_access_minute
			WHERE action = 'block' AND minute >= ? GROUP BY country, province, city ORDER BY n DESC LIMIT 8`, since)
		return nonNilSlice(rows), err
	})
	wg.Wait()
	if firstErr != nil {
		out["analyticsError"] = firstErr.Error()
	}
	return out, nil
}

// placeRow 按属地聚合的一行
type placeRow struct {
	Country   string  `ch:"country" json:"country"`
	Province  string  `ch:"province" json:"province"`
	City      string  `ch:"city" json:"city"`
	Precision string  `ch:"precision" json:"precision"`
	Lat       float32 `ch:"lat" json:"lat"`
	Lng       float32 `ch:"lng" json:"lng"`
	N         uint64  `ch:"n" json:"count"`
}

// place 补坐标：早于坐标列的流水没有坐标，按属地取代表点
func (r placeRow) place() geopolicy.Place {
	p := geopolicy.Place{Country: r.Country, Province: r.Province, City: r.City, Lat: float64(r.Lat), Lng: float64(r.Lng), Precision: r.Precision}
	if p.Precision == "" && p.Country != "" {
		p.Lat, p.Lng, p.Precision = netgeo.PointOf(p.Country, p.Province, p.City)
	}
	return p
}

func placeKey(country, province, city string) string { return country + "|" + province + "|" + city }

// geoPreview 回测：一个区域草稿或一条访问规则草稿，在近 N 天的风控决策里会覆盖多少流量与账号
func (s *Server) geoPreview(ctx context.Context, c *app.RequestContext) (any, error) {
	var in struct {
		Zone  *geopolicy.Zone       `json:"zone"`
		Rule  *geopolicy.AccessRule `json:"rule"`
		Days  int                   `json:"days"`
		AppID int64                 `json:"appId"`
	}
	if err := bind(c, &in); err != nil {
		return nil, err
	}
	if s.CH == nil {
		return nil, errNoCH
	}
	if (in.Zone == nil) == (in.Rule == nil) {
		return nil, bad("区域与规则二选一")
	}
	days := min(max(in.Days, 1), 90)
	var match func(geopolicy.Place) (inside, outside bool)
	if in.Zone != nil {
		z := *in.Zone
		if z.Key == "" {
			z.Key = "preview"
		}
		prog, err := geopolicy.Compile(geopolicy.Policy{Zones: []geopolicy.Zone{z}})
		if err != nil {
			return nil, compileIssues(err)
		}
		match = func(p geopolicy.Place) (bool, bool) { return len(prog.ZonesOf(p)) > 0, false }
	} else {
		r := *in.Rule
		r.ID, r.Enabled, r.ExpiresAt = "preview", true, nil
		if r.Name == "" {
			r.Name = "preview"
		}
		zones, err := s.Store.ListGeoZones(ctx)
		if err != nil {
			return nil, err
		}
		pol := geopolicy.Policy{Rules: []geopolicy.AccessRule{r}}
		for _, z := range zones {
			pol.Zones = append(pol.Zones, z.Zone)
		}
		prog, err := geopolicy.Compile(pol)
		if err != nil {
			return nil, compileIssues(err)
		}
		now := time.Now()
		match = func(p geopolicy.Place) (bool, bool) {
			v := prog.Access(p, now)
			return (v.Rule != nil && v.Rule.ID == "preview") || len(v.Monitors) > 0, v.Outside
		}
	}

	since := time.Now().AddDate(0, 0, -days).UTC()
	appCond, appArgs := "", []any{}
	if in.AppID > 0 {
		appCond, appArgs = " AND app_id = ?", []any{in.AppID}
	}
	conn := s.CH.Conn()
	var rows []placeRow
	if err := conn.Select(ctx, &rows, `SELECT country, province, city, any(geo_precision) AS precision, any(lat) AS lat, any(lng) AS lng, count() AS n
		FROM decisions WHERE ts >= ? AND shadow = 0 AND country != ''`+appCond+` GROUP BY country, province, city`, append([]any{since}, appArgs...)...); err != nil {
		return nil, err
	}
	var inside, outside []string
	var top []placeRow
	var total uint64
	for _, r := range rows {
		total += r.N
		in, out := match(r.place())
		if in {
			inside = append(inside, placeKey(r.Country, r.Province, r.City))
			top = append(top, r)
		}
		if out {
			outside = append(outside, placeKey(r.Country, r.Province, r.City))
		}
	}
	sort.Slice(top, func(i, j int) bool { return top[i].N > top[j].N })
	if len(top) > 20 {
		top = top[:20]
	}
	count := func(keys []string) (map[string]uint64, error) {
		res := map[string]uint64{"decisions": 0, "users": 0, "ips": 0, "logins": 0, "blocked": 0}
		if len(keys) == 0 {
			return res, nil
		}
		var r struct {
			Decisions uint64 `ch:"decisions"`
			Users     uint64 `ch:"users"`
			IPs       uint64 `ch:"ips"`
			Logins    uint64 `ch:"logins"`
			Blocked   uint64 `ch:"blocked"`
		}
		err := conn.QueryRow(ctx, `SELECT count() AS decisions, uniqExactIf(user_id, user_id > 0) AS users, uniqExact(ip) AS ips,
			countIf(scene = 'login') AS logins, countIf(action IN ('block', 'ban')) AS blocked
			FROM decisions WHERE ts >= ? AND shadow = 0`+appCond+` AND has(?, concat(country, '|', province, '|', city))`,
			append(append([]any{since}, appArgs...), keys)...).ScanStruct(&r)
		res["decisions"], res["users"], res["ips"], res["logins"], res["blocked"] = r.Decisions, r.Users, r.IPs, r.Logins, r.Blocked
		return res, err
	}
	matched, err := count(inside)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"days": days, "total": total, "matched": matched, "places": len(inside), "top": nonNilSlice(top)}
	if len(outside) > 0 {
		o, err := count(outside)
		if err != nil {
			return nil, err
		}
		out["outside"] = o
	}
	return out, nil
}

// geoHeatmap 位置热力：kind = login（登录成功）/ anomaly（异地登录）/ risk（风控拦截与封禁）/ block（防火墙地理拦截，全平台）
func (s *Server) geoHeatmap(ctx context.Context, c *app.RequestContext) (any, error) {
	if s.CH == nil {
		return nil, errNoCH
	}
	hours := min(max(qint(c, "hours", 24), 1), 24*90)
	since := time.Now().Add(-time.Duration(hours) * time.Hour).UTC()
	kind := string(c.Query("kind"))
	app := qapp(c)
	appCond, args := "", []any{since}
	if app != nil && kind != "block" {
		appCond = " AND app_id = ?"
		args = append(args, *app)
	}
	var q string
	switch kind {
	case "", "login":
		kind, q = "login", `SELECT country, province, city, any(geo_precision) AS precision, any(lat) AS lat, any(lng) AS lng, count() AS n
			FROM events WHERE type = 'login.success' AND ts >= ?`+appCond+` AND country != '' GROUP BY country, province, city`
	case "anomaly":
		q = `SELECT country, province, city, any(geo_precision) AS precision, any(lat) AS lat, any(lng) AS lng, count() AS n
			FROM events WHERE type = 'geo.anomaly' AND ts >= ?` + appCond + ` AND country != '' GROUP BY country, province, city`
	case "risk":
		q = `SELECT country, province, city, any(geo_precision) AS precision, any(lat) AS lat, any(lng) AS lng, count() AS n
			FROM decisions WHERE ts >= ? AND shadow = 0 AND action IN ('block', 'ban')` + appCond + ` AND country != '' GROUP BY country, province, city`
	case "block":
		q = `SELECT country, province, city, '' AS precision, any(lat) AS lat, any(lng) AS lng, sum(n) AS n
			FROM geo_access_minute WHERE minute >= ? AND action = 'block' AND country != '' GROUP BY country, province, city`
	default:
		return nil, bad("kind 只能是 login / anomaly / risk / block")
	}
	var rows []placeRow
	if err := s.CH.Conn().Select(ctx, &rows, q+" ORDER BY n DESC LIMIT 3000", args...); err != nil {
		return nil, err
	}
	countries := map[string]uint64{}
	var total uint64
	cells := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		p := r.place()
		total += r.N
		countries[r.Country] += r.N
		if !p.HasPoint() {
			continue
		}
		cells = append(cells, map[string]any{"country": r.Country, "province": r.Province, "city": r.City, "lat": p.Lat, "lng": p.Lng,
			"precision": p.Precision, "count": r.N})
	}
	type cs struct {
		Country string `json:"country"`
		Count   uint64 `json:"count"`
	}
	byCountry := make([]cs, 0, len(countries))
	for k, v := range countries {
		byCountry = append(byCountry, cs{k, v})
	}
	sort.Slice(byCountry, func(i, j int) bool { return byCountry[i].Count > byCountry[j].Count })
	return map[string]any{"kind": kind, "hours": hours, "total": total, "cells": cells, "countries": byCountry}, nil
}

// geoClusters 来源聚集区：位置按 geohash 3 位（约 156 公里见方）归并，按次数排前 50
// 输出列的别名都与源表列名不同：ClickHouse 会把别名代入同一条查询的其他表达式，
// 别名叫 lat 时分组键 geohashEncode(lng, lat, 3) 会变成 avg(lat)，叫 hits 时 hits[1] 会变成 count()[1]
func (s *Server) geoClusters(ctx context.Context, c *app.RequestContext) (any, error) {
	if s.CH == nil {
		return nil, errNoCH
	}
	hours := min(max(qint(c, "hours", 24), 1), 24*30)
	since := time.Now().Add(-time.Duration(hours) * time.Hour).UTC()
	kind := string(c.Query("kind"))
	app := qapp(c)
	appCond, args := "", []any{since}
	if app != nil && kind != "block" {
		appCond = " AND app_id = ?"
		args = append(args, *app)
	}
	type cluster struct {
		Cell     string  `ch:"cell" json:"cell"`
		Hits     uint64  `ch:"total" json:"hits"`
		Places   uint64  `ch:"places" json:"places"`
		IPs      uint64  `ch:"ips" json:"ips"`
		Users    uint64  `ch:"users" json:"users"`
		Lat      float64 `ch:"center_lat" json:"lat"`
		Lng      float64 `ch:"center_lng" json:"lng"`
		Country  string  `ch:"top_country" json:"country"`
		Province string  `ch:"top_province" json:"province"`
		Top      string  `ch:"top" json:"top"` // 最常见的规则或原因
	}
	var q string
	switch kind {
	case "", "risk":
		kind, q = "risk", `SELECT geohashEncode(lng, lat, 3) AS cell, count() AS total, uniqExact(city) AS places, uniqExact(ip) AS ips,
			uniqExactIf(user_id, user_id > 0) AS users, avg(lat) AS center_lat, avg(lng) AS center_lng, topK(1)(country)[1] AS top_country,
			topK(1)(province)[1] AS top_province, topKIf(1)(hits[1], length(hits) > 0)[1] AS top
			FROM decisions WHERE ts >= ? AND shadow = 0 AND action IN ('block', 'ban') AND geo_precision != ''`+appCond+` GROUP BY cell`
	case "anomaly":
		q = `SELECT geohashEncode(lng, lat, 3) AS cell, count() AS total, uniqExact(city) AS places, uniqExact(ip) AS ips,
			uniqExactIf(user_id, user_id > 0) AS users, avg(lat) AS center_lat, avg(lng) AS center_lng, topK(1)(country)[1] AS top_country,
			topK(1)(province)[1] AS top_province, '' AS top
			FROM events WHERE type = 'geo.anomaly' AND ts >= ? AND geo_precision != ''` + appCond + ` GROUP BY cell`
	case "block":
		q = `SELECT geohashEncode(lng, lat, 3) AS cell, sum(n) AS total, uniqExact(city) AS places, toUInt64(0) AS ips, toUInt64(0) AS users,
			sum(lat * n) / sum(n) AS center_lat, sum(lng * n) / sum(n) AS center_lng, topK(1)(country)[1] AS top_country, topK(1)(province)[1] AS top_province,
			topKWeighted(1)(rule_id, n)[1] AS top
			FROM geo_access_minute WHERE minute >= ? AND action = 'block' AND (lat != 0 OR lng != 0) GROUP BY cell`
	default:
		return nil, bad("kind 只能是 risk / anomaly / block")
	}
	var rows []cluster
	if err := s.CH.Conn().Select(ctx, &rows, q+" ORDER BY total DESC LIMIT 50", args...); err != nil {
		return nil, err
	}
	return map[string]any{"kind": kind, "hours": hours, "clusters": nonNilSlice(rows)}, nil
}

// trailPoint 登录轨迹的一个点，带与上一个点之间的移动
type trailPoint struct {
	TS        time.Time `ch:"ts" json:"ts"`
	ID        string    `ch:"id" json:"id"`
	IP        string    `ch:"ip" json:"ip"`
	DeviceID  string    `ch:"device_id" json:"deviceId"`
	Country   string    `ch:"country" json:"country"`
	Province  string    `ch:"province" json:"province"`
	City      string    `ch:"city" json:"city"`
	LatF      float32   `ch:"lat" json:"-"`
	LngF      float32   `ch:"lng" json:"-"`
	Precision string    `ch:"geo_precision" json:"precision"`

	Lat              float64  `json:"lat"`
	Lng              float64  `json:"lng"`
	TravelKM         float64  `json:"travelKm"`
	GapMinutes       float64  `json:"gapMinutes"`
	SpeedKMH         float64  `json:"speedKmh"`
	ImpossibleTravel bool     `json:"impossibleTravel"`
	Anomaly          []string `json:"anomaly,omitempty"` // 登录后判出的异常信号（geo.anomaly）
}

// geoTrail 一个账号的登录轨迹（按时间正序）、每段移动的速度与是否不可能旅行，以及当前的地理画像
func (s *Server) geoTrail(ctx context.Context, c *app.RequestContext) (any, error) {
	appID, uid := qint64(c, "app"), qint64(c, "user")
	if appID <= 0 || uid <= 0 {
		return nil, bad("要应用与用户")
	}
	days := min(max(qint(c, "days", 30), 1), 365)
	since := time.Now().AddDate(0, 0, -days).UTC()
	out := map[string]any{"days": days}

	anomaly := geopolicy.DefaultAnomaly()
	if live, _, err := s.liveGeo(ctx); err == nil && live != nil {
		anomaly = live.Policy.Anomaly.WithDefaults()
	}
	if s.Redis != nil {
		prof, err := sources.NewGeoProfiles(s.Redis).Get(ctx, appID, uid)
		if err == nil && prof != nil {
			view := map[string]any{"logins": prof.Logins, "last": prof.Last, "places": prof.Places, "countries": len(prof.Countries), "provinces": len(prof.Provinces)}
			if home, radius, ok := prof.Home(time.Now(), anomaly.HomeHalfLifeDays); ok {
				view["home"], view["homeRadiusKm"] = home, radius
			}
			out["profile"] = view
		}
	}
	if s.CH == nil {
		out["points"] = []trailPoint{}
		return out, nil
	}
	var points []trailPoint
	if err := s.CH.Conn().Select(ctx, &points, `SELECT ts, id, ip, device_id, country, province, city, lat, lng, geo_precision FROM events
		WHERE type = 'login.success' AND app_id = ? AND user_id = ? AND ts >= ? ORDER BY ts LIMIT 1 BY id LIMIT 1000`, appID, uid, since); err != nil {
		return nil, err
	}
	var flagged []struct {
		Login   string   `ch:"login"`
		Signals []string `ch:"signals"`
	}
	if err := s.CH.Conn().Select(ctx, &flagged, `SELECT JSONExtractString(props, 'login_event') AS login, JSONExtract(props, 'signals', 'Array(String)') AS signals
		FROM events WHERE type = 'geo.anomaly' AND app_id = ? AND user_id = ? AND ts >= ?`, appID, uid, since); err != nil {
		return nil, err
	}
	signals := map[string][]string{}
	for _, f := range flagged {
		signals[f.Login] = f.Signals
	}
	for i := range points {
		p := &points[i]
		p.Lat, p.Lng = float64(p.LatF), float64(p.LngF)
		if p.Precision == "" && p.Country != "" {
			p.Lat, p.Lng, p.Precision = netgeo.PointOf(p.Country, p.Province, p.City)
		}
		p.Anomaly = signals[p.ID]
		if i == 0 || p.Precision == "" {
			continue
		}
		prev := points[i-1]
		if prev.Precision == "" {
			continue
		}
		p.GapMinutes = math.Max(0, p.TS.Sub(prev.TS).Minutes())
		d := geopolicy.DistanceKM(prev.Lat, prev.Lng, p.Lat, p.Lng) - netgeo.PrecisionRadiusKM(prev.Precision) - netgeo.PrecisionRadiusKM(p.Precision)
		p.TravelKM = math.Max(0, d)
		if p.TravelKM > 0 && p.GapMinutes <= anomaly.MaxGapHours*60 {
			p.SpeedKMH = p.TravelKM / (math.Max(p.GapMinutes, 1) / 60)
			p.ImpossibleTravel = p.TravelKM >= anomaly.MinTravelKM && p.SpeedKMH > anomaly.MaxSpeedKMH
		}
	}
	out["points"] = nonNilSlice(points)
	out["anomaly"] = anomaly
	return out, nil
}
