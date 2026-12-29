package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"
)

// 新功能提议的评论（docs/feedback-proposals.md「评论」）。规则见 domain/ticket/proposal_comment.go。
//
// 用户端：能看到这条提议的人都能看评论；投票中与待做阶段可以发评论、点赞，其余阶段只能看。
// 自己的评论随时可以删；别人的可以举报，处理人在控制台按举报数看、删除。
// 处理人以官方身份发的评论在用户端以应用名署名、标为「官方」，总在最前。

const (
	errCodeProposalCommentNotFound = 40482 // 404 评论不存在（含：不属于这条提议）
	errCodeProposalCommentClosed   = 40987 // 409 这条提议已不能再评论
	errCodeProposalCommentNotMine  = 40316 // 403 只能删除自己的评论
	errCodeProposalCommentRate     = 42965 // 429 评论过于频繁
)

// ProposalCommentView 用户端看到的一条评论。id 以字符串下发。
type ProposalCommentView struct {
	Quote   *ticketdomain.ProposalQuote `json:"quote,omitempty"`
	ID      int64                       `json:"id,string"`
	Content string                      `json:"content"`
	Images  []FeedbackAttachment        `json:"images"`
	Author  ProposalAuthor              `json:"author"`
	// Role 身份：author 提议人、official 官方、空串为其他用户
	Role      string    `json:"role"`
	LikeCount int64     `json:"likeCount"`
	Liked     bool      `json:"liked"`
	Mine      bool      `json:"mine"`
	CreatedAt time.Time `json:"createdAt"`

	// 回填头像用，不出网
	AppID       int64                  `json:"-"`
	AuthorID    int64                  `json:"-"`
	AuthorRef   ticketdomain.AvatarRef `json:"-"`
	AuthorKnown bool                   `json:"-"`
}

// ProposalCommentList 用户端评论分页。CanComment：此刻能不能发评论、点赞。
type ProposalCommentList struct {
	Items      []ProposalCommentView `json:"items"`
	Page       int                   `json:"page"`
	Limit      int                   `json:"limit"`
	Total      int64                 `json:"total"`
	TotalPages int                   `json:"totalPages"`
	CanComment bool                  `json:"canComment"`
}

// ProposalCommentInput 发评论：正文与配图（先经 POST /feedback/attachments 按图片上传）。
type ProposalCommentInput struct {
	QuoteID  *int64  `json:"quoteId,string,omitempty"`
	Content  string  `json:"content"`
	ImageIDs []int64 `json:"imageIds"`
}

// AdminProposalComment 管理端看到的一条评论：作者是谁、赞数与举报数。
type AdminProposalComment struct {
	Quote      *ticketdomain.ProposalQuote `json:"quote,omitempty"`
	ID         int64                       `json:"id"`
	Content    string                      `json:"content"`
	Images     []ticketdomain.Attachment   `json:"images"`
	AuthorType string                      `json:"authorType"`
	UserID     *int64                      `json:"userId,omitempty"`
	AdminID    *int64                      `json:"adminId,omitempty"`
	// AuthorName 用户是此刻的昵称，官方评论是发评论的处理人
	AuthorName   string    `json:"authorName"`
	AuthorAvatar string    `json:"authorAvatar"`
	Role         string    `json:"role"`
	LikeCount    int64     `json:"likeCount"`
	ReportCount  int64     `json:"reportCount"`
	CreatedAt    time.Time `json:"createdAt"`

	AppID     int64                  `json:"-"`
	AuthorRef ticketdomain.AvatarRef `json:"-"`
}

// AdminProposalCommentList 管理端评论分页。CanComment：此刻能不能以官方身份发评论。
type AdminProposalCommentList struct {
	Items      []AdminProposalComment `json:"items"`
	Page       int                    `json:"page"`
	Limit      int                    `json:"limit"`
	Total      int64                  `json:"total"`
	TotalPages int                    `json:"totalPages"`
	CanComment bool                   `json:"canComment"`
}

// ─────────────── 用户端 ───────────────

// ListProposalComments 一条提议的评论。sort：hot（默认，赞多的在前）/ latest。
func (s *TicketService) ListProposalComments(ctx context.Context, session *authdomain.Session, proposalID int64, sort string, page, limit int) (*ProposalCommentList, error) {
	row, now, err := s.requireUserProposal(ctx, session, proposalID)
	if err != nil {
		return nil, err
	}
	page, limit = normalizeCommentPage(page, limit)
	rows, total, err := s.pg.ListProposalComments(ctx, ticketdomain.ProposalCommentQuery{
		TicketID: proposalID, ViewerID: session.UserID, Sort: normalizeCommentSort(sort), Page: page, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	items := make([]ProposalCommentView, 0, len(rows))
	for i := range rows {
		items = append(items, s.proposalCommentView(ctx, &rows[i], row, session.UserID))
	}
	return &ProposalCommentList{
		Items: items, Page: page, Limit: limit, Total: total, TotalPages: totalPages(total, limit),
		CanComment: ticketdomain.ProposalCommentsOpen(proposalPhaseOf(row, now)),
	}, nil
}

// CreateProposalComment 在提议下发一条评论，返回发出的评论。
func (s *TicketService) CreateProposalComment(ctx context.Context, session *authdomain.Session, proposalID int64, input ProposalCommentInput) (*ProposalCommentView, error) {
	row, now, err := s.requireUserProposal(ctx, session, proposalID)
	if err != nil {
		return nil, err
	}
	if !ticketdomain.ProposalCommentsOpen(proposalPhaseOf(row, now)) {
		return nil, proposalCommentClosedError()
	}
	content, imageIDs, err := normalizeProposalComment(input)
	if err != nil {
		return nil, err
	}
	if input.QuoteID != nil && (row.Ticket.RequesterUserID == nil || *row.Ticket.RequesterUserID != session.UserID) {
		return nil, apperrors.New(40316, http.StatusForbidden, "只有提议人和官方可以引用评论")
	}
	if err := s.checkProposalCommentRate(ctx, session.UserID, now); err != nil {
		return nil, err
	}
	userID := session.UserID
	id, err := s.pg.CreateProposalComment(ctx, ticketdomain.ProposalComment{
		TicketID: proposalID, AppID: row.Ticket.AppID, AuthorType: ticketdomain.CommentAuthorUser,
		UserID: &userID, Content: content, CreatedAt: now, QuoteID: input.QuoteID,
	}, imageIDs, ticketdomain.AttachmentOwner{Type: "user", ID: userID})
	if errors.Is(err, pgrepo.ErrProposalQuoteUnavailable) {
		return nil, apperrors.New(errCodeProposalCommentNotFound, http.StatusNotFound, "引用的评论已不可用")
	}
	if err != nil {
		return nil, mapTicketAttachmentError(err)
	}
	return s.userProposalComment(ctx, row, id, session.UserID)
}

// DeleteProposalComment 删除自己的评论（任何阶段都可以）。
func (s *TicketService) DeleteProposalComment(ctx context.Context, session *authdomain.Session, proposalID, commentID int64) error {
	if _, _, err := s.requireUserProposal(ctx, session, proposalID); err != nil {
		return err
	}
	comment, err := s.requireProposalComment(ctx, proposalID, commentID, session.UserID)
	if err != nil {
		return err
	}
	if comment.AuthorType != ticketdomain.CommentAuthorUser || comment.UserID == nil || *comment.UserID != session.UserID {
		return apperrors.New(errCodeProposalCommentNotMine, http.StatusForbidden, "只能删除自己的评论")
	}
	_, err = s.pg.DeleteProposalComment(ctx, commentID)
	return err
}

// LikeProposalComment 点赞或取消，返回改完的评论。只在能评论的阶段可以点。
func (s *TicketService) LikeProposalComment(ctx context.Context, session *authdomain.Session, proposalID, commentID int64, liked bool) (*ProposalCommentView, error) {
	row, now, err := s.requireUserProposal(ctx, session, proposalID)
	if err != nil {
		return nil, err
	}
	if !ticketdomain.ProposalCommentsOpen(proposalPhaseOf(row, now)) {
		return nil, proposalCommentClosedError()
	}
	if _, err := s.requireProposalComment(ctx, proposalID, commentID, session.UserID); err != nil {
		return nil, err
	}
	if err := s.pg.SetProposalCommentLike(ctx, commentID, session.UserID, liked); err != nil {
		return nil, err
	}
	return s.userProposalComment(ctx, row, commentID, session.UserID)
}

// ReportProposalComment 举报别人的评论；重复举报只记第一次。
func (s *TicketService) ReportProposalComment(ctx context.Context, session *authdomain.Session, proposalID, commentID int64, reason string) error {
	if _, _, err := s.requireUserProposal(ctx, session, proposalID); err != nil {
		return err
	}
	comment, err := s.requireProposalComment(ctx, proposalID, commentID, session.UserID)
	if err != nil {
		return err
	}
	if comment.UserID != nil && *comment.UserID == session.UserID {
		return apperrors.New(40000, http.StatusBadRequest, "不能举报自己的评论")
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > ticketdomain.ProposalCommentReasonMax {
		return apperrors.New(40000, http.StatusBadRequest, "举报理由不能超过 200 字")
	}
	_, err = s.pg.ReportProposalComment(ctx, commentID, session.UserID, reason)
	return err
}

func (s *TicketService) userProposalComment(ctx context.Context, row *pgrepo.ProposalRow, commentID, userID int64) (*ProposalCommentView, error) {
	comment, err := s.pg.GetProposalComment(ctx, commentID, userID)
	if err != nil {
		return nil, err
	}
	if comment == nil {
		return nil, apperrors.New(errCodeProposalCommentNotFound, http.StatusNotFound, "评论不存在")
	}
	view := s.proposalCommentView(ctx, comment, row, userID)
	return &view, nil
}

// requireProposalComment 取评论并确认它属于这条提议；不是的一律按不存在回答。
func (s *TicketService) requireProposalComment(ctx context.Context, proposalID, commentID, viewerID int64) (*ticketdomain.ProposalComment, error) {
	comment, err := s.pg.GetProposalComment(ctx, commentID, viewerID)
	if err != nil {
		return nil, err
	}
	if comment == nil || comment.TicketID != proposalID {
		return nil, apperrors.New(errCodeProposalCommentNotFound, http.StatusNotFound, "评论不存在")
	}
	return comment, nil
}

// proposalCommentView 组装用户端视图：官方评论以应用名署名、不带作者信息；提议人自己的标为 author。
func (s *TicketService) proposalCommentView(ctx context.Context, comment *ticketdomain.ProposalComment, row *pgrepo.ProposalRow, userID int64) ProposalCommentView {
	view := ProposalCommentView{
		ID: comment.ID, Content: comment.Content, Images: []FeedbackAttachment{}, Quote: comment.Quote,
		LikeCount: comment.LikeCount, Liked: comment.Liked, CreatedAt: comment.CreatedAt, AppID: comment.AppID,
	}
	if comment.AuthorType == ticketdomain.CommentAuthorAdmin {
		view.Role = ticketdomain.CommentRoleOfficial
		view.Author = ProposalAuthor{Name: comment.AppName}
	} else if comment.UserID != nil {
		view.Author = ProposalAuthor{Name: comment.AuthorName}
		view.AuthorID, view.AuthorRef, view.AuthorKnown = *comment.UserID, comment.AuthorRef, true
		view.Mine = *comment.UserID == userID
		if row.Ticket.RequesterUserID != nil && *row.Ticket.RequesterUserID == *comment.UserID {
			view.Role = ticketdomain.CommentRoleAuthor
		}
	}
	images := comment.Images
	s.resolveAttachmentURLs(ctx, "", images)
	for i := range images {
		view.Images = append(view.Images, feedbackAttachmentView(&images[i]))
	}
	return view
}

// checkProposalCommentRate 同一用户每小时最多 20 条、每天最多 100 条评论（直接数库，同反馈的做法）。
func (s *TicketService) checkProposalCommentRate(ctx context.Context, userID int64, now time.Time) error {
	for _, limit := range []struct {
		window time.Duration
		max    int64
	}{{time.Hour, ticketdomain.ProposalCommentHourlyMax}, {24 * time.Hour, ticketdomain.ProposalCommentDailyMax}} {
		count, err := s.pg.CountUserProposalCommentsSince(ctx, userID, now.Add(-limit.window))
		if err != nil {
			return err
		}
		if count >= limit.max {
			return apperrors.New(errCodeProposalCommentRate, http.StatusTooManyRequests, "评论过于频繁，请稍后再试")
		}
	}
	return nil
}

// normalizeProposalComment 正文去掉首尾空白后不超过 1000 字；可以只发图不写字，两样都没有不行。图片最多 4 张。
func normalizeProposalComment(input ProposalCommentInput) (string, []int64, error) {
	content := strings.TrimSpace(input.Content)
	imageIDs := distinctIDs(input.ImageIDs)
	if content == "" && len(imageIDs) == 0 {
		return "", nil, apperrors.New(40000, http.StatusBadRequest, "评论内容不能为空")
	}
	if utf8.RuneCountInString(content) > ticketdomain.ProposalCommentMaxRunes {
		return "", nil, apperrors.New(40000, http.StatusBadRequest, "评论不能超过 1000 字")
	}
	if len(imageIDs) > ticketdomain.ProposalCommentMaxImages {
		return "", nil, apperrors.New(errCodeTicketAttachmentLimit, http.StatusUnprocessableEntity, "最多上传 4 张图片")
	}
	return content, imageIDs, nil
}

func normalizeCommentSort(sort string) string {
	if strings.TrimSpace(sort) == "latest" {
		return "latest"
	}
	return "hot"
}

func normalizeCommentPage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = ticketdomain.ProposalCommentPageDefault
	}
	if limit > ticketdomain.ProposalCommentPageMax {
		limit = ticketdomain.ProposalCommentPageMax
	}
	return page, limit
}

func proposalCommentClosedError() error {
	return apperrors.New(errCodeProposalCommentClosed, http.StatusConflict, "这条提议已不能再评论")
}

// ─────────────── 管理端 ───────────────

// requireAdminProposal 处理人能看这张单子，而且它是一条提议；返回此刻的阶段与可做的操作。
func (s *TicketService) requireAdminProposal(ctx context.Context, access *admindomain.AccessContext, ticketID int64) (*ticketdomain.Ticket, string, *ticketdomain.ActionSet, error) {
	item, _, actions, err := s.requireTicketAccess(ctx, access, ticketID)
	if err != nil {
		return nil, "", nil, err
	}
	votes, err := s.pg.ProposalStats(ctx, ticketID)
	if err != nil {
		return nil, "", nil, err
	}
	if votes == nil {
		return nil, "", nil, apperrors.New(errCodeProposalNotFound, http.StatusNotFound, "这条反馈不是新功能提议")
	}
	phase := ticketdomain.ProposalPhase(item.Status, item.ResolvedAt, votes.Decision, votes.Want, votes.Unwant, votes.VotingEndsAt, timeutil.Now())
	return item, phase, actions, nil
}

// ListAdminProposalComments 管理端看一条提议的评论。sort：hot / latest；reportedOnly 只看被举报过的。
func (s *TicketService) ListAdminProposalComments(ctx context.Context, access *admindomain.AccessContext, ticketID int64, sort string, reportedOnly bool, page, limit int) (*AdminProposalCommentList, error) {
	item, phase, actions, err := s.requireAdminProposal(ctx, access, ticketID)
	if err != nil {
		return nil, err
	}
	page, limit = normalizeCommentPage(page, limit)
	rows, total, err := s.pg.ListProposalComments(ctx, ticketdomain.ProposalCommentQuery{
		TicketID: ticketID, Sort: normalizeCommentSort(sort), ReportedOnly: reportedOnly, Page: page, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	items := make([]AdminProposalComment, 0, len(rows))
	for i := range rows {
		items = append(items, s.adminProposalComment(ctx, &rows[i], item))
	}
	return &AdminProposalCommentList{
		Items: items, Page: page, Limit: limit, Total: total, TotalPages: totalPages(total, limit),
		CanComment: actions.Reply && ticketdomain.ProposalCommentsOpen(phase),
	}, nil
}

// CreateOfficialProposalComment 处理人以官方身份发评论（要求能回复这张单子）。配图先经管理端附件接口上传，不带 ticketId。
func (s *TicketService) CreateOfficialProposalComment(ctx context.Context, access *admindomain.AccessContext, ticketID int64, input ProposalCommentInput) (*AdminProposalComment, error) {
	item, phase, actions, err := s.requireAdminProposal(ctx, access, ticketID)
	if err != nil {
		return nil, err
	}
	if !actions.Reply {
		return nil, apperrors.New(40311, http.StatusForbidden, "无权回复该提议")
	}
	if !ticketdomain.ProposalCommentsOpen(phase) {
		return nil, proposalCommentClosedError()
	}
	content, imageIDs, err := normalizeProposalComment(input)
	if err != nil {
		return nil, err
	}
	adminID := access.AdminID
	id, err := s.pg.CreateProposalComment(ctx, ticketdomain.ProposalComment{
		TicketID: ticketID, AppID: item.AppID, AuthorType: ticketdomain.CommentAuthorAdmin,
		AdminID: &adminID, Content: content, CreatedAt: timeutil.Now(), QuoteID: input.QuoteID,
	}, imageIDs, ticketdomain.AttachmentOwner{Type: "admin", ID: adminID})
	if errors.Is(err, pgrepo.ErrProposalQuoteUnavailable) {
		return nil, apperrors.New(errCodeProposalCommentNotFound, http.StatusNotFound, "引用的评论已不可用")
	}
	if err != nil {
		return nil, mapTicketAttachmentError(err)
	}
	_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
		TicketID: ticketID, Event: ticketdomain.EventProposalComment, ActorType: "admin", ActorID: &adminID,
		ActorName: adminDisplayName(access), Summary: "发了官方评论：" + excerpt(commentSummaryText(content, len(imageIDs)), 80),
	})
	comment, err := s.pg.GetProposalComment(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	if comment == nil {
		return nil, apperrors.New(errCodeProposalCommentNotFound, http.StatusNotFound, "评论不存在")
	}
	view := s.adminProposalComment(ctx, comment, item)
	return &view, nil
}

// DeleteAdminProposalComment 处理人删除提议下的一条评论（要求能编辑这张单子），时间线留一条记录。
func (s *TicketService) DeleteAdminProposalComment(ctx context.Context, access *admindomain.AccessContext, ticketID, commentID int64) error {
	_, _, actions, err := s.requireAdminProposal(ctx, access, ticketID)
	if err != nil {
		return err
	}
	if !actions.Edit {
		return apperrors.New(40311, http.StatusForbidden, "无权删除该提议的评论")
	}
	comment, err := s.requireProposalComment(ctx, ticketID, commentID, 0)
	if err != nil {
		return err
	}
	deleted, err := s.pg.DeleteProposalComment(ctx, commentID)
	if err != nil || !deleted {
		return err
	}
	adminID := access.AdminID
	author := comment.AuthorName
	if comment.AuthorType == ticketdomain.CommentAuthorAdmin {
		author = "官方"
	}
	_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
		TicketID: ticketID, Event: ticketdomain.EventProposalCommentDeleted, ActorType: "admin", ActorID: &adminID,
		ActorName: adminDisplayName(access),
		Summary:   "删除了 " + author + " 的评论：" + excerpt(commentSummaryText(comment.Content, len(comment.Images)), 80),
	})
	return nil
}

func (s *TicketService) adminProposalComment(ctx context.Context, comment *ticketdomain.ProposalComment, item *ticketdomain.Ticket) AdminProposalComment {
	out := AdminProposalComment{
		ID: comment.ID, Content: comment.Content, Images: comment.Images, AuthorType: comment.AuthorType,
		UserID: comment.UserID, AdminID: comment.AdminID, AuthorName: comment.AuthorName,
		LikeCount: comment.LikeCount, ReportCount: comment.ReportCount, CreatedAt: comment.CreatedAt,
		AppID: comment.AppID, AuthorRef: comment.AuthorRef, Quote: comment.Quote,
	}
	switch {
	case comment.AuthorType == ticketdomain.CommentAuthorAdmin:
		out.Role = ticketdomain.CommentRoleOfficial
	case comment.UserID != nil && item.RequesterUserID != nil && *comment.UserID == *item.RequesterUserID:
		out.Role = ticketdomain.CommentRoleAuthor
	}
	if out.Images == nil {
		out.Images = []ticketdomain.Attachment{}
	}
	s.resolveAttachmentURLs(ctx, "", out.Images)
	return out
}

// commentSummaryText 时间线摘要：没写字只发图时写「[图片]」。
func commentSummaryText(content string, images int) string {
	if strings.TrimSpace(content) != "" {
		return content
	}
	if images > 0 {
		return "[图片]"
	}
	return ""
}
