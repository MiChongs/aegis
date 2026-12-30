package service

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	realtimedomain "aegis/internal/domain/realtime"

	"go.uber.org/zap"
)

// 在线用户的地理分布：扫描在线记录时按属地坐标聚合成地点，供控制台的实时地图。
//
// 与快照分开存放与下发：地点多、变得慢，跟着快照每两秒推一遍是浪费。快照里只带
// geoVersion，实例发现版本变了才去读，订阅者版本或关注的应用变了才推。

const (
	liveGeoGlobalPoints = 400
	liveGeoAppPoints    = 200
)

type geoUser struct{ app, user int64 }

type geoCell struct {
	point realtimedomain.GeoPoint
	users map[geoUser]struct{}
}

type geoCountryCell struct {
	name        string
	users       map[geoUser]struct{}
	connections int64
}

type geoCounter struct {
	cells     map[string]*geoCell
	countries map[string]*geoCountryCell
	unlocated map[geoUser]struct{}
}

func newGeoCounter() *geoCounter {
	return &geoCounter{cells: map[string]*geoCell{}, countries: map[string]*geoCountryCell{}, unlocated: map[geoUser]struct{}{}}
}

// geoPointKey 地点的标识：代表坐标取三位小数。地图点选用户时控制台回传同一个写法。
func geoPointKey(lat, lng float64) string {
	return strconv.FormatFloat(lat, 'f', 3, 64) + "," + strconv.FormatFloat(lng, 'f', 3, 64)
}

func (g *geoCounter) add(conn realtimedomain.PresenceConnection) {
	who := geoUser{conn.AppID, conn.UserID}
	if conn.CountryCode != "" {
		country := g.countries[conn.CountryCode]
		if country == nil {
			country = &geoCountryCell{users: map[geoUser]struct{}{}}
			g.countries[conn.CountryCode] = country
		}
		country.name = betterName(country.name, conn.Country)
		country.users[who] = struct{}{}
		country.connections++
	}
	if conn.Precision == "" {
		g.unlocated[who] = struct{}{}
		return
	}
	key := geoPointKey(conn.Lat, conn.Lng)
	cell := g.cells[key]
	if cell == nil {
		cell = &geoCell{users: map[geoUser]struct{}{}}
		cell.point = realtimedomain.GeoPoint{
			Lat: math.Round(conn.Lat*1000) / 1000, Lng: math.Round(conn.Lng*1000) / 1000,
			CountryCode: conn.CountryCode, Precision: conn.Precision,
		}
		g.cells[key] = cell
	}
	cell.users[who] = struct{}{}
	cell.point.Connections++
	if conn.IsRealtime() {
		cell.point.Realtime++
	}
	cell.point.Country = betterName(cell.point.Country, conn.Country)
	// 精度只到国家或省份时不写更细的名字：点画在那一级的代表坐标上，写了城市会对不上
	if conn.Precision != "country" {
		cell.point.Region = betterName(cell.point.Region, conn.Region)
	}
	if conn.Precision == "city" {
		cell.point.City = betterName(cell.point.City, conn.City)
	}
}

// betterName 同一地点的名字可能有几种写法（「深圳」「深圳市」）。取长的，一样长取字典序小的，
// 结果与扫描顺序无关，地图上的名字才不会来回跳。
func betterName(current, next string) string {
	next = strings.TrimSpace(next)
	if len(next) > len(current) || (len(next) == len(current) && next < current) {
		return next
	}
	return current
}

func (g *geoCounter) result(top int) realtimedomain.GeoView {
	view := realtimedomain.GeoView{
		Points:    make([]realtimedomain.GeoPoint, 0, len(g.cells)),
		Countries: make([]realtimedomain.GeoCountry, 0, len(g.countries)),
		Unlocated: int64(len(g.unlocated)),
	}
	for _, cell := range g.cells {
		cell.point.Users = int64(len(cell.users))
		view.Points = append(view.Points, cell.point)
	}
	for code, country := range g.countries {
		view.Countries = append(view.Countries, realtimedomain.GeoCountry{
			Code: code, Name: country.name, Users: int64(len(country.users)), Connections: country.connections,
		})
	}
	return trimGeo(view, top)
}

func trimGeo(view realtimedomain.GeoView, top int) realtimedomain.GeoView {
	slices.SortFunc(view.Points, func(a, b realtimedomain.GeoPoint) int {
		return cmp.Or(cmp.Compare(b.Users, a.Users), cmp.Compare(b.Connections, a.Connections),
			cmp.Compare(geoPointKey(a.Lat, a.Lng), geoPointKey(b.Lat, b.Lng)))
	})
	slices.SortFunc(view.Countries, func(a, b realtimedomain.GeoCountry) int {
		return cmp.Or(cmp.Compare(b.Users, a.Users), cmp.Compare(a.Code, b.Code))
	})
	if len(view.Points) > top {
		view.Hidden += int64(len(view.Points) - top)
		view.Points = view.Points[:top]
	}
	return view
}

// mergeGeo 非全局管理员看到的地图是其可见应用之和。用户按应用区分，相加不会重复。
func mergeGeo(parts []realtimedomain.GeoView, top int) realtimedomain.GeoView {
	points := map[string]*realtimedomain.GeoPoint{}
	countries := map[string]*realtimedomain.GeoCountry{}
	out := realtimedomain.GeoView{Points: []realtimedomain.GeoPoint{}, Countries: []realtimedomain.GeoCountry{}}
	for _, part := range parts {
		out.Unlocated += part.Unlocated
		out.Hidden += part.Hidden
		for _, p := range part.Points {
			key := geoPointKey(p.Lat, p.Lng)
			if have := points[key]; have != nil {
				have.Users += p.Users
				have.Connections += p.Connections
				have.Realtime += p.Realtime
			} else {
				points[key] = &p
			}
		}
		for _, c := range part.Countries {
			if have := countries[c.Code]; have != nil {
				have.Users += c.Users
				have.Connections += c.Connections
			} else {
				countries[c.Code] = &c
			}
		}
	}
	for _, p := range points {
		out.Points = append(out.Points, *p)
	}
	for _, c := range countries {
		out.Countries = append(out.Countries, *c)
	}
	return trimGeo(out, top)
}

// loadGeo 快照指向的地理分布还没在本实例时，从 Redis 读一份。
func (h *OnlineLiveHub) loadGeo(ctx context.Context, version int64) {
	if have := h.geo.Load(); version == 0 || (have != nil && have.Version >= version) {
		return
	}
	raw, err := h.repo.LoadGeo(ctx)
	if err != nil || raw == nil {
		return
	}
	geo := &realtimedomain.GeoSnapshot{}
	if err := json.Unmarshal(raw, geo); err != nil {
		h.log.Debug("decode online geo failed", zap.Error(err))
		return
	}
	h.geo.Store(geo)
}

func (h *OnlineLiveHub) storeGeo(ctx context.Context, geo *realtimedomain.GeoSnapshot) {
	h.geo.Store(geo)
	if raw, err := json.Marshal(geo); err == nil {
		// 比快照活得久：地理分布每 dimsEvery 才重算一次
		_ = h.repo.StoreGeo(ctx, raw, h.dimsEvery+h.snapshotTTL)
	}
}

type liveGeoFrame struct {
	Type    string    `json:"t"`
	Version int64     `json:"v"`
	At      time.Time `json:"at"`
	App     int64     `json:"app"`
	realtimedomain.GeoView
}

// pushGeo 版本或关注的应用变了才推。发送队列满时不记版本，下一拍再试。
func (s *liveSubscriber) pushGeo(geo *realtimedomain.GeoSnapshot) {
	if geo == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if geo.Version <= s.geoVersion && s.focus == s.geoFocus {
		return
	}
	frame := liveGeoFrame{Type: "geo", Version: geo.Version, At: geo.At, App: s.focus}
	switch {
	case s.focus > 0:
		if s.allowedLocked(s.focus) {
			frame.GeoView = geo.Apps[s.focus]
		}
	case s.all:
		frame.GeoView = geo.Global
	default:
		parts := make([]realtimedomain.GeoView, 0, len(s.apps))
		for appID := range s.apps {
			if view, ok := geo.Apps[appID]; ok {
				parts = append(parts, view)
			}
		}
		frame.GeoView = mergeGeo(parts, liveGeoGlobalPoints)
	}
	if frame.Points == nil {
		frame.Points = []realtimedomain.GeoPoint{}
	}
	if frame.Countries == nil {
		frame.Countries = []realtimedomain.GeoCountry{}
	}
	if s.sendJSON(frame) {
		s.geoVersion, s.geoFocus = geo.Version, s.focus
	}
}
