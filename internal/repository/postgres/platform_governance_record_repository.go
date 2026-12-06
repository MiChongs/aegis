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

// 违规记分、计划治理、关注档案、治理总览与应用指标。

// ── 违规记分 ──

const strikeColumns = `s.id, s.appid, s.case_id, s.points, s.category, s.severity, COALESCE(s.reason, ''), s.expires_at, s.revoked_at,
    COALESCE(s.revoked_by_name, ''), COALESCE(s.revoke_reason, ''), s.created_by_admin_id, COALESCE(s.created_by_name, ''), s.created_at,
    COALESCE(app.name, ''), COALESCE(app.app_key, '')`

const selectStrikeSQL = `SELECT ` + strikeColumns + `
FROM app_governance_strikes s
LEFT JOIN apps app ON app.id = s.appid`

func insertStrike(ctx context.Context, q queryExecutor, item platformdomain.Strike) (*platformdomain.Strike, error) {
	var id int64
	if err := q.QueryRow(ctx, `INSERT INTO app_governance_strikes (
    appid, case_id, points, category, severity, reason, expires_at, created_by_admin_id, created_by_name, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
RETURNING id`, item.AppID, nullableInt64Ptr(item.CaseID), item.Points, item.Category, item.Severity,
		strings.TrimSpace(item.Reason), item.ExpiresAt, nullableInt64Ptr(item.CreatedByAdminID), strings.TrimSpace(item.CreatedByName)).Scan(&id); err != nil {
		return nil, err
	}
	return scanStrike(q.QueryRow(ctx, selectStrikeSQL+` WHERE s.id = $1`, id))
}

// CreateGovernanceStrike 手动记分；挂了案件时记一条时间线。
func (r *Repository) CreateGovernanceStrike(ctx context.Context, item platformdomain.Strike) (*platformdomain.Strike, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	saved, err := insertStrike(ctx, tx, item)
	if err != nil {
		return nil, err
	}
	if item.CaseID != nil {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *item.CaseID, AppID: item.AppID, Kind: platformdomain.CaseEventStrike, ActorAdminID: item.CreatedByAdminID,
			ActorName: item.CreatedByName, Content: fmt.Sprintf("记 %d 分：%s", item.Points, item.Reason),
			Data: map[string]any{"strikeId": saved.ID, "points": item.Points},
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// RevokeGovernanceStrike 撤销一条记分（已撤销的返回 nil）。
func (r *Repository) RevokeGovernanceStrike(ctx context.Context, strikeID int64, reason string, actorID int64, actorName string) (*platformdomain.Strike, error) {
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
	var caseID *int64
	var points int
	if err := tx.QueryRow(ctx, `UPDATE app_governance_strikes SET
    revoked_at = NOW(), revoked_by_admin_id = $2, revoked_by_name = $3, revoke_reason = $4
WHERE id = $1 AND revoked_at IS NULL
RETURNING appid, case_id, points`, strikeID, nullableInt64(actorID), strings.TrimSpace(actorName), strings.TrimSpace(reason)).
		Scan(&appID, &caseID, &points); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if caseID != nil {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *caseID, AppID: appID, Kind: platformdomain.CaseEventStrike, ActorAdminID: nullableID(actorID), ActorName: actorName,
			Content: fmt.Sprintf("撤销 %d 分：%s", points, reason), Data: map[string]any{"strikeId": strikeID, "revoked": true},
		}); err != nil {
			return nil, err
		}
	}
	saved, err := scanStrike(tx.QueryRow(ctx, selectStrikeSQL+` WHERE s.id = $1`, strikeID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// GetGovernanceStrike 读取一条记分。
func (r *Repository) GetGovernanceStrike(ctx context.Context, strikeID int64) (*platformdomain.Strike, error) {
	item, err := scanStrike(r.pool.QueryRow(ctx, selectStrikeSQL+` WHERE s.id = $1`, strikeID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// ListGovernanceStrikes 记分分页。
func (r *Repository) ListGovernanceStrikes(ctx context.Context, query platformdomain.StrikeQuery, allowedAppIDs []int64) ([]platformdomain.Strike, int64, error) {
	conditions := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if len(allowedAppIDs) > 0 {
		args = append(args, allowedAppIDs)
		conditions = append(conditions, fmt.Sprintf("s.appid = ANY($%d)", len(args)))
	}
	if query.AppID > 0 {
		args = append(args, query.AppID)
		conditions = append(conditions, fmt.Sprintf("s.appid = $%d", len(args)))
	}
	if query.Active {
		conditions = append(conditions, "s.revoked_at IS NULL AND s.expires_at > NOW()")
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_strikes s`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.Strike{}, 0, nil
	}
	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := r.pool.Query(ctx, selectStrikeSQL+where+fmt.Sprintf(`
ORDER BY s.created_at DESC, s.id DESC
LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]platformdomain.Strike, 0, query.Limit)
	for rows.Next() {
		item, err := scanStrike(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func scanStrike(row interface{ Scan(dest ...any) error }) (*platformdomain.Strike, error) {
	var item platformdomain.Strike
	if err := row.Scan(&item.ID, &item.AppID, &item.CaseID, &item.Points, &item.Category, &item.Severity, &item.Reason,
		&item.ExpiresAt, &item.RevokedAt, &item.RevokedByName, &item.RevokeReason, &item.CreatedByAdminID, &item.CreatedByName,
		&item.CreatedAt, &item.AppName, &item.AppKey); err != nil {
		return nil, err
	}
	item.Active = platformdomain.StrikeActive(item, time.Now())
	return &item, nil
}

// ── 计划治理 ──

const scheduleColumns = `sc.id, sc.appid, sc.case_id, sc.input, sc.execute_at, sc.status, COALESCE(sc.error, ''), sc.executed_action_id,
    sc.executed_at, sc.actor_can_danger, sc.created_by_admin_id, COALESCE(sc.created_by_name, ''), COALESCE(sc.cancelled_by_name, ''),
    COALESCE(sc.cancel_reason, ''), sc.created_at, sc.updated_at, COALESCE(app.name, ''), COALESCE(app.app_key, '')`

const selectScheduleSQL = `SELECT ` + scheduleColumns + `
FROM app_governance_schedules sc
LEFT JOIN apps app ON app.id = sc.appid`

// CreateGovernanceSchedule 预约一次治理动作。
func (r *Repository) CreateGovernanceSchedule(ctx context.Context, item platformdomain.Schedule) (*platformdomain.Schedule, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	input, _ := json.Marshal(item.Input)
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO app_governance_schedules (
    appid, case_id, input, execute_at, status, actor_can_danger, created_by_admin_id, created_by_name, created_at, updated_at
) VALUES ($1, $2, $3, $4, 'pending', $5, $6, $7, NOW(), NOW())
RETURNING id`, item.AppID, nullableInt64Ptr(item.CaseID), input, item.ExecuteAt, item.ActorCanDanger,
		nullableInt64Ptr(item.CreatedByAdminID), strings.TrimSpace(item.CreatedByName)).Scan(&id); err != nil {
		return nil, err
	}
	if item.CaseID != nil {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *item.CaseID, AppID: item.AppID, Kind: platformdomain.CaseEventSchedule, ActorAdminID: item.CreatedByAdminID,
			ActorName: item.CreatedByName, Content: item.Input.Reason,
			Data: map[string]any{"scheduleId": id, "action": item.Input.Action, "executeAt": item.ExecuteAt},
		}); err != nil {
			return nil, err
		}
	}
	saved, err := scanSchedule(tx.QueryRow(ctx, selectScheduleSQL+` WHERE sc.id = $1`, id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// CancelGovernanceSchedule 取消待执行的计划。
func (r *Repository) CancelGovernanceSchedule(ctx context.Context, scheduleID int64, reason, actorName string) (*platformdomain.Schedule, error) {
	item, err := scanSchedule(r.pool.QueryRow(ctx, `WITH updated AS (
    UPDATE app_governance_schedules SET status = 'cancelled', cancelled_by_name = $2, cancel_reason = $3, updated_at = NOW()
    WHERE id = $1 AND status = 'pending'
    RETURNING *
)
SELECT `+strings.ReplaceAll(scheduleColumns, "sc.", "updated.")+`
FROM updated LEFT JOIN apps app ON app.id = updated.appid`, scheduleID, strings.TrimSpace(actorName), strings.TrimSpace(reason)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// GetGovernanceSchedule 读取一条计划。
func (r *Repository) GetGovernanceSchedule(ctx context.Context, scheduleID int64) (*platformdomain.Schedule, error) {
	item, err := scanSchedule(r.pool.QueryRow(ctx, selectScheduleSQL+` WHERE sc.id = $1`, scheduleID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// ListGovernanceSchedules 计划分页（待执行的按执行时刻在前）。
func (r *Repository) ListGovernanceSchedules(ctx context.Context, query platformdomain.ScheduleQuery, allowedAppIDs []int64) ([]platformdomain.Schedule, int64, error) {
	conditions := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if len(allowedAppIDs) > 0 {
		args = append(args, allowedAppIDs)
		conditions = append(conditions, fmt.Sprintf("sc.appid = ANY($%d)", len(args)))
	}
	if query.AppID > 0 {
		args = append(args, query.AppID)
		conditions = append(conditions, fmt.Sprintf("sc.appid = $%d", len(args)))
	}
	if query.Status != "" {
		args = append(args, query.Status)
		conditions = append(conditions, fmt.Sprintf("sc.status = $%d", len(args)))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_schedules sc`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.Schedule{}, 0, nil
	}
	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := r.pool.Query(ctx, selectScheduleSQL+where+fmt.Sprintf(`
ORDER BY CASE sc.status WHEN 'pending' THEN 0 ELSE 1 END,
         CASE WHEN sc.status = 'pending' THEN sc.execute_at END ASC,
         sc.updated_at DESC
LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]platformdomain.Schedule, 0, query.Limit)
	for rows.Next() {
		item, err := scanSchedule(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

// ScheduleOutcome 一条计划的执行结果。
type ScheduleOutcome struct {
	ActionID *int64
	Error    string
}

// ProcessDueGovernanceSchedules 认领到点的计划逐条执行（SKIP LOCKED，多实例不重复）。
func (r *Repository) ProcessDueGovernanceSchedules(ctx context.Context, limit int, execute func(platformdomain.Schedule) ScheduleOutcome) ([]platformdomain.Schedule, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	rows, err := tx.Query(ctx, selectScheduleSQL+`
WHERE sc.status = 'pending' AND sc.execute_at <= NOW()
ORDER BY sc.execute_at ASC
LIMIT $1
FOR UPDATE OF sc SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	due := make([]platformdomain.Schedule, 0, limit)
	for rows.Next() {
		item, err := scanSchedule(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, *item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	done := make([]platformdomain.Schedule, 0, len(due))
	for _, item := range due {
		outcome := execute(item)
		status := platformdomain.ScheduleStatusExecuted
		if outcome.ActionID == nil {
			status = platformdomain.ScheduleStatusFailed
		}
		if _, err := tx.Exec(ctx, `UPDATE app_governance_schedules SET
    status = $2, executed_action_id = $3, error = $4, executed_at = NOW(), updated_at = NOW()
WHERE id = $1`, item.ID, status, nullableInt64Ptr(outcome.ActionID), outcome.Error); err != nil {
			return nil, err
		}
		item.Status, item.ExecutedActionID, item.Error = status, outcome.ActionID, outcome.Error
		done = append(done, item)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return done, nil
}

func scanSchedule(row interface{ Scan(dest ...any) error }) (*platformdomain.Schedule, error) {
	var item platformdomain.Schedule
	var input []byte
	if err := row.Scan(&item.ID, &item.AppID, &item.CaseID, &input, &item.ExecuteAt, &item.Status, &item.Error, &item.ExecutedActionID,
		&item.ExecutedAt, &item.ActorCanDanger, &item.CreatedByAdminID, &item.CreatedByName, &item.CancelledByName,
		&item.CancelReason, &item.CreatedAt, &item.UpdatedAt, &item.AppName, &item.AppKey); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(input, &item.Input)
	return &item, nil
}

// ── 关注档案 ──

// GetGovernanceProfile 读取应用的平台侧档案；没有记录返回空档案。
func (r *Repository) GetGovernanceProfile(ctx context.Context, appID int64) (*platformdomain.Profile, error) {
	item := platformdomain.Profile{AppID: appID, Tags: []string{}}
	var updatedAt time.Time
	err := r.pool.QueryRow(ctx, `SELECT watched, COALESCE(watch_reason, ''), COALESCE(tags, '{}'), COALESCE(note, ''),
    COALESCE(updated_by_name, ''), updated_at
FROM app_governance_profiles WHERE appid = $1`, appID).Scan(&item.Watched, &item.WatchReason, &item.Tags, &item.Note,
		&item.UpdatedByName, &updatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &item, nil
		}
		return nil, err
	}
	item.UpdatedAt = &updatedAt
	if item.Tags == nil {
		item.Tags = []string{}
	}
	return &item, nil
}

// UpsertGovernanceProfile 保存应用的平台侧档案。
func (r *Repository) UpsertGovernanceProfile(ctx context.Context, item platformdomain.Profile, actorID int64, actorName string) (*platformdomain.Profile, error) {
	tags := item.Tags
	if tags == nil {
		tags = []string{}
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO app_governance_profiles (appid, watched, watch_reason, tags, note, updated_by_admin_id, updated_by_name, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
ON CONFLICT (appid) DO UPDATE SET
    watched = EXCLUDED.watched, watch_reason = EXCLUDED.watch_reason, tags = EXCLUDED.tags, note = EXCLUDED.note,
    updated_by_admin_id = EXCLUDED.updated_by_admin_id, updated_by_name = EXCLUDED.updated_by_name, updated_at = NOW()`,
		item.AppID, item.Watched, strings.TrimSpace(item.WatchReason), tags, strings.TrimSpace(item.Note),
		nullableInt64(actorID), strings.TrimSpace(actorName)); err != nil {
		return nil, err
	}
	return r.GetGovernanceProfile(ctx, item.AppID)
}

// ListGovernanceTags 全部标签与使用它的应用数（多的在前）。
func (r *Repository) ListGovernanceTags(ctx context.Context, allowedAppIDs []int64) ([]platformdomain.TagCount, error) {
	scope, args := "", []any{}
	if len(allowedAppIDs) > 0 {
		scope = " WHERE appid = ANY($1)"
		args = append(args, allowedAppIDs)
	}
	rows, err := r.pool.Query(ctx, `SELECT tag, COUNT(*) FROM app_governance_profiles, UNNEST(tags) AS tag`+scope+`
GROUP BY tag ORDER BY COUNT(*) DESC, tag ASC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.TagCount, 0, 8)
	for rows.Next() {
		var item platformdomain.TagCount
		if err := rows.Scan(&item.Tag, &item.Count); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ── 治理总览 ──

func scopeArgs(allowedAppIDs []int64, column string) (string, []any) {
	if len(allowedAppIDs) == 0 {
		return "", []any{}
	}
	return " AND " + column + " = ANY($1)", []any{allowedAppIDs}
}

// GovernanceCaseStats 案件统计。
func (r *Repository) GovernanceCaseStats(ctx context.Context, allowedAppIDs []int64, adminID int64) (*platformdomain.CaseStats, error) {
	scope, args := scopeArgs(allowedAppIDs, "appid")
	stats := platformdomain.CaseStats{BySeverity: map[string]int64{}, ByCategory: map[string]int64{}}
	adminArg := len(args) + 1
	args = append(args, adminID)
	if err := r.pool.QueryRow(ctx, fmt.Sprintf(`SELECT
    COUNT(*) FILTER (WHERE status = 'open'),
    COUNT(*) FILTER (WHERE status = 'rectifying'),
    COUNT(*) FILTER (WHERE status = 'enforced'),
    COUNT(*) FILTER (WHERE status = 'closed' AND closed_at >= NOW() - INTERVAL '30 day'),
    COUNT(*) FILTER (WHERE status <> 'closed' AND assignee_admin_id = $%d),
    COUNT(*) FILTER (WHERE status <> 'closed' AND assignee_admin_id IS NULL)
FROM app_governance_cases WHERE TRUE`+scope, adminArg), args...).Scan(
		&stats.Open, &stats.Rectifying, &stats.Enforced, &stats.ClosedLast30d, &stats.MineOpen, &stats.UnassignedOpen); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT 's' AS dim, severity, COUNT(*) FROM app_governance_cases WHERE status <> 'closed'`+scope+` GROUP BY severity
UNION ALL
SELECT 'c', category, COUNT(*) FROM app_governance_cases WHERE status <> 'closed'`+scope+` GROUP BY category`, args[:len(args)-1]...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var dim, key string
		var count int64
		if err := rows.Scan(&dim, &key, &count); err != nil {
			return nil, err
		}
		if dim == "s" {
			stats.BySeverity[key] = count
		} else {
			stats.ByCategory[key] = count
		}
	}
	return &stats, rows.Err()
}

// GovernanceAppealStats 申诉统计。
func (r *Repository) GovernanceAppealStats(ctx context.Context, allowedAppIDs []int64, adminID int64) (*platformdomain.AppealStats, error) {
	scope, args := scopeArgs(allowedAppIDs, "appid")
	stats := platformdomain.AppealStats{DecidedLast30d: map[string]int64{}}
	adminArg := len(args) + 1
	args = append(args, adminID)
	var avg *float64
	if err := r.pool.QueryRow(ctx, fmt.Sprintf(`SELECT
    COUNT(*) FILTER (WHERE status = 'pending'),
    COUNT(*) FILTER (WHERE status = 'reviewing'),
    COUNT(*) FILTER (WHERE status = 'need_info'),
    COUNT(*) FILTER (WHERE status IN ('pending', 'reviewing') AND due_at IS NOT NULL AND due_at < NOW()),
    COUNT(*) FILTER (WHERE status IN `+openAppealStatuses+` AND assignee_admin_id = $%d),
    AVG(EXTRACT(EPOCH FROM (reviewed_at - created_at)) / 3600)
        FILTER (WHERE reviewed_at IS NOT NULL AND reviewed_at >= NOW() - INTERVAL '30 day')
FROM app_governance_appeals WHERE TRUE`+scope, adminArg), args...).Scan(
		&stats.Pending, &stats.Reviewing, &stats.NeedInfo, &stats.Overdue, &stats.MineOpen, &avg); err != nil {
		return nil, err
	}
	if avg != nil {
		stats.AvgHandleHours = float64(int(*avg*10+0.5)) / 10
	}
	rows, err := r.pool.Query(ctx, `SELECT status, COUNT(*) FROM app_governance_appeals
WHERE reviewed_at IS NOT NULL AND reviewed_at >= NOW() - INTERVAL '30 day'`+scope+` GROUP BY status`, args[:len(args)-1]...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		stats.DecidedLast30d[status] = count
	}
	return &stats, rows.Err()
}

// GovernanceNoticeStats 整改通知统计。
func (r *Repository) GovernanceNoticeStats(ctx context.Context, allowedAppIDs []int64) (*platformdomain.NoticeStats, error) {
	scope, args := scopeArgs(allowedAppIDs, "appid")
	var stats platformdomain.NoticeStats
	err := r.pool.QueryRow(ctx, `SELECT
    COUNT(*) FILTER (WHERE status = 'open'),
    COUNT(*) FILTER (WHERE status = 'submitted'),
    COUNT(*) FILTER (WHERE status = 'open' AND deadline_at > NOW() AND deadline_at <= NOW() + INTERVAL '48 hour'),
    COUNT(*) FILTER (WHERE status = 'overdue' OR (status = 'open' AND deadline_at <= NOW())),
    COUNT(*) FILTER (WHERE status = 'escalated' AND resolved_at >= NOW() - INTERVAL '30 day')
FROM app_governance_notices WHERE TRUE`+scope, args...).Scan(&stats.Open, &stats.Submitted, &stats.DueSoon, &stats.Overdue, &stats.Escalated)
	if err != nil {
		return nil, err
	}
	return &stats, nil
}

// GovernanceTrend 近 days 天每天的加重动作、减轻动作与新申诉数，按 tz 分日、补 0。
func (r *Repository) GovernanceTrend(ctx context.Context, allowedAppIDs []int64, days int, tz string) ([]platformdomain.TrendPoint, error) {
	scope, args := scopeArgs(allowedAppIDs, "appid")
	base := len(args)
	args = append(args, tz, days,
		[]string{platformdomain.ActionRestrict, platformdomain.ActionFreeze, platformdomain.ActionSuspend, platformdomain.ActionBan, platformdomain.ActionArchive, platformdomain.ActionEscalate},
		[]string{platformdomain.ActionRestore, platformdomain.ActionExpire, platformdomain.ActionAppealApproved, platformdomain.ActionAppealPartial})
	tzArg, daysArg, punArg, relArg := base+1, base+2, base+3, base+4
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`WITH days AS (
    SELECT generate_series((NOW() AT TIME ZONE $%[1]d)::date - ($%[2]d - 1), (NOW() AT TIME ZONE $%[1]d)::date, INTERVAL '1 day')::date AS day
), acts AS (
    SELECT (created_at AT TIME ZONE $%[1]d)::date AS day,
           COUNT(*) FILTER (WHERE action = ANY($%[3]d)) AS punitive,
           COUNT(*) FILTER (WHERE action = ANY($%[4]d)) AS relief
    FROM app_governance_actions
    WHERE created_at >= NOW() - make_interval(days => $%[2]d + 1)`+scope+`
    GROUP BY 1
), appeals AS (
    SELECT (created_at AT TIME ZONE $%[1]d)::date AS day, COUNT(*) AS cnt
    FROM app_governance_appeals
    WHERE created_at >= NOW() - make_interval(days => $%[2]d + 1)`+scope+`
    GROUP BY 1
)
SELECT to_char(d.day, 'YYYY-MM-DD'), COALESCE(a.punitive, 0), COALESCE(a.relief, 0), COALESCE(p.cnt, 0)
FROM days d
LEFT JOIN acts a ON a.day = d.day
LEFT JOIN appeals p ON p.day = d.day
ORDER BY d.day ASC`, tzArg, daysArg, punArg, relArg), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.TrendPoint, 0, days)
	for rows.Next() {
		var item platformdomain.TrendPoint
		if err := rows.Scan(&item.Date, &item.Punitive, &item.Relief, &item.Appeals); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GovernanceExpiring 7 天内到期的治理（最早的在前）。
func (r *Repository) GovernanceExpiring(ctx context.Context, allowedAppIDs []int64, limit int) ([]platformdomain.Governance, error) {
	scope, args := scopeArgs(allowedAppIDs, "g.appid")
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`SELECT `+appGovernanceColumns+`, COALESCE(app.name, ''), COALESCE(app.app_key, '')
FROM app_governance_states g
LEFT JOIN apps app ON app.id = g.appid
WHERE g.state <> 'active' AND g.end_at IS NOT NULL AND g.end_at <= NOW() + INTERVAL '7 day'`+scope+`
ORDER BY g.end_at ASC
LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.Governance, 0, limit)
	for rows.Next() {
		item, err := scanAppGovernance(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GovernanceLowCredit 有效记分最多的应用。
func (r *Repository) GovernanceLowCredit(ctx context.Context, allowedAppIDs []int64, limit int) ([]platformdomain.CreditRankEntry, error) {
	scope, args := scopeArgs(allowedAppIDs, "s.appid")
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`SELECT s.appid, COALESCE(app.name, ''), COALESCE(app.app_key, ''), COALESCE(g.state, 'active'), SUM(s.points)
FROM app_governance_strikes s
JOIN apps app ON app.id = s.appid
LEFT JOIN app_governance_states g ON g.appid = s.appid
WHERE s.revoked_at IS NULL AND s.expires_at > NOW()`+scope+`
GROUP BY s.appid, app.name, app.app_key, g.state
ORDER BY SUM(s.points) DESC, s.appid ASC
LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.CreditRankEntry, 0, limit)
	for rows.Next() {
		var item platformdomain.CreditRankEntry
		if err := rows.Scan(&item.AppID, &item.AppName, &item.AppKey, &item.State, &item.ActivePoints); err != nil {
			return nil, err
		}
		item.Score = platformdomain.CreditScore(item.ActivePoints)
		items = append(items, item)
	}
	return items, rows.Err()
}

// CountWatchedGovernanceApps 关注名单里的应用数。
func (r *Repository) CountWatchedGovernanceApps(ctx context.Context, allowedAppIDs []int64) (int64, error) {
	scope, args := scopeArgs(allowedAppIDs, "appid")
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_profiles WHERE watched`+scope, args...).Scan(&count)
	return count, err
}

// ListGovernanceAppMetrics 计算异常信号用的应用指标。appID > 0 时只取这一个。
func (r *Repository) ListGovernanceAppMetrics(ctx context.Context, allowedAppIDs []int64, appID int64) ([]platformdomain.AppMetrics, error) {
	conditions := []string{}
	args := []any{}
	if len(allowedAppIDs) > 0 {
		args = append(args, allowedAppIDs)
		conditions = append(conditions, fmt.Sprintf("app.id = ANY($%d)", len(args)))
	}
	if appID > 0 {
		args = append(args, appID)
		conditions = append(conditions, fmt.Sprintf("app.id = $%d", len(args)))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	rows, err := r.pool.Query(ctx, `SELECT app.id, app.name, COALESCE(app.app_key, ''), COALESCE(g.state, 'active'),
    COALESCE(u.total, 0), COALESCE(u.banned, 0), COALESCE(u.today, 0), COALESCE(u.prev7, 0),
    COALESCE(l.success, 0), COALESCE(l.failure, 0),
    COALESCE(o.paid, 0), COALESCE(rf.refunded, 0)
FROM apps app
LEFT JOIN app_governance_states g ON g.appid = app.id
LEFT JOIN LATERAL (
    SELECT COUNT(*) AS total,
           COUNT(*) FILTER (WHERE enabled = false OR (disabled_end_time IS NOT NULL AND disabled_end_time > NOW())) AS banned,
           COUNT(*) FILTER (WHERE created_at >= date_trunc('day', NOW())) AS today,
           COUNT(*) FILTER (WHERE created_at >= date_trunc('day', NOW()) - INTERVAL '7 day' AND created_at < date_trunc('day', NOW())) AS prev7
    FROM users WHERE users.appid = app.id
) u ON TRUE
LEFT JOIN LATERAL (
    SELECT COUNT(*) FILTER (WHERE status = 'success') AS success,
           COUNT(*) FILTER (WHERE status <> 'success') AS failure
    FROM login_audit_logs WHERE login_audit_logs.appid = app.id AND created_at >= date_trunc('day', NOW())
) l ON TRUE
LEFT JOIN LATERAL (
    SELECT COUNT(*) AS paid FROM payment_orders
    WHERE payment_orders.appid = app.id AND paid_at IS NOT NULL AND paid_at >= NOW() - INTERVAL '30 day'
) o ON TRUE
LEFT JOIN LATERAL (
    SELECT COUNT(DISTINCT order_id) AS refunded FROM payment_refunds
    WHERE payment_refunds.appid = app.id AND status = 'success' AND COALESCE(refunded_at, created_at) >= NOW() - INTERVAL '30 day'
) rf ON TRUE`+where+`
ORDER BY app.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.AppMetrics, 0, 16)
	for rows.Next() {
		var item platformdomain.AppMetrics
		if err := rows.Scan(&item.AppID, &item.AppName, &item.AppKey, &item.State, &item.TotalUsers, &item.BannedUsers,
			&item.NewUsersToday, &item.NewUsersPrev7, &item.LoginSuccessToday, &item.LoginFailureToday,
			&item.PaidOrders30d, &item.RefundedOrders30d); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
