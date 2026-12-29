package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"
)

// 新功能提议（docs/feedback-proposals.md）。阶段规则见 domain/ticket/proposal.go。
//
// 用户端：同一应用的所有用户都能看公开阶段（投票中、待做、已上线）的提议并投票。
// 投票中只给参与人数，不给想要 / 不想要各多少，免得后来的人跟着票数投；投票结束后公开结果。
// 对外只露提单人的昵称与头像，联系方式、设备信息、处理过程一律不下发。

const (
	errCodeProposalNotFound     = 40480 // 404 提议不存在（含：不是本应用的、已不公开的）
	errCodeProposalVotingClosed = 40986 // 409 投票已结束
	proposalListMaxLimit        = 50
	proposalListDefaultLimit    = 20
)

// ProposalAuthor 提议人。Avatar 由 Handler 回填出网地址。
type ProposalAuthor struct {
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}

// ProposalSummary 提议列表项。id 与反馈一样以字符串下发（值即工单 ID）。
type ProposalSummary struct {
	ID      int64          `json:"id,string"`
	Title   string         `json:"title"`
	Preview string         `json:"preview"`
	Author  ProposalAuthor `json:"author"`
	// Participants 已参与（投过票）的人数，含提议人自动投的那一票
	Participants int64 `json:"participants"`
	// WantCount / UnwantCount 投票结束后才下发
	WantCount   *int64 `json:"wantCount,omitempty"`
	UnwantCount *int64 `json:"unwantCount,omitempty"`
	// MyVote 我的票：want / unwant / 空串
	MyVote       string    `json:"myVote"`
	Phase        string    `json:"phase"`
	PhaseText    string    `json:"phaseText"`
	VotingEndsAt time.Time `json:"votingEndsAt"`
	// CanVote 此刻能不能投（投票中）
	CanVote    bool `json:"canVote"`
	Mine       bool `json:"mine"`
	ImageCount int  `json:"imageCount"`
	// CommentCount 评论条数（含官方评论）
	CommentCount int64     `json:"commentCount"`
	CreatedAt    time.Time `json:"createdAt"`

	// 回填头像用，不出网
	AppID       int64                  `json:"-"`
	AuthorID    int64                  `json:"-"`
	AuthorRef   ticketdomain.AvatarRef `json:"-"`
	AuthorKnown bool                   `json:"-"`
}

// ProposalDetail 提议详情：完整描述与首条消息里的图片。
type ProposalDetail struct {
	ProposalSummary
	Content string               `json:"content"`
	Images  []FeedbackAttachment `json:"images"`
}

// ProposalList 提议分页。
type ProposalList struct {
	SubmissionPaused bool              `json:"submissionPaused"`
	Items            []ProposalSummary `json:"items"`
	Page             int               `json:"page"`
	Limit            int               `json:"limit"`
	Total            int64             `json:"total"`
	TotalPages       int               `json:"totalPages"`
}

// AdminProposalList 管理端提议分页：工单（带 proposal 区块）+ 各阶段条数。
type AdminProposalList struct {
	Items      []ticketdomain.Ticket            `json:"items"`
	Page       int                              `json:"page"`
	Limit      int                              `json:"limit"`
	Total      int64                            `json:"total"`
	TotalPages int                              `json:"totalPages"`
	Phases     ticketdomain.ProposalPhaseCounts `json:"phases"`
	Scope      *ticketdomain.ScopeInfo          `json:"scope"`
}

// ─────────────── 用户端 ───────────────

// ListProposals 本应用的公开提议。phase 为空看全部公开阶段，也可以是 voting / planned / done；sort 为 latest 或 hot。
func (s *TicketService) ListProposals(ctx context.Context, session *authdomain.Session, phase, sort string, page, limit int) (*ProposalList, error) {
	if session == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "用户未认证")
	}
	phase = strings.TrimSpace(phase)
	var phases []string
	switch phase {
	case "", "all":
	case ticketdomain.ProposalVoting, ticketdomain.ProposalPlanned, ticketdomain.ProposalDone:
		phases = []string{phase}
	default:
		return nil, apperrors.New(40000, http.StatusBadRequest, "无效的提议阶段")
	}
	if sort != "hot" {
		sort = "latest"
	}
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = proposalListDefaultLimit
	}
	if limit > proposalListMaxLimit {
		limit = proposalListMaxLimit
	}
	now := timeutil.Now()
	rows, total, err := s.pg.ListPublicProposals(ctx, pgrepo.PublicProposalQuery{
		AppID: session.AppID, UserID: session.UserID, Phases: phases, Sort: sort, Page: page, Limit: limit, Now: now,
	})
	if err != nil {
		return nil, err
	}
	items := make([]ProposalSummary, 0, len(rows))
	for i := range rows {
		items = append(items, proposalSummary(&rows[i], session.UserID, now))
	}
	enabled, err := s.pg.ProposalSubmissionEnabled(ctx, session.AppID)
	if err != nil {
		return nil, err
	}
	return &ProposalList{SubmissionPaused: !enabled, Items: items, Page: page, Limit: limit, Total: total, TotalPages: totalPages(total, limit)}, nil
}

// ProposalDetail 一条提议。不公开的（未通过、已结束）只有提议人自己还能看到。
func (s *TicketService) ProposalDetail(ctx context.Context, session *authdomain.Session, proposalID int64) (*ProposalDetail, error) {
	row, now, err := s.requireUserProposal(ctx, session, proposalID)
	if err != nil {
		return nil, err
	}
	detail := &ProposalDetail{ProposalSummary: proposalSummary(row, session.UserID, now), Images: []FeedbackAttachment{}}
	messages, err := s.pg.ListTicketMessages(ctx, proposalID, false, false)
	if err != nil {
		return nil, err
	}
	var first *int64
	for _, message := range messages {
		if message.AuthorType == ticketdomain.AuthorRequester {
			detail.Content = message.Content
			id := message.ID
			first = &id
			break
		}
	}
	if first == nil {
		return detail, nil
	}
	// 只公开提议本身（首条消息）的图片：之后的补充与附件属于和处理人的往来，不公开
	attachments, err := s.pg.ListTicketAttachments(ctx, proposalID)
	if err != nil {
		return nil, err
	}
	images := make([]ticketdomain.Attachment, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment.Kind == ticketdomain.AttachmentImage && attachment.MessageID != nil && *attachment.MessageID == *first {
			images = append(images, attachment)
		}
	}
	s.resolveAttachmentURLs(ctx, "", images)
	for i := range images {
		detail.Images = append(detail.Images, feedbackAttachmentView(&images[i]))
	}
	detail.ImageCount = len(detail.Images)
	return detail, nil
}

// VoteProposal 投票：want / unwant，none 撤回。只在投票中可投，返回投完的提议。
func (s *TicketService) VoteProposal(ctx context.Context, session *authdomain.Session, proposalID int64, vote string) (*ProposalSummary, error) {
	var value int16
	switch strings.TrimSpace(vote) {
	case ticketdomain.VoteWant:
		value = 1
	case ticketdomain.VoteUnwant:
		value = -1
	case ticketdomain.VoteNone:
		value = 0
	default:
		return nil, apperrors.New(40000, http.StatusBadRequest, "投票只能是 want、unwant 或 none")
	}
	row, now, err := s.requireUserProposal(ctx, session, proposalID)
	if err != nil {
		return nil, err
	}
	if proposalPhaseOf(row, now) != ticketdomain.ProposalVoting {
		return nil, apperrors.New(errCodeProposalVotingClosed, http.StatusConflict, "投票已结束")
	}
	applied, err := s.pg.SetProposalVote(ctx, proposalID, session.UserID, value, now)
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, apperrors.New(errCodeProposalVotingClosed, http.StatusConflict, "投票已结束")
	}
	fresh, err := s.pg.GetProposal(ctx, proposalID, session.UserID)
	if err != nil {
		return nil, err
	}
	if fresh == nil {
		return nil, apperrors.New(errCodeProposalNotFound, http.StatusNotFound, "提议不存在")
	}
	summary := proposalSummary(fresh, session.UserID, now)
	return &summary, nil
}

// requireUserProposal 取提议并校验：本应用、公开阶段，或者是提议人自己。不满足的一律按不存在回答。
func (s *TicketService) requireUserProposal(ctx context.Context, session *authdomain.Session, proposalID int64) (*pgrepo.ProposalRow, time.Time, error) {
	now := timeutil.Now()
	if session == nil {
		return nil, now, apperrors.New(40110, http.StatusUnauthorized, "用户未认证")
	}
	row, err := s.pg.GetProposal(ctx, proposalID, session.UserID)
	if err != nil {
		return nil, now, err
	}
	notFound := apperrors.New(errCodeProposalNotFound, http.StatusNotFound, "提议不存在")
	if row == nil || row.Ticket.AppID != session.AppID || row.Ticket.Kind != ticketdomain.KindFeedback {
		return nil, now, notFound
	}
	mine := row.Ticket.RequesterUserID != nil && *row.Ticket.RequesterUserID == session.UserID
	if !mine && !ticketdomain.ProposalPublic(proposalPhaseOf(row, now)) {
		return nil, now, notFound
	}
	return row, now, nil
}

func proposalPhaseOf(row *pgrepo.ProposalRow, now time.Time) string {
	return ticketdomain.ProposalPhase(row.Ticket.Status, row.Ticket.ResolvedAt, row.Decision, row.WantCount, row.UnwantCount, row.VotingEndsAt, now)
}

func proposalSummary(row *pgrepo.ProposalRow, userID int64, now time.Time) ProposalSummary {
	item := &row.Ticket
	phase := proposalPhaseOf(row, now)
	summary := ProposalSummary{
		ID:           item.ID,
		Title:        item.Title,
		Preview:      item.Preview,
		Author:       ProposalAuthor{Name: item.RequesterName},
		Participants: row.WantCount + row.UnwantCount,
		Phase:        phase,
		PhaseText:    ticketdomain.ProposalPhaseLabel(phase),
		VotingEndsAt: row.VotingEndsAt,
		CanVote:      phase == ticketdomain.ProposalVoting,
		ImageCount:   item.ImageCount,
		CommentCount: row.CommentCount,
		CreatedAt:    item.CreatedAt,
		AppID:        item.AppID,
		AuthorRef:    item.RequesterAvatarRef,
	}
	switch row.MyVote {
	case 1:
		summary.MyVote = ticketdomain.VoteWant
	case -1:
		summary.MyVote = ticketdomain.VoteUnwant
	}
	if item.RequesterUserID != nil {
		summary.AuthorID = *item.RequesterUserID
		summary.AuthorKnown = true
		summary.Mine = *item.RequesterUserID == userID
	}
	if phase != ticketdomain.ProposalVoting {
		want, unwant := row.WantCount, row.UnwantCount
		summary.WantCount, summary.UnwantCount = &want, &unwant
	}
	return summary
}

// ─────────────── 管理端 ───────────────

// ListAdminProposals 可见范围内的提议（含未通过、已结束），带票数与各阶段条数。
func (s *TicketService) ListAdminProposals(ctx context.Context, access *admindomain.AccessContext, query ticketdomain.ProposalAdminQuery) (*AdminProposalList, error) {
	scope, err := s.ResolveScope(ctx, access)
	if err != nil {
		return nil, err
	}
	query.Phase = strings.TrimSpace(query.Phase)
	if query.Phase == "all" {
		query.Phase = ""
	}
	if query.Phase != "" {
		if _, ok := ticketdomain.ProposalPhaseLabels[query.Phase]; !ok {
			return nil, apperrors.New(40000, http.StatusBadRequest, "无效的提议阶段")
		}
	}
	if query.Page < 1 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = proposalListDefaultLimit
	}
	if query.Limit > 100 {
		query.Limit = 100
	}
	now := timeutil.Now()
	rows, total, counts, err := s.pg.ListAdminProposals(ctx, query, scope, now)
	if err != nil {
		return nil, err
	}
	items := make([]ticketdomain.Ticket, 0, len(rows))
	for i := range rows {
		item := rows[i].Ticket
		item.Proposal = ticketdomain.NewProposalStats(&item, rows[i].Decision, rows[i].WantCount, rows[i].UnwantCount, rows[i].VotingEndsAt, now)
		item.Proposal.CommentCount = rows[i].CommentCount
		items = append(items, item)
	}
	return &AdminProposalList{
		Items: items, Page: query.Page, Limit: query.Limit, Total: total, TotalPages: totalPages(total, query.Limit),
		Phases: counts, Scope: ScopeInfo(scope),
	}, nil
}

// attachProposalStats 管理端详情：是提议就补上票数与阶段。读不出来不影响看反馈本身。
func (s *TicketService) attachProposalStats(ctx context.Context, item *ticketdomain.Ticket) error {
	if item == nil || item.Kind != ticketdomain.KindFeedback {
		return nil
	}
	votes, err := s.pg.ProposalStats(ctx, item.ID)
	if err != nil || votes == nil {
		return err
	}
	item.Proposal = ticketdomain.NewProposalStats(item, votes.Decision, votes.Want, votes.Unwant, votes.VotingEndsAt, timeutil.Now())
	comments, err := s.pg.CountProposalComments(ctx, item.ID)
	if err != nil {
		return err
	}
	item.Proposal.CommentCount = comments
	return nil
}

// SetProposalPhase 处理人在提议页把一条提议改到某个阶段（规则见 ticketdomain.ProposalPhaseCommand）。
//
// 先记结论与截止时刻，再按需改工单状态：改状态走 ChangeStatus，权限、重开、通知提议人、
// 解决说明与不采纳理由的留言都和服务台里改状态一致。改状态失败时结论已经写下，
// 处理人重试同一个阶段即可（两步都是幂等的）。
func (s *TicketService) SetProposalPhase(ctx context.Context, access *admindomain.AccessContext, ticketID int64, cmd ticketdomain.ProposalPhaseCommand) error {
	item, _, actions, err := s.requireTicketAccess(ctx, access, ticketID)
	if err != nil {
		return err
	}
	phase := strings.TrimSpace(cmd.Phase)
	if _, ok := ticketdomain.ProposalPhaseLabels[phase]; !ok {
		return apperrors.New(40000, http.StatusBadRequest, "无效的提议阶段")
	}
	votes, err := s.pg.ProposalStats(ctx, ticketID)
	if err != nil {
		return err
	}
	if votes == nil {
		return apperrors.New(errCodeProposalNotFound, http.StatusNotFound, "这条反馈不是新功能提议")
	}
	now := timeutil.Now()
	before := ticketdomain.ProposalPhase(item.Status, item.ResolvedAt, votes.Decision, votes.Want, votes.Unwant, votes.VotingEndsAt, now)
	note := strings.TrimSpace(cmd.Note)

	// 每个阶段：要写的结论、是否结束投票、是否重新开放投票、工单要改成的状态（空为不动）
	var (
		decision    string
		endVoting   bool
		reopenUntil *time.Time
		status      string
		statusCmd   ticketdomain.StatusCommand
	)
	finished := ticketdomain.IsFinished(item.Status)
	switch phase {
	case ticketdomain.ProposalVoting:
		until := now.Add(ticketdomain.ProposalVotingPeriod)
		reopenUntil = &until
		if finished {
			status = ticketdomain.StatusProcessing
		}
	case ticketdomain.ProposalPlanned:
		decision, endVoting = ticketdomain.ProposalDecisionPlanned, true
		if finished {
			status = ticketdomain.StatusProcessing
		}
	case ticketdomain.ProposalDone:
		decision = votes.Decision
		status = ticketdomain.StatusResolved
		statusCmd.Solution = note
	case ticketdomain.ProposalDeclined:
		decision, endVoting = ticketdomain.ProposalDecisionDeclined, true
		status = ticketdomain.StatusRejected
		statusCmd.Reason = note
	case ticketdomain.ProposalClosed:
		status = ticketdomain.StatusClosed
		statusCmd.Reason = note
	}
	// 已上线的（已解决、解决后关闭）直接关闭仍带着解决时间，还是已上线：先重开再关闭
	reopenFirst := phase == ticketdomain.ProposalClosed && before == ticketdomain.ProposalDone

	// 权限与 ChangeStatus 同一套：已有结论的改回进行中算重开，其余算改状态。先判定再写，免得结论写了状态却改不了
	if reopenFirst || (finished && status != "" && !ticketdomain.IsFinished(status)) {
		if !actions.Reopen {
			return apperrors.New(40311, http.StatusForbidden, "无权重开该工单")
		}
	} else if !actions.ChangeStatus {
		return apperrors.New(40311, http.StatusForbidden, "无权修改该提议")
	}

	if err := s.pg.SetProposalDecision(ctx, ticketID, decision, now, endVoting, reopenUntil); err != nil {
		return err
	}
	if reopenFirst {
		if _, err := s.ChangeStatus(ctx, access, ticketID, ticketdomain.StatusCommand{Status: ticketdomain.StatusProcessing}); err != nil {
			return err
		}
		item.Status = ticketdomain.StatusProcessing
	}
	if status != "" && status != item.Status {
		statusCmd.Status = status
		if _, err := s.ChangeStatus(ctx, access, ticketID, statusCmd); err != nil {
			return err
		}
	}

	// 时间线记一条阶段变化（状态变化另有 ChangeStatus 记的那条）
	if before != phase {
		adminID := access.AdminID
		_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
			TicketID: ticketID, Event: ticketdomain.EventProposalPhase, ActorType: "admin", ActorID: &adminID,
			ActorName: adminDisplayName(access), FromValue: before, ToValue: phase,
			Summary: "提议阶段 " + ticketdomain.ProposalPhaseLabel(before) + " → " + ticketdomain.ProposalPhaseLabel(phase),
		})
	}
	return nil
}

// resolveCategoryProposal 保存分类时定下「公开提议」：请求没带就保持原值；只有反馈分类能开。
func (s *TicketService) resolveCategoryProposal(ctx context.Context, item *ticketdomain.Category) error {
	switch {
	case item.ProposalPatch != nil:
		item.Proposal = *item.ProposalPatch
	case item.ID > 0:
		existing, err := s.pg.GetTicketCategory(ctx, item.ID)
		if err != nil {
			return err
		}
		if existing != nil {
			item.Proposal = existing.Proposal
		}
	}
	if item.Kind != ticketdomain.KindFeedback {
		item.Proposal = false
	}
	return nil
}
