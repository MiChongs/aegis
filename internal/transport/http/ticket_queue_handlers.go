package httptransport

import (
	"net/http"

	ticketdomain "aegis/internal/domain/ticket"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 工单排队（docs/ticket-queue.md）。权限判定全在 TicketService：
// 看策略要 ticket:read 或 ticket:manage；改策略要 ticket:manage；领取要回复权限或处理组成员；
// 置顶要能指派这张单；立刻派单要 ticket:assign。

// TicketQueuePolicyRequest 保存排队策略。appid 也可放在查询参数里。
type TicketQueuePolicyRequest struct {
	AppID         int64                     `json:"appid"`
	Enabled       bool                      `json:"enabled"`
	Kinds         []string                  `json:"kinds"`
	Mode          string                    `json:"mode"`
	Levels        []ticketdomain.QueueLevel `json:"levels"`
	BaseLabel     string                    `json:"baseLabel"`
	PriorityBoost map[string]int            `json:"priorityBoost"`
	AutoDispatch  bool                      `json:"autoDispatch"`
	AgentCapacity int                       `json:"agentCapacity"`
	MaxLength     int                       `json:"maxLength"`
	ShowPosition  bool                      `json:"showPosition"`
	ShowEstimate  bool                      `json:"showEstimate"`
	Notice        string                    `json:"notice"`
}

// TicketQueueClaimRequest 领取下一张。
type TicketQueueClaimRequest struct {
	AppID int64  `json:"appid"`
	Kind  string `json:"kind"`
}

// TicketQueueDispatchRequest 立刻派一轮单。
type TicketQueueDispatchRequest struct {
	AppID int64 `json:"appid"`
}

// TicketQueuePinRequest 置顶 / 取消置顶。
type TicketQueuePinRequest struct {
	Pinned bool `json:"pinned"`
}

// AdminGetTicketQueuePolicy 应用的排队策略
// GET /api/admin/tickets/queue-policy?appid=
func (h *Handler) AdminGetTicketQueuePolicy(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	policy, err := h.ticket.TicketQueuePolicy(c.Request.Context(), session, queryInt64Default(c, "appid", 0))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", policy)
}

// AdminSaveTicketQueuePolicy 修改应用的排队策略（开启时补队并按新规则重排）
// PUT /api/admin/tickets/queue-policy?appid=
func (h *Handler) AdminSaveTicketQueuePolicy(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	var req TicketQueuePolicyRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	appID := queryInt64Default(c, "appid", 0)
	if appID > 0 && req.AppID > 0 && appID != req.AppID {
		response.Error(c, http.StatusBadRequest, 40058, "查询参数与请求体里的应用不一致")
		return
	}
	if appID <= 0 {
		appID = req.AppID
	}
	policy, err := h.ticket.SaveTicketQueuePolicy(c.Request.Context(), session, ticketdomain.QueuePolicy{
		AppID: appID, Enabled: req.Enabled, Kinds: req.Kinds, Mode: req.Mode, Levels: req.Levels,
		BaseLabel: req.BaseLabel, PriorityBoost: req.PriorityBoost, AutoDispatch: req.AutoDispatch,
		AgentCapacity: req.AgentCapacity, MaxLength: req.MaxLength, ShowPosition: req.ShowPosition,
		ShowEstimate: req.ShowEstimate, Notice: req.Notice,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "保存成功", policy)
}

// AdminTicketQueue 队列视图：概览 + 按处理顺序的在排单 + 处理人负载
// GET /api/admin/tickets/queue?appid=&kind=&limit=
func (h *Handler) AdminTicketQueue(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	overview, err := h.ticket.TicketQueue(c.Request.Context(), session, queryInt64Default(c, "appid", 0),
		c.Query("kind"), int(queryInt64Default(c, "limit", 50)))
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range overview.Items {
		h.resolveTicketAvatar(c.Request.Context(), requestBaseURL(c.Request), &overview.Items[i].Ticket)
	}
	response.Success(c, http.StatusOK, "获取成功", overview)
}

// AdminClaimQueuedTicket 领取下一张
// POST /api/admin/tickets/queue/claim
func (h *Handler) AdminClaimQueuedTicket(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	var req TicketQueueClaimRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	item, err := h.ticket.ClaimQueuedTicket(c.Request.Context(), session, req.AppID, req.Kind)
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveTicketAvatar(c.Request.Context(), requestBaseURL(c.Request), item)
	response.Success(c, http.StatusOK, "领取成功", item)
}

// AdminDispatchTicketQueue 立刻按策略派一轮单
// POST /api/admin/tickets/queue/dispatch
func (h *Handler) AdminDispatchTicketQueue(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	var req TicketQueueDispatchRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	count, err := h.ticket.DispatchTicketQueue(c.Request.Context(), session, req.AppID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "派单完成", gin.H{"dispatched": count})
}

// AdminPinQueuedTicket 置顶 / 取消置顶一张在排的单
// POST /api/admin/tickets/:ticketId/queue/pin
func (h *Handler) AdminPinQueuedTicket(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	ticketID, err := pathInt64(c, "ticketId")
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "无效的工单标识")
		return
	}
	var req TicketQueuePinRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	status, err := h.ticket.PinQueuedTicket(c.Request.Context(), session, ticketID, req.Pinned)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已更新", status)
}

// AppFeedbackQueue 提交反馈前的队列概况（开没开、排了多少、我在哪个通道、现在提交大约等多久）
// GET /api/v1/apps/:appkey/feedback/queue
func (h *Handler) AppFeedbackQueue(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	snapshot, err := h.ticket.FeedbackQueueSnapshot(c.Request.Context(), session)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", snapshot)
}

// AppFeedbackQueueStatus 我的一条反馈的排队情况（轮询用）
// GET /api/v1/apps/:appkey/feedback/:feedbackId/queue
func (h *Handler) AppFeedbackQueueStatus(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	feedbackID, ok := feedbackPathID(c)
	if !ok {
		return
	}
	status, err := h.ticket.FeedbackQueueStatus(c.Request.Context(), session, feedbackID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", status)
}
