package httptransport

import (
	"net/http"
	"strings"

	securitydomain "aegis/internal/domain/security"
	"aegis/pkg/response"
	"github.com/gin-gonic/gin"
)

// 管理端：应用用户的安全要素（两步验证、恢复码、Passkey、第三方登录）。
// 查看归「用户 · 查看」，解除与重置归「用户 · 安全要素」（app:user:security）。
// 每次解除都给用户发站内信（notify=false 时不发），revokeSessions=true 时同时下线该用户的全部会话。

// adminSecurityTarget 解析路径上的应用与用户。
func (h *Handler) adminSecurityTarget(c *gin.Context) (int64, int64, bool) {
	if h.security == nil {
		response.Error(c, http.StatusServiceUnavailable, 50321, "安全模块暂不可用")
		return 0, 0, false
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return 0, 0, false
	}
	userID, err := pathInt64(c, "userId")
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "无效的用户标识")
		return 0, 0, false
	}
	return appID, userID, true
}

// AdminAppUserSecurity 查看用户的全部安全要素。
func (h *Handler) AdminAppUserSecurity(c *gin.Context) {
	appID, userID, ok := h.adminSecurityTarget(c)
	if !ok {
		return
	}
	overview, err := h.security.FactorOverview(c.Request.Context(), appID, userID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "获取成功", overview)
}

// AdminDisableAppUserTOTP 关闭用户的两步验证，恢复码一并作废。
func (h *Handler) AdminDisableAppUserTOTP(c *gin.Context) {
	var req AdminSecurityFactorRequest
	if err := bindOptionalBody(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	h.adminRevokeSecurityFactor(c, req, securitydomain.AdminFactorInput{Factors: []string{securitydomain.FactorTOTP}}, "已关闭两步验证")
}

// AdminRevokeAppUserRecoveryCodes 作废用户的全部恢复码。
func (h *Handler) AdminRevokeAppUserRecoveryCodes(c *gin.Context) {
	var req AdminSecurityFactorRequest
	if err := bindOptionalBody(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	h.adminRevokeSecurityFactor(c, req, securitydomain.AdminFactorInput{Factors: []string{securitydomain.FactorRecoveryCodes}}, "已作废恢复码")
}

// AdminRevokeAppUserPasskey 删除用户的一个 Passkey（路径上是 Passkey 记录的 id）。
func (h *Handler) AdminRevokeAppUserPasskey(c *gin.Context) {
	passkeyID, err := pathInt64(c, "passkeyId")
	if err != nil || passkeyID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的 Passkey 标识")
		return
	}
	var req AdminSecurityFactorRequest
	if err := bindOptionalBody(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	h.adminRevokeSecurityFactor(c, req, securitydomain.AdminFactorInput{Factors: []string{securitydomain.FactorPasskeys}, PasskeyID: passkeyID}, "已删除 Passkey")
}

// AdminRevokeAppUserOAuthBinding 解绑用户的一个第三方登录。
func (h *Handler) AdminRevokeAppUserOAuthBinding(c *gin.Context) {
	provider := strings.TrimSpace(c.Param("provider"))
	if provider == "" {
		response.Error(c, http.StatusBadRequest, 40000, "缺少第三方登录渠道")
		return
	}
	var req AdminSecurityFactorRequest
	if err := bindOptionalBody(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	h.adminRevokeSecurityFactor(c, req, securitydomain.AdminFactorInput{Factors: []string{securitydomain.FactorOAuthBindings}, Provider: provider, Force: req.Force}, "已解绑第三方登录")
}

// AdminResetAppUserSecurity 一次重置多项安全要素（用户丢失全部设备时由管理员解除）。
func (h *Handler) AdminResetAppUserSecurity(c *gin.Context) {
	appID, userID, ok := h.adminSecurityTarget(c)
	if !ok {
		return
	}
	var req AdminSecurityResetRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	input := securitydomain.AdminFactorInput{
		AppID: appID, UserID: userID, Factors: req.Factors, Force: req.Force,
		Reason: strings.TrimSpace(req.Reason), Notify: req.Notify == nil || *req.Notify,
	}
	h.finishAdminSecurityChange(c, input, req.RevokeSessions, "安全要素已重置")
}

func (h *Handler) adminRevokeSecurityFactor(c *gin.Context, req AdminSecurityFactorRequest, input securitydomain.AdminFactorInput, message string) {
	appID, userID, ok := h.adminSecurityTarget(c)
	if !ok {
		return
	}
	input.AppID, input.UserID = appID, userID
	input.Reason = strings.TrimSpace(req.Reason)
	input.Notify = req.Notify == nil || *req.Notify
	h.finishAdminSecurityChange(c, input, req.RevokeSessions, message)
}

func (h *Handler) finishAdminSecurityChange(c *gin.Context, input securitydomain.AdminFactorInput, revokeSessions bool, message string) {
	result, err := h.security.AdminRevokeFactors(c.Request.Context(), input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	if revokeSessions {
		if err := h.revokeAllAppUserSessions(c, input.AppID, input.UserID); err != nil {
			h.writeError(c, err)
			return
		}
		result.SessionsRevoked = true
	}
	response.Success(c, http.StatusOK, message, result)
}
