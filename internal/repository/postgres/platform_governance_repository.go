package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdomain "aegis/internal/domain/platform"
	"github.com/jackc/pgx/v5"
)

const appGovernanceColumns = `
g.appid,
g.state,
COALESCE(g.reason, ''),
COALESCE(g.restrictions, '{}'::jsonb),
COALESCE(g.evidence, '{}'::jsonb),
g.start_at,
g.end_at,
g.operator_admin_id,
COALESCE(g.operator_name, ''),
COALESCE(g.last_action, ''),
COALESCE(g.appeal_status, 'none'),
g.case_id,
g.created_at,
g.updated_at`

const appGovernanceActionColumns = `
a.id,
a.appid,
a.action,
a.from_state,
a.to_state,
COALESCE(a.reason, ''),
COALESCE(a.restrictions, '{}'::jsonb),
COALESCE(a.evidence, '{}'::jsonb),
a.end_at,
a.operator_admin_id,
COALESCE(a.operator_name, ''),
COALESCE(a.operator_ip, ''),
a.revoked_sessions,
a.case_id,
COALESCE(a.note, ''),
a.created_at`

// 申诉列：消息数只数对双方可见的那些（内部备注不算往来）。
const appGovernanceAppealColumns = `
p.id,
p.appid,
p.action_id,
p.case_id,
COALESCE(p.state_snapshot, ''),
COALESCE(p.content, ''),
COALESCE(p.attachments, '[]'::jsonb),
p.submitted_by_admin_id,
COALESCE(p.submitted_by_name, ''),
p.status,
p.level,
p.parent_appeal_id,
p.assignee_admin_id,
COALESCE(p.assignee_name, ''),
p.claimed_at,
p.due_at,
p.review_admin_id,
COALESCE(p.review_admin_name, ''),
COALESCE(p.review_note, ''),
COALESCE(p.internal_note, ''),
p.decision_detail,
p.reviewed_at,
p.last_message_at,
p.created_at,
p.updated_at,
(SELECT COUNT(*) FROM app_governance_appeal_messages m WHERE m.appeal_id = p.id AND NOT m.internal),
COALESCE(app.name, ''),
COALESCE(app.app_key, '')`

const selectAppealSQL = `SELECT ` + appGovernanceAppealColumns + `
FROM app_governance_appeals p
LEFT JOIN apps app ON app.id = p.appid`

// openAppealStatuses 进行中的申诉状态（SQL 片段）。
const openAppealStatuses = `('pending', 'reviewing', 'need_info')`

// GetAppGovernance 读取单个应用的治理状态；无记录返回 nil（等价于 active）。
func (r *Repository) GetAppGovernance(ctx context.Context, appID int64) (*platformdomain.Governance, error) {
	item, err := scanAppGovernance(r.pool.QueryRow(ctx, `SELECT `+appGovernanceColumns+`, COALESCE(app.name, ''), COALESCE(app.app_key, '')
FROM app_governance_states g
LEFT JOIN apps app ON app.id = g.appid
WHERE g.appid = $1`, appID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// GetAppIdentity 读取应用名称与 AppKey；应用不存在返回 ok=false。
func (r *Repository) GetAppIdentity(ctx context.Context, appID int64) (string, string, bool, error) {
	var name, key string
	if err := r.pool.QueryRow(ctx, `SELECT name, COALESCE(app_key, '') FROM apps WHERE id = $1`, appID).Scan(&name, &key); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	return name, key, true, nil
}

// ListAppGovernance 加载全部非 active 的治理状态（服务层内存快照的数据源）。
//
// 只取非 active：绝大多数应用没有任何治理，把它们也装进内存纯属浪费，
// 判定时"查不到即放行"与"查到 active"等价。
func (r *Repository) ListAppGovernance(ctx context.Context) ([]platformdomain.Governance, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+appGovernanceColumns+`, COALESCE(app.name, ''), COALESCE(app.app_key, '')
FROM app_governance_states g
LEFT JOIN apps app ON app.id = g.appid
WHERE g.state <> 'active'
ORDER BY g.appid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]platformdomain.Governance, 0, 8)
	for rows.Next() {
		item, err := scanAppGovernance(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// ApplyAppGovernance 在单个事务内写入新的治理状态并追加一条流水；挂了案件时同一事务推进案件。
//
// 状态与流水必须同事务：只写状态会失去追责依据，只写流水会让判定读到旧结论。
func (r *Repository) ApplyAppGovernance(
	ctx context.Context,
	next platformdomain.Governance,
	action platformdomain.ActionRecord,
) (*platformdomain.Governance, *platformdomain.ActionRecord, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	// 锁住应用行，串行化同一应用上的并发治理动作
	var appName, appKey string
	if err := tx.QueryRow(ctx, `SELECT name, COALESCE(app_key, '') FROM apps WHERE id = $1 FOR UPDATE`, next.AppID).
		Scan(&appName, &appKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	restrictionsJSON, _ := json.Marshal(next.Restrictions)
	evidenceJSON, _ := json.Marshal(cloneMap(next.Evidence))
	appealStatus := strings.TrimSpace(next.AppealStatus)
	if appealStatus == "" {
		appealStatus = platformdomain.AppealStatusNone
	}

	saved, err := scanAppGovernanceRowOnly(tx.QueryRow(ctx, `INSERT INTO app_governance_states (
    appid, state, reason, restrictions, evidence, start_at, end_at,
    operator_admin_id, operator_name, last_action, appeal_status, case_id, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NOW(), NOW())
ON CONFLICT (appid) DO UPDATE SET
    state = EXCLUDED.state,
    reason = EXCLUDED.reason,
    restrictions = EXCLUDED.restrictions,
    evidence = EXCLUDED.evidence,
    start_at = EXCLUDED.start_at,
    end_at = EXCLUDED.end_at,
    operator_admin_id = EXCLUDED.operator_admin_id,
    operator_name = EXCLUDED.operator_name,
    last_action = EXCLUDED.last_action,
    appeal_status = EXCLUDED.appeal_status,
    case_id = EXCLUDED.case_id,
    updated_at = NOW()
RETURNING `+strings.ReplaceAll(appGovernanceColumns, "g.", ""),
		next.AppID,
		next.State,
		strings.TrimSpace(next.Reason),
		restrictionsJSON,
		evidenceJSON,
		nullableTimePtr(next.StartAt),
		nullableTimePtr(next.EndAt),
		nullableInt64Ptr(next.OperatorAdminID),
		strings.TrimSpace(next.OperatorName),
		strings.TrimSpace(next.LastAction),
		appealStatus,
		nullableInt64Ptr(next.CaseID),
	))
	if err != nil {
		return nil, nil, err
	}

	record, err := insertGovernanceAction(ctx, tx, action)
	if err != nil {
		return nil, nil, err
	}

	if action.CaseID != nil && *action.CaseID > 0 {
		if err := advanceCaseForAction(ctx, tx, *record); err != nil {
			return nil, nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	tx = nil

	saved.AppName, saved.AppKey = appName, appKey
	record.AppName, record.AppKey = appName, appKey
	return saved, record, nil
}

// advanceCaseForAction 动作挂在案件上时：记一条案件时间线，加重的动作把未结案件推进到「已处置」。
func advanceCaseForAction(ctx context.Context, q queryExecutor, record platformdomain.ActionRecord) error {
	punitive := platformdomain.PunitiveAction(record.Action)
	if _, err := q.Exec(ctx, `UPDATE app_governance_cases SET
    status = CASE WHEN status <> 'closed' AND $3 THEN 'enforced' ELSE status END,
    updated_at = NOW()
WHERE id = $1 AND appid = $2`, *record.CaseID, record.AppID, punitive); err != nil {
		return err
	}
	return insertCaseEvent(ctx, q, platformdomain.CaseEvent{
		CaseID: *record.CaseID, AppID: record.AppID, Kind: platformdomain.CaseEventAction,
		ActorAdminID: record.OperatorAdminID, ActorName: record.OperatorName, Content: record.Reason,
		Data: map[string]any{"actionId": record.ID, "action": record.Action, "fromState": record.FromState, "toState": record.ToState},
	})
}

func insertGovernanceAction(ctx context.Context, q queryExecutor, action platformdomain.ActionRecord) (*platformdomain.ActionRecord, error) {
	restrictionsJSON, _ := json.Marshal(action.Restrictions)
	evidenceJSON, _ := json.Marshal(cloneMap(action.Evidence))
	return scanAppGovernanceActionRowOnly(q.QueryRow(ctx, `INSERT INTO app_governance_actions (
    appid, action, from_state, to_state, reason, restrictions, evidence, end_at,
    operator_admin_id, operator_name, operator_ip, revoked_sessions, case_id, note, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, NOW())
RETURNING `+strings.ReplaceAll(appGovernanceActionColumns, "a.", ""),
		action.AppID,
		action.Action,
		action.FromState,
		action.ToState,
		strings.TrimSpace(action.Reason),
		restrictionsJSON,
		evidenceJSON,
		nullableTimePtr(action.EndAt),
		nullableInt64Ptr(action.OperatorAdminID),
		strings.TrimSpace(action.OperatorName),
		strings.TrimSpace(action.OperatorIP),
		action.RevokedSessions,
		nullableInt64Ptr(action.CaseID),
		strings.TrimSpace(action.Note),
	))
}

// RecordAppGovernanceAction 只追加流水、不改状态（如强制下线全站会话）。
func (r *Repository) RecordAppGovernanceAction(ctx context.Context, action platformdomain.ActionRecord) (*platformdomain.ActionRecord, error) {
	return insertGovernanceAction(ctx, r.pool, action)
}

// UpdateGovernanceActionRevokedSessions 回写某条流水实际踢掉的会话数。
//
// 会话清扫发生在事务提交之后（Redis 与 Postgres 不共享事务，把它放进事务里
// 只会让"库里已封、Redis 没清"和"清了但事务回滚"两种错位都变得可能），
// 因此数字只能事后补记。
func (r *Repository) UpdateGovernanceActionRevokedSessions(ctx context.Context, actionID int64, revoked int) error {
	_, err := r.pool.Exec(ctx, `UPDATE app_governance_actions SET revoked_sessions = $2 WHERE id = $1`, actionID, revoked)
	return err
}

// ExpireDueAppGovernance 把已到期的治理状态批量恢复为 active，并为每条写入 expire 流水。
// 返回被恢复的应用治理快照，供服务层刷新内存并通知。
func (r *Repository) ExpireDueAppGovernance(ctx context.Context, limit int) ([]platformdomain.Governance, error) {
	if limit <= 0 {
		limit = 100
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	rows, err := tx.Query(ctx, `SELECT g.appid, g.state, g.case_id, COALESCE(app.name, ''), COALESCE(app.app_key, '')
FROM app_governance_states g
LEFT JOIN apps app ON app.id = g.appid
WHERE g.state <> 'active' AND g.end_at IS NOT NULL AND g.end_at <= NOW()
ORDER BY g.end_at ASC
LIMIT $1
FOR UPDATE OF g SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	type dueRow struct {
		appID   int64
		state   string
		caseID  *int64
		appName string
		appKey  string
	}
	due := make([]dueRow, 0, limit)
	for rows.Next() {
		var item dueRow
		if err := rows.Scan(&item.appID, &item.state, &item.caseID, &item.appName, &item.appKey); err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return nil, nil
	}

	restored := make([]platformdomain.Governance, 0, len(due))
	for _, item := range due {
		saved, err := scanAppGovernanceRowOnly(tx.QueryRow(ctx, `UPDATE app_governance_states SET
    state = 'active',
    reason = '',
    restrictions = '{}'::jsonb,
    start_at = NULL,
    end_at = NULL,
    operator_admin_id = NULL,
    operator_name = '',
    last_action = $2,
    case_id = NULL,
    updated_at = NOW()
WHERE appid = $1
RETURNING `+strings.ReplaceAll(appGovernanceColumns, "g.", ""), item.appID, platformdomain.ActionExpire))
		if err != nil {
			return nil, err
		}
		record, err := insertGovernanceAction(ctx, tx, platformdomain.ActionRecord{
			AppID: item.appID, Action: platformdomain.ActionExpire, FromState: item.state,
			ToState: platformdomain.StateActive, Reason: "治理期限到期，自动恢复", OperatorName: "系统",
			CaseID: item.caseID,
		})
		if err != nil {
			return nil, err
		}
		if item.caseID != nil {
			if err := advanceCaseForAction(ctx, tx, *record); err != nil {
				return nil, err
			}
		}
		saved.AppName, saved.AppKey = item.appName, item.appKey
		restored = append(restored, *saved)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return restored, nil
}

// ListAppGovernanceActions 治理流水分页查询。
func (r *Repository) ListAppGovernanceActions(ctx context.Context, query platformdomain.ActionQuery) ([]platformdomain.ActionRecord, int64, error) {
	conditions := make([]string, 0, 8)
	args := make([]any, 0, 8)
	add := func(cond string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(cond, len(args)))
	}
	if query.AppID > 0 {
		add("a.appid = $%d", query.AppID)
	}
	if query.CaseID > 0 {
		add("a.case_id = $%d", query.CaseID)
	}
	if query.OperatorID > 0 {
		add("a.operator_admin_id = $%d", query.OperatorID)
	}
	if action := strings.TrimSpace(query.Action); action != "" {
		add("a.action = $%d", action)
	}
	if state := strings.TrimSpace(query.State); state != "" {
		add("a.to_state = $%d", state)
	}
	switch query.Kind {
	case "punitive":
		add("a.action = ANY($%d)", []string{
			platformdomain.ActionRestrict, platformdomain.ActionFreeze, platformdomain.ActionSuspend,
			platformdomain.ActionBan, platformdomain.ActionArchive, platformdomain.ActionEscalate,
		})
	case "relief":
		add("a.action = ANY($%d)", []string{
			platformdomain.ActionRestore, platformdomain.ActionExpire,
			platformdomain.ActionAppealApproved, platformdomain.ActionAppealPartial,
		})
	}
	if query.From != nil {
		add("a.created_at >= $%d", *query.From)
	}
	if query.To != nil {
		add("a.created_at < $%d", *query.To)
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		args = append(args, "%"+keyword+"%")
		idx := len(args)
		conditions = append(conditions, fmt.Sprintf("(app.name ILIKE $%d OR a.reason ILIKE $%d OR a.operator_name ILIKE $%d OR a.note ILIKE $%d)", idx, idx, idx, idx))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_actions a
LEFT JOIN apps app ON app.id = a.appid`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.ActionRecord{}, 0, nil
	}

	offset := (query.Page - 1) * query.Limit
	args = append(args, query.Limit, offset)
	rows, err := r.pool.Query(ctx, `SELECT `+appGovernanceActionColumns+`, COALESCE(app.name, ''), COALESCE(app.app_key, '')
FROM app_governance_actions a
LEFT JOIN apps app ON app.id = a.appid`+where+fmt.Sprintf(`
ORDER BY a.created_at DESC, a.id DESC
LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]platformdomain.ActionRecord, 0, query.Limit)
	for rows.Next() {
		item, err := scanAppGovernanceAction(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

// 信用分（SQL 片段）：100 − 未到期且未撤销的记分之和，最低 0。
const activeStrikePointsSQL = `COALESCE((SELECT SUM(s.points) FROM app_governance_strikes s
    WHERE s.appid = app.id AND s.revoked_at IS NULL AND s.expires_at > NOW()), 0)`

// ListAppGovernanceOverview 全站应用总览：应用元数据 + 治理状态 + 用量指标 + 治理档案。
//
// 一次查询取齐，避免 N 个应用打 N 次统计查询。
func (r *Repository) ListAppGovernanceOverview(ctx context.Context, query platformdomain.OverviewQuery, allowedAppIDs []int64) ([]platformdomain.AppOverviewItem, int64, error) {
	conditions := make([]string, 0, 6)
	args := make([]any, 0, 6)
	if len(allowedAppIDs) > 0 {
		args = append(args, allowedAppIDs)
		conditions = append(conditions, fmt.Sprintf("app.id = ANY($%d)", len(args)))
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		args = append(args, "%"+keyword+"%")
		idx := len(args)
		conditions = append(conditions, fmt.Sprintf("(app.name ILIKE $%d OR app.app_key ILIKE $%d OR CAST(app.id AS TEXT) = TRIM(BOTH '%%' FROM $%d))", idx, idx, idx))
	}
	if state := strings.TrimSpace(query.State); state != "" {
		args = append(args, state)
		conditions = append(conditions, fmt.Sprintf("COALESCE(g.state, 'active') = $%d", len(args)))
	} else if query.Governed {
		conditions = append(conditions, "COALESCE(g.state, 'active') <> 'active'")
	}
	if tag := strings.TrimSpace(query.Tag); tag != "" {
		args = append(args, tag)
		conditions = append(conditions, fmt.Sprintf("$%d = ANY(COALESCE(prof.tags, '{}'))", len(args)))
	}
	switch query.Focus {
	case platformdomain.FocusAppeal:
		conditions = append(conditions, "EXISTS (SELECT 1 FROM app_governance_appeals p WHERE p.appid = app.id AND p.status IN "+openAppealStatuses+")")
	case platformdomain.FocusCase:
		conditions = append(conditions, "EXISTS (SELECT 1 FROM app_governance_cases c WHERE c.appid = app.id AND c.status <> 'closed')")
	case platformdomain.FocusNotice:
		conditions = append(conditions, "EXISTS (SELECT 1 FROM app_governance_notices n WHERE n.appid = app.id AND n.status IN ('open', 'submitted'))")
	case platformdomain.FocusSchedule:
		conditions = append(conditions, "EXISTS (SELECT 1 FROM app_governance_schedules sc WHERE sc.appid = app.id AND sc.status = 'pending')")
	case platformdomain.FocusExpiring:
		conditions = append(conditions, "g.state <> 'active' AND g.end_at IS NOT NULL AND g.end_at <= NOW() + INTERVAL '7 day'")
	case platformdomain.FocusWatched:
		conditions = append(conditions, "COALESCE(prof.watched, FALSE)")
	case platformdomain.FocusCredit:
		args = append(args, query.CreditBelow)
		conditions = append(conditions, fmt.Sprintf("GREATEST(0, 100 - "+activeStrikePointsSQL+") <= $%d", len(args)))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM apps app
LEFT JOIN app_governance_states g ON g.appid = app.id
LEFT JOIN app_governance_profiles prof ON prof.appid = app.id`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.AppOverviewItem{}, 0, nil
	}

	orderBy := "app.id ASC"
	descending := strings.EqualFold(strings.TrimSpace(query.SortOrder), "desc")
	direction := "ASC"
	if descending {
		direction = "DESC"
	}
	switch strings.TrimSpace(query.SortBy) {
	case "name":
		orderBy = "app.name " + direction
	case "users":
		orderBy = "stats.total_users " + direction
	case "newUsers":
		orderBy = "stats.new_users_today " + direction
	case "createdAt":
		orderBy = "app.created_at " + direction
	case "state":
		orderBy = "COALESCE(g.state, 'active') " + direction + ", app.id ASC"
	case "credit":
		orderBy = "credit.active_points " + reverseDirection(direction) + ", app.id ASC"
	case "updatedAt":
		orderBy = "COALESCE(g.updated_at, app.updated_at) " + direction
	case "severity":
		orderBy = `CASE COALESCE(g.state, 'active') WHEN 'banned' THEN 4 WHEN 'archived' THEN 4 WHEN 'suspended' THEN 3
    WHEN 'frozen' THEN 2 WHEN 'restricted' THEN 1 ELSE 0 END ` + direction + ", app.id ASC"
	}

	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := r.pool.Query(ctx, `SELECT
    app.id, app.name, COALESCE(app.app_key, ''), app.status, app.login_status, app.register_status,
    COALESCE(g.state, 'active'), COALESCE(g.reason, ''), COALESCE(g.restrictions, '{}'::jsonb),
    g.start_at, g.end_at, COALESCE(g.operator_name, ''), COALESCE(g.last_action, ''), COALESCE(g.appeal_status, 'none'),
    COALESCE(stats.total_users, 0), COALESCE(stats.disabled_users, 0), COALESCE(stats.banned_users, 0),
    COALESCE(stats.new_users_today, 0),
    COALESCE(logins.success_today, 0), COALESCE(logins.failure_today, 0),
    COALESCE(admins.admin_count, 0),
    credit.active_points,
    COALESCE(prof.watched, FALSE), COALESCE(prof.tags, '{}'),
    (SELECT COUNT(*) FROM app_governance_cases c WHERE c.appid = app.id AND c.status <> 'closed'),
    (SELECT COUNT(*) FROM app_governance_notices n WHERE n.appid = app.id AND n.status IN ('open', 'submitted')),
    (SELECT COUNT(*) FROM app_governance_schedules sc WHERE sc.appid = app.id AND sc.status = 'pending'),
    app.created_at, app.updated_at
FROM apps app
LEFT JOIN app_governance_states g ON g.appid = app.id
LEFT JOIN app_governance_profiles prof ON prof.appid = app.id
LEFT JOIN LATERAL (SELECT `+activeStrikePointsSQL+` AS active_points) credit ON TRUE
LEFT JOIN LATERAL (
    SELECT
      COUNT(*) AS total_users,
      COUNT(*) FILTER (WHERE enabled = false) AS disabled_users,
      COUNT(*) FILTER (WHERE disabled_end_time IS NOT NULL AND disabled_end_time > NOW()) AS banned_users,
      COUNT(*) FILTER (WHERE created_at >= date_trunc('day', NOW())) AS new_users_today
    FROM users WHERE users.appid = app.id
) stats ON TRUE
LEFT JOIN LATERAL (
    SELECT
      COUNT(*) FILTER (WHERE status = 'success') AS success_today,
      COUNT(*) FILTER (WHERE status <> 'success') AS failure_today
    FROM login_audit_logs
    WHERE login_audit_logs.appid = app.id AND created_at >= date_trunc('day', NOW())
) logins ON TRUE
LEFT JOIN LATERAL (
    SELECT COUNT(DISTINCT admin_id) AS admin_count
    FROM admin_assignments WHERE admin_assignments.appid = app.id
) admins ON TRUE`+where+fmt.Sprintf(`
ORDER BY %s
LIMIT $%d OFFSET $%d`, orderBy, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]platformdomain.AppOverviewItem, 0, query.Limit)
	for rows.Next() {
		var item platformdomain.AppOverviewItem
		var restrictions []byte
		if err := rows.Scan(
			&item.AppID, &item.Name, &item.AppKey, &item.Status, &item.LoginStatus, &item.RegisterStatus,
			&item.State, &item.Reason, &restrictions,
			&item.StartAt, &item.EndAt, &item.OperatorName, &item.LastAction, &item.AppealStatus,
			&item.TotalUsers, &item.DisabledUsers, &item.BannedUsers, &item.NewUsersToday,
			&item.LoginSuccessToday, &item.LoginFailureToday,
			&item.AdminCount,
			&item.ActivePoints,
			&item.Watched, &item.Tags,
			&item.OpenCases, &item.OpenNotices, &item.PendingSchedules,
			&item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal(restrictions, &item.Restrictions)
		item.CreditScore = platformdomain.CreditScore(item.ActivePoints)
		if item.Tags == nil {
			item.Tags = []string{}
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func reverseDirection(direction string) string {
	if direction == "ASC" {
		return "DESC"
	}
	return "ASC"
}

// GetAppGovernanceSummary 全站聚合指标。
func (r *Repository) GetAppGovernanceSummary(ctx context.Context, allowedAppIDs []int64) (*platformdomain.OverviewSummary, error) {
	scopeClause := ""
	args := make([]any, 0, 1)
	if len(allowedAppIDs) > 0 {
		args = append(args, allowedAppIDs)
		scopeClause = " WHERE app.id = ANY($1)"
	}

	summary := platformdomain.OverviewSummary{StateCounts: map[string]int64{}}
	rows, err := r.pool.Query(ctx, `SELECT COALESCE(g.state, 'active') AS state, COUNT(*)
FROM apps app
LEFT JOIN app_governance_states g ON g.appid = app.id`+scopeClause+`
GROUP BY 1`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var state string
		var count int64
		if err := rows.Scan(&state, &count); err != nil {
			rows.Close()
			return nil, err
		}
		summary.StateCounts[state] = count
		summary.TotalApps += count
		if state == platformdomain.StateActive {
			summary.ActiveApps += count
		} else {
			summary.GovernedApps += count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	userScope, andScope := "", ""
	if len(allowedAppIDs) > 0 {
		userScope = " WHERE appid = ANY($1)"
		andScope = " AND appid = ANY($1)"
	}
	if err := r.pool.QueryRow(ctx, `SELECT
    (SELECT COUNT(*) FROM users`+userScope+`),
    (SELECT COUNT(*) FROM users WHERE created_at >= date_trunc('day', NOW())`+andScope+`),
    (SELECT COUNT(*) FROM login_audit_logs WHERE created_at >= date_trunc('day', NOW()) AND status = 'success'`+andScope+`),
    (SELECT COUNT(*) FROM app_governance_appeals WHERE status IN `+openAppealStatuses+andScope+`),
    (SELECT COUNT(*) FROM app_governance_states WHERE state <> 'active' AND end_at IS NOT NULL AND end_at <= NOW() + INTERVAL '24 hour'`+andScope+`)`,
		args...).Scan(
		&summary.TotalUsers,
		&summary.NewUsersToday,
		&summary.LoginsToday,
		&summary.PendingAppeals,
		&summary.ExpiringSoon,
	); err != nil {
		return nil, err
	}
	return &summary, nil
}

// CountPendingGovernanceAppeals 进行中的申诉数量。
func (r *Repository) CountPendingGovernanceAppeals(ctx context.Context) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_appeals WHERE status IN `+openAppealStatuses).Scan(&count)
	return count, err
}

// ── 申诉 ──

// ErrGovernanceAppealOpen 该应用已有进行中的申诉，或这份初审已经申请过复审（唯一索引兜底并发提交）。
var ErrGovernanceAppealOpen = errors.New("postgres: governance appeal already open")

// AddGovernanceAppealNote 给任意状态的申诉追加一条内部备注（不推进状态，不刷新最后往来时间）。
func (r *Repository) AddGovernanceAppealNote(ctx context.Context, message platformdomain.AppealMessage) (*platformdomain.AppealMessage, *platformdomain.Appeal, error) {
	var appID int64
	if err := r.pool.QueryRow(ctx, `SELECT appid FROM app_governance_appeals WHERE id = $1`, message.AppealID).Scan(&appID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	message.AppID = appID
	message.Internal = true
	saved, err := insertAppealMessage(ctx, r.pool, message)
	if err != nil {
		return nil, nil, err
	}
	appeal, err := r.GetGovernanceAppeal(ctx, message.AppealID)
	if err != nil {
		return nil, nil, err
	}
	return saved, appeal, nil
}

// AppealCreateRecord 新建申诉的落库参数。
type AppealCreateRecord struct {
	AppID          int64
	StateSnapshot  string
	CaseID         *int64
	Level          int
	ParentAppealID *int64
	Content        string
	Attachments    []platformdomain.Attachment
	AdminID        int64
	AdminName      string
	DueAt          *time.Time
}

// CreateGovernanceAppeal 提交申诉：申诉行 + 第一条对话 + 状态表 appeal_status 同一事务。
func (r *Repository) CreateGovernanceAppeal(ctx context.Context, rec AppealCreateRecord) (*platformdomain.Appeal, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	attachmentsJSON := marshalAttachments(rec.Attachments)
	level := rec.Level
	if level <= 0 {
		level = 1
	}
	var appealID int64
	if err := tx.QueryRow(ctx, `INSERT INTO app_governance_appeals (
    appid, case_id, state_snapshot, content, attachments, submitted_by_admin_id, submitted_by_name,
    status, level, parent_appeal_id, due_at, last_message_at, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $9, $10, NOW(), NOW(), NOW())
RETURNING id`,
		rec.AppID, nullableInt64Ptr(rec.CaseID), rec.StateSnapshot, strings.TrimSpace(rec.Content), attachmentsJSON,
		nullableInt64(rec.AdminID), strings.TrimSpace(rec.AdminName), level, nullableInt64Ptr(rec.ParentAppealID),
		nullableTimePtr(rec.DueAt)).Scan(&appealID); err != nil {
		if isUniqueViolation(err) {
			return nil, ErrGovernanceAppealOpen
		}
		return nil, err
	}
	if _, err := insertAppealMessage(ctx, tx, platformdomain.AppealMessage{
		AppealID: appealID, AppID: rec.AppID, Side: platformdomain.MessageSideApp, Kind: platformdomain.MessageKindMessage,
		AuthorAdminID: nullableID(rec.AdminID), AuthorName: rec.AdminName, Content: rec.Content, Attachments: rec.Attachments,
	}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE app_governance_states SET appeal_status = 'pending', updated_at = NOW() WHERE appid = $1`, rec.AppID); err != nil {
		return nil, err
	}
	if rec.CaseID != nil {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *rec.CaseID, AppID: rec.AppID, Kind: platformdomain.CaseEventAppeal,
			ActorAdminID: nullableID(rec.AdminID), ActorName: rec.AdminName,
			Content: "应用提交申诉", Data: map[string]any{"appealId": appealID, "level": level, "status": platformdomain.AppealStatusPending},
		}); err != nil {
			return nil, err
		}
	}
	appeal, err := scanGovernanceAppeal(tx.QueryRow(ctx, selectAppealSQL+` WHERE p.id = $1`, appealID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return appeal, nil
}

// GetGovernanceAppeal 读取单条申诉。
func (r *Repository) GetGovernanceAppeal(ctx context.Context, appealID int64) (*platformdomain.Appeal, error) {
	item, err := scanGovernanceAppeal(r.pool.QueryRow(ctx, selectAppealSQL+` WHERE p.id = $1`, appealID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// GetOpenGovernanceAppeal 读取某应用当前进行中的申诉。
func (r *Repository) GetOpenGovernanceAppeal(ctx context.Context, appID int64) (*platformdomain.Appeal, error) {
	item, err := scanGovernanceAppeal(r.pool.QueryRow(ctx, selectAppealSQL+`
WHERE p.appid = $1 AND p.status IN `+openAppealStatuses+`
ORDER BY p.created_at DESC
LIMIT 1`, appID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// ListAppGovernanceAppeals 某应用的全部申诉（新的在前，最多 limit 条）。
func (r *Repository) ListAppGovernanceAppeals(ctx context.Context, appID int64, limit int) ([]platformdomain.Appeal, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := r.pool.Query(ctx, selectAppealSQL+`
WHERE p.appid = $1
ORDER BY p.created_at DESC, p.id DESC
LIMIT $2`, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.Appeal, 0, 8)
	for rows.Next() {
		item, err := scanGovernanceAppeal(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// ListGovernanceAppeals 申诉分页查询。
func (r *Repository) ListGovernanceAppeals(ctx context.Context, query platformdomain.AppealQuery, allowedAppIDs []int64) ([]platformdomain.Appeal, int64, error) {
	conditions := make([]string, 0, 8)
	args := make([]any, 0, 8)
	add := func(cond string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(cond, len(args)))
	}
	if len(allowedAppIDs) > 0 {
		add("p.appid = ANY($%d)", allowedAppIDs)
	}
	if query.AppID > 0 {
		add("p.appid = $%d", query.AppID)
	}
	if status := strings.TrimSpace(query.Status); status != "" {
		add("p.status = $%d", status)
	}
	if query.Open {
		conditions = append(conditions, "p.status IN "+openAppealStatuses)
	}
	if query.Closed {
		conditions = append(conditions, "p.status NOT IN "+openAppealStatuses)
	}
	if query.Level > 0 {
		add("p.level = $%d", query.Level)
	}
	if query.AssigneeID > 0 {
		add("p.assignee_admin_id = $%d", query.AssigneeID)
	}
	if query.Overdue {
		conditions = append(conditions, "p.status IN ('pending', 'reviewing') AND p.due_at IS NOT NULL AND p.due_at < NOW()")
	}
	if query.From != nil {
		add("p.created_at >= $%d", *query.From)
	}
	if query.To != nil {
		add("p.created_at < $%d", *query.To)
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		args = append(args, "%"+keyword+"%")
		idx := len(args)
		conditions = append(conditions, fmt.Sprintf("(app.name ILIKE $%d OR p.content ILIKE $%d OR p.submitted_by_name ILIKE $%d)", idx, idx, idx))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_appeals p
LEFT JOIN apps app ON app.id = p.appid`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.Appeal{}, 0, nil
	}

	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := r.pool.Query(ctx, selectAppealSQL+where+fmt.Sprintf(`
ORDER BY CASE p.status WHEN 'pending' THEN 0 WHEN 'reviewing' THEN 1 WHEN 'need_info' THEN 2 ELSE 3 END,
         CASE WHEN p.status IN ('pending', 'reviewing') THEN p.due_at END ASC NULLS LAST,
         p.created_at DESC
LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]platformdomain.Appeal, 0, query.Limit)
	for rows.Next() {
		item, err := scanGovernanceAppeal(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

// AppealDecisionRecord 裁决落库参数。
type AppealDecisionRecord struct {
	AppealID     int64
	Decision     string
	Note         string
	InternalNote string
	Detail       *platformdomain.PartialRelief
	AdminID      int64
	AdminName    string
	// GovernanceAppealStatus 写回状态表的摘要值；应用已被解除时为 none
	GovernanceAppealStatus string
}

// ReviewGovernanceAppeal 裁决申诉：申诉行 + 一条裁决消息 + 状态表摘要 + 案件时间线，同一事务。
// 只对进行中的申诉生效；已结案的返回 nil。
func (r *Repository) ReviewGovernanceAppeal(ctx context.Context, rec AppealDecisionRecord) (*platformdomain.Appeal, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var detail any
	if rec.Detail != nil {
		raw, _ := json.Marshal(rec.Detail)
		detail = raw
	}
	var appID int64
	var caseID *int64
	if err := tx.QueryRow(ctx, `UPDATE app_governance_appeals SET
    status = $2,
    review_admin_id = $3,
    review_admin_name = $4,
    review_note = $5,
    internal_note = $6,
    decision_detail = $7,
    reviewed_at = NOW(),
    last_message_at = NOW(),
    assignee_admin_id = COALESCE(assignee_admin_id, $3),
    assignee_name = CASE WHEN assignee_name = '' THEN $4 ELSE assignee_name END,
    updated_at = NOW()
WHERE id = $1 AND status IN `+openAppealStatuses+`
RETURNING appid, case_id`,
		rec.AppealID, rec.Decision, nullableInt64(rec.AdminID), strings.TrimSpace(rec.AdminName),
		strings.TrimSpace(rec.Note), strings.TrimSpace(rec.InternalNote), detail).Scan(&appID, &caseID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	content := strings.TrimSpace(rec.Note)
	if _, err := insertAppealMessage(ctx, tx, platformdomain.AppealMessage{
		AppealID: rec.AppealID, AppID: appID, Side: platformdomain.MessageSidePlatform, Kind: platformdomain.MessageKindDecision,
		AuthorAdminID: nullableID(rec.AdminID), AuthorName: rec.AdminName, Content: content,
	}); err != nil {
		return nil, err
	}
	if strings.TrimSpace(rec.InternalNote) != "" {
		if _, err := insertAppealMessage(ctx, tx, platformdomain.AppealMessage{
			AppealID: rec.AppealID, AppID: appID, Side: platformdomain.MessageSidePlatform, Kind: platformdomain.MessageKindMessage,
			AuthorAdminID: nullableID(rec.AdminID), AuthorName: rec.AdminName, Content: rec.InternalNote, Internal: true,
		}); err != nil {
			return nil, err
		}
	}
	summary := rec.GovernanceAppealStatus
	if summary == "" {
		summary = rec.Decision
	}
	if _, err := tx.Exec(ctx, `UPDATE app_governance_states SET appeal_status = $2, updated_at = NOW() WHERE appid = $1`, appID, summary); err != nil {
		return nil, err
	}
	if caseID != nil {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *caseID, AppID: appID, Kind: platformdomain.CaseEventAppeal,
			ActorAdminID: nullableID(rec.AdminID), ActorName: rec.AdminName, Content: content,
			Data: map[string]any{"appealId": rec.AppealID, "status": rec.Decision},
		}); err != nil {
			return nil, err
		}
	}
	appeal, err := scanGovernanceAppeal(tx.QueryRow(ctx, selectAppealSQL+` WHERE p.id = $1`, rec.AppealID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return appeal, nil
}

// WithdrawGovernanceAppeal 撤回进行中的申诉。只有本应用的管理员能撤回（服务层按应用作用域判定），
// 这里再按应用核对一次，防止拿别的应用的申诉 ID 撤回。
func (r *Repository) WithdrawGovernanceAppeal(ctx context.Context, appID, appealID int64, adminID int64, adminName string) (*platformdomain.Appeal, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var caseID *int64
	if err := tx.QueryRow(ctx, `UPDATE app_governance_appeals SET
    status = 'withdrawn', due_at = NULL, last_message_at = NOW(), updated_at = NOW()
WHERE id = $1 AND appid = $2 AND status IN `+openAppealStatuses+`
RETURNING case_id`, appealID, appID).Scan(&caseID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if _, err := insertAppealMessage(ctx, tx, platformdomain.AppealMessage{
		AppealID: appealID, AppID: appID, Side: platformdomain.MessageSideSystem, Kind: platformdomain.MessageKindStatus,
		AuthorAdminID: nullableID(adminID), AuthorName: adminName, Content: "申诉已撤回",
	}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE app_governance_states SET appeal_status = 'none', updated_at = NOW() WHERE appid = $1`, appID); err != nil {
		return nil, err
	}
	if caseID != nil {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *caseID, AppID: appID, Kind: platformdomain.CaseEventAppeal, ActorAdminID: nullableID(adminID), ActorName: adminName,
			Content: "应用撤回申诉", Data: map[string]any{"appealId": appealID, "status": platformdomain.AppealStatusWithdrawn},
		}); err != nil {
			return nil, err
		}
	}
	appeal, err := scanGovernanceAppeal(tx.QueryRow(ctx, selectAppealSQL+` WHERE p.id = $1`, appealID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return appeal, nil
}

// ClaimGovernanceAppeal 受理：待受理 → 审理中，记受理人。已被他人受理的返回 nil。
func (r *Repository) ClaimGovernanceAppeal(ctx context.Context, appealID, adminID int64, adminName string) (*platformdomain.Appeal, error) {
	return r.transitionAppeal(ctx, appealID, `UPDATE app_governance_appeals SET
    status = CASE WHEN status = 'pending' THEN 'reviewing' ELSE status END,
    assignee_admin_id = $2, assignee_name = $3, claimed_at = NOW(), updated_at = NOW()
WHERE id = $1 AND status IN `+openAppealStatuses+` AND (assignee_admin_id IS NULL OR assignee_admin_id = $2)
RETURNING appid`, []any{appealID, nullableInt64(adminID), strings.TrimSpace(adminName)},
		platformdomain.AppealMessage{Side: platformdomain.MessageSideSystem, Kind: platformdomain.MessageKindStatus,
			AuthorAdminID: nullableID(adminID), AuthorName: adminName, Content: "平台已受理申诉"})
}

// ReleaseGovernanceAppeal 放回队列：审理中 → 待受理，清受理人。只有当前受理人能放回。
func (r *Repository) ReleaseGovernanceAppeal(ctx context.Context, appealID, adminID int64, adminName string) (*platformdomain.Appeal, error) {
	return r.transitionAppeal(ctx, appealID, `UPDATE app_governance_appeals SET
    status = CASE WHEN status = 'reviewing' THEN 'pending' ELSE status END,
    assignee_admin_id = NULL, assignee_name = '', claimed_at = NULL, updated_at = NOW()
WHERE id = $1 AND status IN `+openAppealStatuses+` AND assignee_admin_id = $2
RETURNING appid`, []any{appealID, adminID},
		platformdomain.AppealMessage{Side: platformdomain.MessageSideSystem, Kind: platformdomain.MessageKindStatus,
			AuthorAdminID: nullableID(adminID), AuthorName: adminName, Content: "申诉已放回待受理队列", Internal: true})
}

func (r *Repository) transitionAppeal(ctx context.Context, appealID int64, sql string, args []any, message platformdomain.AppealMessage) (*platformdomain.Appeal, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	var appID int64
	if err := tx.QueryRow(ctx, sql, args...).Scan(&appID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	message.AppealID, message.AppID = appealID, appID
	if _, err := insertAppealMessage(ctx, tx, message); err != nil {
		return nil, err
	}
	appeal, err := scanGovernanceAppeal(tx.QueryRow(ctx, selectAppealSQL+` WHERE p.id = $1`, appealID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return appeal, nil
}

// AppealMessageRecord 追加申诉消息的落库参数。
type AppealMessageRecord struct {
	Message platformdomain.AppealMessage
	// NextStatus 非空时同时推进申诉状态（要求补充 → need_info；补充后 → pending / reviewing）
	NextStatus string
	// ResetDueAt 非 nil 时重设处理时限；ClearDueAt 为真时清空（待补充期间暂停计时）
	ResetDueAt *time.Time
	ClearDueAt bool
}

// AddGovernanceAppealMessage 追加一条申诉消息（可同时推进状态）。申诉已结案返回 nil。
func (r *Repository) AddGovernanceAppealMessage(ctx context.Context, rec AppealMessageRecord) (*platformdomain.AppealMessage, *platformdomain.Appeal, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	touch := "last_message_at = NOW(),"
	if rec.Message.Internal {
		touch = ""
	}
	var appID int64
	if err := tx.QueryRow(ctx, `UPDATE app_governance_appeals SET
    status = CASE WHEN $2::text = '' THEN status ELSE $2::text END,
    due_at = CASE WHEN $4::boolean THEN NULL WHEN $3::timestamptz IS NOT NULL THEN $3::timestamptz ELSE due_at END,
    overdue_notified_at = CASE WHEN $4::boolean OR $3::timestamptz IS NOT NULL THEN NULL ELSE overdue_notified_at END,
    `+touch+`
    updated_at = NOW()
WHERE id = $1 AND status IN `+openAppealStatuses+`
RETURNING appid`, rec.Message.AppealID, rec.NextStatus, nullableTimePtr(rec.ResetDueAt), rec.ClearDueAt).Scan(&appID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	rec.Message.AppID = appID
	saved, err := insertAppealMessage(ctx, tx, rec.Message)
	if err != nil {
		return nil, nil, err
	}
	appeal, err := scanGovernanceAppeal(tx.QueryRow(ctx, selectAppealSQL+` WHERE p.id = $1`, rec.Message.AppealID))
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	tx = nil
	return saved, appeal, nil
}

// ListGovernanceAppealMessages 申诉对话（旧的在前）。includeInternal 为假时不含内部备注。
func (r *Repository) ListGovernanceAppealMessages(ctx context.Context, appealID int64, includeInternal bool) ([]platformdomain.AppealMessage, error) {
	filter := ""
	if !includeInternal {
		filter = " AND NOT internal"
	}
	rows, err := r.pool.Query(ctx, `SELECT id, appeal_id, appid, side, kind, author_admin_id, COALESCE(author_name, ''),
    COALESCE(content, ''), COALESCE(attachments, '[]'::jsonb), internal, created_at
FROM app_governance_appeal_messages
WHERE appeal_id = $1`+filter+`
ORDER BY created_at ASC, id ASC`, appealID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.AppealMessage, 0, 8)
	for rows.Next() {
		item, err := scanAppealMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// ListOverdueGovernanceAppeals 已超时且还没提醒过的进行中申诉。
func (r *Repository) ListOverdueGovernanceAppeals(ctx context.Context, limit int) ([]platformdomain.Appeal, error) {
	rows, err := r.pool.Query(ctx, selectAppealSQL+`
WHERE p.status IN ('pending', 'reviewing') AND p.due_at IS NOT NULL AND p.due_at < NOW() AND p.overdue_notified_at IS NULL
ORDER BY p.due_at ASC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.Appeal, 0, 4)
	for rows.Next() {
		item, err := scanGovernanceAppeal(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// MarkGovernanceAppealOverdueNotified 记下超时提醒已发出（条件更新，并发巡检只有一个成功）。
func (r *Repository) MarkGovernanceAppealOverdueNotified(ctx context.Context, appealID int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE app_governance_appeals SET overdue_notified_at = NOW()
WHERE id = $1 AND overdue_notified_at IS NULL`, appealID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func insertAppealMessage(ctx context.Context, q queryExecutor, message platformdomain.AppealMessage) (*platformdomain.AppealMessage, error) {
	kind := message.Kind
	if kind == "" {
		kind = platformdomain.MessageKindMessage
	}
	return scanAppealMessage(q.QueryRow(ctx, `INSERT INTO app_governance_appeal_messages (
    appeal_id, appid, side, kind, author_admin_id, author_name, content, attachments, internal, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
RETURNING id, appeal_id, appid, side, kind, author_admin_id, COALESCE(author_name, ''),
          COALESCE(content, ''), COALESCE(attachments, '[]'::jsonb), internal, created_at`,
		message.AppealID, message.AppID, message.Side, kind, nullableInt64Ptr(message.AuthorAdminID),
		strings.TrimSpace(message.AuthorName), strings.TrimSpace(message.Content),
		marshalAttachments(message.Attachments), message.Internal))
}

// ListAppAdminIDs 列出对某应用具有角色分配的管理员（治理通知的收件人）。
func (r *Repository) ListAppAdminIDs(ctx context.Context, appID int64) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT a.admin_id
FROM admin_assignments a
JOIN admin_accounts acc ON acc.id = a.admin_id
WHERE a.appid = $1 AND acc.status = 'active'`, appID)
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

// ── 扫描辅助 ──

func marshalAttachments(items []platformdomain.Attachment) []byte {
	if items == nil {
		items = []platformdomain.Attachment{}
	}
	clean := make([]platformdomain.Attachment, 0, len(items))
	for _, item := range items {
		// URL 是读取时换算的，落库只存引用
		item.URL = ""
		clean = append(clean, item)
	}
	raw, _ := json.Marshal(clean)
	return raw
}

func unmarshalAttachments(raw []byte) []platformdomain.Attachment {
	items := []platformdomain.Attachment{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &items)
	}
	if items == nil {
		items = []platformdomain.Attachment{}
	}
	return items
}

func scanAppGovernance(row interface{ Scan(dest ...any) error }) (*platformdomain.Governance, error) {
	var item platformdomain.Governance
	var restrictions, evidence []byte
	if err := row.Scan(
		&item.AppID, &item.State, &item.Reason, &restrictions, &evidence,
		&item.StartAt, &item.EndAt, &item.OperatorAdminID, &item.OperatorName, &item.LastAction,
		&item.AppealStatus, &item.CaseID, &item.CreatedAt, &item.UpdatedAt,
		&item.AppName, &item.AppKey,
	); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(restrictions, &item.Restrictions)
	_ = json.Unmarshal(evidence, &item.Evidence)
	return &item, nil
}

func scanAppGovernanceRowOnly(row interface{ Scan(dest ...any) error }) (*platformdomain.Governance, error) {
	var item platformdomain.Governance
	var restrictions, evidence []byte
	if err := row.Scan(
		&item.AppID, &item.State, &item.Reason, &restrictions, &evidence,
		&item.StartAt, &item.EndAt, &item.OperatorAdminID, &item.OperatorName, &item.LastAction,
		&item.AppealStatus, &item.CaseID, &item.CreatedAt, &item.UpdatedAt,
	); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(restrictions, &item.Restrictions)
	_ = json.Unmarshal(evidence, &item.Evidence)
	return &item, nil
}

func scanAppGovernanceAction(row interface{ Scan(dest ...any) error }) (*platformdomain.ActionRecord, error) {
	var item platformdomain.ActionRecord
	var restrictions, evidence []byte
	if err := row.Scan(
		&item.ID, &item.AppID, &item.Action, &item.FromState, &item.ToState, &item.Reason,
		&restrictions, &evidence, &item.EndAt, &item.OperatorAdminID, &item.OperatorName,
		&item.OperatorIP, &item.RevokedSessions, &item.CaseID, &item.Note, &item.CreatedAt,
		&item.AppName, &item.AppKey,
	); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(restrictions, &item.Restrictions)
	_ = json.Unmarshal(evidence, &item.Evidence)
	return &item, nil
}

func scanAppGovernanceActionRowOnly(row interface{ Scan(dest ...any) error }) (*platformdomain.ActionRecord, error) {
	var item platformdomain.ActionRecord
	var restrictions, evidence []byte
	if err := row.Scan(
		&item.ID, &item.AppID, &item.Action, &item.FromState, &item.ToState, &item.Reason,
		&restrictions, &evidence, &item.EndAt, &item.OperatorAdminID, &item.OperatorName,
		&item.OperatorIP, &item.RevokedSessions, &item.CaseID, &item.Note, &item.CreatedAt,
	); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(restrictions, &item.Restrictions)
	_ = json.Unmarshal(evidence, &item.Evidence)
	return &item, nil
}

func scanGovernanceAppeal(row interface{ Scan(dest ...any) error }) (*platformdomain.Appeal, error) {
	var item platformdomain.Appeal
	var attachments, decision []byte
	var level int16
	if err := row.Scan(
		&item.ID, &item.AppID, &item.ActionID, &item.CaseID, &item.StateSnapshot, &item.Content, &attachments,
		&item.SubmittedByAdminID, &item.SubmittedByName, &item.Status, &level, &item.ParentAppealID,
		&item.AssigneeAdminID, &item.AssigneeName, &item.ClaimedAt, &item.DueAt,
		&item.ReviewAdminID, &item.ReviewAdminName, &item.ReviewNote, &item.InternalNote, &decision,
		&item.ReviewedAt, &item.LastMessageAt, &item.CreatedAt, &item.UpdatedAt, &item.MessageCount,
		&item.AppName, &item.AppKey,
	); err != nil {
		return nil, err
	}
	item.Level = int(level)
	item.Attachments = unmarshalAttachments(attachments)
	if len(decision) > 0 && string(decision) != "null" {
		var detail platformdomain.PartialRelief
		if json.Unmarshal(decision, &detail) == nil {
			item.Decision = &detail
		}
	}
	item.Overdue = (item.Status == platformdomain.AppealStatusPending || item.Status == platformdomain.AppealStatusReviewing) &&
		item.DueAt != nil && item.DueAt.Before(time.Now())
	return &item, nil
}

func scanAppealMessage(row interface{ Scan(dest ...any) error }) (*platformdomain.AppealMessage, error) {
	var item platformdomain.AppealMessage
	var attachments []byte
	if err := row.Scan(&item.ID, &item.AppealID, &item.AppID, &item.Side, &item.Kind, &item.AuthorAdminID,
		&item.AuthorName, &item.Content, &attachments, &item.Internal, &item.CreatedAt); err != nil {
		return nil, err
	}
	item.Attachments = unmarshalAttachments(attachments)
	return &item, nil
}

func nullableInt64Ptr(value *int64) any {
	if value == nil || *value <= 0 {
		return nil
	}
	return *value
}
