package admin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"aegis/services/risk/events"
	"aegis/services/risk/geopolicy"
	"aegis/services/risk/internal/bundle"
	"aegis/services/risk/internal/store"
	"aegis/services/risk/netgeo"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route"
)

// 地理风控的管理接口（/v1/geo/*）：区域、访问规则、异地判定设置三样草稿，整份发布到 etcd；
// 态势、轨迹、回测、地址查询在 geo_query.go。定义与判定见 services/risk/geopolicy，说明见 docs/risk-geo.md。

func (s *Server) geoRoutes(g *route.RouterGroup) {
	g.GET("/geo/meta", s.wrap(s.geoMeta))
	g.GET("/geo/overview", s.wrap(s.geoOverview))
	g.GET("/geo/areas", s.wrap(s.geoAreas))
	g.GET("/geo/locate", s.wrap(s.geoLocate))

	g.GET("/geo/zones", s.wrap(s.listGeoZones))
	g.PUT("/geo/zones/:key", s.wrap(s.saveGeoZone))
	g.DELETE("/geo/zones/:key", s.wrap(s.deleteGeoZone))
	g.POST("/geo/preview", s.wrap(s.geoPreview))

	g.GET("/geo/rules", s.wrap(s.listGeoRules))
	g.POST("/geo/rules", s.wrap(s.saveGeoRule))
	g.PUT("/geo/rules/:id", s.wrap(s.saveGeoRule))
	g.DELETE("/geo/rules/:id", s.wrap(s.deleteGeoRule))
	g.POST("/geo/rules/batch", s.wrap(s.batchGeoRules))

	g.GET("/geo/anomaly", s.wrap(s.getGeoAnomaly))
	g.PUT("/geo/anomaly", s.wrap(s.saveGeoAnomaly))
	g.GET("/geo/scene-rules", s.wrap(s.geoSceneRules))

	g.GET("/geo/draft", s.wrap(s.geoDraft))
	g.POST("/geo/publish", s.wrap(s.publishGeo))
	g.GET("/geo/releases", s.wrap(s.listGeoReleases))
	g.GET("/geo/releases/:id", s.wrap(s.getGeoRelease))
	g.POST("/geo/rollback", s.wrap(s.rollbackGeo))
	g.POST("/geo/withdraw", s.wrap(s.withdrawGeo))

	g.GET("/geo/heatmap", s.wrap(s.geoHeatmap))
	g.GET("/geo/clusters", s.wrap(s.geoClusters))
	g.GET("/geo/trail", s.wrap(s.geoTrail))
}

func (s *Server) geoMeta(_ context.Context, _ *app.RequestContext) (any, error) {
	return map[string]any{
		"zoneKinds":      []string{geopolicy.ZonePolygon, geopolicy.ZoneCircle, geopolicy.ZoneRegions},
		"targets":        []string{geopolicy.TargetRegion, geopolicy.TargetASN, geopolicy.TargetISP, geopolicy.TargetZone},
		"actions":        []string{geopolicy.ActionBlock, geopolicy.ActionAllow, geopolicy.ActionMonitor},
		"precisions":     []string{netgeo.PrecisionCity, netgeo.PrecisionProvince, netgeo.PrecisionCountry},
		"precisionKm":    map[string]float64{netgeo.PrecisionCity: netgeo.PrecisionRadiusKM(netgeo.PrecisionCity), netgeo.PrecisionProvince: netgeo.PrecisionRadiusKM(netgeo.PrecisionProvince), netgeo.PrecisionCountry: netgeo.PrecisionRadiusKM(netgeo.PrecisionCountry)},
		"signals":        geopolicy.AllSignals(),
		"defaultAnomaly": geopolicy.DefaultAnomaly(),
		"templateKey":    "geo",
	}, nil
}

// ── 区域 ──

func (s *Server) listGeoZones(ctx context.Context, _ *app.RequestContext) (any, error) {
	zones, err := s.Store.ListGeoZones(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.Store.ListGeoRules(ctx)
	if err != nil {
		return nil, err
	}
	type zoneView struct {
		store.GeoZone
		Rules []string `json:"rules"` // 引用它的访问规则名
	}
	out := make([]zoneView, 0, len(zones))
	for _, z := range zones {
		v := zoneView{GeoZone: z, Rules: []string{}}
		for _, r := range rules {
			if r.Target == geopolicy.TargetZone && slices.Contains(r.Zones, z.Key) {
				v.Rules = append(v.Rules, r.Name)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) saveGeoZone(ctx context.Context, c *app.RequestContext) (any, error) {
	var z geopolicy.Zone
	if err := bind(c, &z); err != nil {
		return nil, err
	}
	z.Key = c.Param("key")
	z.Name, z.Note = strings.TrimSpace(z.Name), strings.TrimSpace(z.Note)
	if _, err := geopolicy.Compile(geopolicy.Policy{Zones: []geopolicy.Zone{z}}); err != nil {
		return nil, compileIssues(err)
	}
	if err := s.Store.SaveGeoZone(ctx, z, operator(c)); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, operator(c), "geo.zone.save", z.Key, map[string]any{"name": z.Name, "kind": z.Kind})
	return s.Store.GetGeoZone(ctx, z.Key)
}

func (s *Server) deleteGeoZone(ctx context.Context, c *app.RequestContext) (any, error) {
	key := c.Param("key")
	users, err := s.Store.DeleteGeoZone(ctx, key)
	if errors.Is(err, store.ErrGeoZoneInUse) {
		return nil, badData("区域还被访问规则引用："+strings.Join(users, "、"), users)
	}
	if err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, operator(c), "geo.zone.delete", key, nil)
	return map[string]any{"deleted": key}, nil
}

// compileIssues 编译问题 → 422，控制台逐条标在对应项上
func compileIssues(err error) error {
	var ce *geopolicy.CompileError
	if errors.As(err, &ce) {
		return badData(ce.Issues[0].Message, ce.Issues)
	}
	return bad(err.Error())
}

// ── 访问规则 ──

func (s *Server) listGeoRules(ctx context.Context, c *app.RequestContext) (any, error) {
	rules, err := s.Store.ListGeoRules(ctx)
	if err != nil {
		return nil, err
	}
	hits := s.geoRuleHits(ctx, 24*time.Hour)
	type ruleView struct {
		store.GeoRule
		Hits24h int64 `json:"hits24h"`
		Expired bool  `json:"expired"`
	}
	now := time.Now()
	out := make([]ruleView, 0, len(rules))
	for _, r := range rules {
		out = append(out, ruleView{GeoRule: r, Hits24h: hits[r.ID], Expired: r.ExpiresAt != nil && !r.ExpiresAt.After(now)})
	}
	return out, nil
}

func (s *Server) saveGeoRule(ctx context.Context, c *app.RequestContext) (any, error) {
	var r geopolicy.AccessRule
	if err := bind(c, &r); err != nil {
		return nil, err
	}
	if id := c.Param("id"); id != "" {
		if _, err := s.Store.GetGeoRule(ctx, id); err != nil {
			return nil, err
		}
		r.ID = id
	} else {
		r.ID = "geo-" + events.NewID()[:16]
	}
	r.Name, r.Reason = strings.TrimSpace(r.Name), strings.TrimSpace(r.Reason)
	if r.Name == "" {
		return nil, bad("规则名称必填")
	}
	if r.Priority < -1000 || r.Priority > 1000 {
		return nil, bad("优先级要在 -1000 到 1000 之间")
	}
	// 引用的区域按当前草稿校验
	zones, err := s.Store.ListGeoZones(ctx)
	if err != nil {
		return nil, err
	}
	p := geopolicy.Policy{Rules: []geopolicy.AccessRule{r}}
	for _, z := range zones {
		p.Zones = append(p.Zones, z.Zone)
	}
	if _, err := geopolicy.Compile(p); err != nil {
		return nil, compileIssues(err)
	}
	if err := s.Store.SaveGeoRule(ctx, r, operator(c)); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, operator(c), "geo.rule.save", r.ID, map[string]any{"name": r.Name, "target": r.Target, "action": r.Action, "enabled": r.Enabled})
	return s.Store.GetGeoRule(ctx, r.ID)
}

func (s *Server) deleteGeoRule(ctx context.Context, c *app.RequestContext) (any, error) {
	id := c.Param("id")
	n, err := s.Store.BatchGeoRules(ctx, []string{id}, "delete", operator(c))
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, missing("规则不存在")
	}
	s.Store.Audit(ctx, operator(c), "geo.rule.delete", id, nil)
	return map[string]any{"deleted": id}, nil
}

func (s *Server) batchGeoRules(ctx context.Context, c *app.RequestContext) (any, error) {
	var in struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"` // enable / disable / delete
	}
	if err := bind(c, &in); err != nil {
		return nil, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return nil, bad("一次选择 1–500 条规则")
	}
	n, err := s.Store.BatchGeoRules(ctx, in.IDs, in.Action, operator(c))
	if err != nil {
		return nil, bad(err.Error())
	}
	s.Store.Audit(ctx, operator(c), "geo.rule.batch", in.Action, map[string]any{"ids": in.IDs, "affected": n})
	return map[string]any{"affected": n}, nil
}

// ── 异地判定 ──

func (s *Server) getGeoAnomaly(ctx context.Context, _ *app.RequestContext) (any, error) {
	a, at, by, err := s.Store.GetGeoAnomaly(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"anomaly": a, "updatedAt": at, "updatedBy": by}, nil
}

func (s *Server) saveGeoAnomaly(ctx context.Context, c *app.RequestContext) (any, error) {
	a := geopolicy.DefaultAnomaly()
	if err := bind(c, &a); err != nil {
		return nil, err
	}
	if err := a.Validate(); err != nil {
		return nil, bad(err.Error())
	}
	a = a.WithDefaults()
	if err := s.Store.SaveGeoAnomaly(ctx, a, operator(c)); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, operator(c), "geo.anomaly.save", "", a)
	return s.getGeoAnomaly(ctx, c)
}

// geoSceneRules 各场景里地理维度的规则（异地判定的分值在规则里改，改完随场景发布生效）
func (s *Server) geoSceneRules(ctx context.Context, _ *app.RequestContext) (any, error) {
	rules, err := s.Store.ListRules(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]store.Rule, 0)
	for _, r := range rules {
		if r.Dimension == bundle.DimGeo {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Scene != out[j].Scene {
			return out[i].Scene < out[j].Scene
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

// ── 草稿、发布、回滚 ──

// liveGeo 当前生效的发布；没有时为 nil
func (s *Server) liveGeo(ctx context.Context) (*store.GeoRelease, store.GeoState, error) {
	st, err := s.Store.GetGeoState(ctx)
	if err != nil || st.ReleaseID == nil {
		return nil, st, err
	}
	r, err := s.Store.GetGeoRelease(ctx, *st.ReleaseID)
	return r, st, err
}

// geoChanges 草稿相对生效版本的变化（新增 / 修改 / 删除的区域与规则、设置是否改过）
func geoChanges(draft geopolicy.Policy, live *geopolicy.Policy) map[string]any {
	diff := func(a, b map[string]string) (added, changed, removed []string) {
		for k, v := range a {
			if old, ok := b[k]; !ok {
				added = append(added, k)
			} else if old != v {
				changed = append(changed, k)
			}
		}
		for k := range b {
			if _, ok := a[k]; !ok {
				removed = append(removed, k)
			}
		}
		sort.Strings(added)
		sort.Strings(changed)
		sort.Strings(removed)
		return nonNilSlice(added), nonNilSlice(changed), nonNilSlice(removed)
	}
	zonesOf := func(p *geopolicy.Policy) map[string]string {
		out := map[string]string{}
		if p != nil {
			for _, z := range p.Zones {
				out[z.Key] = geopolicy.Policy{Zones: []geopolicy.Zone{z}}.ComputeChecksum()
			}
		}
		return out
	}
	rulesOf := func(p *geopolicy.Policy) map[string]string {
		out := map[string]string{}
		if p != nil {
			for _, r := range p.Rules {
				out[r.ID] = geopolicy.Policy{Rules: []geopolicy.AccessRule{r}}.ComputeChecksum()
			}
		}
		return out
	}
	za, zc, zr := diff(zonesOf(&draft), zonesOf(live))
	ra, rc, rr := diff(rulesOf(&draft), rulesOf(live))
	anomaly := live == nil || geopolicy.Policy{Anomaly: draft.Anomaly.WithDefaults()}.ComputeChecksum() != geopolicy.Policy{Anomaly: live.Anomaly.WithDefaults()}.ComputeChecksum()
	return map[string]any{
		"zones":   map[string]any{"added": za, "changed": zc, "removed": zr},
		"rules":   map[string]any{"added": ra, "changed": rc, "removed": rr},
		"anomaly": anomaly,
		"dirty":   len(za)+len(zc)+len(zr)+len(ra)+len(rc)+len(rr) > 0 || anomaly,
	}
}

func (s *Server) geoDraft(ctx context.Context, _ *app.RequestContext) (any, error) {
	draft, err := s.Store.BuildGeoPolicy(ctx)
	if err != nil {
		return nil, err
	}
	issues := []geopolicy.Issue{}
	if _, err := geopolicy.Compile(draft); err != nil {
		var ce *geopolicy.CompileError
		if !errors.As(err, &ce) {
			return nil, err
		}
		issues = ce.Issues
	}
	live, _, err := s.liveGeo(ctx)
	if err != nil {
		return nil, err
	}
	var lp *geopolicy.Policy
	if live != nil {
		lp = &live.Policy
	}
	return map[string]any{"policy": draft, "issues": issues, "changes": geoChanges(draft, lp)}, nil
}

func (s *Server) publishGeo(ctx context.Context, c *app.RequestContext) (any, error) {
	var in struct {
		Note string `json:"note"`
	}
	if err := bind(c, &in); err != nil {
		return nil, err
	}
	draft, err := s.Store.BuildGeoPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := geopolicy.Compile(draft); err != nil {
		return nil, compileIssues(err)
	}
	r, err := s.Store.CreateGeoRelease(ctx, draft, strings.TrimSpace(in.Note), operator(c))
	if err != nil {
		return nil, err
	}
	if err := geopolicy.Publish(ctx, s.Etcd, r.Policy); err != nil {
		return nil, fmt.Errorf("版本 %s 已记录，但没有推送到 etcd：%w", r.Version, err)
	}
	s.Store.Audit(ctx, operator(c), "geo.publish", r.Version, map[string]any{"note": in.Note, "zones": len(draft.Zones), "rules": len(draft.Rules)})
	return map[string]any{"id": r.ID, "version": r.Version, "publishedAt": r.PublishedAt}, nil
}

func (s *Server) listGeoReleases(ctx context.Context, _ *app.RequestContext) (any, error) {
	list, err := s.Store.ListGeoReleases(ctx, 100)
	if err != nil {
		return nil, err
	}
	st, err := s.Store.GetGeoState(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"list": nonNilSlice(list), "liveId": st.ReleaseID}, nil
}

func (s *Server) getGeoRelease(ctx context.Context, c *app.RequestContext) (any, error) {
	var id int64
	if _, err := fmt.Sscan(c.Param("id"), &id); err != nil {
		return nil, bad("版本 ID 无效")
	}
	return s.Store.GetGeoRelease(ctx, id)
}

// rollbackGeo 重新生效一个历史版本（草稿不动）
func (s *Server) rollbackGeo(ctx context.Context, c *app.RequestContext) (any, error) {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := bind(c, &in); err != nil {
		return nil, err
	}
	r, err := s.Store.GetGeoRelease(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if _, err := geopolicy.Compile(r.Policy); err != nil {
		return nil, compileIssues(err)
	}
	if err := geopolicy.Publish(ctx, s.Etcd, r.Policy); err != nil {
		return nil, err
	}
	if err := s.Store.SetGeoState(ctx, &r.ID, operator(c)); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, operator(c), "geo.rollback", r.Version, nil)
	return map[string]any{"id": r.ID, "version": r.Version}, nil
}

// withdrawGeo 撤下：防火墙不再按地理规则拦截，决策里没有区域、阈值回到默认
func (s *Server) withdrawGeo(ctx context.Context, c *app.RequestContext) (any, error) {
	if err := geopolicy.Withdraw(ctx, s.Etcd); err != nil {
		return nil, err
	}
	if err := s.Store.SetGeoState(ctx, nil, operator(c)); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, operator(c), "geo.withdraw", "", nil)
	return map[string]any{"withdrawn": true}, nil
}

// geoProgramFor 草稿或生效版本编译好的地理策略（模拟用）；生效版本不存在时为 nil
func (s *Server) geoProgramFor(ctx context.Context, draft bool) (*geopolicy.Program, error) {
	if draft {
		p, err := s.Store.BuildGeoPolicy(ctx)
		if err != nil {
			return nil, err
		}
		prog, err := geopolicy.Compile(p)
		if err != nil {
			return nil, compileIssues(err)
		}
		return prog, nil
	}
	live, _, err := s.liveGeo(ctx)
	if err != nil || live == nil {
		return nil, err
	}
	return geopolicy.Compile(live.Policy)
}

// ── 属地目录与地址查询 ──

// geoAreas 属地目录：不带 country 时列国家（带省份数），带 country 时列这个国家的省份与城市（带代表坐标）
func (s *Server) geoAreas(_ context.Context, c *app.RequestContext) (any, error) {
	country := strings.ToUpper(strings.TrimSpace(string(c.Query("country"))))
	q := strings.ToLower(strings.TrimSpace(string(c.Query("q"))))
	areas := netgeo.Areas()
	if country == "" {
		type countryView struct {
			Country   string  `json:"country"`
			Provinces int     `json:"provinces"`
			Lat       float64 `json:"lat"`
			Lng       float64 `json:"lng"`
		}
		index := map[string]*countryView{}
		var order []string
		for _, a := range areas {
			v := index[a.Country]
			if v == nil {
				v = &countryView{Country: a.Country}
				index[a.Country] = v
				order = append(order, a.Country)
			}
			if a.Province == "" && a.City == "" {
				v.Lat, v.Lng = a.Lat, a.Lng
			}
		}
		seen := map[string]bool{}
		for _, a := range areas {
			if a.Province != "" && !seen[a.Country+"|"+a.Province] {
				seen[a.Country+"|"+a.Province] = true
				index[a.Country].Provinces++
			}
		}
		out := make([]countryView, 0, len(order))
		for _, k := range order {
			if q == "" || strings.Contains(strings.ToLower(k), q) {
				out = append(out, *index[k])
			}
		}
		return out, nil
	}
	type cityView struct {
		City      string  `json:"city"`
		Lat       float64 `json:"lat"`
		Lng       float64 `json:"lng"`
		Precision string  `json:"precision"`
	}
	type provinceView struct {
		Province string     `json:"province"`
		Lat      float64    `json:"lat"`
		Lng      float64    `json:"lng"`
		Cities   []cityView `json:"cities"`
	}
	index := map[string]*provinceView{}
	var order []string
	for _, a := range areas {
		if a.Country != country || a.Province == "" {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(a.Province), q) && !strings.Contains(strings.ToLower(a.City), q) {
			continue
		}
		p := index[a.Province]
		if p == nil {
			p = &provinceView{Province: a.Province, Cities: []cityView{}}
			index[a.Province] = p
			order = append(order, a.Province)
		}
		if a.City == "" {
			p.Lat, p.Lng = a.Lat, a.Lng
		} else {
			p.Cities = append(p.Cities, cityView{City: a.City, Lat: a.Lat, Lng: a.Lng, Precision: a.Precision})
			if p.Lat == 0 && p.Lng == 0 {
				p.Lat, p.Lng = a.Lat, a.Lng
			}
		}
	}
	out := make([]provinceView, 0, len(order))
	for _, k := range order {
		out = append(out, *index[k])
	}
	return out, nil
}

// geoLocate 一个地址：属地与坐标、在哪些区域里、草稿与生效版本各会怎么判
func (s *Server) geoLocate(ctx context.Context, c *app.RequestContext) (any, error) {
	ip := strings.TrimSpace(string(c.Query("ip")))
	if ip == "" {
		return nil, bad("要一个 IP")
	}
	place := geopolicy.Locate(ip)
	out := map[string]any{"ip": ip, "place": place}
	now := time.Now()
	if draft, err := s.Store.BuildGeoPolicy(ctx); err == nil {
		if prog, err := geopolicy.Compile(draft); err == nil {
			out["draft"] = map[string]any{"zones": nonNilSlice(prog.ZonesOf(place)), "verdict": prog.Access(place, now)}
		} else {
			out["draftError"] = err.Error()
		}
	}
	if live, _, err := s.liveGeo(ctx); err == nil && live != nil {
		if prog, err := geopolicy.Compile(live.Policy); err == nil {
			out["live"] = map[string]any{"version": live.Version, "zones": nonNilSlice(prog.ZonesOf(place)), "verdict": prog.Access(place, now)}
		}
	}
	return out, nil
}
