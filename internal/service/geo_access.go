package service

import (
	"context"
	"sync"
	"time"

	firewalldomain "aegis/internal/domain/firewall"
	riskcontrol "aegis/services/risk/control"
	riskevents "aegis/services/risk/events"
	"aegis/services/risk/geopolicy"

	"go.uber.org/zap"
)

// GeoAccess 防火墙的地理访问判定。
//
// 规则在风控平台里编辑、整份发布到 etcd（geopolicy.Key），这里 watch 同一个键、编译通过才换上，
// 判定用 geopolicy.Program.Access：位置按 netgeo 离线查，决策服务、risk-ingest 与这里是同一份数据、同一段代码。
// 风控平台没接入（没配 RISK_ETCD_ENDPOINTS）或从没发布过时一律放行。
//
// 命中（拦截、放行、观察）在内存里按「规则 + 动作 + 属地」逐分钟累加，每分钟一条 geo.access 事件报给风控平台，
// 控制台的命中次数、拦截热力与聚集区都从这里来；一分钟里属地组合超过上限的部分归到不带属地的那一格。
type GeoAccess struct {
	log     *zap.Logger
	risk    *RiskService
	watcher *geopolicy.Watcher
	now     func() time.Time

	mu   sync.Mutex
	hits map[geoHitKey]int64
}

type geoHitKey struct {
	rule, name, action      string
	outside                 bool
	country, province, city string
	lat, lng                float64
	precision               string
}

// geoHitCells 一分钟里最多记多少个不同的（规则、属地）组合
const geoHitCells = 5000

// NewGeoAccess 新建；risk 没接 etcd 时 watcher 为空，判定一律放行
func NewGeoAccess(log *zap.Logger, risk *RiskService) *GeoAccess {
	g := &GeoAccess{log: log, risk: risk, now: time.Now, hits: map[geoHitKey]int64{}}
	if risk != nil && risk.etcd != nil {
		g.watcher = geopolicy.NewWatcher(risk.etcd, func(format string, args ...any) { log.Sugar().Infof(format, args...) })
	}
	return g
}

// Start 开始 watch 发布并按分钟上报命中，直到 ctx 结束
func (g *GeoAccess) Start(ctx context.Context) {
	if g == nil || g.watcher == nil {
		return
	}
	go func() { _ = g.watcher.Run(ctx) }()
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				g.flush(context.Background())
				return
			case <-t.C:
				g.flush(ctx)
			}
		}
	}()
}

// Current 当前生效的地理策略；没有时为 nil
func (g *GeoAccess) Current() *geopolicy.Program {
	if g == nil {
		return nil
	}
	return g.watcher.Current()
}

// Status 加载状态（控制台运行条与 IP 查询展示）
func (g *GeoAccess) Status() geopolicy.Status {
	if g == nil || g.watcher == nil {
		return geopolicy.Status{}
	}
	return g.watcher.Status()
}

// Inspect 一个地址会被怎么判（不计命中）；没有生效的策略时 ok 为 false
func (g *GeoAccess) Inspect(ip string) (geopolicy.Verdict, bool) {
	prog := g.Current()
	if prog == nil {
		return geopolicy.Verdict{}, false
	}
	return prog.Access(geopolicy.Locate(ip), g.now()), true
}

// Check 防火墙判定并计入命中。没有启用的规则时不查属地。
//
// 平台关了地理访问时一律放行；应用级的开关要先认出这次请求属于哪个应用，解析请求比判规则贵，
// 所以只在命中之后才认（见 firewalldomain.WithApps，由防火墙中间件放进上下文）。
func (g *GeoAccess) Check(ctx context.Context, ip string) firewalldomain.BanDecision {
	prog := g.Current()
	if prog != nil && !g.risk.Allowed(0, riskcontrol.ModuleGeo) {
		return firewalldomain.BanDecision{}
	}
	now := g.now()
	if prog == nil || !prog.HasRules(now) {
		return firewalldomain.BanDecision{}
	}
	v := prog.Access(geopolicy.Locate(ip), now)
	if (v.Rule != nil || v.Outside || len(v.Monitors) > 0) && g.appsExempt(ctx) {
		return firewalldomain.BanDecision{}
	}
	if v.Rule != nil || v.Outside {
		ref := geopolicy.RuleRef{Action: geopolicy.ActionBlock}
		if v.Rule != nil {
			ref = *v.Rule
		}
		g.count(ref, v.Outside, v.Place)
	}
	for _, m := range v.Monitors {
		g.count(m, false, v.Place)
	}
	if !v.Blocked {
		return firewalldomain.BanDecision{}
	}
	return firewalldomain.BanDecision{Banned: true, Mode: v.Mode, Reason: v.Reason}
}

// appsExempt 这次请求涉及的应用是否全部关了地理访问。认不出应用时不豁免
func (g *GeoAccess) appsExempt(ctx context.Context) bool {
	if !g.risk.controls().AnyAppOff(riskcontrol.ModuleGeo) {
		return false
	}
	apps := firewalldomain.AppsFrom(ctx)
	if len(apps) == 0 {
		return false
	}
	for _, id := range apps {
		if g.risk.Allowed(id, riskcontrol.ModuleGeo) {
			return false
		}
	}
	return true
}

func (g *GeoAccess) count(r geopolicy.RuleRef, outside bool, p geopolicy.Place) {
	k := geoHitKey{rule: r.ID, name: r.Name, action: r.Action, outside: outside,
		country: p.Country, province: p.Province, city: p.City, lat: p.Lat, lng: p.Lng, precision: p.Precision}
	g.mu.Lock()
	if _, ok := g.hits[k]; !ok && len(g.hits) >= geoHitCells {
		k.country, k.province, k.city, k.lat, k.lng, k.precision = "", "", "", 0, 0, ""
	}
	g.hits[k]++
	g.mu.Unlock()
}

// flush 把这一分钟的命中报出去
func (g *GeoAccess) flush(ctx context.Context) {
	g.mu.Lock()
	hits := g.hits
	g.hits = map[geoHitKey]int64{}
	g.mu.Unlock()
	if len(hits) == 0 || g.risk == nil {
		return
	}
	ts := g.now().Truncate(time.Minute).Add(-time.Minute).UnixMilli()
	for k, n := range hits {
		g.risk.Report(ctx, riskevents.Event{
			Type: riskevents.TypeGeoAccess, TS: ts, Action: k.action, Amount: float64(n),
			Country: k.country, Province: k.province, City: k.city, Lat: k.lat, Lng: k.lng, GeoPrecision: k.precision,
			Props: map[string]any{"rule_id": k.rule, "rule_name": k.name, "outside": k.outside},
		})
	}
}
