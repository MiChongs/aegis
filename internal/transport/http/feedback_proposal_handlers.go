package httptransport

import (
	"net/http"

	ticketdomain "aegis/internal/domain/ticket"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 新功能提议（docs/feedback-proposals.md）。
// 用户端 /api/v1/apps/:appkey/feedback/proposals*；管理端 /api/admin/tickets/proposals。

// ProposalListQuery 用户端提议列表。phase：空 / voting / planned / done；sort：latest / hot。
type ProposalListQuery struct {
	Phase string `form:"phase"`
	Sort  string `form:"sort"`
	Page  int    `form:"page"`
	Limit int    `form:"limit"`
}

// ProposalVoteRequest 投票：want 想要、unwant 不想要、none 撤回。
type ProposalVoteRequest struct {
	Vote string `json:"vote" binding:"required"`
}

// AdminProposalListQuery 管理端提议列表。
type AdminProposalListQuery struct {
	AppID *int64 `form:"appid"`
	Phase string `form:"phase"`
	Sort  string `form:"sort"`
	Page  int    `form:"page"`
	Limit int    `form:"limit"`
}

// AppListProposals 新功能提议列表
// GET /api/v1/apps/:appkey/feedback/proposals
func (h *Handler) AppListProposals(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	var q ProposalListQuery
	_ = c.ShouldBindQuery(&q)
	result, err := h.ticket.ListProposals(c.Request.Context(), session, q.Phase, q.Sort, q.Page, q.Limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range result.Items {
		h.resolveProposalAuthor(c, &result.Items[i])
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AppGetProposal 新功能提议详情
// GET /api/v1/apps/:appkey/feedback/proposals/:proposalId
func (h *Handler) AppGetProposal(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, ok := proposalPathID(c)
	if !ok {
		return
	}
	detail, err := h.ticket.ProposalDetail(c.Request.Context(), session, proposalID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveProposalAuthor(c, &detail.ProposalSummary)
	response.Success(c, http.StatusOK, "获取成功", detail)
}

// AppVoteProposal 给新功能提议投票
// PUT /api/v1/apps/:appkey/feedback/proposals/:proposalId/vote
func (h *Handler) AppVoteProposal(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, ok := proposalPathID(c)
	if !ok {
		return
	}
	var req ProposalVoteRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	summary, err := h.ticket.VoteProposal(c.Request.Context(), session, proposalID, req.Vote)
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveProposalAuthor(c, summary)
	response.Success(c, http.StatusOK, "投票成功", summary)
}

// AdminListProposals 管理端新功能提议列表
// GET /api/admin/tickets/proposals
func (h *Handler) AdminListProposals(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	var q AdminProposalListQuery
	_ = c.ShouldBindQuery(&q)
	result, err := h.ticket.ListAdminProposals(c.Request.Context(), session, ticketdomain.ProposalAdminQuery{
		AppID: q.AppID, Phase: q.Phase, Sort: q.Sort, Page: q.Page, Limit: q.Limit,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveTicketAvatars(c, result.Items)
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AdminProposalPhaseRequest 处理人在提议页改阶段。
type AdminProposalPhaseRequest struct {
	// Phase voting / planned / done / declined / closed
	Phase string `json:"phase" binding:"required"`
	// Note 已上线时是解决说明，未通过时是理由，都会发给提议人；其余阶段记在时间线
	Note string `json:"note"`
}

// AdminSetProposalPhase 把一条新功能提议改到某个阶段，返回改完的详情
// POST /api/admin/tickets/:ticketId/proposal-phase
func (h *Handler) AdminSetProposalPhase(c *gin.Context) {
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
	var req AdminProposalPhaseRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	ctx := c.Request.Context()
	if err := h.ticket.SetProposalPhase(ctx, session, ticketID, ticketdomain.ProposalPhaseCommand{Phase: req.Phase, Note: req.Note}); err != nil {
		h.writeError(c, err)
		return
	}
	item, err := h.ticket.Detail(ctx, session, ticketID, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveTicketDetailAvatars(c, item)
	response.Success(c, http.StatusOK, "操作成功", item)
}

// resolveProposalAuthor 回填提议人头像的出网地址。
func (h *Handler) resolveProposalAuthor(c *gin.Context, item *service.ProposalSummary) {
	if h.avatar == nil || item == nil || !item.AuthorKnown {
		return
	}
	ref := item.AuthorRef
	item.Author.Avatar = h.avatar.ResolveUserAvatar(c.Request.Context(), requestBaseURL(c.Request), item.AppID, item.AuthorID, ref.Raw, ref.Email, ref.Account)
}

func proposalPathID(c *gin.Context) (int64, bool) {
	id, err := pathInt64(c, "proposalId")
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的提议标识")
		return 0, false
	}
	return id, true
}
