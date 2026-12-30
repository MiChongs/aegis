package httptransport

import (
	"net/http"
	"strconv"
	"strings"

	userdomain "aegis/internal/domain/user"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 账号处置（一键解除风控、关联删除风险账号），编排在 service/risk_ops.go。
// /api/admin/system/risk-ops/* 面向全部应用；/api/admin/apps/:appkey/risk-ops/* 只处理路径里的应用，
// 动不了防火墙封禁、全站封禁与全平台名单。

func riskOpsOperator(c *gin.Context) service.RiskOpsOperator {
	op := service.RiskOpsOperator{}
	if session, ok := adminAccessSession(c); ok && session != nil {
		op.AdminID = session.AdminID
		op.Name = strings.TrimSpace(session.DisplayName)
		if op.Name == "" {
			op.Name = session.Account
		}
	}
	return op
}

// AdminRiskOpsBanned 正被风控平台封禁的账号
func (h *Handler) AdminRiskOpsBanned(c *gin.Context) {
	if h.risk == nil {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控未接入")
		return
	}
	appID, ok := h.riskScope(c)
	if !ok {
		return
	}
	if appID == 0 {
		appID, _ = strconv.ParseInt(c.Query("app"), 10, 64)
	}
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	items, total, err := h.risk.RiskOpsBanned(c.Request.Context(), userdomain.RiskBannedQuery{AppID: appID, Keyword: c.Query("q"), Page: page, Limit: limit})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", gin.H{"items": items, "total": total, "page": max(page, 1)})
}

// AdminRiskOpsFind 按风控信号发现风险账号（不需要先打开某个用户）
func (h *Handler) AdminRiskOpsFind(c *gin.Context) {
	if h.risk == nil {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控未接入")
		return
	}
	num := func(k string) int {
		v, _ := strconv.Atoi(c.Query(k))
		return v
	}
	appID, ok := h.riskScope(c)
	if !ok {
		return
	}
	if appID == 0 {
		appID, _ = strconv.ParseInt(c.Query("app"), 10, 64)
	}
	out, err := h.risk.RiskOpsFind(c.Request.Context(), service.RiskOpsCandidateQuery{
		AppID: appID, Source: c.Query("source"), Days: num("days"), Min: num("min"), Limit: num("limit"), Query: c.Query("q"), Page: num("page"),
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", out)
}

// AdminRiskOpsInspect 一组账号的处置清单与关联账号
func (h *Handler) AdminRiskOpsInspect(c *gin.Context) {
	if h.risk == nil {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控未接入")
		return
	}
	var in struct {
		AppID   int64   `json:"appId"`
		UserIDs []int64 `json:"userIds"`
		Related bool    `json:"related"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请求参数不正确")
		return
	}
	own, ok := h.riskScope(c)
	if !ok {
		return
	}
	if own > 0 {
		in.AppID = own
	}
	out, err := h.risk.RiskOpsInspect(c.Request.Context(), in.AppID, in.UserIDs, in.Related, own > 0)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", out)
}

// AdminRiskOpsRelease 一键解除风控
func (h *Handler) AdminRiskOpsRelease(c *gin.Context) {
	if h.risk == nil {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控未接入")
		return
	}
	var in service.RiskOpsReleaseInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请求参数不正确")
		return
	}
	own, ok := h.riskScope(c)
	if !ok {
		return
	}
	if own > 0 {
		in.AppID, in.AppScoped = own, true
	}
	out, err := h.risk.RiskOpsRelease(c.Request.Context(), riskOpsOperator(c), in)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Success(c, 200, "已解除", out)
}

// AdminRiskOpsPurge 删除风险账号（可连同关联账号）
func (h *Handler) AdminRiskOpsPurge(c *gin.Context) {
	if h.risk == nil {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控未接入")
		return
	}
	var in service.RiskOpsPurgeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请求参数不正确")
		return
	}
	own, ok := h.riskScope(c)
	if !ok {
		return
	}
	if own > 0 {
		in.AppID, in.AppScoped = own, true
	}
	out, err := h.risk.RiskOpsPurge(c.Request.Context(), riskOpsOperator(c), in)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Success(c, 200, "已删除", out)
}
