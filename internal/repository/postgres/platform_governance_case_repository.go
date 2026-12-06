package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	platformdomain "aegis/internal/domain/platform"
	"github.com/jackc/pgx/v5"
)

const governanceCaseColumns = `
c.id, c.appid, c.title, c.category, c.severity, c.status, COALESCE(c.outcome, ''), c.source, COALESCE(c.signal_key, ''),
COALESCE(c.summary, ''), COALESCE(c.public_summary, ''), c.assignee_admin_id, COALESCE(c.assignee_name, ''),
c.created_by_admin_id, COALESCE(c.created_by_name, ''), COALESCE(c.metrics_snapshot, '{}'::jsonb), c.strike_points,
COALESCE(c.close_note, ''), c.closed_at, COALESCE(c.closed_by_name, ''), c.created_at, c.updated_at,
(SELECT COUNT(*) FROM app_governance_evidence e WHERE e.case_id = c.id),
(SELECT COUNT(*) FROM app_governance_actions a WHERE a.case_id = c.id),
(SELECT COUNT(*) FROM app_governance_notices n WHERE n.case_id = c.id AND n.status IN ('open', 'submitted')),
COALESCE(app.name, ''), COALESCE(app.app_key, '')`

const selectCaseSQL = `SELECT ` + governanceCaseColumns + `
FROM app_governance_cases c
LEFT JOIN apps app ON app.id = c.appid`

// ErrGovernanceSignalCaseExists 同一应用同一信号已有未结案件。
var ErrGovernanceSignalCaseExists = errors.New("postgres: open case for signal exists")

// CreateGovernanceCase 立案 + 第一条时间线。
func (r *Repository) CreateGovernanceCase(ctx context.Context, item platformdomain.Case) (*platformdomain.Case, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	metrics, _ := json.Marshal(cloneMap(item.MetricsSnapshot))
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO app_governance_cases (
    appid, title, category, severity, status, source, signal_key, summary, public_summary,
    assignee_admin_id, assignee_name, created_by_admin_id, created_by_name, metrics_snapshot, created_at, updated_at
) VALUES ($1, $2, $3, $4, 'open', $5, $6, $7, $8, $9, $10, $11, $12, $13, NOW(), NOW())
RETURNING id`,
		item.AppID, strings.TrimSpace(item.Title), item.Category, item.Severity, item.Source, item.SignalKey,
		strings.TrimSpace(item.Summary), strings.TrimSpace(item.PublicSummary),
		nullableInt64Ptr(item.AssigneeAdminID), strings.TrimSpace(item.AssigneeName),
		nullableInt64Ptr(item.CreatedByAdminID), strings.TrimSpace(item.CreatedByName), metrics).Scan(&id); err != nil {
		if isUniqueViolation(err) {
			return nil, ErrGovernanceSignalCaseExists
		}
		return nil, err
	}
	if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
		CaseID: id, AppID: item.AppID, Kind: platformdomain.CaseEventCreated,
		ActorAdminID: item.CreatedByAdminID, ActorName: item.CreatedByName, Content: item.Title,
		Data: map[string]any{"category": item.Category, "severity": item.Severity, "source": item.Source, "signalKey": item.SignalKey},
	}); err != nil {
		return nil, err
	}
	saved, err := scanGovernanceCase(tx.QueryRow(ctx, selectCaseSQL+` WHERE c.id = $1`, id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// GetGovernanceCase 读取单个案件。
func (r *Repository) GetGovernanceCase(ctx context.Context, caseID int64) (*platformdomain.Case, error) {
	item, err := scanGovernanceCase(r.pool.QueryRow(ctx, selectCaseSQL+` WHERE c.id = $1`, caseID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// UpdateGovernanceCase 改标题、类别、严重度与说明（已结案的不改），并记时间线。
func (r *Repository) UpdateGovernanceCase(ctx context.Context, caseID int64, input platformdomain.CaseInput, actorID int64, actorName string, changes map[string]any) (*platformdomain.Case, error) {
	return r.mutateCase(ctx, caseID, `UPDATE app_governance_cases SET
    title = $2, category = $3, severity = $4, summary = $5, public_summary = $6, updated_at = NOW()
WHERE id = $1 AND status <> 'closed'
RETURNING appid`, []any{caseID, strings.TrimSpace(input.Title), input.Category, input.Severity,
		strings.TrimSpace(input.Summary), strings.TrimSpace(input.PublicSummary)},
		platformdomain.CaseEvent{Kind: platformdomain.CaseEventUpdated, ActorAdminID: nullableID(actorID), ActorName: actorName, Data: changes})
}

// AssignGovernanceCase 指定承办人（adminID 为 0 表示取消承办）。
func (r *Repository) AssignGovernanceCase(ctx context.Context, caseID, assigneeID int64, assigneeName string, actorID int64, actorName string) (*platformdomain.Case, error) {
	content := "取消承办"
	if assigneeID > 0 {
		content = "承办人：" + assigneeName
	}
	return r.mutateCase(ctx, caseID, `UPDATE app_governance_cases SET
    assignee_admin_id = $2, assignee_name = $3, updated_at = NOW()
WHERE id = $1 AND status <> 'closed'
RETURNING appid`, []any{caseID, nullableInt64(assigneeID), strings.TrimSpace(assigneeName)},
		platformdomain.CaseEvent{Kind: platformdomain.CaseEventAssigned, ActorAdminID: nullableID(actorID), ActorName: actorName,
			Content: content, Data: map[string]any{"assigneeId": assigneeID}})
}

// SetGovernanceCaseStatus 推进未结案件的状态（整改中 / 已处置 / 调查中）。
func (r *Repository) SetGovernanceCaseStatus(ctx context.Context, q queryExecutor, caseID int64, status string) error {
	if q == nil {
		q = r.pool
	}
	_, err := q.Exec(ctx, `UPDATE app_governance_cases SET status = $2, updated_at = NOW() WHERE id = $1 AND status <> 'closed'`, caseID, status)
	return err
}

// CloseGovernanceCase 结案：违规成立且记分 > 0 时同一事务写入记分。
func (r *Repository) CloseGovernanceCase(ctx context.Context, caseID int64, outcome, note string, strike *platformdomain.Strike, actorID int64, actorName string) (*platformdomain.Case, *platformdomain.Strike, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	points := 0
	if strike != nil {
		points = strike.Points
	}
	var appID int64
	if err := tx.QueryRow(ctx, `UPDATE app_governance_cases SET
    status = 'closed', outcome = $2, close_note = $3, strike_points = $4,
    closed_at = NOW(), closed_by_admin_id = $5, closed_by_name = $6, updated_at = NOW()
WHERE id = $1 AND status <> 'closed'
RETURNING appid`, caseID, outcome, strings.TrimSpace(note), points, nullableInt64(actorID), strings.TrimSpace(actorName)).Scan(&appID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	var savedStrike *platformdomain.Strike
	if strike != nil && strike.Points > 0 {
		strike.AppID = appID
		strike.CaseID = &caseID
		savedStrike, err = insertStrike(ctx, tx, *strike)
		if err != nil {
			return nil, nil, err
		}
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: caseID, AppID: appID, Kind: platformdomain.CaseEventStrike, ActorAdminID: nullableID(actorID), ActorName: actorName,
			Content: fmt.Sprintf("记 %d 分", strike.Points), Data: map[string]any{"strikeId": savedStrike.ID, "points": strike.Points},
		}); err != nil {
			return nil, nil, err
		}
	}
	if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
		CaseID: caseID, AppID: appID, Kind: platformdomain.CaseEventClosed, ActorAdminID: nullableID(actorID), ActorName: actorName,
		Content: note, Data: map[string]any{"outcome": outcome, "points": points},
	}); err != nil {
		return nil, nil, err
	}
	saved, err := scanGovernanceCase(tx.QueryRow(ctx, selectCaseSQL+` WHERE c.id = $1`, caseID))
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	tx = nil
	return saved, savedStrike, nil
}

// ReopenGovernanceCase 重新打开已结案件（不撤销结案时记的分，撤分走记分撤销）。
func (r *Repository) ReopenGovernanceCase(ctx context.Context, caseID int64, reason string, actorID int64, actorName string) (*platformdomain.Case, error) {
	return r.mutateCase(ctx, caseID, `UPDATE app_governance_cases SET
    status = 'open', outcome = '', closed_at = NULL, closed_by_admin_id = NULL, closed_by_name = '', updated_at = NOW()
WHERE id = $1 AND status = 'closed'
RETURNING appid`, []any{caseID},
		platformdomain.CaseEvent{Kind: platformdomain.CaseEventReopened, ActorAdminID: nullableID(actorID), ActorName: actorName, Content: reason})
}

// AddGovernanceCaseNote 追加一条案件备注。
func (r *Repository) AddGovernanceCaseNote(ctx context.Context, caseID, appID int64, content string, actorID int64, actorName string) (*platformdomain.CaseEvent, error) {
	if _, err := r.pool.Exec(ctx, `UPDATE app_governance_cases SET updated_at = NOW() WHERE id = $1`, caseID); err != nil {
		return nil, err
	}
	return scanCaseEvent(r.pool.QueryRow(ctx, `INSERT INTO app_governance_case_events (case_id, appid, kind, actor_admin_id, actor_name, content, data, created_at)
VALUES ($1, $2, $3, $4, $5, $6, '{}'::jsonb, NOW())
RETURNING id, case_id, appid, kind, actor_admin_id, COALESCE(actor_name, ''), COALESCE(content, ''), COALESCE(data, '{}'::jsonb), created_at`,
		caseID, appID, platformdomain.CaseEventNote, nullableInt64(actorID), strings.TrimSpace(actorName), strings.TrimSpace(content)))
}

// AddGovernanceCaseEvent 追加一条时间线（服务层的通知、计划等事件用）。
func (r *Repository) AddGovernanceCaseEvent(ctx context.Context, event platformdomain.CaseEvent) error {
	return insertCaseEvent(ctx, r.pool, event)
}

func (r *Repository) mutateCase(ctx context.Context, caseID int64, sql string, args []any, event platformdomain.CaseEvent) (*platformdomain.Case, error) {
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
	event.CaseID, event.AppID = caseID, appID
	if err := insertCaseEvent(ctx, tx, event); err != nil {
		return nil, err
	}
	saved, err := scanGovernanceCase(tx.QueryRow(ctx, selectCaseSQL+` WHERE c.id = $1`, caseID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// ListGovernanceCases 案件分页。
func (r *Repository) ListGovernanceCases(ctx context.Context, query platformdomain.CaseQuery, allowedAppIDs []int64) ([]platformdomain.Case, int64, error) {
	conditions := make([]string, 0, 8)
	args := make([]any, 0, 8)
	add := func(cond string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(cond, len(args)))
	}
	if len(allowedAppIDs) > 0 {
		add("c.appid = ANY($%d)", allowedAppIDs)
	}
	if query.AppID > 0 {
		add("c.appid = $%d", query.AppID)
	}
	if status := strings.TrimSpace(query.Status); status != "" {
		add("c.status = $%d", status)
	}
	if query.Open {
		conditions = append(conditions, "c.status <> 'closed'")
	}
	if query.Severity != "" {
		add("c.severity = $%d", query.Severity)
	}
	if query.Category != "" {
		add("c.category = $%d", query.Category)
	}
	if query.AssigneeID > 0 {
		add("c.assignee_admin_id = $%d", query.AssigneeID)
	} else if query.AssigneeID < 0 {
		conditions = append(conditions, "c.assignee_admin_id IS NULL")
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		args = append(args, "%"+keyword+"%")
		idx := len(args)
		conditions = append(conditions, fmt.Sprintf("(c.title ILIKE $%d OR c.summary ILIKE $%d OR app.name ILIKE $%d OR CAST(c.id AS TEXT) = TRIM(BOTH '%%' FROM $%d))", idx, idx, idx, idx))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_cases c LEFT JOIN apps app ON app.id = c.appid`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.Case{}, 0, nil
	}
	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := r.pool.Query(ctx, selectCaseSQL+where+fmt.Sprintf(`
ORDER BY CASE c.status WHEN 'closed' THEN 1 ELSE 0 END,
         CASE c.severity WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END,
         c.updated_at DESC
LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]platformdomain.Case, 0, query.Limit)
	for rows.Next() {
		item, err := scanGovernanceCase(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

// ListGovernanceCaseEvents 案件时间线（新的在前）。
func (r *Repository) ListGovernanceCaseEvents(ctx context.Context, caseID int64) ([]platformdomain.CaseEvent, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, case_id, appid, kind, actor_admin_id, COALESCE(actor_name, ''), COALESCE(content, ''),
    COALESCE(data, '{}'::jsonb), created_at
FROM app_governance_case_events WHERE case_id = $1
ORDER BY created_at DESC, id DESC
LIMIT 500`, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.CaseEvent, 0, 16)
	for rows.Next() {
		item, err := scanCaseEvent(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// OpenSignalCases 各应用就各信号已有的未结案件：map[appID]map[signalKey]caseID。
func (r *Repository) OpenSignalCases(ctx context.Context) (map[int64]map[string]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT appid, signal_key, id FROM app_governance_cases WHERE status <> 'closed' AND signal_key <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]int64{}
	for rows.Next() {
		var appID, id int64
		var key string
		if err := rows.Scan(&appID, &key, &id); err != nil {
			return nil, err
		}
		if out[appID] == nil {
			out[appID] = map[string]int64{}
		}
		out[appID][key] = id
	}
	return out, rows.Err()
}

// ── 证据 ──

// AddGovernanceEvidence 添加证据 + 时间线。
func (r *Repository) AddGovernanceEvidence(ctx context.Context, item platformdomain.Evidence) (*platformdomain.Evidence, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	var attachment any
	if item.Attachment != nil {
		clean := *item.Attachment
		clean.URL = ""
		raw, _ := json.Marshal(clean)
		attachment = raw
	}
	saved, err := scanEvidence(tx.QueryRow(ctx, `INSERT INTO app_governance_evidence (
    case_id, appid, kind, title, content, url, attachment, visible_to_app, created_by_admin_id, created_by_name, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW())
RETURNING `+evidenceColumns,
		item.CaseID, item.AppID, item.Kind, strings.TrimSpace(item.Title), strings.TrimSpace(item.Content),
		strings.TrimSpace(item.URL), attachment, item.VisibleToApp, nullableInt64Ptr(item.CreatedByAdminID), strings.TrimSpace(item.CreatedByName)))
	if err != nil {
		return nil, err
	}
	title := saved.Title
	if title == "" {
		title = saved.Kind
	}
	if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
		CaseID: item.CaseID, AppID: item.AppID, Kind: platformdomain.CaseEventEvidence,
		ActorAdminID: item.CreatedByAdminID, ActorName: item.CreatedByName, Content: title,
		Data: map[string]any{"evidenceId": saved.ID, "kind": saved.Kind, "visibleToApp": saved.VisibleToApp},
	}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE app_governance_cases SET updated_at = NOW() WHERE id = $1`, item.CaseID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// SetGovernanceEvidenceVisibility 切换证据对应用是否可见。
func (r *Repository) SetGovernanceEvidenceVisibility(ctx context.Context, caseID, evidenceID int64, visible bool) (*platformdomain.Evidence, error) {
	item, err := scanEvidence(r.pool.QueryRow(ctx, `UPDATE app_governance_evidence SET visible_to_app = $3
WHERE id = $1 AND case_id = $2
RETURNING `+evidenceColumns, evidenceID, caseID, visible))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// DeleteGovernanceEvidence 删除证据并在时间线留痕（证据删了，删过这件事不能消失）。
func (r *Repository) DeleteGovernanceEvidence(ctx context.Context, caseID, evidenceID int64, actorID int64, actorName string) (bool, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	var appID int64
	var kind, title string
	if err := tx.QueryRow(ctx, `DELETE FROM app_governance_evidence WHERE id = $1 AND case_id = $2 RETURNING appid, kind, COALESCE(title, '')`,
		evidenceID, caseID).Scan(&appID, &kind, &title); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if title == "" {
		title = kind
	}
	if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
		CaseID: caseID, AppID: appID, Kind: platformdomain.CaseEventEvidenceDrop, ActorAdminID: nullableID(actorID), ActorName: actorName,
		Content: title, Data: map[string]any{"evidenceId": evidenceID, "kind": kind},
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	tx = nil
	return true, nil
}

const evidenceColumns = `id, case_id, appid, kind, COALESCE(title, ''), COALESCE(content, ''), COALESCE(url, ''), attachment,
    visible_to_app, created_by_admin_id, COALESCE(created_by_name, ''), created_at`

// ListGovernanceEvidence 案件证据（新的在前）。onlyVisible 为真时只取对应用可见的。
func (r *Repository) ListGovernanceEvidence(ctx context.Context, caseIDs []int64, onlyVisible bool) ([]platformdomain.Evidence, error) {
	if len(caseIDs) == 0 {
		return []platformdomain.Evidence{}, nil
	}
	filter := ""
	if onlyVisible {
		filter = " AND visible_to_app"
	}
	rows, err := r.pool.Query(ctx, `SELECT `+evidenceColumns+`
FROM app_governance_evidence WHERE case_id = ANY($1)`+filter+`
ORDER BY created_at DESC, id DESC`, caseIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.Evidence, 0, 8)
	for rows.Next() {
		item, err := scanEvidence(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// ── 扫描 ──

func insertCaseEvent(ctx context.Context, q queryExecutor, event platformdomain.CaseEvent) error {
	data, _ := json.Marshal(cloneMap(event.Data))
	_, err := q.Exec(ctx, `INSERT INTO app_governance_case_events (case_id, appid, kind, actor_admin_id, actor_name, content, data, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())`,
		event.CaseID, event.AppID, event.Kind, nullableInt64Ptr(event.ActorAdminID), strings.TrimSpace(event.ActorName),
		strings.TrimSpace(event.Content), data)
	return err
}

func scanGovernanceCase(row interface{ Scan(dest ...any) error }) (*platformdomain.Case, error) {
	var item platformdomain.Case
	var metrics []byte
	if err := row.Scan(
		&item.ID, &item.AppID, &item.Title, &item.Category, &item.Severity, &item.Status, &item.Outcome, &item.Source, &item.SignalKey,
		&item.Summary, &item.PublicSummary, &item.AssigneeAdminID, &item.AssigneeName,
		&item.CreatedByAdminID, &item.CreatedByName, &metrics, &item.StrikePoints,
		&item.CloseNote, &item.ClosedAt, &item.ClosedByName, &item.CreatedAt, &item.UpdatedAt,
		&item.EvidenceCount, &item.ActionCount, &item.OpenNotices,
		&item.AppName, &item.AppKey,
	); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(metrics, &item.MetricsSnapshot)
	return &item, nil
}

func scanCaseEvent(row interface{ Scan(dest ...any) error }) (*platformdomain.CaseEvent, error) {
	var item platformdomain.CaseEvent
	var data []byte
	if err := row.Scan(&item.ID, &item.CaseID, &item.AppID, &item.Kind, &item.ActorAdminID, &item.ActorName,
		&item.Content, &data, &item.CreatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(data, &item.Data)
	return &item, nil
}

func scanEvidence(row interface{ Scan(dest ...any) error }) (*platformdomain.Evidence, error) {
	var item platformdomain.Evidence
	var attachment []byte
	if err := row.Scan(&item.ID, &item.CaseID, &item.AppID, &item.Kind, &item.Title, &item.Content, &item.URL, &attachment,
		&item.VisibleToApp, &item.CreatedByAdminID, &item.CreatedByName, &item.CreatedAt); err != nil {
		return nil, err
	}
	if len(attachment) > 0 && string(attachment) != "null" {
		var value platformdomain.Attachment
		if json.Unmarshal(attachment, &value) == nil {
			item.Attachment = &value
		}
	}
	return &item, nil
}
