package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	ticketdomain "aegis/internal/domain/ticket"

	"github.com/jackc/pgx/v5"
)

// 工单数据访问层。
//
// 可见范围（Scope）在 SQL 层收敛，而不是查完再过滤：
//   - Scope.All            → 不加范围条件
//   - Scope.PersonalOnly   → 只保留「与我有关」（受理人 / 提单人 / 关注人 / 我所在组）
//   - 否则                 → appid IN (...) OR「与我有关」
//
// 这样即使某管理员只是某个处理组成员、没有任何 ticket:read 权限点，
// 也能查到指派给自己或本组的工单，而绝不会看到其它工单。

const ticketColumns = `t.id, t.ticket_no, t.appid,
	t.requester_type, t.requester_user_id, t.requester_admin_id, t.requester_name, t.requester_contact,
	t.category_id, t.title, t.status, t.priority, t.source,
	t.assignee_admin_id, t.group_id,
	t.sla_policy_id, t.first_response_due_at, t.resolve_due_at, t.first_responded_at,
	t.resolved_at, t.closed_at, t.sla_state,
	t.message_count, t.last_message_at, t.last_message_role, t.reopened_count,
	t.rating, t.rating_comment, t.rated_at,
	t.tags, COALESCE(t.metadata, '{}'::jsonb), t.locked,
	t.created_by_admin_id, t.created_at, t.updated_at,
	COALESCE(c.name, ''), COALESCE(g.name, ''), COALESCE(a.display_name, a.account, ''), COALESCE(ap.name, ''),
	t.kind, COALESCE(c.key, ''),
	COALESCE(rp.avatar, ra.avatar, ''), COALESCE(rp.email, ra.email, ''), COALESCE(ru.account, ra.account, ''),
	COALESCE(a.avatar, ''), COALESCE(a.email, ''), COALESCE(a.account, ''),
	` + ticketPreviewColumn + `,
	` + ticketAttachmentCountColumns

// ticketPreviewColumn 提单人首条内容的开头。列表行靠它不点开就能读到正文，
// 走 ticket_messages(ticket_id) 索引取第一行，代价与附件计数那两个子查询同级。
const ticketPreviewColumn = `COALESCE((SELECT LEFT(pm.content, 160) FROM ticket_messages pm
		WHERE pm.ticket_id = t.id AND pm.internal = FALSE AND pm.deleted_at IS NULL AND pm.author_type = 'requester'
		ORDER BY pm.id ASC LIMIT 1), '')`

// ticketAttachmentCountColumns 对外可见附件的分类计数（挂在内部备注与已撤回消息上的不算）。
// 列表页要显示「几张图、几个附件」，逐单再查一次附件表太贵，这里用相关子查询一次带出。
const ticketAttachmentCountColumns = `(SELECT COUNT(*) FILTER (WHERE ta.kind = 'image') FROM ticket_attachments ta
		LEFT JOIN ticket_messages tm ON tm.id = ta.message_id
		WHERE ta.ticket_id = t.id AND COALESCE(tm.internal, FALSE) = FALSE AND tm.deleted_at IS NULL),
	(SELECT COUNT(*) FILTER (WHERE ta.kind = 'file') FROM ticket_attachments ta
		LEFT JOIN ticket_messages tm ON tm.id = ta.message_id
		WHERE ta.ticket_id = t.id AND COALESCE(tm.internal, FALSE) = FALSE AND tm.deleted_at IS NULL)`

// ErrTicketAttachmentUnavailable 待绑定的附件里有不存在、已绑定或不属于当前上传者的。
// 整个建单 / 回复事务随之回滚，不会出现「挂上了一半附件」的工单。
var ErrTicketAttachmentUnavailable = errors.New("ticket attachment unavailable")

const ticketJoins = `FROM tickets t
	LEFT JOIN ticket_categories c ON c.id = t.category_id
	LEFT JOIN ticket_groups g ON g.id = t.group_id
	LEFT JOIN admin_accounts a ON a.id = t.assignee_admin_id
	LEFT JOIN apps ap ON ap.id = t.appid
	LEFT JOIN users ru ON ru.id = t.requester_user_id
	LEFT JOIN user_profiles rp ON rp.user_id = t.requester_user_id
	LEFT JOIN admin_accounts ra ON ra.id = t.requester_admin_id`

// scanTicket 读一行 ticketColumns；extra 接在固定列之后（例如搜索命中的消息）。
func scanTicket(row interface{ Scan(dest ...any) error }, extra ...any) (*ticketdomain.Ticket, error) {
	item := &ticketdomain.Ticket{}
	var (
		metadataRaw []byte
		tags        []string
	)
	dest := []any{
		&item.ID, &item.TicketNo, &item.AppID,
		&item.RequesterType, &item.RequesterUserID, &item.RequesterAdminID, &item.RequesterName, &item.RequesterContact,
		&item.CategoryID, &item.Title, &item.Status, &item.Priority, &item.Source,
		&item.AssigneeAdminID, &item.GroupID,
		&item.SLAPolicyID, &item.FirstResponseDueAt, &item.ResolveDueAt, &item.FirstRespondedAt,
		&item.ResolvedAt, &item.ClosedAt, &item.SLAState,
		&item.MessageCount, &item.LastMessageAt, &item.LastMessageRole, &item.ReopenedCount,
		&item.Rating, &item.RatingComment, &item.RatedAt,
		&tags, &metadataRaw, &item.Locked,
		&item.CreatedByAdminID, &item.CreatedAt, &item.UpdatedAt,
		&item.CategoryName, &item.GroupName, &item.AssigneeName, &item.AppName,
		&item.Kind, &item.CategoryKey,
		&item.RequesterAvatarRef.Raw, &item.RequesterAvatarRef.Email, &item.RequesterAvatarRef.Account,
		&item.AssigneeAvatarRef.Raw, &item.AssigneeAvatarRef.Email, &item.AssigneeAvatarRef.Account,
		&item.Preview,
		&item.ImageCount, &item.AttachmentCount,
	}
	err := row.Scan(append(dest, extra...)...)
	if err != nil {
		return nil, err
	}
	item.Tags = tags
	if item.Tags == nil {
		item.Tags = []string{}
	}
	if len(metadataRaw) > 0 {
		_ = json.Unmarshal(metadataRaw, &item.Metadata)
	}
	return item, nil
}

// ticketScopeClause 生成范围条件；返回 "" 表示不限。
func ticketScopeClause(scope ticketdomain.Scope, args *[]any) string {
	if scope.All {
		return ""
	}
	personalClause := ticketPersonalClause(scope, args)
	if scope.PersonalOnly || len(scope.AppIDs) == 0 {
		return personalClause
	}
	*args = append(*args, scope.AppIDs)
	return fmt.Sprintf("(t.appid = ANY($%d) OR %s)", len(*args), personalClause)
}

// ticketPersonalClause 「与我有关」：受理人 / 管理员提单人 / 代提人 / 关注人 / 我所在的处理组。
func ticketPersonalClause(scope ticketdomain.Scope, args *[]any) string {
	personal := make([]string, 0, 5)
	*args = append(*args, scope.AdminID)
	adminPos := len(*args)
	personal = append(personal,
		fmt.Sprintf("t.assignee_admin_id = $%d", adminPos),
		fmt.Sprintf("t.requester_admin_id = $%d", adminPos),
		fmt.Sprintf("t.created_by_admin_id = $%d", adminPos),
		fmt.Sprintf("EXISTS (SELECT 1 FROM ticket_watchers w WHERE w.ticket_id = t.id AND w.admin_id = $%d)", adminPos),
	)
	if len(scope.GroupIDs) > 0 {
		*args = append(*args, scope.GroupIDs)
		personal = append(personal, fmt.Sprintf("t.group_id = ANY($%d)", len(*args)))
	}
	return "(" + strings.Join(personal, " OR ") + ")"
}

// ticketNotProposal 不是新功能提议的工单。意见反馈的反馈台、统计与按应用计数用它把提议分出去，
// 提议在提议页（feedback_proposal_repository.go）单独处理；排队也不收提议（ticketQueueWaiting）。
const ticketNotProposal = `NOT EXISTS (SELECT 1 FROM feedback_proposals np WHERE np.ticket_id = t.id)`

// ticketFilterClauses 把查询条件翻译成 WHERE 片段。
func ticketFilterClauses(query ticketdomain.ListQuery, scope ticketdomain.Scope, args *[]any) []string {
	clauses := make([]string, 0, 12)
	if c := ticketScopeClause(scope, args); c != "" {
		clauses = append(clauses, c)
	}
	if query.AppID != nil {
		*args = append(*args, *query.AppID)
		clauses = append(clauses, fmt.Sprintf("t.appid = $%d", len(*args)))
	}
	if kind := strings.TrimSpace(query.Kind); kind != "" {
		*args = append(*args, kind)
		clauses = append(clauses, fmt.Sprintf("t.kind = $%d", len(*args)))
	}
	if len(query.Statuses) > 0 {
		*args = append(*args, query.Statuses)
		clauses = append(clauses, fmt.Sprintf("t.status = ANY($%d)", len(*args)))
	} else if !query.IncludeClosed {
		*args = append(*args, []string{ticketdomain.StatusClosed, ticketdomain.StatusCancelled, ticketdomain.StatusRejected})
		clauses = append(clauses, fmt.Sprintf("t.status <> ALL($%d)", len(*args)))
	}
	if len(query.Priorities) > 0 {
		*args = append(*args, query.Priorities)
		clauses = append(clauses, fmt.Sprintf("t.priority = ANY($%d)", len(*args)))
	}
	if query.CategoryID != nil {
		*args = append(*args, *query.CategoryID)
		clauses = append(clauses, fmt.Sprintf("t.category_id = $%d", len(*args)))
	}
	if query.GroupID != nil {
		*args = append(*args, *query.GroupID)
		clauses = append(clauses, fmt.Sprintf("t.group_id = $%d", len(*args)))
	}
	if query.Unassigned {
		clauses = append(clauses, "t.assignee_admin_id IS NULL")
	} else if query.AssigneeID != nil {
		*args = append(*args, *query.AssigneeID)
		clauses = append(clauses, fmt.Sprintf("t.assignee_admin_id = $%d", len(*args)))
	}
	if query.RequesterID != nil {
		*args = append(*args, *query.RequesterID)
		clauses = append(clauses, fmt.Sprintf("(t.requester_user_id = $%d OR t.requester_admin_id = $%d)", len(*args), len(*args)))
	}
	// 搜索框里的一整句（关键词 + 限定条件），语法见 domain/ticket/search.go 与 docs/ticket-search.md
	clauses = append(clauses, ticketSearchClauses(query.Search, scope, args)...)
	if len(query.Tags) > 0 {
		*args = append(*args, query.Tags)
		clauses = append(clauses, fmt.Sprintf("t.tags && $%d", len(*args)))
	}
	if state := strings.TrimSpace(query.SLAState); state != "" {
		*args = append(*args, state)
		clauses = append(clauses, fmt.Sprintf("t.sla_state = $%d", len(*args)))
	}
	if query.OverdueOnly {
		clauses = append(clauses, ticketOverdueCondition)
	}
	if query.CreatedFrom != nil {
		*args = append(*args, *query.CreatedFrom)
		clauses = append(clauses, fmt.Sprintf("t.created_at >= $%d", len(*args)))
	}
	if query.CreatedTo != nil {
		*args = append(*args, *query.CreatedTo)
		clauses = append(clauses, fmt.Sprintf("t.created_at <= $%d", len(*args)))
	}
	if query.Owned {
		*args = append(*args, scope.AdminID)
		clauses = append(clauses, fmt.Sprintf("ap.created_by = $%d", len(*args)))
	}
	if query.ExcludeProposals {
		clauses = append(clauses, ticketNotProposal)
	}
	if query.Rated != nil {
		if *query.Rated {
			clauses = append(clauses, "t.rating IS NOT NULL")
		} else {
			clauses = append(clauses, "t.rating IS NULL")
		}
	}
	return clauses
}

// ticketOrderBy 排序。score 是相关度表达式（ticketSearchScore），只有 sortBy=relevance 时用到。
func ticketOrderBy(query ticketdomain.ListQuery, adminID int64, score string) string {
	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(query.SortDir), "asc") {
		dir = "ASC"
	}
	prefix := "ORDER BY "
	// 按编号搜索时编号正好相同的那张排最前，其余模糊匹配到的照常排。id 是解析出的整数，直接拼进 SQL
	if ids := ticketSearchExactIDs(query.Search); len(ids) > 0 {
		prefix += fmt.Sprintf("(t.id IN (%s)) DESC, ", joinInt64(ids))
	}
	// 我创建的应用排前面。adminID 来自会话（整数），直接拼进 SQL 不需要占位符
	if query.OwnedFirst && adminID > 0 {
		prefix += fmt.Sprintf("(ap.created_by IS NOT DISTINCT FROM %d) DESC, ", adminID)
	}
	switch strings.TrimSpace(query.SortBy) {
	case "relevance":
		// 相关度：关键词命中在标题、提单人、单号上的分高；没有关键词时退回最近更新
		if score != "" {
			return prefix + "(" + score + ") DESC, t.updated_at DESC, t.id DESC"
		}
		return prefix + "t.updated_at DESC, t.id DESC"
	case "created":
		return prefix + "t.created_at " + dir + ", t.id " + dir
	case "priority":
		// 紧急在前；同级按更新时间
		return prefix + `CASE t.priority WHEN 'urgent' THEN 4 WHEN 'high' THEN 3 WHEN 'normal' THEN 2 ELSE 1 END ` + dir + `, t.updated_at DESC`
	case "due":
		return prefix + "COALESCE(t.first_response_due_at, t.resolve_due_at) " + dir + " NULLS LAST, t.id DESC"
	case "queue":
		// 排队顺序：在排的单按处理顺序在前，其余按更新时间（方向固定，忽略 SortDir）
		return prefix + "(" + ticketQueueWaiting + ") DESC, " + ticketQueueOrder + ", t.updated_at DESC"
	default:
		return prefix + "t.updated_at " + dir + ", t.id " + dir
	}
}

// ListTickets 分页查询工单（含总数）。
func (r *Repository) ListTickets(ctx context.Context, query ticketdomain.ListQuery, scope ticketdomain.Scope) ([]ticketdomain.Ticket, int64, error) {
	args := make([]any, 0, 16)
	clauses := ticketFilterClauses(query, scope, &args)
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	countSQL := "SELECT COUNT(*) " + ticketJoins + where
	if err := r.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []ticketdomain.Ticket{}, 0, nil
	}

	limit := query.Limit
	if limit <= 0 {
		limit = 20
	}
	page := query.Page
	if page < 1 {
		page = 1
	}
	// 相关度与命中片段只有列表这一句用到，参数放在计数之后追加（计数语句里不能有用不上的参数）
	score := ""
	if strings.TrimSpace(query.SortBy) == "relevance" {
		score = ticketSearchScore(query.Search, &args)
	}
	hitJoin, hitColumns := ticketSearchHitJoin(query.Search, scope, &args)
	args = append(args, limit, (page-1)*limit)
	listSQL := "SELECT " + ticketColumns + hitColumns + " " + ticketJoins + hitJoin + where + " " + ticketOrderBy(query, scope.AdminID, score) +
		fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args))

	rows, err := r.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	terms := query.Search.HighlightTerms()
	items := make([]ticketdomain.Ticket, 0, limit)
	for rows.Next() {
		var (
			item *ticketdomain.Ticket
			err  error
		)
		if hitJoin == "" {
			item, err = scanTicket(rows)
		} else {
			var (
				hitID       *int64
				hitContent  *string
				hitInternal *bool
			)
			item, err = scanTicket(rows, &hitID, &hitContent, &hitInternal)
			if err == nil && hitID != nil && hitContent != nil {
				item.SearchHit = &ticketdomain.SearchHit{
					MessageID: *hitID,
					Internal:  hitInternal != nil && *hitInternal,
					Snippet:   ticketdomain.SearchSnippet(*hitContent, terms, 140),
				}
			}
		}
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

// TicketSearchFacets 当前搜索按状态分的命中数：去掉视图的状态限制（状态、含已结、只看超时），搜索本身的条件照常生效。
func (r *Repository) TicketSearchFacets(ctx context.Context, query ticketdomain.ListQuery, scope ticketdomain.Scope) (*ticketdomain.SearchFacets, error) {
	query.Statuses = nil
	query.IncludeClosed = true
	query.OverdueOnly = false
	args := make([]any, 0, 16)
	clauses := ticketFilterClauses(query, scope, &args)
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	sql := `SELECT t.status, COUNT(*),
		COUNT(*) FILTER (WHERE t.status IN ('open','processing','pending') AND ` + ticketOverdueCondition + `) ` +
		ticketJoins + where + " GROUP BY t.status"
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	facets := &ticketdomain.SearchFacets{Statuses: map[string]int64{}}
	for rows.Next() {
		var (
			status         string
			count, overdue int64
		)
		if err := rows.Scan(&status, &count, &overdue); err != nil {
			return nil, err
		}
		facets.Statuses[status] = count
		facets.Overdue += overdue
		facets.Total += count
	}
	return facets, rows.Err()
}

// GetTicketByID 单条查询（不做范围校验，由服务层判定）。
func (r *Repository) GetTicketByID(ctx context.Context, id int64) (*ticketdomain.Ticket, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketColumns+" "+ticketJoins+" WHERE t.id = $1", id)
	item, err := scanTicket(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// GetTicketByNo 按工单号查询。
func (r *Repository) GetTicketByNo(ctx context.Context, ticketNo string) (*ticketdomain.Ticket, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketColumns+" "+ticketJoins+" WHERE t.ticket_no = $1", strings.TrimSpace(ticketNo))
	item, err := scanTicket(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// CreateTicket 建单：工单 + 首条消息 + created 事件 + 附件归属，同一事务完成。
func (r *Repository) CreateTicket(ctx context.Context, cmd ticketdomain.CreateCommand, ticketNo string,
	firstResponseDue *time.Time, resolveDue *time.Time, slaPolicyID *int64) (*ticketdomain.Ticket, error) {

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	if cmd.ProposalVotingEndsAt != nil {
		// 与管理员修改开关互斥，读到开启后直到提议和首票提交才释放行锁。
		var enabled bool
		if err := tx.QueryRow(ctx, "SELECT proposal_submission_enabled FROM apps WHERE id = $1 FOR SHARE", cmd.AppID).Scan(&enabled); err != nil {
			return nil, err
		}
		if !enabled {
			return nil, ErrProposalSubmissionPaused
		}
	}
	metadataJSON, _ := json.Marshal(orEmptyMap(cmd.Metadata))
	tags := cmd.Tags
	if tags == nil {
		tags = []string{}
	}

	kind := strings.TrimSpace(cmd.Kind)
	if kind == "" {
		kind = ticketdomain.KindTicket
	}

	var ticketID int64
	insertSQL := `INSERT INTO tickets (
		kind, ticket_no, appid, requester_type, requester_user_id, requester_admin_id, requester_name, requester_contact,
		category_id, title, status, priority, source, assignee_admin_id, group_id,
		sla_policy_id, first_response_due_at, resolve_due_at,
		message_count, last_message_at, last_message_role,
		tags, metadata, created_by_admin_id, created_at, updated_at)
	VALUES ($21,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,1,NOW(),'requester',$18,$19,$20,NOW(),NOW())
	RETURNING id`
	if err := tx.QueryRow(ctx, insertSQL,
		ticketNo, cmd.AppID, cmd.RequesterType, cmd.RequesterUserID, cmd.RequesterAdminID, cmd.RequesterName, cmd.RequesterContact,
		cmd.CategoryID, cmd.Title, ticketdomain.StatusOpen, cmd.Priority, cmd.Source, cmd.AssigneeAdminID, cmd.GroupID,
		slaPolicyID, firstResponseDue, resolveDue,
		tags, metadataJSON, cmd.CreatedByAdminID, kind,
	).Scan(&ticketID); err != nil {
		return nil, err
	}

	contentType := strings.TrimSpace(cmd.ContentType)
	if contentType == "" {
		contentType = "text"
	}
	var messageID int64
	msgSQL := `INSERT INTO ticket_messages (ticket_id, author_type, author_user_id, author_admin_id, author_name, internal, content, content_type)
		VALUES ($1, 'requester', $2, $3, $4, FALSE, $5, $6) RETURNING id`
	if err := tx.QueryRow(ctx, msgSQL, ticketID, cmd.RequesterUserID, cmd.RequesterAdminID, cmd.RequesterName, cmd.Content, contentType).Scan(&messageID); err != nil {
		return nil, err
	}

	if err := bindTicketAttachments(ctx, tx, ticketID, messageID, cmd.AttachmentIDs, cmd.AttachmentOwner); err != nil {
		return nil, err
	}

	actorType, actorID := requesterActor(cmd)
	if _, err := tx.Exec(ctx,
		`INSERT INTO ticket_events (ticket_id, event, actor_type, actor_id, actor_name, to_value, summary)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ticketID, ticketdomain.EventCreated, actorType, actorID, cmd.RequesterName, ticketdomain.StatusOpen,
		"提交工单："+cmd.Title); err != nil {
		return nil, err
	}

	if cmd.ProposalVotingEndsAt != nil {
		if err := insertFeedbackProposal(ctx, tx, ticketID, cmd.AppID, cmd.RequesterUserID, *cmd.ProposalVotingEndsAt); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	committed = true
	return r.GetTicketByID(ctx, ticketID)
}

// bindTicketAttachments 把附件挂到某条消息上。
//
// 只认「尚未挂到任何消息上」的附件（ticket_id 为空，或管理端上传时已指定为本工单），
// owner 非空时还要求上传者就是当前操作者。早先这里只看 ticket_id IS NULL 且不检查影响行数：
// 别人刚传、还没提交的附件，猜中 ID 就能挂到自己的单里；不满足条件的 ID 则被静默忽略。
// 现在只要有一个对不上就返回 ErrTicketAttachmentUnavailable，整个事务回滚。
func bindTicketAttachments(ctx context.Context, tx pgx.Tx, ticketID, messageID int64, ids []int64, owner *ticketdomain.AttachmentOwner) error {
	ids = distinctPositiveIDs(ids)
	if len(ids) == 0 {
		return nil
	}
	ownerType := ""
	var ownerID int64
	if owner != nil {
		ownerType = owner.Type
		ownerID = owner.ID
	}
	tag, err := tx.Exec(ctx, `
		UPDATE ticket_attachments SET ticket_id = $1, message_id = $2
		WHERE id = ANY($3) AND message_id IS NULL AND comment_id IS NULL AND (ticket_id IS NULL OR ticket_id = $1)
		  AND ($4::text = '' OR (uploaded_by_type = $4::text AND uploaded_by_id = $5::bigint))`,
		ticketID, messageID, ids, ownerType, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return ErrTicketAttachmentUnavailable
	}
	return nil
}

func distinctPositiveIDs(ids []int64) []int64 {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func requesterActor(cmd ticketdomain.CreateCommand) (string, *int64) {
	if cmd.RequesterType == ticketdomain.RequesterAdmin {
		return "admin", cmd.RequesterAdminID
	}
	return "user", cmd.RequesterUserID
}

func orEmptyMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	return in
}

// UpdateTicketFields 局部更新工单字段。传入 nil 的字段保持不变。
func (r *Repository) UpdateTicketFields(ctx context.Context, id int64, cmd ticketdomain.UpdateCommand) error {
	sets := make([]string, 0, 5)
	args := make([]any, 0, 6)
	if cmd.Title != nil {
		args = append(args, strings.TrimSpace(*cmd.Title))
		sets = append(sets, fmt.Sprintf("title = $%d", len(args)))
	}
	if cmd.CategoryID != nil {
		if *cmd.CategoryID <= 0 {
			sets = append(sets, "category_id = NULL")
		} else {
			args = append(args, *cmd.CategoryID)
			sets = append(sets, fmt.Sprintf("category_id = $%d", len(args)))
		}
	}
	if cmd.Priority != nil {
		args = append(args, *cmd.Priority)
		sets = append(sets, fmt.Sprintf("priority = $%d", len(args)))
	}
	if cmd.Tags != nil {
		tags := *cmd.Tags
		if tags == nil {
			tags = []string{}
		}
		args = append(args, tags)
		sets = append(sets, fmt.Sprintf("tags = $%d", len(args)))
	}
	if cmd.Locked != nil {
		args = append(args, *cmd.Locked)
		sets = append(sets, fmt.Sprintf("locked = $%d", len(args)))
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = NOW()")
	args = append(args, id)
	sql := "UPDATE tickets SET " + strings.Join(sets, ", ") + fmt.Sprintf(" WHERE id = $%d", len(args))
	_, err := r.pool.Exec(ctx, sql, args...)
	return err
}

// AssignTicket 更新受理人 / 处理组。首次指派时若仍为 open 则推进到 processing。
//
// 参数必须显式加类型标注：`$2` 同时出现在赋值位（可推出 bigint）与 `$2 IS NOT NULL`
// （不提供任何类型信息）两处，Postgres 会直接报 42P08「无法确定参数类型」。
func (r *Repository) AssignTicket(ctx context.Context, id int64, assigneeID *int64, groupID *int64) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE tickets
		SET assignee_admin_id = $2::bigint,
		    group_id = $3::bigint,
		    status = CASE WHEN status = 'open' AND $2::bigint IS NOT NULL
		        AND NOT EXISTS (SELECT 1 FROM feedback_proposals fp WHERE fp.ticket_id = tickets.id)
		        THEN 'processing' ELSE status END,
		    updated_at = NOW()
		WHERE id = $1::bigint`, id, assigneeID, groupID)
	return err
}

// UpdateTicketStatus 状态流转，同时维护 resolved_at / closed_at / reopened_count。
//
// `$2::text` 的标注不可省：同一参数既赋值给 varchar 列（推导为 varchar），
// 又与裸字面量比较（推导为 text），两次推导冲突会让整条语句报 42P08。
func (r *Repository) UpdateTicketStatus(ctx context.Context, id int64, status string, reopen bool) error {
	return updateTicketStatus(ctx, r.pool, id, status, reopen)
}

func updateTicketStatus(ctx context.Context, db queryExecutor, id int64, status string, reopen bool) error {
	_, err := db.Exec(ctx, `
		UPDATE tickets
		SET status = $2::text,
		    resolved_at = CASE WHEN $2::text = 'resolved' THEN NOW() WHEN $3::boolean THEN NULL ELSE resolved_at END,
		    closed_at   = CASE WHEN $2::text IN ('closed','cancelled','rejected') THEN NOW() WHEN $3::boolean THEN NULL ELSE closed_at END,
		    reopened_count = reopened_count + CASE WHEN $3::boolean THEN 1 ELSE 0 END,
		    sla_state = CASE
		        WHEN $2::text IN ('resolved','rejected','closed') AND sla_state <> 'breached' THEN 'met'
		        WHEN $3::boolean THEN 'ontime'
		        ELSE sla_state END,
		    locked = CASE WHEN $2::text = 'closed' THEN TRUE WHEN $3::boolean THEN FALSE ELSE locked END,
		    updated_at = NOW()
		WHERE id = $1::bigint`, id, status, reopen)
	return err
}

// ListPendingExpired 等待提单人回复已到期的意见反馈：等待中、最后一条对外消息是处理人发的、
// 从 pending_since 起等过了 before。公开提议不在内（它们按投票流程结束）。老的在前，最多 limit 条。
func (r *Repository) ListPendingExpired(ctx context.Context, before time.Time, limit int) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT t.id FROM tickets t
		WHERE t.status = 'pending' AND t.kind = 'feedback'
		  AND t.pending_since IS NOT NULL AND t.pending_since < $1
		  AND t.last_message_role = 'agent'
		  AND NOT EXISTS (SELECT 1 FROM feedback_proposals p WHERE p.ticket_id = t.id)
		ORDER BY t.pending_since ASC
		LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ClosePendingExpired 把一条到期的等待中反馈关闭。条件在同一条 UPDATE 里再判一次：
// 提单人恰好在这之前回复（状态已回到处理中）或处理人刚又回复（pending_since 刷新）时不关。返回是否关闭。
func (r *Repository) ClosePendingExpired(ctx context.Context, id int64, before time.Time) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE tickets
		SET status = 'closed',
		    closed_at = NOW(),
		    sla_state = CASE WHEN sla_state <> 'breached' THEN 'met' ELSE sla_state END,
		    locked = TRUE,
		    updated_at = NOW()
		WHERE id = $1 AND status = 'pending' AND pending_since < $2 AND last_message_role = 'agent'`, id, before)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// UpdateTicketSLAWindow 重开或改优先级后重算 SLA 时限。
func (r *Repository) UpdateTicketSLAWindow(ctx context.Context, id int64, policyID *int64, firstResponseDue, resolveDue *time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE tickets SET sla_policy_id = $2, first_response_due_at = $3, resolve_due_at = $4, updated_at = NOW() WHERE id = $1`,
		id, policyID, firstResponseDue, resolveDue)
	return err
}

// SetTicketSLAState 由 SLA 巡检器写入。
func (r *Repository) SetTicketSLAState(ctx context.Context, id int64, state string) error {
	_, err := r.pool.Exec(ctx, `UPDATE tickets SET sla_state = $2, updated_at = updated_at WHERE id = $1 AND sla_state <> $2`, id, state)
	return err
}

// SubmitTicketRating 提交满意度评价。仅在尚未评价时生效，返回是否写入。
func (r *Repository) SubmitTicketRating(ctx context.Context, id int64, rating int16, comment string) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE tickets SET rating = $2, rating_comment = $3, rated_at = NOW(), updated_at = NOW() WHERE id = $1 AND rating IS NULL`,
		id, rating, strings.TrimSpace(comment))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// DeleteTicket 物理删除（级联删除消息/事件/附件）。
func (r *Repository) DeleteTicket(ctx context.Context, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM tickets WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ─────────────── 消息 ───────────────

const ticketMessageColumns = `id, ticket_id, author_type, author_user_id, author_admin_id, author_name,
	internal, content, content_type, COALESCE(metadata, '{}'::jsonb), edited_at, created_at,
	deleted_at, deleted_by_admin_id, deleted_by_name, delete_reason`

func scanTicketMessage(row interface{ Scan(dest ...any) error }) (*ticketdomain.Message, error) {
	item := &ticketdomain.Message{}
	var metadataRaw []byte
	if err := row.Scan(
		&item.ID, &item.TicketID, &item.AuthorType, &item.AuthorUserID, &item.AuthorAdminID, &item.AuthorName,
		&item.Internal, &item.Content, &item.ContentType, &metadataRaw, &item.EditedAt, &item.CreatedAt,
		&item.DeletedAt, &item.DeletedByAdminID, &item.DeletedByName, &item.DeleteReason,
	); err != nil {
		return nil, err
	}
	item.Retracted = item.DeletedAt != nil
	if len(metadataRaw) > 0 {
		_ = json.Unmarshal(metadataRaw, &item.Metadata)
	}
	return item, nil
}

// ListTicketMessages 会话消息。includeInternal=false 时过滤内部备注，includeRetracted=false 时过滤已撤回的消息。
// 提单人侧（反馈详情）两个都传 false；管理端详情列出已撤回的消息，由 service 决定是否露出原文。
func (r *Repository) ListTicketMessages(ctx context.Context, ticketID int64, includeInternal bool, includeRetracted bool) ([]ticketdomain.Message, error) {
	sql := "SELECT " + ticketMessageColumns + " FROM ticket_messages WHERE ticket_id = $1"
	if !includeInternal {
		sql += " AND internal = FALSE"
	}
	if !includeRetracted {
		sql += " AND deleted_at IS NULL"
	}
	sql += " ORDER BY id ASC"
	rows, err := r.pool.Query(ctx, sql, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Message, 0, 16)
	for rows.Next() {
		item, err := scanTicketMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// AddTicketMessageInput 追加消息的入参。
type AddTicketMessageInput struct {
	TicketID      int64
	AuthorType    string
	AuthorUserID  *int64
	AuthorAdminID *int64
	AuthorName    string
	Internal      bool
	Content       string
	ContentType   string
	Metadata      map[string]any
	AttachmentIDs []int64
	// AttachmentOwner 非空时只允许绑定该上传者传的附件（用户端回复）
	AttachmentOwner *ticketdomain.AttachmentOwner
	// NextStatus 非空时同事务切换状态
	NextStatus string
	// RequesterClient 非空时同事务把工单的 metadata.client 换成它；工单上原来有 client 且还没有 firstClient 时，
	// 原来那份先存进 firstClient（提交反馈时的版本）。
	RequesterClient map[string]any
}

// AddTicketMessage 追加消息，同事务维护工单冗余字段：
// message_count / last_message_* / first_responded_at（首次对外 agent 回复）。
func (r *Repository) AddTicketMessage(ctx context.Context, input AddTicketMessageInput) (*ticketdomain.Message, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	message, err := addTicketMessage(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return message, nil
}

func addTicketMessage(ctx context.Context, tx pgx.Tx, input AddTicketMessageInput) (*ticketdomain.Message, error) {
	contentType := strings.TrimSpace(input.ContentType)
	if contentType == "" {
		contentType = "text"
	}
	metadataJSON, _ := json.Marshal(orEmptyMap(input.Metadata))

	var messageID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO ticket_messages (ticket_id, author_type, author_user_id, author_admin_id, author_name, internal, content, content_type, metadata)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		input.TicketID, input.AuthorType, input.AuthorUserID, input.AuthorAdminID, input.AuthorName,
		input.Internal, input.Content, contentType, metadataJSON,
	).Scan(&messageID); err != nil {
		return nil, err
	}

	if err := bindTicketAttachments(ctx, tx, input.TicketID, messageID, input.AttachmentIDs, input.AttachmentOwner); err != nil {
		return nil, err
	}

	if input.RequesterClient != nil {
		clientJSON, _ := json.Marshal(input.RequesterClient)
		if _, err := tx.Exec(ctx, `
			UPDATE tickets
			SET metadata = CASE
			        WHEN metadata ? 'client' AND NOT metadata ? 'firstClient'
			            THEN metadata || jsonb_build_object('firstClient', metadata->'client', 'client', $2::jsonb)
			        ELSE COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('client', $2::jsonb)
			    END
			WHERE id = $1::bigint`,
			input.TicketID, clientJSON); err != nil {
			return nil, err
		}
	}

	// 内部备注不改变对外会话状态，也不计首响
	if !input.Internal {
		markFirstResponse := input.AuthorType == ticketdomain.AuthorAgent
		// 同 UpdateTicketStatus：$4 既与裸字面量比较又赋值给 varchar 列，
		// 不显式标注会触发 42P08（参数类型推导冲突）。
		if _, err := tx.Exec(ctx, `
			UPDATE tickets
			SET message_count = message_count + 1,
			    last_message_at = NOW(),
			    last_message_role = $2::text,
			    first_responded_at = CASE WHEN $3::boolean AND first_responded_at IS NULL THEN NOW() ELSE first_responded_at END,
			    status = CASE
			        WHEN EXISTS (SELECT 1 FROM feedback_proposals fp WHERE fp.ticket_id = tickets.id) THEN status
			        WHEN $4::text <> '' THEN $4::text
			        WHEN status = 'open' AND $3::boolean THEN 'processing'
			        WHEN status IN ('resolved','pending') AND NOT $3::boolean THEN 'processing'
			        ELSE status END,
			    updated_at = NOW()
			WHERE id = $1::bigint`,
			input.TicketID, input.AuthorType, markFirstResponse, strings.TrimSpace(input.NextStatus)); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE tickets SET updated_at = NOW() WHERE id = $1`, input.TicketID); err != nil {
			return nil, err
		}
	}

	row := tx.QueryRow(ctx, "SELECT "+ticketMessageColumns+" FROM ticket_messages WHERE id = $1", messageID)
	return scanTicketMessage(row)
}

// GetTicketMessage 单条消息（含已撤回的）。不存在或不属于该工单返回 nil。
func (r *Repository) GetTicketMessage(ctx context.Context, ticketID int64, messageID int64) (*ticketdomain.Message, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketMessageColumns+" FROM ticket_messages WHERE id = $1 AND ticket_id = $2", messageID, ticketID)
	item, err := scanTicketMessage(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// ErrTicketMessageAlreadyRetracted 消息已经撤回过（并发撤回时后到的那次）。
var ErrTicketMessageAlreadyRetracted = errors.New("ticket message already retracted")

// RetractTicketMessageInput 撤回入参。
type RetractTicketMessageInput struct {
	TicketID  int64
	MessageID int64
	AdminID   *int64
	AdminName string
	Reason    string
}

// RetractTicketMessage 软删除一条消息，同事务按剩下的对外消息重算工单冗余字段：
// message_count / last_message_at / last_message_role。
//
// first_responded_at 不回退：首次响应确实发生过，SLA 计的是「客服什么时候回了话」，
// 撤回不改变这个事实（与 AddTicketMessage 只在首次对外 agent 回复时写入一致）。
func (r *Repository) RetractTicketMessage(ctx context.Context, input RetractTicketMessageInput) (*ticketdomain.Message, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	var internal bool
	err = tx.QueryRow(ctx, `
		UPDATE ticket_messages
		SET deleted_at = NOW(), deleted_by_admin_id = $3, deleted_by_name = $4, delete_reason = $5
		WHERE id = $1 AND ticket_id = $2 AND deleted_at IS NULL
		RETURNING internal`,
		input.MessageID, input.TicketID, input.AdminID, input.AdminName, input.Reason).Scan(&internal)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrTicketMessageAlreadyRetracted
		}
		return nil, err
	}

	if !internal {
		// 汇总字段只数对外消息（内部备注从来不计入，见 AddTicketMessage）。
		// 不论撤回的是不是最后一条都整体重算：一条语句，结果与「逐条追加」时维护的口径一致。
		if _, err := tx.Exec(ctx, `
			UPDATE tickets t
			SET message_count = s.cnt,
			    last_message_at = s.last_at,
			    last_message_role = COALESCE(s.last_role, ''),
			    updated_at = NOW()
			FROM (
			    SELECT
			        (SELECT COUNT(*)::int FROM ticket_messages m
			          WHERE m.ticket_id = $1 AND m.internal = FALSE AND m.deleted_at IS NULL) AS cnt,
			        (SELECT m.created_at FROM ticket_messages m
			          WHERE m.ticket_id = $1 AND m.internal = FALSE AND m.deleted_at IS NULL
			          ORDER BY m.id DESC LIMIT 1) AS last_at,
			        (SELECT m.author_type FROM ticket_messages m
			          WHERE m.ticket_id = $1 AND m.internal = FALSE AND m.deleted_at IS NULL
			          ORDER BY m.id DESC LIMIT 1) AS last_role
			) s
			WHERE t.id = $1`, input.TicketID); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE tickets SET updated_at = NOW() WHERE id = $1`, input.TicketID); err != nil {
			return nil, err
		}
	}

	row := tx.QueryRow(ctx, "SELECT "+ticketMessageColumns+" FROM ticket_messages WHERE id = $1", input.MessageID)
	item, err := scanTicketMessage(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	committed = true
	return item, nil
}

// TicketReplyNotificationQuery 找「某条回复生成的通知」的条件。
//
// 新通知的元数据带 messageId，按它精确命中；早于这个字段的通知按
// 事件 + 工单 + 发出时间窗 + 正文片段兜底匹配（回复落库后才异步投递，窗口取发言后 30 分钟）。
type TicketReplyNotificationQuery struct {
	AppID      int64
	UserID     int64 // 用户站内信用；管理员收件箱查询时忽略
	Resource   string
	ResourceID string
	EventKey   string
	MessageID  int64
	SentAfter  time.Time
	Probe      string // 回复正文开头的一段；为空则只按 messageId 命中
}

// FindTicketReplyNotifications 应用用户站内信里由某条回复生成的那几条。
func (r *Repository) FindTicketReplyNotifications(ctx context.Context, q TicketReplyNotificationQuery) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id FROM notifications
		WHERE appid = $1 AND user_id = $2
		  AND metadata->>'resource' = $3 AND metadata->>'resourceId' = $4
		  AND (
		      metadata->>'messageId' = $5::text
		   OR (NOT (metadata ? 'messageId') AND metadata->>'event' = $6::text
		       AND created_at >= $7::timestamptz - INTERVAL '1 minute'
		       AND created_at <= $7::timestamptz + INTERVAL '30 minutes'
		       AND $8::text <> '' AND strpos(content, $8::text) > 0)
		  )
		ORDER BY id ASC`,
		q.AppID, q.UserID, q.Resource, q.ResourceID, fmt.Sprint(q.MessageID), q.EventKey, q.SentAfter, q.Probe)
	if err != nil {
		return nil, err
	}
	return collectTicketIDRows(rows)
}

// FindTicketReplyAdminInbox 管理员收件箱里由某条回复生成的那几条（同事、关注人、管理员提单人收到的）。
func (r *Repository) FindTicketReplyAdminInbox(ctx context.Context, q TicketReplyNotificationQuery) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id FROM admin_notifications
		WHERE resource = $1 AND resource_id = $2
		  AND (
		      metadata->>'messageId' = $3::text
		   OR (NOT (metadata ? 'messageId') AND metadata->>'event' = $4::text
		       AND created_at >= $5::timestamptz - INTERVAL '1 minute'
		       AND created_at <= $5::timestamptz + INTERVAL '30 minutes'
		       AND $6::text <> '' AND strpos(content, $6::text) > 0)
		  )
		ORDER BY id ASC`,
		q.Resource, q.ResourceID, fmt.Sprint(q.MessageID), q.EventKey, q.SentAfter, q.Probe)
	if err != nil {
		return nil, err
	}
	return collectTicketIDRows(rows)
}

// DeleteAdminNotificationsByIDs 按 ID 删除管理员收件箱条目（跨管理员），返回受影响的管理员。
func (r *Repository) DeleteAdminNotificationsByIDs(ctx context.Context, ids []int64) (int64, []int64, error) {
	ids = distinctPositiveIDs(ids)
	if len(ids) == 0 {
		return 0, nil, nil
	}
	rows, err := r.pool.Query(ctx, `DELETE FROM admin_notifications WHERE id = ANY($1) RETURNING admin_id`, ids)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var deleted int64
	seen := map[int64]struct{}{}
	admins := make([]int64, 0, 4)
	for rows.Next() {
		var adminID int64
		if err := rows.Scan(&adminID); err != nil {
			return 0, nil, err
		}
		deleted++
		if _, ok := seen[adminID]; !ok {
			seen[adminID] = struct{}{}
			admins = append(admins, adminID)
		}
	}
	return deleted, admins, rows.Err()
}

func collectTicketIDRows(rows pgx.Rows) ([]int64, error) {
	defer rows.Close()
	out := make([]int64, 0, 4)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ─────────────── 附件 ───────────────

const ticketAttachmentColumns = `id, ticket_id, message_id, file_name, content_type, size_bytes, storage_ref,
	uploaded_by_type, uploaded_by_id, created_at, kind, comment_id`

func scanTicketAttachment(row interface{ Scan(dest ...any) error }) (*ticketdomain.Attachment, error) {
	item := &ticketdomain.Attachment{}
	if err := row.Scan(&item.ID, &item.TicketID, &item.MessageID, &item.FileName, &item.ContentType,
		&item.SizeBytes, &item.StorageRef, &item.UploadedByType, &item.UploadedByID, &item.CreatedAt, &item.Kind, &item.CommentID); err != nil {
		return nil, err
	}
	return item, nil
}

// CreateTicketAttachment 落库一条附件。ticketID 传 0 表示"待关联"（提单表单先传附件再建单）。
func (r *Repository) CreateTicketAttachment(ctx context.Context, item ticketdomain.Attachment) (*ticketdomain.Attachment, error) {
	kind := item.Kind
	if kind != ticketdomain.AttachmentImage {
		kind = ticketdomain.AttachmentFile
	}
	row := r.pool.QueryRow(ctx,
		`INSERT INTO ticket_attachments (ticket_id, message_id, file_name, content_type, size_bytes, storage_ref, uploaded_by_type, uploaded_by_id, kind)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+ticketAttachmentColumns,
		item.TicketID, item.MessageID, item.FileName, item.ContentType, item.SizeBytes, item.StorageRef,
		item.UploadedByType, item.UploadedByID, kind)
	return scanTicketAttachment(row)
}

// ListTicketAttachmentsByIDs 按 ID 批量取附件（绑定前校验归属与类型用）。
func (r *Repository) ListTicketAttachmentsByIDs(ctx context.Context, ids []int64) ([]ticketdomain.Attachment, error) {
	ids = distinctPositiveIDs(ids)
	if len(ids) == 0 {
		return []ticketdomain.Attachment{}, nil
	}
	rows, err := r.pool.Query(ctx, "SELECT "+ticketAttachmentColumns+" FROM ticket_attachments WHERE id = ANY($1) ORDER BY id ASC", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Attachment, 0, len(ids))
	for rows.Next() {
		item, err := scanTicketAttachment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// CountUserTicketsSince 某用户在某应用下自 since 起提交的指定类型工单数（反馈频率限制用）。
func (r *Repository) CountUserTicketsSince(ctx context.Context, appID int64, userID int64, kind string, since time.Time) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM tickets
		WHERE appid = $1 AND kind = $2 AND requester_user_id = $3 AND created_at >= $4`,
		appID, kind, userID, since).Scan(&count)
	return count, err
}

// ListTicketAttachments 工单全部附件。
func (r *Repository) ListTicketAttachments(ctx context.Context, ticketID int64) ([]ticketdomain.Attachment, error) {
	rows, err := r.pool.Query(ctx, "SELECT "+ticketAttachmentColumns+" FROM ticket_attachments WHERE ticket_id = $1 ORDER BY id ASC", ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Attachment, 0, 8)
	for rows.Next() {
		item, err := scanTicketAttachment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GetTicketAttachment 单条附件（下载鉴权用）。
func (r *Repository) GetTicketAttachment(ctx context.Context, id int64) (*ticketdomain.Attachment, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketAttachmentColumns+" FROM ticket_attachments WHERE id = $1", id)
	item, err := scanTicketAttachment(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// ─────────────── 时间线 ───────────────

// AddTicketEvent 追加时间线条目。
func (r *Repository) AddTicketEvent(ctx context.Context, item ticketdomain.Event) error {
	return addTicketEvent(ctx, r.pool, item)
}

func addTicketEvent(ctx context.Context, db queryExecutor, item ticketdomain.Event) error {
	metadataJSON, _ := json.Marshal(orEmptyMap(item.Metadata))
	_, err := db.Exec(ctx,
		`INSERT INTO ticket_events (ticket_id, event, actor_type, actor_id, actor_name, from_value, to_value, summary, metadata)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		item.TicketID, item.Event, item.ActorType, item.ActorID, item.ActorName,
		item.FromValue, item.ToValue, item.Summary, metadataJSON)
	return err
}

// ListTicketEvents 时间线。
func (r *Repository) ListTicketEvents(ctx context.Context, ticketID int64) ([]ticketdomain.Event, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, ticket_id, event, actor_type, actor_id, actor_name, from_value, to_value, summary, COALESCE(metadata, '{}'::jsonb), created_at
		 FROM ticket_events WHERE ticket_id = $1 ORDER BY id ASC`, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Event, 0, 16)
	for rows.Next() {
		var item ticketdomain.Event
		var metadataRaw []byte
		if err := rows.Scan(&item.ID, &item.TicketID, &item.Event, &item.ActorType, &item.ActorID, &item.ActorName,
			&item.FromValue, &item.ToValue, &item.Summary, &metadataRaw, &item.CreatedAt); err != nil {
			return nil, err
		}
		if len(metadataRaw) > 0 {
			_ = json.Unmarshal(metadataRaw, &item.Metadata)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ─────────────── 关注人 ───────────────

// AddTicketWatcher 添加关注人（幂等）。
func (r *Repository) AddTicketWatcher(ctx context.Context, ticketID int64, adminID int64) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO ticket_watchers (ticket_id, admin_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, ticketID, adminID)
	return err
}

// RemoveTicketWatcher 取消关注。
func (r *Repository) RemoveTicketWatcher(ctx context.Context, ticketID int64, adminID int64) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM ticket_watchers WHERE ticket_id = $1 AND admin_id = $2`, ticketID, adminID)
	return err
}

// ListTicketWatchers 关注人（带管理员账号信息）。
func (r *Repository) ListTicketWatchers(ctx context.Context, ticketID int64) ([]ticketdomain.Watcher, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT w.ticket_id, w.admin_id, a.account, COALESCE(a.display_name, ''), w.created_at
		FROM ticket_watchers w JOIN admin_accounts a ON a.id = w.admin_id
		WHERE w.ticket_id = $1 ORDER BY w.created_at ASC`, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Watcher, 0, 8)
	for rows.Next() {
		var item ticketdomain.Watcher
		if err := rows.Scan(&item.TicketID, &item.AdminID, &item.Account, &item.DisplayName, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListAdminAvatarRefs 一批管理员的头像引用与标识（会话里客服的头像、关注人头像用）。
func (r *Repository) ListAdminAvatarRefs(ctx context.Context, adminIDs []int64) (map[int64]ticketdomain.AvatarRef, error) {
	refs := make(map[int64]ticketdomain.AvatarRef, len(adminIDs))
	if len(adminIDs) == 0 {
		return refs, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, COALESCE(avatar, ''), COALESCE(email, ''), COALESCE(account, '')
		FROM admin_accounts WHERE id = ANY($1)`, adminIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id  int64
			ref ticketdomain.AvatarRef
		)
		if err := rows.Scan(&id, &ref.Raw, &ref.Email, &ref.Account); err != nil {
			return nil, err
		}
		refs[id] = ref
	}
	return refs, rows.Err()
}

// CountRequesterTickets 某应用用户提交过的工单 / 反馈数量（提单人资料卡用）。
func (r *Repository) CountRequesterTickets(ctx context.Context, appID int64, userID int64) (ticketdomain.RequesterTicketStats, error) {
	var stats ticketdomain.RequesterTicketStats
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*),
			COUNT(*) FILTER (WHERE status NOT IN ('resolved', 'rejected', 'closed', 'cancelled')),
			COUNT(*) FILTER (WHERE kind = 'feedback')
		FROM tickets WHERE appid = $1 AND requester_user_id = $2`, appID, userID).
		Scan(&stats.Total, &stats.Open, &stats.Feedback)
	return stats, err
}

// ListTicketNotifyTargets 汇总某工单需要通知的管理员：受理人 + 关注人 + 处理组成员。
func (r *Repository) ListTicketNotifyTargets(ctx context.Context, ticketID int64) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT admin_id FROM (
			SELECT assignee_admin_id AS admin_id FROM tickets WHERE id = $1 AND assignee_admin_id IS NOT NULL
			UNION
			SELECT admin_id FROM ticket_watchers WHERE ticket_id = $1
			UNION
			SELECT m.admin_id FROM ticket_group_members m
			  JOIN tickets t ON t.group_id = m.group_id
			 WHERE t.id = $1
		) s WHERE admin_id IS NOT NULL`, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0, 8)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ─────────────── 分类 ───────────────

const ticketCategoryColumns = `id, appid, parent_id, key, name, description, default_priority,
	default_group_id, sla_policy_id, COALESCE(form_schema, '[]'::jsonb), user_submittable, sort, enabled, created_at, updated_at, kind, proposal`

func scanTicketCategory(row interface{ Scan(dest ...any) error }) (*ticketdomain.Category, error) {
	item := &ticketdomain.Category{}
	var schemaRaw []byte
	if err := row.Scan(&item.ID, &item.AppID, &item.ParentID, &item.Key, &item.Name, &item.Description,
		&item.DefaultPriority, &item.DefaultGroupID, &item.SLAPolicyID, &schemaRaw,
		&item.UserSubmittable, &item.Sort, &item.Enabled, &item.CreatedAt, &item.UpdatedAt, &item.Kind, &item.Proposal); err != nil {
		return nil, err
	}
	item.FormSchema = []ticketdomain.FormField{}
	if len(schemaRaw) > 0 {
		_ = json.Unmarshal(schemaRaw, &item.FormSchema)
	}
	return item, nil
}

// ListTicketCategories 列出分类。appID>0 时同时返回平台级（appid=0）分类。
func (r *Repository) ListTicketCategories(ctx context.Context, appID int64, onlyEnabled bool) ([]ticketdomain.Category, error) {
	sql := "SELECT " + ticketCategoryColumns + " FROM ticket_categories WHERE (appid = $1 OR appid = 0)"
	if onlyEnabled {
		sql += " AND enabled = TRUE"
	}
	sql += " ORDER BY appid ASC, sort ASC, id ASC"
	rows, err := r.pool.Query(ctx, sql, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Category, 0, 16)
	for rows.Next() {
		item, err := scanTicketCategory(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GetTicketCategory 单条。
func (r *Repository) GetTicketCategory(ctx context.Context, id int64) (*ticketdomain.Category, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketCategoryColumns+" FROM ticket_categories WHERE id = $1", id)
	item, err := scanTicketCategory(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// UpsertTicketCategory 新建（ID=0）或更新。
func (r *Repository) UpsertTicketCategory(ctx context.Context, item ticketdomain.Category) (*ticketdomain.Category, error) {
	schemaJSON, _ := json.Marshal(orEmptyFields(item.FormSchema))
	if item.ID > 0 {
		row := r.pool.QueryRow(ctx, `
			UPDATE ticket_categories
			SET parent_id = $2, key = $3, name = $4, description = $5, default_priority = $6,
			    default_group_id = $7, sla_policy_id = $8, form_schema = $9,
			    user_submittable = $10, sort = $11, enabled = $12, kind = $13, proposal = $14, updated_at = NOW()
			WHERE id = $1 RETURNING `+ticketCategoryColumns,
			item.ID, item.ParentID, item.Key, item.Name, item.Description, item.DefaultPriority,
			item.DefaultGroupID, item.SLAPolicyID, schemaJSON, item.UserSubmittable, item.Sort, item.Enabled, item.Kind, item.Proposal)
		return scanTicketCategory(row)
	}
	row := r.pool.QueryRow(ctx, `
		INSERT INTO ticket_categories (appid, parent_id, key, name, description, default_priority,
			default_group_id, sla_policy_id, form_schema, user_submittable, sort, enabled, kind, proposal)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING `+ticketCategoryColumns,
		item.AppID, item.ParentID, item.Key, item.Name, item.Description, item.DefaultPriority,
		item.DefaultGroupID, item.SLAPolicyID, schemaJSON, item.UserSubmittable, item.Sort, item.Enabled, item.Kind, item.Proposal)
	return scanTicketCategory(row)
}

func orEmptyFields(in []ticketdomain.FormField) []ticketdomain.FormField {
	if in == nil {
		return []ticketdomain.FormField{}
	}
	return in
}

// DeleteTicketCategory 删除分类（工单的 category_id 置空）。
func (r *Repository) DeleteTicketCategory(ctx context.Context, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM ticket_categories WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ─────────────── 处理组 ───────────────

// ListTicketGroups 处理组（含成员数与待办数）。
func (r *Repository) ListTicketGroups(ctx context.Context, appID int64, onlyEnabled bool) ([]ticketdomain.Group, error) {
	sql := `SELECT g.id, g.appid, g.key, g.name, g.description, g.assign_strategy, g.enabled, g.created_at, g.updated_at,
		(SELECT COUNT(*) FROM ticket_group_members m WHERE m.group_id = g.id),
		(SELECT COUNT(*) FROM tickets t WHERE t.group_id = g.id AND t.status NOT IN ('closed','cancelled','rejected'))
		FROM ticket_groups g WHERE (g.appid = $1 OR g.appid = 0)`
	if onlyEnabled {
		sql += " AND g.enabled = TRUE"
	}
	sql += " ORDER BY g.appid ASC, g.id ASC"
	rows, err := r.pool.Query(ctx, sql, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Group, 0, 8)
	for rows.Next() {
		var item ticketdomain.Group
		if err := rows.Scan(&item.ID, &item.AppID, &item.Key, &item.Name, &item.Description,
			&item.AssignStrategy, &item.Enabled, &item.CreatedAt, &item.UpdatedAt,
			&item.MemberCount, &item.OpenCount); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetTicketGroup 单条处理组。
func (r *Repository) GetTicketGroup(ctx context.Context, id int64) (*ticketdomain.Group, error) {
	var item ticketdomain.Group
	err := r.pool.QueryRow(ctx, `
		SELECT g.id, g.appid, g.key, g.name, g.description, g.assign_strategy, g.enabled, g.created_at, g.updated_at,
		(SELECT COUNT(*) FROM ticket_group_members m WHERE m.group_id = g.id),
		(SELECT COUNT(*) FROM tickets t WHERE t.group_id = g.id AND t.status NOT IN ('closed','cancelled','rejected'))
		FROM ticket_groups g WHERE g.id = $1`, id).Scan(
		&item.ID, &item.AppID, &item.Key, &item.Name, &item.Description,
		&item.AssignStrategy, &item.Enabled, &item.CreatedAt, &item.UpdatedAt,
		&item.MemberCount, &item.OpenCount)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// UpsertTicketGroup 新建或更新处理组。
func (r *Repository) UpsertTicketGroup(ctx context.Context, item ticketdomain.Group) (*ticketdomain.Group, error) {
	var id int64
	if item.ID > 0 {
		if err := r.pool.QueryRow(ctx, `
			UPDATE ticket_groups SET key = $2, name = $3, description = $4, assign_strategy = $5, enabled = $6, updated_at = NOW()
			WHERE id = $1 RETURNING id`,
			item.ID, item.Key, item.Name, item.Description, item.AssignStrategy, item.Enabled).Scan(&id); err != nil {
			return nil, err
		}
	} else {
		if err := r.pool.QueryRow(ctx, `
			INSERT INTO ticket_groups (appid, key, name, description, assign_strategy, enabled)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			item.AppID, item.Key, item.Name, item.Description, item.AssignStrategy, item.Enabled).Scan(&id); err != nil {
			return nil, err
		}
	}
	return r.GetTicketGroup(ctx, id)
}

// DeleteTicketGroup 删除处理组。
func (r *Repository) DeleteTicketGroup(ctx context.Context, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM ticket_groups WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ListTicketGroupMembers 组成员（带账号信息与当前待办量）。
func (r *Repository) ListTicketGroupMembers(ctx context.Context, groupID int64) ([]ticketdomain.GroupMember, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.group_id, m.admin_id, a.account, COALESCE(a.display_name, ''), COALESCE(a.avatar, ''), m.role, m.created_at,
		       (SELECT COUNT(*) FROM tickets t WHERE t.assignee_admin_id = m.admin_id AND t.status NOT IN ('closed','cancelled','rejected'))
		FROM ticket_group_members m JOIN admin_accounts a ON a.id = m.admin_id
		WHERE m.group_id = $1 ORDER BY m.created_at ASC`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.GroupMember, 0, 8)
	for rows.Next() {
		var item ticketdomain.GroupMember
		if err := rows.Scan(&item.GroupID, &item.AdminID, &item.Account, &item.DisplayName, &item.Avatar,
			&item.Role, &item.CreatedAt, &item.OpenCount); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// SetTicketGroupMembers 全量覆盖组成员。
func (r *Repository) SetTicketGroupMembers(ctx context.Context, groupID int64, members []ticketdomain.GroupMember) error {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if _, err := tx.Exec(ctx, `DELETE FROM ticket_group_members WHERE group_id = $1`, groupID); err != nil {
		return err
	}
	for _, m := range members {
		role := strings.TrimSpace(m.Role)
		if role != "leader" {
			role = "agent"
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ticket_group_members (group_id, admin_id, role) VALUES ($1,$2,$3) ON CONFLICT (group_id, admin_id) DO UPDATE SET role = EXCLUDED.role`,
			groupID, m.AdminID, role); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}

// ListTicketGroupIDsForAdmin 某管理员所属的处理组 ID（Scope 推导用）。
func (r *Repository) ListTicketGroupIDsForAdmin(ctx context.Context, adminID int64) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT group_id FROM ticket_group_members WHERE admin_id = $1`, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0, 4)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// IsTicketGroupLeader 是否为组内负责人（负责人可处理组内全部工单）。
func (r *Repository) IsTicketGroupLeader(ctx context.Context, adminID int64, groupID int64) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM ticket_group_members WHERE admin_id = $1 AND group_id = $2 AND role = 'leader')`,
		adminID, groupID).Scan(&exists)
	return exists, err
}

// PickTicketGroupAgent 按组策略挑选一名成员：
//   - round_robin：按游标轮询
//   - least_open：挑当前未结工单最少的人
//   - manual：不自动挑人
//
// 返回 nil 表示组为空或策略为 manual。
func (r *Repository) PickTicketGroupAgent(ctx context.Context, groupID int64) (*int64, error) {
	var strategy string
	var cursor int
	if err := r.pool.QueryRow(ctx, `SELECT assign_strategy, round_robin_cursor FROM ticket_groups WHERE id = $1`, groupID).
		Scan(&strategy, &cursor); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	switch strategy {
	case "least_open":
		var adminID int64
		err := r.pool.QueryRow(ctx, `
			SELECT m.admin_id FROM ticket_group_members m
			JOIN admin_accounts a ON a.id = m.admin_id AND a.status = 'active'
			WHERE m.group_id = $1
			ORDER BY (SELECT COUNT(*) FROM tickets t WHERE t.assignee_admin_id = m.admin_id AND t.status NOT IN ('closed','cancelled','rejected')) ASC,
			         m.admin_id ASC
			LIMIT 1`, groupID).Scan(&adminID)
		if err != nil {
			if err == pgx.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}
		return &adminID, nil
	case "round_robin":
		var ids []int64
		rows, err := r.pool.Query(ctx, `
			SELECT m.admin_id FROM ticket_group_members m
			JOIN admin_accounts a ON a.id = m.admin_id AND a.status = 'active'
			WHERE m.group_id = $1 ORDER BY m.admin_id ASC`, groupID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, nil
		}
		next := cursor % len(ids)
		_, _ = r.pool.Exec(ctx, `UPDATE ticket_groups SET round_robin_cursor = $2 WHERE id = $1`, groupID, (next+1)%len(ids))
		return &ids[next], nil
	default:
		return nil, nil
	}
}

// ─────────────── SLA 策略 ───────────────

const ticketSLAColumns = `id, appid, name, description, first_response_minutes, resolve_minutes, business_hours, warn_ratio, enabled, created_at, updated_at`

func scanTicketSLA(row interface{ Scan(dest ...any) error }) (*ticketdomain.SLAPolicy, error) {
	item := &ticketdomain.SLAPolicy{}
	var firstRaw, resolveRaw, hoursRaw []byte
	if err := row.Scan(&item.ID, &item.AppID, &item.Name, &item.Description,
		&firstRaw, &resolveRaw, &hoursRaw, &item.WarnRatio, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return nil, err
	}
	item.FirstResponseMinutes = map[string]int{}
	item.ResolveMinutes = map[string]int{}
	if len(firstRaw) > 0 {
		_ = json.Unmarshal(firstRaw, &item.FirstResponseMinutes)
	}
	if len(resolveRaw) > 0 {
		_ = json.Unmarshal(resolveRaw, &item.ResolveMinutes)
	}
	if len(hoursRaw) > 0 {
		var hours ticketdomain.BusinessHours
		if err := json.Unmarshal(hoursRaw, &hours); err == nil && strings.TrimSpace(hours.Start) != "" {
			item.BusinessHours = &hours
		}
	}
	return item, nil
}

// ListTicketSLAPolicies SLA 策略列表（含平台级）。
func (r *Repository) ListTicketSLAPolicies(ctx context.Context, appID int64) ([]ticketdomain.SLAPolicy, error) {
	rows, err := r.pool.Query(ctx,
		"SELECT "+ticketSLAColumns+" FROM ticket_sla_policies WHERE (appid = $1 OR appid = 0) ORDER BY appid ASC, id ASC", appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.SLAPolicy, 0, 8)
	for rows.Next() {
		item, err := scanTicketSLA(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GetTicketSLAPolicy 单条。
func (r *Repository) GetTicketSLAPolicy(ctx context.Context, id int64) (*ticketdomain.SLAPolicy, error) {
	row := r.pool.QueryRow(ctx, "SELECT "+ticketSLAColumns+" FROM ticket_sla_policies WHERE id = $1", id)
	item, err := scanTicketSLA(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// UpsertTicketSLAPolicy 新建或更新。
func (r *Repository) UpsertTicketSLAPolicy(ctx context.Context, item ticketdomain.SLAPolicy) (*ticketdomain.SLAPolicy, error) {
	firstJSON, _ := json.Marshal(item.FirstResponseMinutes)
	resolveJSON, _ := json.Marshal(item.ResolveMinutes)
	var hoursJSON []byte
	if item.BusinessHours != nil {
		hoursJSON, _ = json.Marshal(item.BusinessHours)
	}
	if item.ID > 0 {
		row := r.pool.QueryRow(ctx, `
			UPDATE ticket_sla_policies SET name = $2, description = $3, first_response_minutes = $4,
			  resolve_minutes = $5, business_hours = $6, warn_ratio = $7, enabled = $8, updated_at = NOW()
			WHERE id = $1 RETURNING `+ticketSLAColumns,
			item.ID, item.Name, item.Description, firstJSON, resolveJSON, hoursJSON, item.WarnRatio, item.Enabled)
		return scanTicketSLA(row)
	}
	row := r.pool.QueryRow(ctx, `
		INSERT INTO ticket_sla_policies (appid, name, description, first_response_minutes, resolve_minutes, business_hours, warn_ratio, enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+ticketSLAColumns,
		item.AppID, item.Name, item.Description, firstJSON, resolveJSON, hoursJSON, item.WarnRatio, item.Enabled)
	return scanTicketSLA(row)
}

// DeleteTicketSLAPolicy 删除策略。
func (r *Repository) DeleteTicketSLAPolicy(ctx context.Context, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM ticket_sla_policies WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ─────────────── 快捷回复 ───────────────

const ticketQuickReplyColumns = `id, appid, title, content, category_id, owner_admin_id, usage_count, sort, enabled, created_at, updated_at`

// ListTicketQuickReplies 快捷回复：共享话术 + 自己的私人话术。
func (r *Repository) ListTicketQuickReplies(ctx context.Context, appID int64, adminID int64) ([]ticketdomain.QuickReply, error) {
	rows, err := r.pool.Query(ctx,
		"SELECT "+ticketQuickReplyColumns+` FROM ticket_quick_replies
		 WHERE (appid = $1 OR appid = 0) AND enabled = TRUE AND (owner_admin_id IS NULL OR owner_admin_id = $2)
		 ORDER BY sort ASC, id ASC`, appID, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.QuickReply, 0, 16)
	for rows.Next() {
		var item ticketdomain.QuickReply
		if err := rows.Scan(&item.ID, &item.AppID, &item.Title, &item.Content, &item.CategoryID,
			&item.OwnerAdminID, &item.UsageCount, &item.Sort, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// UpsertTicketQuickReply 新建或更新快捷回复。
func (r *Repository) UpsertTicketQuickReply(ctx context.Context, item ticketdomain.QuickReply) (*ticketdomain.QuickReply, error) {
	var row pgx.Row
	if item.ID > 0 {
		row = r.pool.QueryRow(ctx, `
			UPDATE ticket_quick_replies SET title = $2, content = $3, category_id = $4, owner_admin_id = $5,
			  sort = $6, enabled = $7, updated_at = NOW() WHERE id = $1 RETURNING `+ticketQuickReplyColumns,
			item.ID, item.Title, item.Content, item.CategoryID, item.OwnerAdminID, item.Sort, item.Enabled)
	} else {
		row = r.pool.QueryRow(ctx, `
			INSERT INTO ticket_quick_replies (appid, title, content, category_id, owner_admin_id, sort, enabled)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+ticketQuickReplyColumns,
			item.AppID, item.Title, item.Content, item.CategoryID, item.OwnerAdminID, item.Sort, item.Enabled)
	}
	var out ticketdomain.QuickReply
	if err := row.Scan(&out.ID, &out.AppID, &out.Title, &out.Content, &out.CategoryID,
		&out.OwnerAdminID, &out.UsageCount, &out.Sort, &out.Enabled, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteTicketQuickReply 删除快捷回复。
func (r *Repository) DeleteTicketQuickReply(ctx context.Context, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM ticket_quick_replies WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// IncrTicketQuickReplyUsage 使用计数 +1（用于排序热度）。
func (r *Repository) IncrTicketQuickReplyUsage(ctx context.Context, id int64) error {
	_, err := r.pool.Exec(ctx, `UPDATE ticket_quick_replies SET usage_count = usage_count + 1 WHERE id = $1`, id)
	return err
}

// ─────────────── 统计 ───────────────

// TicketStats 概览统计（受 Scope 约束）。
// kind 为空表示不区分类型。
func (r *Repository) TicketStats(ctx context.Context, appID *int64, kind string, excludeProposals bool, scope ticketdomain.Scope) (*ticketdomain.Stats, error) {
	args := make([]any, 0, 6)
	clauses := make([]string, 0, 4)
	if c := ticketScopeClause(scope, &args); c != "" {
		clauses = append(clauses, c)
	}
	if appID != nil {
		args = append(args, *appID)
		clauses = append(clauses, fmt.Sprintf("t.appid = $%d", len(args)))
	}
	if kind != "" {
		args = append(args, kind)
		clauses = append(clauses, fmt.Sprintf("t.kind = $%d", len(args)))
	}
	if excludeProposals {
		clauses = append(clauses, ticketNotProposal)
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	args = append(args, scope.AdminID)
	minePos := len(args)

	stats := &ticketdomain.Stats{ByPriority: map[string]int64{}}
	sql := `SELECT
		COUNT(*),
		COUNT(*) FILTER (WHERE t.status = 'open'),
		COUNT(*) FILTER (WHERE t.status = 'processing'),
		COUNT(*) FILTER (WHERE t.status = 'pending'),
		COUNT(*) FILTER (WHERE t.status = 'resolved'),
		COUNT(*) FILTER (WHERE t.status = 'rejected'),
		COUNT(*) FILTER (WHERE t.status IN ('closed','cancelled')),
		COUNT(*) FILTER (WHERE t.assignee_admin_id IS NULL AND t.status NOT IN ('closed','cancelled','rejected')),
		COUNT(*) FILTER (WHERE t.assignee_admin_id = $` + fmt.Sprint(minePos) + ` AND t.status NOT IN ('closed','cancelled','rejected')),
		COUNT(*) FILTER (WHERE t.first_responded_at IS NULL AND t.first_response_due_at IS NOT NULL AND t.first_response_due_at < NOW() AND t.status NOT IN ('closed','cancelled','rejected')),
		COUNT(*) FILTER (WHERE t.resolved_at IS NULL AND t.resolve_due_at IS NOT NULL AND t.resolve_due_at < NOW() AND t.status NOT IN ('closed','cancelled','rejected')),
		COUNT(*) FILTER (WHERE t.created_at >= date_trunc('day', NOW())),
		COUNT(*) FILTER (WHERE t.resolved_at >= date_trunc('day', NOW())),
		COUNT(*) FILTER (WHERE t.priority = 'low'),
		COUNT(*) FILTER (WHERE t.priority = 'normal'),
		COUNT(*) FILTER (WHERE t.priority = 'high'),
		COUNT(*) FILTER (WHERE t.priority = 'urgent'),
		COALESCE(AVG(EXTRACT(EPOCH FROM (t.first_responded_at - t.created_at)) * 1000) FILTER (WHERE t.first_responded_at IS NOT NULL), 0),
		COALESCE(AVG(EXTRACT(EPOCH FROM (t.resolved_at - t.created_at)) * 1000) FILTER (WHERE t.resolved_at IS NOT NULL), 0),
		COALESCE(AVG(t.rating) FILTER (WHERE t.rating IS NOT NULL), 0),
		COUNT(*) FILTER (WHERE t.rating IS NOT NULL)
	FROM tickets t` + where

	var low, normal, high, urgent int64
	var avgFirst, avgResolve, avgRating float64
	if err := r.pool.QueryRow(ctx, sql, args...).Scan(
		&stats.Total, &stats.Open, &stats.Processing, &stats.Pending, &stats.Resolved, &stats.Rejected, &stats.Closed,
		&stats.Unassigned, &stats.MineAssigned, &stats.OverdueFirst, &stats.OverdueResolve,
		&stats.CreatedToday, &stats.ResolvedToday,
		&low, &normal, &high, &urgent,
		&avgFirst, &avgResolve, &avgRating, &stats.RatingCount,
	); err != nil {
		return nil, err
	}
	stats.ByPriority["low"] = low
	stats.ByPriority["normal"] = normal
	stats.ByPriority["high"] = high
	stats.ByPriority["urgent"] = urgent
	stats.AvgFirstRespMs = int64(avgFirst)
	stats.AvgResolveMs = int64(avgResolve)
	stats.AvgRating = avgRating

	// 分类分布单独查
	catArgs := make([]any, 0, 4)
	catClauses := make([]string, 0, 2)
	if c := ticketScopeClause(scope, &catArgs); c != "" {
		catClauses = append(catClauses, c)
	}
	if appID != nil {
		catArgs = append(catArgs, *appID)
		catClauses = append(catClauses, fmt.Sprintf("t.appid = $%d", len(catArgs)))
	}
	if kind != "" {
		catArgs = append(catArgs, kind)
		catClauses = append(catClauses, fmt.Sprintf("t.kind = $%d", len(catArgs)))
	}
	if excludeProposals {
		catClauses = append(catClauses, ticketNotProposal)
	}
	catWhere := ""
	if len(catClauses) > 0 {
		catWhere = " WHERE " + strings.Join(catClauses, " AND ")
	}
	rows, err := r.pool.Query(ctx, `
		SELECT t.category_id, COALESCE(c.name, '未分类'), COUNT(*)
		FROM tickets t LEFT JOIN ticket_categories c ON c.id = t.category_id`+catWhere+`
		GROUP BY t.category_id, c.name ORDER BY COUNT(*) DESC LIMIT 20`, catArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stats.ByCategory = make([]ticketdomain.CategoryStat, 0, 8)
	for rows.Next() {
		var item ticketdomain.CategoryStat
		if err := rows.Scan(&item.CategoryID, &item.CategoryName, &item.Count); err != nil {
			return nil, err
		}
		stats.ByCategory = append(stats.ByCategory, item)
	}
	return stats, rows.Err()
}

// TicketAppSummaries 分别计算工单计数和可选应用。筛选后计数为零的应用仍可切换。
func (r *Repository) TicketAppSummaries(ctx context.Context, kind string, excludeProposals bool, scope ticketdomain.Scope) ([]ticketdomain.AppSummary, error) {
	args := make([]any, 0, 6)
	clauses := make([]string, 0, 3)
	if c := ticketScopeClause(scope, &args); c != "" {
		clauses = append(clauses, c)
	}
	if kind != "" {
		args = append(args, kind)
		clauses = append(clauses, fmt.Sprintf("t.kind = $%d", len(args)))
	}
	if excludeProposals {
		clauses = append(clauses, ticketNotProposal)
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	args = append(args, scope.AdminID)
	me := fmt.Sprintf("$%d", len(args))

	visibleApps := "ap.created_by = " + me
	if scope.All {
		visibleApps = "TRUE"
	} else if !scope.PersonalOnly && len(scope.AppIDs) > 0 {
		args = append(args, scope.AppIDs)
		visibleApps += fmt.Sprintf(" OR ap.id = ANY($%d::bigint[])", len(args))
	}

	const active = `t.status IN ('open','processing','pending')`
	sql := `WITH s AS (
		SELECT t.appid,
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE ` + active + `) AS active,
			COUNT(*) FILTER (WHERE t.status = 'open') AS unaccepted,
			COUNT(*) FILTER (WHERE ` + active + ` AND t.assignee_admin_id IS NULL) AS unassigned,
			COUNT(*) FILTER (WHERE ` + active + ` AND (
				(t.first_responded_at IS NULL AND t.first_response_due_at IS NOT NULL AND t.first_response_due_at < NOW())
				OR (t.resolved_at IS NULL AND t.resolve_due_at IS NOT NULL AND t.resolve_due_at < NOW()))) AS overdue,
			COUNT(*) FILTER (WHERE ` + active + ` AND t.assignee_admin_id = ` + me + `) AS mine,
			COUNT(*) FILTER (WHERE t.created_at >= date_trunc('day', NOW())) AS today,
			MAX(t.updated_at) AS last_at
		FROM tickets t` + where + `
		GROUP BY t.appid
	)
	SELECT s.appid, COALESCE(ap.app_key, ''), COALESCE(ap.name, ''), COALESCE(ap.created_by = ` + me + `, FALSE),
		s.total, s.active, s.unaccepted, s.unassigned, s.overdue, s.mine, s.today, s.last_at
	FROM s LEFT JOIN apps ap ON ap.id = s.appid
	UNION ALL
	SELECT ap.id, COALESCE(ap.app_key, ''), ap.name, COALESCE(ap.created_by = ` + me + `, FALSE), 0, 0, 0, 0, 0, 0, 0, NULL::timestamptz
	FROM apps ap
	WHERE (` + visibleApps + `) AND NOT EXISTS (SELECT 1 FROM s WHERE s.appid = ap.id)`

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.AppSummary, 0, 16)
	for rows.Next() {
		var item ticketdomain.AppSummary
		if err := rows.Scan(&item.AppID, &item.AppKey, &item.AppName, &item.Owned,
			&item.Total, &item.Active, &item.Unaccepted, &item.Unassigned, &item.Overdue, &item.Mine,
			&item.CreatedToday, &item.LastAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// NumberReviewApps 号码审核与工单独立，只读取选择应用需要的字段。
func (r *Repository) NumberReviewApps(ctx context.Context, adminID int64) ([]ticketdomain.AppSummary, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, COALESCE(app_key,''), name, COALESCE(created_by=$1,FALSE) AS owned
		FROM apps WHERE id>0 ORDER BY owned DESC, id`, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.AppSummary, 0)
	for rows.Next() {
		var item ticketdomain.AppSummary
		if err := rows.Scan(&item.AppID, &item.AppKey, &item.AppName, &item.Owned); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// TicketTrend 近 N 天创建 / 解决 / 关闭趋势。
func (r *Repository) TicketTrend(ctx context.Context, appID *int64, kind string, scope ticketdomain.Scope, days int) ([]ticketdomain.TrendPoint, error) {
	if days <= 0 || days > 180 {
		days = 30
	}
	args := make([]any, 0, 4)
	clauses := []string{fmt.Sprintf("t.created_at >= NOW() - INTERVAL '%d days'", days)}
	if c := ticketScopeClause(scope, &args); c != "" {
		clauses = append(clauses, c)
	}
	if appID != nil {
		args = append(args, *appID)
		clauses = append(clauses, fmt.Sprintf("t.appid = $%d", len(args)))
	}
	if kind != "" {
		args = append(args, kind)
		clauses = append(clauses, fmt.Sprintf("t.kind = $%d", len(args)))
	}
	sql := `SELECT to_char(date_trunc('day', t.created_at), 'YYYY-MM-DD') AS d,
		COUNT(*),
		COUNT(*) FILTER (WHERE t.resolved_at IS NOT NULL),
		COUNT(*) FILTER (WHERE t.closed_at IS NOT NULL)
		FROM tickets t WHERE ` + strings.Join(clauses, " AND ") + `
		GROUP BY d ORDER BY d ASC`
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.TrendPoint, 0, days)
	for rows.Next() {
		var item ticketdomain.TrendPoint
		if err := rows.Scan(&item.Date, &item.Created, &item.Resolved, &item.Closed); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// TicketAgentStats 处理人绩效榜。
func (r *Repository) TicketAgentStats(ctx context.Context, appID *int64, kind string, scope ticketdomain.Scope, limit int) ([]ticketdomain.AgentStat, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	args := make([]any, 0, 4)
	clauses := []string{"t.assignee_admin_id IS NOT NULL"}
	if c := ticketScopeClause(scope, &args); c != "" {
		clauses = append(clauses, c)
	}
	if appID != nil {
		args = append(args, *appID)
		clauses = append(clauses, fmt.Sprintf("t.appid = $%d", len(args)))
	}
	if kind != "" {
		args = append(args, kind)
		clauses = append(clauses, fmt.Sprintf("t.kind = $%d", len(args)))
	}
	args = append(args, limit)
	sql := `SELECT a.id, a.account, COALESCE(a.display_name, ''),
		COUNT(*),
		COUNT(*) FILTER (WHERE t.resolved_at IS NOT NULL),
		COUNT(*) FILTER (WHERE t.status NOT IN ('closed','cancelled','rejected')),
		COALESCE(AVG(EXTRACT(EPOCH FROM (t.first_responded_at - t.created_at)) * 1000) FILTER (WHERE t.first_responded_at IS NOT NULL), 0),
		COALESCE(AVG(EXTRACT(EPOCH FROM (t.resolved_at - t.created_at)) * 1000) FILTER (WHERE t.resolved_at IS NOT NULL), 0),
		COALESCE(AVG(t.rating) FILTER (WHERE t.rating IS NOT NULL), 0),
		COUNT(*) FILTER (WHERE t.sla_state = 'breached')
		FROM tickets t JOIN admin_accounts a ON a.id = t.assignee_admin_id
		WHERE ` + strings.Join(clauses, " AND ") + `
		GROUP BY a.id, a.account, a.display_name
		ORDER BY COUNT(*) DESC
		LIMIT $` + fmt.Sprint(len(args))
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.AgentStat, 0, limit)
	for rows.Next() {
		var item ticketdomain.AgentStat
		var avgFirst, avgResolve, avgRating float64
		if err := rows.Scan(&item.AdminID, &item.Account, &item.DisplayName,
			&item.Assigned, &item.Resolved, &item.Open, &avgFirst, &avgResolve, &avgRating, &item.Breached); err != nil {
			return nil, err
		}
		item.AvgFirstRespMs = int64(avgFirst)
		item.AvgResolveMs = int64(avgResolve)
		item.AvgRating = avgRating
		items = append(items, item)
	}
	return items, rows.Err()
}

// ─────────────── SLA 巡检 ───────────────

// SLAScanRow SLA 巡检返回的最小工单信息。
type SLAScanRow struct {
	ID                 int64
	TicketNo           string
	AppID              int64
	Title              string
	Priority           string
	Status             string
	SLAState           string
	AssigneeAdminID    *int64
	GroupID            *int64
	CategoryID         *int64
	FirstResponseDueAt *time.Time
	ResolveDueAt       *time.Time
	FirstRespondedAt   *time.Time
	WarnRatio          float64
	CreatedAt          time.Time
}

// ScanTicketsForSLA 拉取未终结且设置了时限的工单，供 SLA 巡检器判定预警/超时。
func (r *Repository) ScanTicketsForSLA(ctx context.Context, limit int) ([]SLAScanRow, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := r.pool.Query(ctx, `
		SELECT t.id, t.ticket_no, t.appid, t.title, t.priority, t.status, t.sla_state,
		       t.assignee_admin_id, t.group_id, t.category_id,
		       t.first_response_due_at, t.resolve_due_at, t.first_responded_at,
		       COALESCE(p.warn_ratio, 0.8), t.created_at
		FROM tickets t LEFT JOIN ticket_sla_policies p ON p.id = t.sla_policy_id
		WHERE t.status NOT IN ('closed','cancelled','rejected','resolved')
		  AND (t.first_response_due_at IS NOT NULL OR t.resolve_due_at IS NOT NULL)
		  AND t.sla_state <> 'breached'
		ORDER BY COALESCE(t.first_response_due_at, t.resolve_due_at) ASC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SLAScanRow, 0, limit)
	for rows.Next() {
		var item SLAScanRow
		if err := rows.Scan(&item.ID, &item.TicketNo, &item.AppID, &item.Title, &item.Priority, &item.Status, &item.SLAState,
			&item.AssigneeAdminID, &item.GroupID, &item.CategoryID,
			&item.FirstResponseDueAt, &item.ResolveDueAt, &item.FirstRespondedAt, &item.WarnRatio, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// NextTicketSequence 取工单流水号。走 Postgres 序列而非 COUNT(*)：
// 序列是原子的，并发建单不会撞号，删除历史工单也不会重号。
func (r *Repository) NextTicketSequence(ctx context.Context) (int64, error) {
	var seq int64
	if err := r.pool.QueryRow(ctx, `SELECT nextval('ticket_no_seq')`).Scan(&seq); err != nil {
		return 0, err
	}
	return seq, nil
}

// CountAdminOpenTickets 某管理员当前待办数量（工作台角标）。
func (r *Repository) CountAdminOpenTickets(ctx context.Context, adminID int64) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM tickets t
		WHERE t.status NOT IN ('closed','cancelled','rejected')
		  AND (t.assignee_admin_id = $1
		       OR (t.assignee_admin_id IS NULL AND t.group_id IN (SELECT group_id FROM ticket_group_members WHERE admin_id = $1)))`,
		adminID).Scan(&count)
	return count, err
}

// ListTicketsForExport 导出（不分页，受 Scope 约束）。
func (r *Repository) ListTicketsForExport(ctx context.Context, query ticketdomain.ListQuery, scope ticketdomain.Scope, limit int) ([]ticketdomain.Ticket, error) {
	if limit <= 0 || limit > 20000 {
		limit = 5000
	}
	args := make([]any, 0, 16)
	clauses := ticketFilterClauses(query, scope, &args)
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	score := ""
	if strings.TrimSpace(query.SortBy) == "relevance" {
		score = ticketSearchScore(query.Search, &args)
	}
	args = append(args, limit)
	sql := "SELECT " + ticketColumns + " " + ticketJoins + where + " " + ticketOrderBy(query, scope.AdminID, score) + fmt.Sprintf(" LIMIT $%d", len(args))
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ticketdomain.Ticket, 0, 256)
	for rows.Next() {
		item, err := scanTicket(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}
