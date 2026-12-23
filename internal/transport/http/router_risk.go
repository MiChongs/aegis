package httptransport

import "github.com/gin-gonic/gin"

// 风控平台的路由。逐条登记而不是一条 /risk/*path 通配：权限按路由模板判定，通配分不出「看名单」和「发布场景」。
// 新接口先在 risk-admin 里加，再登记到这里并在 authz 权限树与审计目录里补上。

type riskRoute struct{ method, path string }

// riskPlatformRoutes /api/admin/system/risk 下转发到 risk-admin /v1 的接口
var riskPlatformRoutes = []riskRoute{
	{"GET", "/meta"},
	{"POST", "/expr/validate"},
	{"GET", "/scenes"},
	{"GET", "/scenes/:key"},
	{"PUT", "/scenes/:key"},
	{"DELETE", "/scenes/:key"},
	{"GET", "/scenes/:key/bundle"},
	{"POST", "/scenes/:key/validate"},
	{"POST", "/scenes/:key/simulate"},
	{"POST", "/scenes/:key/publish"},
	{"POST", "/scenes/:key/promote"},
	{"POST", "/scenes/:key/rollback"},
	{"POST", "/scenes/:key/withdraw"},
	{"POST", "/scenes/:key/traffic"},
	{"GET", "/scenes/:key/releases"},
	{"GET", "/releases/:id"},
	{"GET", "/features"},
	{"PUT", "/features/:key"},
	{"DELETE", "/features/:key"},
	{"GET", "/features/:key/sql"},
	{"POST", "/features/sync"},
	{"GET", "/rules"},
	{"GET", "/rules/hits"},
	{"POST", "/rules"},
	{"PUT", "/rules/:id"},
	{"DELETE", "/rules/:id"},
	{"GET", "/graph/backfill"},
	{"POST", "/graph/backfill"},
	{"GET", "/templates"},
	{"POST", "/templates/apply"},
	{"GET", "/models"},
	{"POST", "/models"},
	{"PUT", "/models/:key"},
	{"DELETE", "/models/:key"},
	{"POST", "/models/:key/predict"},
	{"GET", "/lists"},
	{"GET", "/lists/stats"},
	{"POST", "/lists"},
	{"POST", "/lists/remove"},
	{"POST", "/lists/check"},
	{"POST", "/lists/rebuild"},
	{"GET", "/cep/patterns"},
	{"PUT", "/cep/patterns/:key"},
	{"DELETE", "/cep/patterns/:key"},
	{"GET", "/dashboard"},
	{"GET", "/decisions"},
	{"GET", "/decisions/:id"},
	{"GET", "/events"},
	{"GET", "/alerts"},
	{"GET", "/cases"},
	{"GET", "/cases/stats"},
	{"POST", "/cases/:id/review"},
	{"GET", "/graph"},
	{"GET", "/profile"},
	{"GET", "/status"},
	{"GET", "/audit"},
	{"GET", "/report"},
	{"GET", "/users/score"},
	{"POST", "/dispose"},
	{"POST", "/subjects/inspect"},
	{"GET", "/subjects/related"},
	{"GET", "/subjects/candidates"},
	{"GET", "/geo/meta"},
	{"GET", "/geo/overview"},
	{"GET", "/geo/areas"},
	{"GET", "/geo/locate"},
	{"GET", "/geo/zones"},
	{"PUT", "/geo/zones/:key"},
	{"DELETE", "/geo/zones/:key"},
	{"POST", "/geo/preview"},
	{"GET", "/geo/rules"},
	{"POST", "/geo/rules"},
	{"PUT", "/geo/rules/:id"},
	{"DELETE", "/geo/rules/:id"},
	{"POST", "/geo/rules/batch"},
	{"GET", "/geo/anomaly"},
	{"PUT", "/geo/anomaly"},
	{"GET", "/geo/scene-rules"},
	{"GET", "/geo/draft"},
	{"POST", "/geo/publish"},
	{"GET", "/geo/releases"},
	{"GET", "/geo/releases/:id"},
	{"POST", "/geo/rollback"},
	{"POST", "/geo/withdraw"},
	{"GET", "/geo/heatmap"},
	{"GET", "/geo/clusters"},
	{"GET", "/geo/trail"},
}

// riskAppRoutes /api/admin/apps/:appkey/risk 下转发到 risk-admin /v1/apps/:app 的接口。
// 场景、规则、模型、特征与行为模式在这里只有名称与状态，改它们属于平台。
var riskAppRoutes = []riskRoute{
	{"GET", "/meta"},
	{"GET", "/scenes"},
	{"GET", "/features"},
	{"GET", "/rules"},
	{"GET", "/rules/hits"},
	{"GET", "/models"},
	{"GET", "/lists"},
	{"GET", "/lists/stats"},
	{"POST", "/lists"},
	{"POST", "/lists/remove"},
	{"POST", "/lists/check"},
	{"GET", "/cep/patterns"},
	{"GET", "/dashboard"},
	{"GET", "/decisions"},
	{"GET", "/decisions/:id"},
	{"GET", "/events"},
	{"GET", "/alerts"},
	{"GET", "/cases"},
	{"GET", "/cases/stats"},
	{"POST", "/cases/:id/review"},
	{"GET", "/graph"},
	{"GET", "/profile"},
	{"GET", "/users/score"},
	{"GET", "/geo/trail"},
	{"POST", "/dispose"},
	{"GET", "/subjects/related"},
}

func (h *Handler) registerPlatformRisk(system *gin.RouterGroup) {
	system.GET("/risk/control", h.AdminRiskControl)
	system.PUT("/risk/control", h.AdminUpdateRiskControl)
	for _, r := range riskPlatformRoutes {
		system.Handle(r.method, "/risk"+r.path, h.AdminRiskProxy)
	}
	// 账号处置：一键解除风控、关联删除风险账号（主服务编排封号 / 防火墙 / 删号，风控侧经 risk-admin）
	registerRiskOps(system.Group("/risk-ops"), h)
}

func (h *Handler) registerAppRisk(admin *gin.RouterGroup) {
	app := admin.Group("/apps/:appkey")
	app.GET("/risk/control", h.AdminAppRiskControl)
	app.PUT("/risk/control", h.AdminUpdateAppRiskControl)
	for _, r := range riskAppRoutes {
		app.Handle(r.method, "/risk"+r.path, h.AdminRiskProxy)
	}
	registerRiskOps(app.Group("/risk-ops"), h)
}

func registerRiskOps(g *gin.RouterGroup, h *Handler) {
	g.GET("/banned", h.AdminRiskOpsBanned)
	g.GET("/candidates", h.AdminRiskOpsFind)
	g.POST("/inspect", h.AdminRiskOpsInspect)
	g.POST("/release", h.AdminRiskOpsRelease)
	g.POST("/purge", h.AdminRiskOpsPurge)
}
