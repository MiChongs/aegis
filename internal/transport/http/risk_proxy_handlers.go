package httptransport

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"aegis/internal/middleware"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 风控平台的管理接口在独立服务 risk-admin 里（services/risk，docs/risk-platform.md），主服务只做登录与权限：
//
//	/api/admin/system/risk/*        → /v1/*            平台作用域，权限点 system:risk:*
//	/api/admin/apps/:appkey/risk/*  → /v1/apps/:app/*  应用作用域，权限点 app:risk:* 与 app:user:risk:*
//
// 两组接口都逐条登记（router_risk.go），权限由中间件按路由判定，这里不再看是不是超级管理员。
// 请求体、查询参数、响应（含 {code, data} 信封）都不改；应用 ID 写进转发路径，risk-admin 只认路径里的。

var riskProxyTransport = &http.Transport{
	Proxy:                 nil,
	MaxIdleConns:          64,
	MaxIdleConnsPerHost:   32,
	IdleConnTimeout:       90 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
}

// riskScope 当前路由的作用域：平台级返回 0，应用级返回鉴权通过的应用。
func (h *Handler) riskScope(c *gin.Context) (int64, bool) {
	if c.Param("appkey") == "" {
		return 0, true
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return 0, false
	}
	// 处理的必须是鉴权通过的那个应用；取不到说明这条路由没按应用作用域鉴权，拒绝执行
	if scoped, _ := c.Get(middleware.AdminScopeAppIDKey); scoped != appID {
		response.Error(c, http.StatusForbidden, 40311, "没有该应用的权限")
		return 0, false
	}
	return appID, true
}

// riskAdminPath 按命中的路由模板拼出 risk-admin 的路径（已转义）。
func (h *Handler) riskAdminPath(c *gin.Context) (string, bool) {
	appID, ok := h.riskScope(c)
	if !ok {
		return "", false
	}
	path, ok := riskUpstreamPath(c.FullPath(), c.Param, appID)
	if !ok {
		response.Error(c, http.StatusBadRequest, 40000, "请求参数不正确")
	}
	return path, ok
}

// riskUpstreamPath 路由模板 → risk-admin 路径；appID 为 0 是平台作用域。
// 不直接截请求路径：参数里的斜杠与 .. 会把请求带到没有鉴权过的接口上。
func riskUpstreamPath(template string, param func(string) string, appID int64) (string, bool) {
	_, rest, _ := strings.Cut(template, "/risk/")
	segments := strings.Split(rest, "/")
	for i, seg := range segments {
		name, isParam := strings.CutPrefix(seg, ":")
		if !isParam {
			continue
		}
		value := param(name)
		if value == "" || value == "." || value == ".." {
			return "", false
		}
		segments[i] = url.PathEscape(value)
	}
	prefix := "/v1/"
	if appID > 0 {
		prefix += "apps/" + strconv.FormatInt(appID, 10) + "/"
	}
	return prefix + strings.Join(segments, "/"), true
}

func riskOperator(c *gin.Context) string {
	session, ok := adminAccessSession(c)
	if !ok {
		return "admin"
	}
	if name := strings.TrimSpace(session.DisplayName); name != "" {
		return name
	}
	return session.Account
}

// AdminRiskProxy 转发到 risk-admin
func (h *Handler) AdminRiskProxy(c *gin.Context) {
	if h.risk == nil || !h.risk.Enabled() {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控平台未接入（未配置 RISK_ETCD_ENDPOINTS）")
		return
	}
	path, ok := h.riskAdminPath(c)
	if !ok {
		return
	}
	base, err := h.risk.AdminBaseURL(c.Request.Context())
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, 50302, "风控管理服务不可用："+err.Error())
		return
	}
	target, err := url.Parse(base)
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, 50302, "风控管理服务地址无效")
		return
	}
	operator := riskOperator(c)
	proxy := &httputil.ReverseProxy{
		Transport: riskProxyTransport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.URL.Path, _ = url.PathUnescape(path)
			r.Out.URL.RawPath = path
			r.Out.URL.RawQuery = c.Request.URL.RawQuery
			r.Out.Host = target.Host
			// 主服务的登录凭据不往下游带
			r.Out.Header.Del("Authorization")
			r.Out.Header.Del("Cookie")
			r.Out.Header.Set("X-Risk-Token", h.risk.InternalToken())
			r.Out.Header.Set("X-Risk-Operator", url.PathEscape(operator))
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			response.Error(c, http.StatusBadGateway, 50303, "风控管理服务请求失败："+err.Error())
		},
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}
