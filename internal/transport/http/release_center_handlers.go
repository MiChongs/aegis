package httptransport

import (
	"context"
	"net/http"
	"strconv"

	appdomain "aegis/internal/domain/app"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 发布中心的管理接口第二部分：定向目录、人群、受众预估、客户端分布、历史、检查清单、放量计划与批量操作。

// AdminReleaseAudienceRequest 新建或编辑人群。
type AdminReleaseAudienceRequest struct {
	Name        string                `json:"name" binding:"required"`
	Description string                `json:"description"`
	Rule        appdomain.ReleaseRule `json:"rule"`
}

// AdminReleaseEstimateRequest 受众预估：拿这份草稿对最近 days 天检测过更新的客户端逐个判定。
// versionCode 大于 0 时同时要求客户端版本低于它；releaseId 是已保存版本的 ID，灰度分桶按它算。
type AdminReleaseEstimateRequest struct {
	ReleaseID   int64                      `json:"releaseId"`
	Platform    string                     `json:"platform"`
	VersionCode int64                      `json:"versionCode"`
	Visibility  string                     `json:"visibility"`
	ChannelID   int64                      `json:"channelId"`
	Targeting   appdomain.ReleaseTargeting `json:"targeting"`
	RolloutBps  int                        `json:"rolloutBps"`
	Days        int                        `json:"days"`
}

// AdminReleaseBulkRequest 批量操作：action 为 publish / pause / resume / revoke。
type AdminReleaseBulkRequest struct {
	IDs    []int64 `json:"ids" binding:"required"`
	Action string  `json:"action" binding:"required"`
	Reason string  `json:"reason"`
}

// releaseOperatorContext 带上当前管理员，操作历史据此留名。
func releaseOperatorContext(c *gin.Context) context.Context {
	ctx := c.Request.Context()
	access, ok := adminAccessSession(c)
	if !ok {
		return ctx
	}
	name := access.DisplayName
	if name == "" {
		name = access.Account
	}
	return service.WithReleaseOperator(ctx, access.AdminID, name)
}

// releaseScope 解析应用并确认发布中心可用。
func (h *Handler) releaseScope(c *gin.Context) (int64, bool) {
	appID, ok := resolveAppID(c, h.app)
	return appID, ok && h.releaseReady(c)
}

// releaseItemScope 另外解析版本 ID。
func (h *Handler) releaseItemScope(c *gin.Context) (int64, int64, bool) {
	appID, ok := h.releaseScope(c)
	if !ok {
		return 0, 0, false
	}
	id, ok := releaseIDParam(c)
	return appID, id, ok
}

func bindRelease[T any](c *gin.Context, req *T) bool {
	if err := bind(c, req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return false
	}
	return true
}

func respondRelease[T any](h *Handler, c *gin.Context, message string, data T, err error) {
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, message, data)
}

// AdminReleaseCatalog GET /api/admin/apps/:appkey/releases/catalog 定向规则的字段、运算符与取值。
func (h *Handler) AdminReleaseCatalog(c *gin.Context) {
	if _, ok := h.releaseScope(c); ok {
		response.Success(c, http.StatusOK, "获取成功", appdomain.ReleaseRuleCatalogView())
	}
}

// AdminReleaseHistory GET /api/admin/apps/:appkey/releases/history
func (h *Handler) AdminReleaseHistory(c *gin.Context) {
	if appID, ok := h.releaseScope(c); ok {
		h.writeReleaseHistory(c, appID, 0)
	}
}

// AdminReleaseItemHistory GET /api/admin/apps/:appkey/releases/:rid/history
func (h *Handler) AdminReleaseItemHistory(c *gin.Context) {
	if appID, id, ok := h.releaseItemScope(c); ok {
		h.writeReleaseHistory(c, appID, id)
	}
}

func (h *Handler) writeReleaseHistory(c *gin.Context, appID, releaseID int64) {
	cursor, _ := strconv.ParseInt(c.Query("cursor"), 10, 64)
	page, err := h.release.Timeline(c.Request.Context(), appID, releaseID, cursor, queryInt(c, "limit", 30))
	respondRelease(h, c, "获取成功", page, err)
}

// AdminReleaseClientStats GET /api/admin/apps/:appkey/releases/clients/stats?days=&platform=
func (h *Handler) AdminReleaseClientStats(c *gin.Context) {
	if appID, ok := h.releaseScope(c); ok {
		stats, err := h.release.ClientStats(c.Request.Context(), appID, c.Query("platform"), queryInt(c, "days", 30))
		respondRelease(h, c, "获取成功", stats, err)
	}
}

// AdminListReleaseAudiences GET /api/admin/apps/:appkey/releases/audiences
func (h *Handler) AdminListReleaseAudiences(c *gin.Context) {
	if appID, ok := h.releaseScope(c); ok {
		items, err := h.release.Audiences(c.Request.Context(), appID)
		respondRelease(h, c, "获取成功", gin.H{"items": items}, err)
	}
}

// AdminCreateReleaseAudience POST /api/admin/apps/:appkey/releases/audiences
func (h *Handler) AdminCreateReleaseAudience(c *gin.Context) {
	if appID, ok := h.releaseScope(c); ok {
		h.saveReleaseAudience(c, appID, 0)
	}
}

// AdminUpdateReleaseAudience PUT /api/admin/apps/:appkey/releases/audiences/:aid
func (h *Handler) AdminUpdateReleaseAudience(c *gin.Context) {
	appID, ok := h.releaseScope(c)
	if !ok {
		return
	}
	if id, ok := releaseAudienceIDParam(c); ok {
		h.saveReleaseAudience(c, appID, id)
	}
}

func (h *Handler) saveReleaseAudience(c *gin.Context, appID, id int64) {
	var req AdminReleaseAudienceRequest
	if !bindRelease(c, &req) {
		return
	}
	item, err := h.release.SaveAudience(c.Request.Context(), appdomain.ReleaseAudience{ID: id, AppID: appID, Name: req.Name, Description: req.Description, Rule: req.Rule})
	respondRelease(h, c, "保存成功", item, err)
}

// AdminDeleteReleaseAudience DELETE /api/admin/apps/:appkey/releases/audiences/:aid
func (h *Handler) AdminDeleteReleaseAudience(c *gin.Context) {
	appID, ok := h.releaseScope(c)
	if !ok {
		return
	}
	if id, ok := releaseAudienceIDParam(c); ok {
		respondRelease(h, c, "已删除", gin.H{"deleted": true}, h.release.DeleteAudience(c.Request.Context(), appID, id))
	}
}

func releaseAudienceIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("aid"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "人群 ID 无效")
		return 0, false
	}
	return id, true
}

// AdminEstimateReleaseAudience POST /api/admin/apps/:appkey/releases/audience-estimate
func (h *Handler) AdminEstimateReleaseAudience(c *gin.Context) {
	appID, ok := h.releaseScope(c)
	var req AdminReleaseEstimateRequest
	if !ok || !bindRelease(c, &req) {
		return
	}
	estimate, err := h.release.EstimateReach(c.Request.Context(), appID, service.ReleaseReachInput(req))
	respondRelease(h, c, "预估完成", estimate, err)
}

// AdminBulkReleases POST /api/admin/apps/:appkey/releases/bulk
func (h *Handler) AdminBulkReleases(c *gin.Context) {
	appID, ok := h.releaseScope(c)
	var req AdminReleaseBulkRequest
	if !ok || !bindRelease(c, &req) {
		return
	}
	results, err := h.release.Bulk(releaseOperatorContext(c), appID, req.IDs, req.Action, req.Reason, requestBaseURL(c.Request))
	respondRelease(h, c, "操作完成", gin.H{"results": results}, err)
}

// AdminReleaseChecklist GET /api/admin/apps/:appkey/releases/:rid/checklist
func (h *Handler) AdminReleaseChecklist(c *gin.Context) {
	if appID, id, ok := h.releaseItemScope(c); ok {
		list, err := h.release.Checklist(c.Request.Context(), appID, id)
		respondRelease(h, c, "获取成功", list, err)
	}
}

// AdminDuplicateRelease POST /api/admin/apps/:appkey/releases/:rid/duplicate
func (h *Handler) AdminDuplicateRelease(c *gin.Context) {
	appID, id, ok := h.releaseItemScope(c)
	var req appdomain.ReleaseDuplicateInput
	if !ok || !bindRelease(c, &req) {
		return
	}
	item, err := h.release.Duplicate(releaseOperatorContext(c), appID, id, req, currentAdminID(c), requestBaseURL(c.Request))
	respondRelease(h, c, "已复制为草稿", item, err)
}

// AdminSetReleaseRolloutPlan PUT /api/admin/apps/:appkey/releases/:rid/rollout-plan
func (h *Handler) AdminSetReleaseRolloutPlan(c *gin.Context) {
	appID, id, ok := h.releaseItemScope(c)
	var req appdomain.ReleaseRolloutPlan
	if !ok || !bindRelease(c, &req) {
		return
	}
	item, err := h.release.SetRolloutPlan(releaseOperatorContext(c), appID, id, req, requestBaseURL(c.Request))
	respondRelease(h, c, "放量计划已保存", item, err)
}

// AdminAdvanceRelease POST /api/admin/apps/:appkey/releases/:rid/advance
func (h *Handler) AdminAdvanceRelease(c *gin.Context) {
	if appID, id, ok := h.releaseItemScope(c); ok {
		item, err := h.release.AdvanceStage(releaseOperatorContext(c), appID, id, requestBaseURL(c.Request))
		respondRelease(h, c, "已进入下一阶段", item, err)
	}
}
