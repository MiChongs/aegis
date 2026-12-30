package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"aegis/services/risk/internal/bundle"
	"aegis/services/risk/internal/graph"
	"aegis/services/risk/internal/lists"
	"aegis/services/risk/internal/store"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route"
)

// 应用作用域的接口：/v1/apps/:app/*，主服务 /api/admin/apps/:appkey/risk/* 转发到这里。
//
// 与 /v1/* 是同一批处理函数，应用 ID 由 appScope 从路径固定下来，请求里带的 app / appId 一律不认：
//   - 查询类：查询参数 app 被改写成路径里的应用，各处按它过滤；
//   - 单条读取与处置：处理函数自己核对归属，不是本应用的当作不存在；
//   - 名单：只看、只动本应用的条目，新增的设备与 IP 名单只对本应用生效（全平台名单、防火墙封禁归平台）；
//   - 关系图：别的应用的账号，以及只能经它们连过来的对象都不返回；
//   - 场景、规则、特征、模型、行为模式只给名称与状态，表达式、策略与决策流属于平台配置。
//
// 没有列在 appRoutes 里的能力（改场景与规则、发布、地理策略、系统状态……）在应用作用域里不存在，
// 旧版本 risk-admin 没有这组路由时返回 404，不会退化成看到全站数据。

const scopeAppKey = "risk.scope_app"

func (s *Server) appScope(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("app"), 10, 64)
	if err != nil || id <= 0 {
		c.AbortWithStatusJSON(http.StatusBadRequest, map[string]any{"code": 40000, "message": "应用不正确"})
		return
	}
	c.Set(scopeAppKey, id)
	args := c.QueryArgs()
	args.Del("app")
	args.Set("app", strconv.FormatInt(id, 10))
	c.Next(ctx)
}

// scopedApp 这次请求限定在哪个应用；平台作用域返回 0
func scopedApp(c *app.RequestContext) int64 { return c.GetInt64(scopeAppKey) }

func (s *Server) appRoutes(g *route.RouterGroup) {
	g.GET("/meta", s.wrap(s.meta))
	g.GET("/scenes", s.wrap(s.appScenes))
	g.GET("/rules", s.wrap(s.appRules))
	g.GET("/rules/hits", s.wrap(s.ruleHits))
	g.GET("/features", s.wrap(s.appFeatures))
	g.GET("/models", s.wrap(s.appModels))
	g.GET("/cep/patterns", s.wrap(s.appPatterns))

	g.GET("/dashboard", s.wrap(s.dashboard))
	g.GET("/decisions", s.wrap(s.listDecisions))
	g.GET("/decisions/:id", s.wrap(s.getDecision))
	g.GET("/events", s.wrap(s.listEvents))
	g.GET("/alerts", s.wrap(s.listAlerts))
	g.GET("/graph", s.wrap(s.graph))
	g.GET("/profile", s.wrap(s.profile))
	g.GET("/users/score", s.wrap(s.userScore))
	g.GET("/geo/trail", s.wrap(s.geoTrail))

	g.GET("/cases", s.wrap(s.listCases))
	g.GET("/cases/stats", s.wrap(s.caseStats))
	g.POST("/cases/:id/review", s.wrap(s.reviewCase))
	g.POST("/dispose", s.wrap(s.dispose))

	g.GET("/lists", s.wrap(s.listEntries))
	g.GET("/lists/stats", s.wrap(s.listStats))
	g.POST("/lists", s.wrap(s.addEntries))
	g.POST("/lists/remove", s.wrap(s.removeEntries))
	g.POST("/lists/check", s.wrap(s.checkList))

	g.POST("/subjects/inspect", s.wrap(s.inspectSubjects))
	g.GET("/subjects/related", s.wrap(s.relatedSubjects))
	g.GET("/subjects/candidates", s.wrap(s.subjectCandidates))
	g.POST("/subjects/release", s.wrap(s.releaseSubjects))
	g.POST("/subjects/forget", s.wrap(s.forgetSubjects))
}

// ownEntries 只留对这个应用生效的名单（本应用的与全平台的），别的应用加的不返回
func ownEntries(es []lists.Entry, appID int64) []lists.Entry {
	return slices.DeleteFunc(es, func(e lists.Entry) bool { return e.AppID != 0 && e.AppID != appID })
}

// ── 配置的名称视图 ──

func appliesTo(appIDs []int64, appID int64) bool {
	return len(appIDs) == 0 || slices.Contains(appIDs, appID)
}

// appScenes 对这个应用生效的场景：名称、说明与发布状态
func (s *Server) appScenes(ctx context.Context, c *app.RequestContext) (any, error) {
	scenes, err := s.Store.ListScenes(ctx)
	if err != nil {
		return nil, err
	}
	states, err := s.Store.ListStates(ctx)
	if err != nil {
		return nil, err
	}
	type view struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Live        bool   `json:"live"`
	}
	out := []view{}
	for _, sc := range scenes {
		if !appliesTo(sc.AppIDs, scopedApp(c)) {
			continue
		}
		st, ok := states[sc.Key]
		out = append(out, view{Key: sc.Key, Name: sc.Name, Description: sc.Description, Live: ok && st.PrimaryID != nil})
	}
	return out, nil
}

// appRules 规则的名称、维度与分值
func (s *Server) appRules(ctx context.Context, c *app.RequestContext) (any, error) {
	rules, err := s.Store.ListRules(ctx, string(c.Query("scene")))
	if err != nil {
		return nil, err
	}
	out := make([]store.Rule, 0, len(rules))
	for _, r := range rules {
		v := store.Rule{ID: r.ID, Scene: r.Scene, Enabled: r.Enabled}
		v.Rule = bundle.Rule{Key: r.Key, Name: r.Name, Dimension: r.Dimension, Score: r.Score, Mode: r.Mode, Decision: r.Decision}
		out = append(out, v)
	}
	return out, nil
}

type namedConfig struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Kind     string `json:"kind,omitempty"`
	Severity string `json:"severity,omitempty"`
	Enabled  bool   `json:"enabled"`
}

func (s *Server) appFeatures(ctx context.Context, _ *app.RequestContext) (any, error) {
	fs, err := s.Store.ListFeatures(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]namedConfig, 0, len(fs))
	for _, f := range fs {
		out = append(out, namedConfig{Key: f.Key, Name: f.Name, Kind: f.Kind, Enabled: true})
	}
	return out, nil
}

func (s *Server) appModels(ctx context.Context, _ *app.RequestContext) (any, error) {
	ms, err := s.Store.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]namedConfig, 0, len(ms))
	for _, m := range ms {
		out = append(out, namedConfig{Key: m.Key, Name: m.Name, Enabled: true})
	}
	return out, nil
}

func (s *Server) appPatterns(ctx context.Context, c *app.RequestContext) (any, error) {
	ps, err := s.Store.ListPatterns(ctx, false)
	if err != nil {
		return nil, err
	}
	out := []namedConfig{}
	for _, p := range ps {
		if appliesTo(p.AppIDs, scopedApp(c)) {
			out = append(out, namedConfig{Key: p.Key, Name: p.Name, Severity: p.Severity, Enabled: p.Enabled})
		}
	}
	return out, nil
}

// ── 关系图 ──

// scopeGraph 把关系图收窄到一个应用：去掉别的应用的账号与登录名，再去掉从中心点走不到的对象
// （只经那些账号连过来的手机号、设备等）。中心是设备或 IP 而本应用没人用过时返回 nil。
func scopeGraph(g *graph.Subgraph, appID int64) *graph.Subgraph {
	if g == nil {
		return nil
	}
	keep := make(map[string]bool, len(g.Nodes))
	users := 0
	for _, n := range g.Nodes {
		if !graph.InApp(n.ID, appID) {
			continue
		}
		keep[n.ID] = true
		if _, _, ok := graph.ParseUserVID(n.ID); ok {
			users++
		}
	}
	if !keep[g.Center] || users == 0 {
		return nil
	}
	next := map[string][]string{}
	for _, l := range g.Links {
		if keep[l.Source] && keep[l.Target] {
			next[l.Source] = append(next[l.Source], l.Target)
			next[l.Target] = append(next[l.Target], l.Source)
		}
	}
	reached := map[string]bool{g.Center: true}
	queue := []string{g.Center}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, n := range next[id] {
			if !reached[n] {
				reached[n] = true
				queue = append(queue, n)
			}
		}
	}
	out := *g
	out.Nodes = slices.DeleteFunc(slices.Clone(g.Nodes), func(n graph.Node) bool { return !reached[n.ID] })
	out.Links = slices.DeleteFunc(slices.Clone(g.Links), func(l graph.Link) bool { return !reached[l.Source] || !reached[l.Target] })
	return &out
}
