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

type ProposalPolicyRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}

// AdminProposalPolicy 查看或修改指定应用的新功能提议提交开关。
func (h *Handler) AdminProposalPolicy(c *gin.Context) {
	session, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
		return
	}
	var query AppIDQuery
	if err := c.ShouldBindQuery(&query); err != nil || query.AppID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "请指定应用")
		return
	}
	var req ProposalPolicyRequest
	if c.Request.Method == http.MethodPut {
		if err := bind(c, &req); err != nil || req.Enabled == nil {
			response.Error(c, http.StatusBadRequest, 40000, "请指定是否允许提交新功能提议")
			return
		}
	}
	enabled, err := h.ticket.ProposalPolicy(c.Request.Context(), session, query.AppID, req.Enabled)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "操作成功", gin.H{"appid": query.AppID, "enabled": enabled})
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

// ─────────────── 评论（docs/feedback-proposals.md「评论」） ───────────────

// ProposalCommentListQuery 评论分页。sort：hot（默认）/ latest。
type ProposalCommentListQuery struct {
	Sort  string `form:"sort"`
	Page  int    `form:"page"`
	Limit int    `form:"limit"`
}

// ProposalCommentRequest 发评论：正文与配图 ID（先按图片上传）。正文与配图至少有一样。
type ProposalCommentRequest struct {
	QuoteID  *int64  `json:"quoteId,string,omitempty"`
	Content  string  `json:"content"`
	ImageIDs []int64 `json:"imageIds"`
}

// ProposalCommentLikeRequest 点赞：true 点赞、false 取消。
type ProposalCommentLikeRequest struct {
	Liked bool `json:"liked"`
}

// ProposalCommentReportRequest 举报：理由选填，200 字内。
type ProposalCommentReportRequest struct {
	Reason string `json:"reason"`
}

// AdminProposalCommentListQuery 管理端评论分页；reported=true 只看被举报过的。
type AdminProposalCommentListQuery struct {
	Sort     string `form:"sort"`
	Reported bool   `form:"reported"`
	Page     int    `form:"page"`
	Limit    int    `form:"limit"`
}

// AppListProposalComments 新功能提议的评论
// GET /api/v1/apps/:appkey/feedback/proposals/:proposalId/comments
func (h *Handler) AppListProposalComments(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, ok := proposalPathID(c)
	if !ok {
		return
	}
	var q ProposalCommentListQuery
	_ = c.ShouldBindQuery(&q)
	result, err := h.ticket.ListProposalComments(c.Request.Context(), session, proposalID, q.Sort, q.Page, q.Limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range result.Items {
		h.resolveProposalCommentAuthor(c, &result.Items[i])
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AppCreateProposalComment 在新功能提议下发评论
// POST /api/v1/apps/:appkey/feedback/proposals/:proposalId/comments
func (h *Handler) AppCreateProposalComment(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, ok := proposalPathID(c)
	if !ok {
		return
	}
	var req ProposalCommentRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	view, err := h.ticket.CreateProposalComment(c.Request.Context(), session, proposalID, service.ProposalCommentInput(req))
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveProposalCommentAuthor(c, view)
	response.Success(c, http.StatusOK, "评论成功", view)
}

// AppDeleteProposalComment 删除自己的评论
// DELETE /api/v1/apps/:appkey/feedback/proposals/:proposalId/comments/:commentId
func (h *Handler) AppDeleteProposalComment(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, commentID, ok := proposalCommentPathIDs(c)
	if !ok {
		return
	}
	if err := h.ticket.DeleteProposalComment(c.Request.Context(), session, proposalID, commentID); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "删除成功", nil)
}

// AppLikeProposalComment 给评论点赞或取消
// PUT /api/v1/apps/:appkey/feedback/proposals/:proposalId/comments/:commentId/like
func (h *Handler) AppLikeProposalComment(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, commentID, ok := proposalCommentPathIDs(c)
	if !ok {
		return
	}
	var req ProposalCommentLikeRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	view, err := h.ticket.LikeProposalComment(c.Request.Context(), session, proposalID, commentID, req.Liked)
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveProposalCommentAuthor(c, view)
	response.Success(c, http.StatusOK, "操作成功", view)
}

// AppReportProposalComment 举报评论
// POST /api/v1/apps/:appkey/feedback/proposals/:proposalId/comments/:commentId/report
func (h *Handler) AppReportProposalComment(c *gin.Context) {
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "用户未认证")
		return
	}
	proposalID, commentID, ok := proposalCommentPathIDs(c)
	if !ok {
		return
	}
	var req ProposalCommentReportRequest
	_ = c.ShouldBindJSON(&req)
	if err := h.ticket.ReportProposalComment(c.Request.Context(), session, proposalID, commentID, req.Reason); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已收到举报", nil)
}

// AdminListProposalComments 管理端看一条提议的评论
// GET /api/admin/tickets/:ticketId/proposal-comments
func (h *Handler) AdminListProposalComments(c *gin.Context) {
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
	var q AdminProposalCommentListQuery
	_ = c.ShouldBindQuery(&q)
	result, err := h.ticket.ListAdminProposalComments(c.Request.Context(), session, ticketID, q.Sort, q.Reported, q.Page, q.Limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range result.Items {
		h.resolveAdminProposalCommentAuthor(c, &result.Items[i])
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AdminCreateProposalComment 以官方身份在提议下发评论
// POST /api/admin/tickets/:ticketId/proposal-comments
func (h *Handler) AdminCreateProposalComment(c *gin.Context) {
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
	var req ProposalCommentRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	item, err := h.ticket.CreateOfficialProposalComment(c.Request.Context(), session, ticketID, service.ProposalCommentInput(req))
	if err != nil {
		h.writeError(c, err)
		return
	}
	h.resolveAdminProposalCommentAuthor(c, item)
	response.Success(c, http.StatusOK, "评论成功", item)
}

// AdminDeleteProposalComment 删除提议下的一条评论
// DELETE /api/admin/tickets/:ticketId/proposal-comments/:commentId
func (h *Handler) AdminDeleteProposalComment(c *gin.Context) {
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
	commentID, err := pathInt64(c, "commentId")
	if err != nil || commentID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的评论标识")
		return
	}
	if err := h.ticket.DeleteAdminProposalComment(c.Request.Context(), session, ticketID, commentID); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "删除成功", nil)
}

// resolveProposalCommentAuthor 回填用户评论作者头像的出网地址；官方评论不带头像，由客户端画应用图标。
func (h *Handler) resolveProposalCommentAuthor(c *gin.Context, item *service.ProposalCommentView) {
	if h.avatar == nil || item == nil || !item.AuthorKnown {
		return
	}
	ref := item.AuthorRef
	item.Author.Avatar = h.avatar.ResolveUserAvatar(c.Request.Context(), requestBaseURL(c.Request), item.AppID, item.AuthorID, ref.Raw, ref.Email, ref.Account)
}

func (h *Handler) resolveAdminProposalCommentAuthor(c *gin.Context, item *service.AdminProposalComment) {
	if h.avatar == nil || item == nil || item.UserID == nil {
		return
	}
	ref := item.AuthorRef
	item.AuthorAvatar = h.avatar.ResolveUserAvatar(c.Request.Context(), requestBaseURL(c.Request), item.AppID, *item.UserID, ref.Raw, ref.Email, ref.Account)
}

func proposalCommentPathIDs(c *gin.Context) (int64, int64, bool) {
	proposalID, ok := proposalPathID(c)
	if !ok {
		return 0, 0, false
	}
	commentID, err := pathInt64(c, "commentId")
	if err != nil || commentID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的评论标识")
		return 0, 0, false
	}
	return proposalID, commentID, true
}
