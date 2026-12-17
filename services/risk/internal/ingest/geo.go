package ingest

import (
	"context"
	"fmt"
	"time"

	"aegis/services/risk/events"
	"aegis/services/risk/geopolicy"
	"aegis/services/risk/netgeo"
)

// fillGeo 补齐事件的属地与代表坐标：主服务发来的业务事件只带 IP，属地以风控自己离线查的为准（netgeo），
// 与决策流水是同一个口径。决策事件已经带了就不动
func fillGeo(e *events.Event) {
	if e.IP == "" || e.GeoPrecision != "" {
		return
	}
	info := netgeo.LookupIP(e.IP)
	if e.Country == "" {
		e.Country, e.Province, e.City = info.Country, info.Province, info.City
		if e.ISP == "" {
			e.ISP = info.ISP
		}
		if e.ASN == 0 {
			e.ASN = info.ASN
		}
	}
	lat, lng, precision := netgeo.PointOf(e.Country, e.Province, e.City)
	if precision != "" {
		e.Lat, e.Lng, e.GeoPrecision = lat, lng, precision
	}
}

// anomaly 当前生效的异地判定阈值
func (w *Worker) anomaly() geopolicy.Anomaly {
	if p := w.Geo.Current(); p != nil {
		return p.Policy.Anomaly
	}
	return geopolicy.DefaultAnomaly()
}

// observeLogins 登录成功后更新地理画像：先拿登录之前的画像判一次（与登录前的决策同一个口径），再把这次登录记进去。
// 判出异常时发 geo.anomaly（进流水、关系图、流式特征与行为模式），设置要提醒的信号再发一条提醒命令给主服务。
//
// 幂等：画像记着最后处理的事件 ID 与时刻，重投的、比最后一次更早的登录都跳过（乱序到达的旧登录不计入画像）。
// 异常事件与提醒命令的 ID 由登录事件 ID 派生，重投时 JetStream 按消息 ID 去重、主服务按命令 ID 去重
func (w *Worker) observeLogins(ctx context.Context, evs []events.Event) error {
	if w.GeoProfiles == nil {
		return nil
	}
	anomaly := w.anomaly()
	for _, e := range evs {
		if e.Type != events.TypeLoginSuccess || e.UserID <= 0 || e.AppID <= 0 || e.Country == "" {
			continue
		}
		place := geopolicy.Place{Country: e.Country, Province: e.Province, City: e.City, Lat: e.Lat, Lng: e.Lng, Precision: e.GeoPrecision}
		at := time.UnixMilli(e.TS).UTC()
		v := geopolicy.VisitOf(place, e.IP, at)
		var signals geopolicy.Signals
		fresh := false
		err := w.GeoProfiles.Update(ctx, e.AppID, e.UserID, func(p *geopolicy.Profile) bool {
			if p.LastEvent == e.ID || (p.Last != nil && v.At < p.Last.At) {
				return false
			}
			signals = geopolicy.Assess(p, v, anomaly, at)
			p.Observe(v)
			p.LastEvent = e.ID
			fresh = true
			return true
		})
		if err != nil {
			return fmt.Errorf("地理画像：%w", err)
		}
		if !fresh || !signals.Any() {
			continue
		}
		if err := w.reportAnomaly(ctx, e, v, signals, anomaly); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) reportAnomaly(ctx context.Context, login events.Event, v geopolicy.Visit, s geopolicy.Signals, a geopolicy.Anomaly) error {
	if w.Bus == nil {
		return nil
	}
	detail := s.Describe(v)
	props := map[string]any{"signals": s.Names(), "detail": detail, "login_event": login.ID,
		"travel_km": s.TravelKM, "speed_kmh": s.SpeedKMH, "gap_minutes": s.GapMinutes, "home_km": s.HomeKM}
	ev := events.Event{
		ID: login.ID + ":geo", Type: events.TypeGeoAnomaly, Scene: login.Scene, TS: login.TS, AppID: login.AppID, UserID: login.UserID,
		Account: login.Account, IP: login.IP, DeviceID: login.DeviceID, Country: v.Country, Province: v.Province, City: v.City,
		Lat: v.Lat, Lng: v.Lng, GeoPrecision: v.Precision, Props: props,
	}
	if err := w.Bus.PublishEvent(ctx, ev); err != nil {
		return fmt.Errorf("发布 geo.anomaly：%w", err)
	}
	if !a.ShouldNotify(s) {
		return nil
	}
	cmd := events.Command{
		ID: login.ID + ":" + events.CmdGeoAnomalyNotify, Kind: events.CmdGeoAnomalyNotify, Target: "user", Value: fmt.Sprint(login.UserID),
		AppID: login.AppID, Reason: detail, Source: "geo", TS: login.TS,
		Detail: map[string]any{"ip": login.IP, "country": v.Country, "province": v.Province, "city": v.City, "at": login.TS, "signals": s.Names()},
	}
	if err := w.Bus.PublishCommand(ctx, cmd); err != nil {
		return fmt.Errorf("发布异常登录提醒：%w", err)
	}
	return nil
}
