package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 管理端事件出口（docs/mcp-events.md）：事件由迁移 000210 的触发器随业务事务写入 admin_events。
//
// 位置是 (tx_id, id)。读取只看 tx_id 小于当前快照 xmin 的行：比 xmin 小的事务都已结束，
// 之后提交的事件 tx_id 一定不小于这次读到的 xmin，所以「读到 xmin 为止」之后可以把位置推进到 (xmin, 0)。

// AdminEventChannel 新事件提交时 pg_notify 的通道
const AdminEventChannel = "admin_events"

// AdminEventPosition 事件流里的位置：排在它之后的是 (tx_id, id) 更大的事件。
type AdminEventPosition struct {
	TxID uint64
	ID   int64
}

// String 位置的对外表示：「事务号.事件 ID」。
func (p AdminEventPosition) String() string {
	return strconv.FormatUint(p.TxID, 10) + "." + strconv.FormatInt(p.ID, 10)
}

// Less 是否排在 other 之前。
func (p AdminEventPosition) Less(other AdminEventPosition) bool {
	if p.TxID != other.TxID {
		return p.TxID < other.TxID
	}
	return p.ID < other.ID
}

// ParseAdminEventPosition 解析 String 的结果。
func ParseAdminEventPosition(raw string) (AdminEventPosition, error) {
	tx, id, ok := strings.Cut(strings.TrimSpace(raw), ".")
	if !ok {
		return AdminEventPosition{}, fmt.Errorf("游标格式不正确")
	}
	txID, err := strconv.ParseUint(tx, 10, 64)
	if err != nil {
		return AdminEventPosition{}, fmt.Errorf("游标格式不正确")
	}
	eventID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || eventID < 0 {
		return AdminEventPosition{}, fmt.Errorf("游标格式不正确")
	}
	return AdminEventPosition{TxID: txID, ID: eventID}, nil
}

// AdminEvent 一条事件。
type AdminEvent struct {
	Position   AdminEventPosition
	Name       string
	AppID      *int64
	Data       json.RawMessage
	OccurredAt time.Time
}

// AdminEventFilter 一个事件类型的放行条件：All 为全部；否则应用、处理组、相关管理员任一命中即放行。
type AdminEventFilter struct {
	Name     string
	All      bool
	AppIDs   []int64
	GroupIDs []int64
	// AdminID 非零时，admin_ids 含本人的事件放行
	AdminID int64
}

// AdminEventQuery 一次读取。
type AdminEventQuery struct {
	Filters []AdminEventFilter
	// Apps 请求方限定的应用（nil 为不限）
	Apps  []int64
	After AdminEventPosition
	// Since 只要这个时间之后发生的事件
	Since *time.Time
	// Before 只要这个时间之前发生的事件
	Before *time.Time
	Limit  int
}

// AdminEventBatch 读取结果。Horizon 是这次读取的快照 xmin：比它小的事务都已结束。
type AdminEventBatch struct {
	Events  []AdminEvent
	HasMore bool
	Horizon uint64
}

// ListAdminEvents 按位置读一批事件（同一条语句里取快照 xmin 并按它截断，读到的范围不会被之后的提交插队）。
func (r *Repository) ListAdminEvents(ctx context.Context, query AdminEventQuery) (*AdminEventBatch, error) {
	if query.Limit < 1 {
		query.Limit = 50
	}
	args := []any{strconv.FormatUint(query.After.TxID, 10), query.After.ID, query.Limit + 1}
	arg := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}

	clauses := make([]string, 0, len(query.Filters))
	for _, filter := range query.Filters {
		clause := "e.name = " + arg(filter.Name)
		if !filter.All {
			var ors []string
			if len(filter.AppIDs) > 0 {
				ors = append(ors, "e.appid = ANY("+arg(filter.AppIDs)+"::bigint[])")
			}
			if len(filter.GroupIDs) > 0 {
				ors = append(ors, "e.group_id = ANY("+arg(filter.GroupIDs)+"::bigint[])")
			}
			if filter.AdminID != 0 {
				ors = append(ors, "e.admin_ids @> ARRAY["+arg(filter.AdminID)+"::bigint]")
			}
			if len(ors) == 0 {
				continue
			}
			clause += " AND (" + strings.Join(ors, " OR ") + ")"
		}
		clauses = append(clauses, "("+clause+")")
	}

	where := []string{"e.tx_id < h.horizon", "(e.tx_id, e.id) > ($1::text::xid8, $2)"}
	if len(clauses) == 0 {
		where = append(where, "FALSE")
	} else {
		where = append(where, "("+strings.Join(clauses, " OR ")+")")
	}
	if query.Apps != nil {
		where = append(where, "e.appid = ANY("+arg(query.Apps)+"::bigint[])")
	}
	if query.Since != nil {
		where = append(where, "e.occurred_at >= "+arg(*query.Since))
	}
	if query.Before != nil {
		where = append(where, "e.occurred_at < "+arg(*query.Before))
	}

	sql := `WITH h AS (SELECT pg_snapshot_xmin(pg_current_snapshot()) AS horizon)
SELECT h.horizon::text, e.id, e.tx_id::text, e.name, e.appid, e.data, e.occurred_at
FROM h LEFT JOIN LATERAL (
    SELECT e.id, e.tx_id, e.name, e.appid, e.data, e.occurred_at
    FROM admin_events e
    WHERE ` + strings.Join(where, " AND ") + `
    ORDER BY e.tx_id, e.id
    LIMIT $3
) e ON TRUE`

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	batch := &AdminEventBatch{Events: []AdminEvent{}}
	for rows.Next() {
		var (
			horizon    string
			id         *int64
			txID       *string
			name       *string
			appID      *int64
			data       []byte
			occurredAt *time.Time
		)
		if err := rows.Scan(&horizon, &id, &txID, &name, &appID, &data, &occurredAt); err != nil {
			return nil, err
		}
		if batch.Horizon, err = strconv.ParseUint(horizon, 10, 64); err != nil {
			return nil, err
		}
		if id == nil {
			continue
		}
		tx, err := strconv.ParseUint(*txID, 10, 64)
		if err != nil {
			return nil, err
		}
		batch.Events = append(batch.Events, AdminEvent{
			Position: AdminEventPosition{TxID: tx, ID: *id}, Name: *name, AppID: appID,
			Data: json.RawMessage(data), OccurredAt: *occurredAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(batch.Events) > query.Limit {
		batch.Events = batch.Events[:query.Limit]
		batch.HasMore = true
	}
	return batch, nil
}

// AdminEventRetention 已清理到的位置与时间；还没清理过时 ok 为 false。
func (r *Repository) AdminEventRetention(ctx context.Context) (AdminEventPosition, time.Time, bool, error) {
	var (
		tx     string
		id     int64
		before time.Time
	)
	err := r.pool.QueryRow(ctx, `SELECT tx_id::text, event_id, pruned_before FROM admin_event_retention WHERE id = 1`).Scan(&tx, &id, &before)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminEventPosition{}, time.Time{}, false, nil
	}
	if err != nil {
		return AdminEventPosition{}, time.Time{}, false, err
	}
	txID, err := strconv.ParseUint(tx, 10, 64)
	if err != nil {
		return AdminEventPosition{}, time.Time{}, false, err
	}
	return AdminEventPosition{TxID: txID, ID: id}, before, true, nil
}

// PruneAdminEvents 删除 before 之前发生的事件，并把清理位置推进到删掉的最后一条。
// 多实例同时执行时只有拿到事务级咨询锁的那个动手。
func (r *Repository) PruneAdminEvents(ctx context.Context, before time.Time) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('admin_events.prune', 0))`).Scan(&locked); err != nil {
		return 0, err
	}
	if !locked {
		return 0, nil
	}
	var (
		count  int64
		lastTx *string
		lastID *int64
	)
	err = tx.QueryRow(ctx, `WITH gone AS (
    DELETE FROM admin_events WHERE occurred_at < $1 RETURNING tx_id, id
), last AS (
    SELECT tx_id, id FROM gone ORDER BY tx_id DESC, id DESC LIMIT 1
)
SELECT (SELECT COUNT(*) FROM gone), (SELECT tx_id::text FROM last), (SELECT id FROM last)`, before).Scan(&count, &lastTx, &lastID)
	if err != nil {
		return 0, err
	}
	if count > 0 && lastTx != nil && lastID != nil {
		_, err = tx.Exec(ctx, `INSERT INTO admin_event_retention (id, tx_id, event_id, pruned_before, updated_at)
VALUES (1, $1::text::xid8, $2, $3, NOW())
ON CONFLICT (id) DO UPDATE SET
    tx_id = GREATEST(admin_event_retention.tx_id, EXCLUDED.tx_id),
    event_id = CASE WHEN EXCLUDED.tx_id > admin_event_retention.tx_id
                      OR (EXCLUDED.tx_id = admin_event_retention.tx_id AND EXCLUDED.event_id > admin_event_retention.event_id)
                    THEN EXCLUDED.event_id ELSE admin_event_retention.event_id END,
    pruned_before = GREATEST(admin_event_retention.pruned_before, EXCLUDED.pruned_before),
    updated_at = NOW()`, *lastTx, *lastID, before)
		if err != nil {
			return 0, err
		}
	}
	return count, tx.Commit(ctx)
}

// EmitUnfulfilledOrderEvents 付款超过 olderThan 仍未履约的订单记一条 order.unfulfilled（每单只记一次）。
// 条件与工作台「待履约」同一段（UnfulfilledOrderWhere）；只看 window 之内付款的单，更早的不再补记。
func (r *Repository) EmitUnfulfilledOrderEvents(ctx context.Context, intentKeys, intentTypes []string, olderThan, window time.Duration) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('admin_events.unfulfilled', 0))`).Scan(&locked); err != nil {
		return 0, err
	}
	if !locked {
		return 0, nil
	}
	var count int64
	err = tx.QueryRow(ctx, `WITH due AS (
    SELECT o.id, o.appid, o.user_id, o.order_no, o.subject, o.amount, o.payment_method,
           COALESCE(o.paid_at, o.created_at) AS paid_at
    FROM payment_orders o
    WHERE `+UnfulfilledOrderWhere(1)+`
      AND COALESCE(o.paid_at, o.created_at) < NOW() - $3::interval
      AND COALESCE(o.paid_at, o.created_at) >= NOW() - $4::interval
      AND NOT EXISTS (SELECT 1 FROM admin_events e WHERE e.name = 'order.unfulfilled' AND e.dedupe_key = o.order_no)
    ORDER BY COALESCE(o.paid_at, o.created_at)
    LIMIT 500
), emitted AS (
    SELECT admin_event_emit('order.unfulfilled', d.appid, d.order_no,
        jsonb_build_object('orderId', d.id, 'orderNo', d.order_no, 'appid', d.appid, 'userId', d.user_id,
                           'subject', d.subject, 'amount', d.amount::text, 'paymentMethod', d.payment_method,
                           'paidAt', d.paid_at))
    FROM due d
)
SELECT COUNT(*) FROM emitted`, intentKeys, intentTypes, intervalText(olderThan), intervalText(window)).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, tx.Commit(ctx)
}

// ListenAdminEvents 独占一条连接 LISTEN 事件通道，每收到一次通知调用 notify；ctx 结束或连接出错时返回。
// 监听连接按池的连接参数单独建立，不占池的名额；连接常驻，所以不挂查询追踪，连接监视不会把它当作借出未还。
func (r *Repository) ListenAdminEvents(ctx context.Context, notify func()) error {
	cfg := r.pool.Config().ConnConfig.Copy()
	cfg.Tracer = nil
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+AdminEventChannel); err != nil {
		return err
	}
	// 连上时可能已有事件提交，先唤醒一次
	notify()
	for {
		if _, err := conn.WaitForNotification(ctx); err != nil {
			return err
		}
		notify()
	}
}

func intervalText(d time.Duration) string {
	return strconv.FormatInt(int64(d/time.Second), 10) + " seconds"
}
