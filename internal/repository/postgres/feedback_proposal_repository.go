package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	ticketdomain "aegis/internal/domain/ticket"

	"github.com/jackc/pgx/v5"
)

// 新功能提议（docs/feedback-proposals.md）。
//
// 提议的阶段不落库：proposalPhaseSQL 与 ticketdomain.ProposalPhase 是同一套规则的 SQL 写法，
// 列表按阶段筛选、计数都直接在库里算，改规则时两处一起改（集成测试会对照两边的结果）。

// proposalJoins 在 ticketJoins 后面接上提议与票数。票数按 (ticket_id) 主键前缀数出来，一条提议一次。
const proposalJoins = `
	JOIN feedback_proposals fp ON fp.ticket_id = t.id
	LEFT JOIN LATERAL (
		SELECT COUNT(*) FILTER (WHERE v.vote = 1) AS want, COUNT(*) FILTER (WHERE v.vote = -1) AS unwant
		FROM feedback_proposal_votes v WHERE v.ticket_id = t.id
	) pv ON TRUE`

// proposalPhaseSQL 阶段表达式；%s 是「此刻」的占位符（例如 $3）。
const proposalPhaseSQL = `(CASE
	WHEN t.status = 'resolved' OR (t.status = 'closed' AND t.resolved_at IS NOT NULL) THEN 'done'
	WHEN t.status = 'rejected' AND fp.decision = 'declined' THEN 'declined'
	WHEN t.status IN ('rejected', 'cancelled', 'closed') THEN 'closed'
	WHEN fp.decision = 'planned' THEN 'planned'
	WHEN fp.voting_ends_at > %s THEN 'voting'
	WHEN pv.want > pv.unwant THEN 'planned'
	ELSE 'declined' END)`

// proposalCommentCountColumn 列表与详情里每条提议的评论数。
var proposalCommentCountColumn = fmt.Sprintf(proposalCommentCountSQL, "t.id")

// ProposalRow 一条提议：工单本身（含提单人头像引用、正文开头、图片数）+ 票数 + 截止时刻 + 当前用户的票。
type ProposalRow struct {
	Ticket       ticketdomain.Ticket
	WantCount    int64
	UnwantCount  int64
	VotingEndsAt time.Time
	// Decision 处理人结论（ticketdomain.ProposalDecision*），空为没定过
	Decision string
	// MyVote 当前用户的票：1 想要、-1 不想要、0 没投（管理端列表恒为 0）
	MyVote int16
	// SQLPhase 库里按 proposalPhaseSQL 判定的阶段（只有管理端列表带），用来核对与 Go 的判定一致
	SQLPhase string
	// CommentCount 评论条数（含官方评论）
	CommentCount int64
}

// PublicProposalQuery 用户端列表。
type PublicProposalQuery struct {
	AppID  int64
	UserID int64
	// Phases 只看这些阶段；空为全部公开阶段（投票中、待做、已上线）
	Phases []string
	// Sort latest 最新（默认）/ hot 参与人数多的在前
	Sort  string
	Page  int
	Limit int
	Now   time.Time
}

// insertFeedbackProposal 建单事务里登记提议，提单用户自动投一票「想要」。
func insertFeedbackProposal(ctx context.Context, tx pgx.Tx, ticketID, appID int64, requesterUserID *int64, votingEndsAt time.Time) error {
	if _, err := tx.Exec(ctx,
		`INSERT INTO feedback_proposals (ticket_id, appid, voting_ends_at) VALUES ($1, $2, $3)`,
		ticketID, appID, votingEndsAt); err != nil {
		return err
	}
	if requesterUserID == nil {
		return nil
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO feedback_proposal_votes (ticket_id, user_id, vote) VALUES ($1, $2, 1)`,
		ticketID, *requesterUserID)
	return err
}

func scanProposalRow(rows pgx.Row, withMyVote bool) (*ProposalRow, error) {
	row := &ProposalRow{}
	extra := []any{&row.WantCount, &row.UnwantCount, &row.VotingEndsAt, &row.Decision}
	if withMyVote {
		extra = append(extra, &row.MyVote)
	} else {
		extra = append(extra, &row.SQLPhase)
	}
	extra = append(extra, &row.CommentCount)
	item, err := scanTicket(rows, extra...)
	if err != nil {
		return nil, err
	}
	row.Ticket = *item
	return row, nil
}

// ListPublicProposals 用户端列表：本应用、公开阶段的提议，带当前用户的票。
func (r *Repository) ListPublicProposals(ctx context.Context, q PublicProposalQuery) ([]ProposalRow, int64, error) {
	args := []any{q.AppID, q.Now}
	phase := fmt.Sprintf(proposalPhaseSQL, "$2")
	phases := q.Phases
	if len(phases) == 0 {
		phases = []string{ticketdomain.ProposalVoting, ticketdomain.ProposalPlanned, ticketdomain.ProposalDone}
	}
	args = append(args, phases)
	where := fmt.Sprintf(" WHERE t.appid = $1 AND t.kind = 'feedback' AND %s = ANY($3)", phase)

	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*) FROM tickets t"+proposalJoins+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []ProposalRow{}, 0, nil
	}
	order := " ORDER BY t.created_at DESC, t.id DESC"
	if q.Sort == "hot" {
		order = " ORDER BY (pv.want + pv.unwant) DESC, t.created_at DESC, t.id DESC"
	}
	args = append(args, q.UserID, q.Limit, (q.Page-1)*q.Limit)
	listSQL := "SELECT " + ticketColumns + `, pv.want, pv.unwant, fp.voting_ends_at, COALESCE(fp.decision, ''),
		COALESCE((SELECT mv.vote FROM feedback_proposal_votes mv WHERE mv.ticket_id = t.id AND mv.user_id = $4), 0), ` +
		proposalCommentCountColumn + " " + ticketJoins + proposalJoins + where + order + " LIMIT $5 OFFSET $6"
	rows, err := r.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]ProposalRow, 0, q.Limit)
	for rows.Next() {
		row, err := scanProposalRow(rows, true)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *row)
	}
	return items, total, rows.Err()
}

// GetProposal 一条提议（不论阶段、不做应用校验，由服务层判定）；不是提议时返回 nil。
func (r *Repository) GetProposal(ctx context.Context, ticketID, userID int64) (*ProposalRow, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketColumns+`, pv.want, pv.unwant, fp.voting_ends_at, COALESCE(fp.decision, ''),
		COALESCE((SELECT mv.vote FROM feedback_proposal_votes mv WHERE mv.ticket_id = t.id AND mv.user_id = $2), 0), `+
		proposalCommentCountColumn+" "+ticketJoins+proposalJoins+" WHERE t.id = $1", ticketID, userID)
	item, err := scanProposalRow(row, true)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// SetProposalVote 投票或撤回（vote 为 0）。只在投票截止前生效，返回是否生效；
// 截止判定与写入在同一句里，截止那一刻前后的并发请求不会漏网。
func (r *Repository) SetProposalVote(ctx context.Context, ticketID, userID int64, vote int16, now time.Time) (bool, error) {
	if vote == 0 {
		var open bool
		err := r.pool.QueryRow(ctx, `
			WITH open AS (SELECT 1 FROM feedback_proposals WHERE ticket_id = $1 AND voting_ends_at > $3),
			gone AS (DELETE FROM feedback_proposal_votes WHERE ticket_id = $1 AND user_id = $2 AND EXISTS (SELECT 1 FROM open))
			SELECT EXISTS (SELECT 1 FROM open)`, ticketID, userID, now).Scan(&open)
		return open, err
	}
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO feedback_proposal_votes (ticket_id, user_id, vote)
		SELECT ticket_id, $2, $3 FROM feedback_proposals WHERE ticket_id = $1 AND voting_ends_at > $4
		ON CONFLICT (ticket_id, user_id) DO UPDATE SET vote = EXCLUDED.vote, updated_at = NOW()`,
		ticketID, userID, vote, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ProposalVotes 一条提议的票数、截止时刻与处理人结论（管理端详情用）。
type ProposalVotes struct {
	Want         int64
	Unwant       int64
	VotingEndsAt time.Time
	Decision     string
}

// ProposalStats 管理端详情用：票数、截止时刻与处理人结论；不是提议时返回 nil。
func (r *Repository) ProposalStats(ctx context.Context, ticketID int64) (*ProposalVotes, error) {
	out := &ProposalVotes{}
	err := r.pool.QueryRow(ctx, `
		SELECT fp.voting_ends_at, COALESCE(fp.decision, ''),
			(SELECT COUNT(*) FROM feedback_proposal_votes v WHERE v.ticket_id = fp.ticket_id AND v.vote = 1),
			(SELECT COUNT(*) FROM feedback_proposal_votes v WHERE v.ticket_id = fp.ticket_id AND v.vote = -1)
		FROM feedback_proposals fp WHERE fp.ticket_id = $1`, ticketID).Scan(&out.VotingEndsAt, &out.Decision, &out.Want, &out.Unwant)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repository) IsProposal(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM feedback_proposals WHERE ticket_id = $1)", id).Scan(&exists)
	return exists, err
}

var ErrProposalPhaseChanged = errors.New("提议阶段已变更，请刷新后重试")

type ProposalTransition struct {
	Event                                      ticketdomain.Event
	PreviousStatus, Status, Decision, Solution string
	Now                                        time.Time
	EndVoting, Reopen                          bool
	ReopenUntil                                *time.Time
}

// ApplyProposalPhase 结论、投票期限、兼容字段、上线说明和阶段事件一起提交。
func (r *Repository) ApplyProposalPhase(ctx context.Context, change ProposalTransition) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		e := change.Event
		var status, phase string
		err := tx.QueryRow(ctx, "SELECT t.status, "+fmt.Sprintf(proposalPhaseSQL, "$2")+
			" FROM tickets t "+proposalJoins+" WHERE t.id = $1 FOR UPDATE OF t, fp", e.TicketID, change.Now).Scan(&status, &phase)
		if err != nil {
			return err
		}
		if phase != e.FromValue || status != change.PreviousStatus {
			return ErrProposalPhaseChanged
		}
		if err := setProposalDecision(ctx, tx, e.TicketID, change.Decision, change.Now, change.EndVoting, change.ReopenUntil); err != nil {
			return err
		}
		if change.Status != "" && (status != change.Status || change.Reopen) {
			if err := updateTicketStatus(ctx, tx, e.TicketID, change.Status, change.Reopen); err != nil {
				return err
			}
		}
		if e.FromValue == e.ToValue {
			return nil
		}
		if change.Solution != "" {
			if _, err := addTicketMessage(ctx, tx, AddTicketMessageInput{
				TicketID: e.TicketID, AuthorType: ticketdomain.AuthorAgent, AuthorAdminID: e.ActorID,
				AuthorName: e.ActorName, Content: change.Solution, ContentType: "text",
			}); err != nil {
				return err
			}
		}
		return addTicketEvent(ctx, tx, e)
	})
}

func setProposalDecision(ctx context.Context, tx pgx.Tx, ticketID int64, decision string, now time.Time, endVoting bool, reopenUntil *time.Time) error {
	var value any
	if decision != "" {
		value = decision
	}
	var until any
	if reopenUntil != nil {
		until = *reopenUntil
	}
	tag, err := tx.Exec(ctx, `
		UPDATE feedback_proposals SET decision = $2,
			voting_ends_at = CASE
				WHEN $4 THEN LEAST(voting_ends_at, $3)
				WHEN $5::timestamptz IS NOT NULL AND voting_ends_at <= $3 THEN $5::timestamptz
				ELSE voting_ends_at END
		WHERE ticket_id = $1`, ticketID, value, now, endVoting, until)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// ListAdminProposals 管理端列表：可见范围内的提议，可按应用与阶段筛选；另给出各阶段的条数（不受阶段筛选影响）。
func (r *Repository) ListAdminProposals(ctx context.Context, q ticketdomain.ProposalAdminQuery, scope ticketdomain.Scope, now time.Time) (
	[]ProposalRow, int64, ticketdomain.ProposalPhaseCounts, error) {

	args := []any{now}
	phase := fmt.Sprintf(proposalPhaseSQL, "$1")
	clauses := []string{"t.kind = 'feedback'"}
	if c := ticketScopeClause(scope, &args); c != "" {
		clauses = append(clauses, c)
	}
	if q.AppID != nil {
		args = append(args, *q.AppID)
		clauses = append(clauses, fmt.Sprintf("t.appid = $%d", len(args)))
	}
	baseWhere := " WHERE " + strings.Join(clauses, " AND ")

	counts := ticketdomain.ProposalPhaseCounts{}
	countRows, err := r.pool.Query(ctx, "SELECT "+phase+", COUNT(*) "+ticketJoins+proposalJoins+baseWhere+" GROUP BY 1", args...)
	if err != nil {
		return nil, 0, nil, err
	}
	var all int64
	for countRows.Next() {
		var (
			name  string
			count int64
		)
		if err := countRows.Scan(&name, &count); err != nil {
			countRows.Close()
			return nil, 0, nil, err
		}
		counts[name] = count
		all += count
	}
	countRows.Close()
	if err := countRows.Err(); err != nil {
		return nil, 0, nil, err
	}

	where := baseWhere
	total := all
	if q.Phase != "" {
		args = append(args, q.Phase)
		where += fmt.Sprintf(" AND %s = $%d", phase, len(args))
		total = counts[q.Phase]
	}
	if total == 0 {
		return []ProposalRow{}, 0, counts, nil
	}
	order := " ORDER BY t.created_at DESC, t.id DESC"
	switch q.Sort {
	case "want":
		order = " ORDER BY pv.want DESC, t.created_at DESC, t.id DESC"
	case "votes":
		order = " ORDER BY (pv.want + pv.unwant) DESC, t.created_at DESC, t.id DESC"
	}
	args = append(args, q.Limit, (q.Page-1)*q.Limit)
	listSQL := "SELECT " + ticketColumns + ", pv.want, pv.unwant, fp.voting_ends_at, COALESCE(fp.decision, ''), " + phase + ", " + proposalCommentCountColumn + " " + ticketJoins + proposalJoins + where + order +
		fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := r.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, nil, err
	}
	defer rows.Close()
	items := make([]ProposalRow, 0, q.Limit)
	for rows.Next() {
		row, err := scanProposalRow(rows, false)
		if err != nil {
			return nil, 0, nil, err
		}
		items = append(items, *row)
	}
	return items, total, counts, rows.Err()
}
