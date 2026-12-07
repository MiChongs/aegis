package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	ticketdomain "aegis/internal/domain/ticket"
)

// 工单排队（docs/ticket-queue.md）。
//
// 「在队列里」= queued_at 非空 + status = 'open' + 没有受理人 + 不是新功能提议，各处 SQL 共用 ticketQueueWaiting。
// 新功能提议靠投票推进、在提议页处理，不排队；建单时就不入队，早先入过队的也由这一条排除。
// 顺序一律是 queue_pinned DESC, queue_rank DESC, queue_order_at ASC, id ASC；
// 「排在我前面」写成行比较 ((NOT pinned)::int, -rank, order_at, id) < 我的同一组值，与 ORDER BY 等价。
// 领取与派单都是比较交换（WHERE status = 'open' AND assignee_admin_id IS NULL），
// 两个处理人同时点「领取下一张」不会领到同一张，输的一方换下一张。

const ticketQueueWaiting = `t.queued_at IS NOT NULL AND t.status = 'open' AND t.assignee_admin_id IS NULL AND ` + ticketNotProposal

const ticketQueueOrder = `t.queue_pinned DESC, t.queue_rank DESC, COALESCE(t.queue_order_at, t.queued_at) ASC, t.id ASC`

// ticketQueueAhead t 排在 me 前面。
const ticketQueueAhead = `((NOT t.queue_pinned)::int, -t.queue_rank, COALESCE(t.queue_order_at, t.queued_at), t.id)
	< ((NOT me.queue_pinned)::int, -me.queue_rank, COALESCE(me.queue_order_at, me.queued_at), me.id)`

// ─────────────── 策略 ───────────────

// GetTicketQueuePolicy 应用的排队策略；没有配置时返回推荐默认值（未开启，Configured=false）。
func (r *Repository) GetTicketQueuePolicy(ctx context.Context, appID int64) (*ticketdomain.QueuePolicy, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+ticketQueuePolicyColumns+` FROM ticket_queue_policies WHERE appid = $1`, appID)
	policy, err := scanTicketQueuePolicy(row)
	if errors.Is(err, pgx.ErrNoRows) {
		fallback := ticketdomain.DefaultQueuePolicy(appID)
		return &fallback, nil
	}
	return policy, err
}

// ListEnabledTicketQueuePolicies 开启了排队的全部应用（派单巡检用）。
func (r *Repository) ListEnabledTicketQueuePolicies(ctx context.Context) ([]ticketdomain.QueuePolicy, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+ticketQueuePolicyColumns+` FROM ticket_queue_policies WHERE enabled ORDER BY appid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ticketdomain.QueuePolicy{}
	for rows.Next() {
		policy, err := scanTicketQueuePolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *policy)
	}
	return out, rows.Err()
}

const ticketQueuePolicyColumns = `appid, enabled, kinds, mode, levels, base_label, priority_boost, auto_dispatch,
agent_capacity, max_length, show_position, show_estimate, notice, updated_by_name, updated_at`

func scanTicketQueuePolicy(row pgx.Row) (*ticketdomain.QueuePolicy, error) {
	var (
		policy    ticketdomain.QueuePolicy
		levels    []byte
		boost     []byte
		updatedAt time.Time
	)
	if err := row.Scan(&policy.AppID, &policy.Enabled, &policy.Kinds, &policy.Mode, &levels, &policy.BaseLabel, &boost,
		&policy.AutoDispatch, &policy.AgentCapacity, &policy.MaxLength, &policy.ShowPosition, &policy.ShowEstimate,
		&policy.Notice, &policy.UpdatedByName, &updatedAt); err != nil {
		return nil, err
	}
	policy.Levels = []ticketdomain.QueueLevel{}
	if len(levels) > 0 {
		_ = json.Unmarshal(levels, &policy.Levels)
	}
	policy.PriorityBoost = map[string]int{}
	if len(boost) > 0 {
		_ = json.Unmarshal(boost, &policy.PriorityBoost)
	}
	if policy.Kinds == nil {
		policy.Kinds = []string{}
	}
	policy.Configured = true
	policy.UpdatedAt = &updatedAt
	return &policy, nil
}

// SaveTicketQueuePolicy 写入（覆盖）应用的排队策略。调用方先经 NormalizeQueuePolicy 校验。
func (r *Repository) SaveTicketQueuePolicy(ctx context.Context, policy ticketdomain.QueuePolicy, adminID *int64, adminName string) (*ticketdomain.QueuePolicy, error) {
	levels, err := json.Marshal(policy.Levels)
	if err != nil {
		return nil, err
	}
	if policy.Levels == nil {
		levels = []byte("[]")
	}
	boost, err := json.Marshal(policy.PriorityBoost)
	if err != nil {
		return nil, err
	}
	if policy.PriorityBoost == nil {
		boost = []byte("{}")
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO ticket_queue_policies (appid, enabled, kinds, mode, levels, base_label,
priority_boost, auto_dispatch, agent_capacity, max_length, show_position, show_estimate, notice,
updated_by_admin_id, updated_by_name)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7::jsonb, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (appid) DO UPDATE SET enabled = EXCLUDED.enabled, kinds = EXCLUDED.kinds, mode = EXCLUDED.mode,
    levels = EXCLUDED.levels, base_label = EXCLUDED.base_label, priority_boost = EXCLUDED.priority_boost,
    auto_dispatch = EXCLUDED.auto_dispatch, agent_capacity = EXCLUDED.agent_capacity,
    max_length = EXCLUDED.max_length, show_position = EXCLUDED.show_position,
    show_estimate = EXCLUDED.show_estimate, notice = EXCLUDED.notice,
    updated_by_admin_id = EXCLUDED.updated_by_admin_id, updated_by_name = EXCLUDED.updated_by_name, updated_at = NOW()`,
		policy.AppID, policy.Enabled, policy.Kinds, policy.Mode, levels, policy.BaseLabel, boost, policy.AutoDispatch,
		policy.AgentCapacity, policy.MaxLength, policy.ShowPosition, policy.ShowEstimate, policy.Notice,
		adminID, adminName); err != nil {
		return nil, err
	}
	return r.GetTicketQueuePolicy(ctx, policy.AppID)
}

// ─────────────── 入队与定级 ───────────────

// SetTicketQueuePlacement 写入定级与排序键。queued_at 只在第一次入队时写（之后保留原位）。
func (r *Repository) SetTicketQueuePlacement(ctx context.Context, ticketID int64, queuedAt time.Time, placement ticketdomain.QueuePlacement) error {
	var tierID *int64
	if placement.TierID > 0 {
		tierID = &placement.TierID
	}
	_, err := r.pool.Exec(ctx, `UPDATE tickets SET queued_at = COALESCE(queued_at, $2), queue_tier_id = $3,
		queue_level = $4, queue_rank = $5, queue_order_at = $6
		WHERE id = $1`, ticketID, queuedAt, tierID, placement.Label, placement.Rank, placement.OrderAt)
	return err
}

// BackfillTicketQueue 开启排队时把已在待受理、无人认领的单补进队列（按建单时刻，原有顺序不变）。返回补入数。
func (r *Repository) BackfillTicketQueue(ctx context.Context, appID int64, kinds []string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE tickets SET queued_at = created_at, queue_order_at = created_at, queue_left_at = NULL
		WHERE appid = $1 AND kind = ANY($2) AND status = 'open' AND assignee_admin_id IS NULL AND queued_at IS NULL`,
		appID, kinds)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// QueueRerankRow 重排用的一行：按记录的档位与优先级重新算排序键。
type QueueRerankRow struct {
	ID              int64
	Kind            string
	Priority        string
	QueuedAt        time.Time
	TierID          *int64
	Level           string
	RequesterUserID *int64
}

// ListTicketQueueForRerank 应用里在排的单（至多 limit 张，按入队先后）。
func (r *Repository) ListTicketQueueForRerank(ctx context.Context, appID int64, limit int) ([]QueueRerankRow, error) {
	rows, err := r.pool.Query(ctx, `SELECT t.id, t.kind, t.priority, t.queued_at, t.queue_tier_id, t.queue_level, t.requester_user_id
		FROM tickets t WHERE t.appid = $1 AND `+ticketQueueWaiting+` ORDER BY t.queued_at ASC, t.id ASC LIMIT $2`, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueueRerankRow{}
	for rows.Next() {
		var row QueueRerankRow
		if err := rows.Scan(&row.ID, &row.Kind, &row.Priority, &row.QueuedAt, &row.TierID, &row.Level, &row.RequesterUserID); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// SetTicketQueuePinned 置顶 / 取消置顶（只对在排的单生效）。返回是否改到了。
func (r *Repository) SetTicketQueuePinned(ctx context.Context, ticketID int64, pinned bool) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE tickets t SET queue_pinned = $2 WHERE t.id = $1 AND `+ticketQueueWaiting, ticketID, pinned)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ─────────────── 位置与统计 ───────────────

// TicketQueueSpot 一张单在队列里的位置。Waiting=false 时 Ahead / Length 无意义。
type TicketQueueSpot struct {
	Waiting  bool
	QueuedAt *time.Time
	LeftAt   *time.Time
	Level    string
	TierID   *int64
	Pinned   bool
	Rank     int
	Ahead    int64
	Length   int64
}

// GetTicketQueueSpot 单张单的排队位置。没入过队返回 nil。
func (r *Repository) GetTicketQueueSpot(ctx context.Context, ticketID int64) (*TicketQueueSpot, error) {
	var spot TicketQueueSpot
	err := r.pool.QueryRow(ctx, `WITH me AS (SELECT * FROM tickets WHERE id = $1 AND queued_at IS NOT NULL)
		SELECT (me.status = 'open' AND me.assignee_admin_id IS NULL), me.queued_at, me.queue_left_at, me.queue_level,
		       me.queue_tier_id, me.queue_pinned, me.queue_rank,
		       CASE WHEN me.status = 'open' AND me.assignee_admin_id IS NULL THEN
		           (SELECT COUNT(*) FROM tickets t WHERE t.appid = me.appid AND t.kind = me.kind AND `+ticketQueueWaiting+`
		              AND `+ticketQueueAhead+`) ELSE 0 END,
		       (SELECT COUNT(*) FROM tickets t WHERE t.appid = me.appid AND t.kind = me.kind AND `+ticketQueueWaiting+`)
		FROM me`, ticketID).Scan(&spot.Waiting, &spot.QueuedAt, &spot.LeftAt, &spot.Level, &spot.TierID, &spot.Pinned,
		&spot.Rank, &spot.Ahead, &spot.Length)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &spot, nil
}

// TicketQueuePositions 一批单在各自队列里的名次（1 起）。不在排的不出现在结果里。
// 只扫这些单所在应用的在排单（部分索引），列表页一次带出，不逐条查。
func (r *Repository) TicketQueuePositions(ctx context.Context, ids []int64) (map[int64]int64, error) {
	out := make(map[int64]int64, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `WITH scope AS (SELECT DISTINCT appid, kind FROM tickets WHERE id = ANY($1) AND queued_at IS NOT NULL),
		ranked AS (
		    SELECT t.id, ROW_NUMBER() OVER (PARTITION BY t.appid, t.kind ORDER BY `+ticketQueueOrder+`) AS position
		    FROM tickets t JOIN scope s ON s.appid = t.appid AND s.kind = t.kind
		    WHERE `+ticketQueueWaiting+`)
		SELECT id, position FROM ranked WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, position int64
		if err := rows.Scan(&id, &position); err != nil {
			return nil, err
		}
		out[id] = position
	}
	return out, rows.Err()
}

// CountTicketQueue 某应用某类型在排的单数。
func (r *Repository) CountTicketQueue(ctx context.Context, appID int64, kind string) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM tickets t WHERE t.appid = $1 AND t.kind = $2 AND `+ticketQueueWaiting,
		appID, kind).Scan(&count)
	return count, err
}

// TicketQueueThroughput 自 since 起出队的单数与它们的平均等待秒数（预计等待与看板用）。
func (r *Repository) TicketQueueThroughput(ctx context.Context, appID int64, kind string, since time.Time) (int64, float64, error) {
	var (
		served int64
		avg    float64
	)
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*), COALESCE(AVG(EXTRACT(EPOCH FROM (queue_left_at - queued_at))), 0)
		FROM tickets WHERE appid = $1 AND kind = $2 AND queue_left_at IS NOT NULL AND queue_left_at >= $3
		  AND queued_at IS NOT NULL AND queue_left_at >= queued_at`, appID, kind, since).Scan(&served, &avg)
	return served, avg, err
}

// TicketQueueLevelCounts 各通道在排的数量与平均已等秒数，以及等得最久的那张的入队时刻。
func (r *Repository) TicketQueueLevelCounts(ctx context.Context, appID int64, kind string) ([]ticketdomain.QueueLevelCount, *time.Time, error) {
	rows, err := r.pool.Query(ctx, `SELECT t.queue_level, COALESCE(t.queue_tier_id, 0), COUNT(*),
		COALESCE(AVG(EXTRACT(EPOCH FROM (NOW() - t.queued_at))), 0), MIN(t.queued_at)
		FROM tickets t WHERE t.appid = $1 AND t.kind = $2 AND `+ticketQueueWaiting+`
		GROUP BY t.queue_level, COALESCE(t.queue_tier_id, 0)
		ORDER BY MAX(t.queue_rank) DESC, COUNT(*) DESC`, appID, kind)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []ticketdomain.QueueLevelCount{}
	var oldest *time.Time
	for rows.Next() {
		var (
			item  ticketdomain.QueueLevelCount
			avg   float64
			first time.Time
		)
		if err := rows.Scan(&item.Label, &item.TierID, &item.Count, &avg, &first); err != nil {
			return nil, nil, err
		}
		item.Priority = item.TierID > 0
		item.AvgWaitMinute = int(avg / 60)
		if oldest == nil || first.Before(*oldest) {
			at := first
			oldest = &at
		}
		out = append(out, item)
	}
	return out, oldest, rows.Err()
}

// ListTicketQueue 队列视图：按处理顺序列出在排的单（受可见范围约束）。
func (r *Repository) ListTicketQueue(ctx context.Context, appID int64, kind string, scope ticketdomain.Scope, limit int) ([]ticketdomain.QueueTicket, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []any{appID, kind}
	where := []string{"t.appid = $1", "t.kind = $2", ticketQueueWaiting}
	if clause := ticketScopeClause(scope, &args); clause != "" {
		where = append(where, clause)
	}
	args = append(args, limit)
	// 名次在整个队列里算（不受可见范围影响）：看不到的单也占位
	query := `WITH ranked AS (SELECT t.id, ROW_NUMBER() OVER (ORDER BY ` + ticketQueueOrder + `) AS position
		    FROM tickets t WHERE t.appid = $1 AND t.kind = $2 AND ` + ticketQueueWaiting + `)
		SELECT ` + ticketColumns + `, rk.position, t.queue_level, t.queue_tier_id, t.queue_rank, t.queue_pinned,
		       t.queued_at, COALESCE(t.queue_order_at, t.queued_at)
		` + ticketJoins + ` JOIN ranked rk ON rk.id = t.id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY rk.position ASC LIMIT $` + fmt.Sprint(len(args))
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ticketdomain.QueueTicket{}
	now := time.Now()
	for rows.Next() {
		var item ticketdomain.QueueTicket
		scanner := extraScanner{row: rows, extra: []any{&item.Position, &item.QueueLevel, &item.QueueTierID,
			&item.QueueRank, &item.QueuePinned, &item.QueuedAt, &item.OrderAt}}
		ticket, err := scanTicket(scanner)
		if err != nil {
			return nil, err
		}
		item.Ticket = *ticket
		item.QueuePriority = item.QueueTierID != nil && *item.QueueTierID > 0
		item.WaitedMinutes = int(now.Sub(item.QueuedAt).Minutes())
		out = append(out, item)
	}
	return out, rows.Err()
}

// extraScanner 在 scanTicket 的列后面接着读几列。
type extraScanner struct {
	row   interface{ Scan(dest ...any) error }
	extra []any
}

func (s extraScanner) Scan(dest ...any) error {
	return s.row.Scan(append(dest, s.extra...)...)
}

// ─────────────── 领取与派单 ───────────────

// QueueHead 队首的一张：派单要看它挂在哪个处理组。
type QueueHead struct {
	ID      int64
	GroupID *int64
}

// TicketQueueHeads 按处理顺序取前 limit 张。groupIDs 非空时只取挂在这些组、或没挂组的单（onlyGroups 时连没挂组的也不要）。
func (r *Repository) TicketQueueHeads(ctx context.Context, appID int64, kind string, groupIDs []int64, onlyGroups bool, limit int) ([]QueueHead, error) {
	if limit <= 0 {
		limit = 20
	}
	args := []any{appID, kind, limit}
	filter := ""
	if onlyGroups {
		args = append(args, groupIDs)
		filter = " AND t.group_id = ANY($4)"
	}
	rows, err := r.pool.Query(ctx, `SELECT t.id, t.group_id FROM tickets t
		WHERE t.appid = $1 AND t.kind = $2 AND `+ticketQueueWaiting+filter+`
		ORDER BY `+ticketQueueOrder+` LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueueHead{}
	for rows.Next() {
		var head QueueHead
		if err := rows.Scan(&head.ID, &head.GroupID); err != nil {
			return nil, err
		}
		out = append(out, head)
	}
	return out, rows.Err()
}

// TakeQueuedTicket 把一张仍在排的单交给 adminID（比较交换）：受理人落上、状态转处理中。
// 返回 false 表示它已被别人领走或已不在排。
func (r *Repository) TakeQueuedTicket(ctx context.Context, ticketID, adminID int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE tickets t SET assignee_admin_id = $2, status = 'processing', updated_at = NOW()
		WHERE t.id = $1 AND `+ticketQueueWaiting, ticketID, adminID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// QueueAgentRow 可派单的处理人：所在处理组与手上未结的单数。
type QueueAgentRow struct {
	ticketdomain.QueueAgent
	GroupIDs []int64
}

// ListTicketQueueAgents 应用下启用的处理组里的有效成员，以及各自手上未结（待受理 / 处理中 / 等待中）的单数。
func (r *Repository) ListTicketQueueAgents(ctx context.Context, appID int64) ([]QueueAgentRow, error) {
	rows, err := r.pool.Query(ctx, `SELECT m.admin_id, a.account, COALESCE(NULLIF(a.display_name, ''), a.account),
		ARRAY_AGG(DISTINCT m.group_id ORDER BY m.group_id),
		(SELECT COUNT(*) FROM tickets t WHERE t.assignee_admin_id = m.admin_id AND t.status IN ('open','processing','pending'))
		FROM ticket_group_members m
		JOIN ticket_groups g ON g.id = m.group_id AND g.enabled AND (g.appid = $1 OR g.appid = 0)
		JOIN admin_accounts a ON a.id = m.admin_id AND a.status = 'active'
		GROUP BY m.admin_id, a.account, a.display_name
		ORDER BY m.admin_id`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueueAgentRow{}
	for rows.Next() {
		var row QueueAgentRow
		if err := rows.Scan(&row.AdminID, &row.Account, &row.DisplayName, &row.GroupIDs, &row.Active); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
