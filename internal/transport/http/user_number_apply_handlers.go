package httptransport

import (
	"net/http"
	"strconv"

	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 短号申请（docs/user-number.md「短号申请」）：用户端申请页、查号、空闲短号、提交与撤回；管理端审核列表、发放、不发放、批量处理。

// UserNumberApplyRequest 提交短号申请。
type UserNumberApplyRequest struct {
	// Number 申请的短号（1–4 位数字字符串，首位的 0 原样保留）
	Number string `json:"number"`
	// Reason 申请理由（选填，最多 100 字）
	Reason string `json:"reason"`
}

// AppUserNumberApply 申请页：开关与规则、我待审核的申请、最近的申请、被拒冷却、各位数的空闲数。
func (h *Handler) AppUserNumberApply(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40100, "未认证")
		return
	}
	if !h.userNumberReady(c) {
		return
	}
	result, err := h.userNumber.ApplyState(c.Request.Context(), session.AppID, session.UserID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", result)
}

// AppCheckUserNumberApply 申请页查号：能不能申请；不能时给一批相关的空闲短号。
func (h *Handler) AppCheckUserNumberApply(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40100, "未认证")
		return
	}
	if !h.userNumberReady(c) {
		return
	}
	result, err := h.userNumber.ApplyCheck(c.Request.Context(), session.AppID, session.UserID, c.Query("number"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", result)
}

// AppFreeUserNumberApply 随机取一批空闲短号（length 可选，只取这个位数；count 1–30，默认 12）。
func (h *Handler) AppFreeUserNumberApply(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40100, "未认证")
		return
	}
	if !h.userNumberReady(c) {
		return
	}
	length, _ := strconv.Atoi(c.Query("length"))
	items, err := h.userNumber.ApplyFree(c.Request.Context(), session.AppID, length, parsePositiveInt(c.Query("count"), 12))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items})
}

// AppSubmitUserNumberApply 提交短号申请：号码立即锁定给自己，等管理员审核。
func (h *Handler) AppSubmitUserNumberApply(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40100, "未认证")
		return
	}
	if !h.userNumberReady(c) {
		return
	}
	var req UserNumberApplyRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.userNumber.Apply(c.Request.Context(), session.AppID, session.UserID, req.Number, req.Reason)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已提交申请", result)
}

// AppWithdrawUserNumberApply 撤回自己待审核的申请，号码放出。
func (h *Handler) AppWithdrawUserNumberApply(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40100, "未认证")
		return
	}
	if !h.userNumberReady(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("applicationId"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "申请编号不合法")
		return
	}
	result, err := h.userNumber.WithdrawApply(c.Request.Context(), session.AppID, session.UserID, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已撤回", result)
}

// ── 管理端 ──

// AdminUserNumberApplications 审核列表（status、q 可选；不带 status 时待审核的排前面、先来先审）与各状态的计数。
func (h *Handler) AdminUserNumberApplications(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.userNumberReady(c) {
		return
	}
	page, limit := parsePositiveInt(c.Query("page"), 1), parsePositiveInt(c.Query("limit"), 20)
	result, err := h.userNumber.AdminApplications(c.Request.Context(), appID, c.Query("status"), c.Query("q"), page, limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	if h.avatar != nil {
		ctx, baseURL := c.Request.Context(), requestBaseURL(c.Request)
		for i := range result.Items {
			item := &result.Items[i]
			if item.UserID > 0 {
				item.Avatar = h.avatar.ResolveUserAvatar(ctx, baseURL, appID, item.UserID, item.AvatarRaw, item.AvatarEmail, item.Account)
			}
		}
	}
	response.Success(c, http.StatusOK, "ok", result)
}

// UserNumberApplyDecisionRequest 发放（note 选填备注）或不发放（note 为原因，必填）。
type UserNumberApplyDecisionRequest struct {
	Note string `json:"note"`
}

// AdminApproveUserNumberApplication 发放：换上申请的号（不扣权益、不看冷却，旧号冻结给本人），发站内信。
func (h *Handler) AdminApproveUserNumberApplication(c *gin.Context) {
	h.decideUserNumberApplication(c, service.ApplyActionApprove)
}

// AdminRejectUserNumberApplication 不发放：原因必填并写进站内信，号码放出。
func (h *Handler) AdminRejectUserNumberApplication(c *gin.Context) {
	h.decideUserNumberApplication(c, service.ApplyActionReject)
}

func (h *Handler) decideUserNumberApplication(c *gin.Context, action string) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.userNumberReady(c) {
		return
	}
	id, ok := cardKeyPathID(c, "applicationId")
	if !ok {
		return
	}
	var req UserNumberApplyDecisionRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	_, operator := adminAccount(c)
	if action == service.ApplyActionApprove {
		result, err := h.userNumber.ApproveApplication(c.Request.Context(), appID, id, req.Note, operator)
		if err != nil {
			h.writeError(c, err)
			return
		}
		response.Success(c, http.StatusOK, "已发放", result)
		return
	}
	result, err := h.userNumber.RejectApplication(c.Request.Context(), appID, id, req.Note, operator)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已设为不发放", result)
}

// UserNumberApplyBatchRequest 批量发放或不发放。
type UserNumberApplyBatchRequest struct {
	IDs []int64 `json:"ids"`
	// Action approve 发放 / reject 不发放
	Action string `json:"action"`
	// Note 发放时的备注（选填）或不发放的原因（必填）
	Note string `json:"note"`
}

// AdminBatchUserNumberApplications 批量处理（最多 100 条，逐条各自一个事务；失败的写明原因）。
func (h *Handler) AdminBatchUserNumberApplications(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.userNumberReady(c) {
		return
	}
	var req UserNumberApplyBatchRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	_, operator := adminAccount(c)
	result, err := h.userNumber.BatchDecideApplications(c.Request.Context(), appID, req.IDs, req.Action, req.Note, operator)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "处理完成", result)
}
