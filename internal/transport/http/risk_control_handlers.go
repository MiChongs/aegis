package httptransport

import (
	"net/http"

	"aegis/internal/service"
	"aegis/pkg/response"
	riskcontrol "aegis/services/risk/control"

	"github.com/gin-gonic/gin"
)

// 风控开关（docs/risk-center.md#风控开关）。平台与应用各一份，权限点分开：
// system:risk:control:write 改平台的，app:risk:switch 改本应用的，互相带不出对方。

// AdminRiskControl GET /api/admin/system/risk/control
func (h *Handler) AdminRiskControl(c *gin.Context) {
	if !h.riskControlReady(c) {
		return
	}
	writeRiskControl(c, "获取成功")(h.riskControl.PlatformView(c.Request.Context()))
}

// AdminUpdateRiskControl PUT /api/admin/system/risk/control
func (h *Handler) AdminUpdateRiskControl(c *gin.Context) {
	if !h.riskControlReady(c) {
		return
	}
	var in riskcontrol.Patch
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请求参数不正确")
		return
	}
	var adminID *int64
	if id, _ := adminActor(c); id > 0 {
		adminID = &id
	}
	writeRiskControl(c, "已保存")(h.riskControl.UpdatePlatform(c.Request.Context(), adminID, riskOperator(c), in))
}

// AdminAppRiskControl GET /api/admin/apps/:appkey/risk/control
func (h *Handler) AdminAppRiskControl(c *gin.Context) {
	if !h.riskControlReady(c) {
		return
	}
	appID, ok := h.riskScope(c)
	if !ok {
		return
	}
	writeRiskControl(c, "获取成功")(h.riskControl.AppView(c.Request.Context(), appID))
}

// AdminUpdateAppRiskControl PUT /api/admin/apps/:appkey/risk/control
func (h *Handler) AdminUpdateAppRiskControl(c *gin.Context) {
	if !h.riskControlReady(c) {
		return
	}
	appID, ok := h.riskScope(c)
	if !ok {
		return
	}
	var in riskcontrol.Patch
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请求参数不正确")
		return
	}
	writeRiskControl(c, "已保存")(h.riskControl.UpdateApp(c.Request.Context(), appID, riskOperator(c), in))
}

func (h *Handler) riskControlReady(c *gin.Context) bool {
	if h.riskControl == nil {
		response.Error(c, http.StatusServiceUnavailable, 50301, "风控未接入")
		return false
	}
	return true
}

func writeRiskControl(c *gin.Context, message string) func(*service.RiskControlView, error) {
	return func(view *service.RiskControlView, err error) {
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.Success(c, http.StatusOK, message, view)
	}
}
