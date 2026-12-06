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

const govNoticeColumns = `n.id, n.appid, n.case_id, n.title, COALESCE(n.content, ''), n.deadline_at, n.status, n.escalation,
    n.escalated_action_id, COALESCE(n.escalation_error, ''), n.issued_by_admin_id, COALESCE(n.issued_by_name, ''),
    n.resolved_at, n.created_at, n.updated_at, COALESCE(app.name, ''), COALESCE(app.app_key, '')`

const selectNoticeSQL = `SELECT ` + govNoticeColumns + `
FROM app_governance_notices n
LEFT JOIN apps app ON app.id = n.appid`

// CreateGovernanceNotice 下发整改通知：通知 + 逐条要求 + 案件推进到「整改中」，同一事务。
func (r *Repository) CreateGovernanceNotice(ctx context.Context, notice platformdomain.Notice, requirements []string) (*platformdomain.Notice, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var escalation any
	if notice.Escalation != nil {
		raw, _ := json.Marshal(notice.Escalation)
		escalation = raw
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO app_governance_notices (
    appid, case_id, title, content, deadline_at, status, escalation, issued_by_admin_id, issued_by_name, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, 'open', $6, $7, $8, NOW(), NOW())
RETURNING id`, notice.AppID, nullableInt64Ptr(notice.CaseID), strings.TrimSpace(notice.Title), strings.TrimSpace(notice.Content),
		notice.DeadlineAt, escalation, nullableInt64Ptr(notice.IssuedByAdminID), strings.TrimSpace(notice.IssuedByName)).Scan(&id); err != nil {
		return nil, err
	}
	for i, requirement := range requirements {
		if _, err := tx.Exec(ctx, `INSERT INTO app_governance_notice_items (notice_id, seq, requirement, status)
VALUES ($1, $2, $3, 'pending')`, id, i+1, strings.TrimSpace(requirement)); err != nil {
			return nil, err
		}
	}
	if notice.CaseID != nil {
		if err := r.SetGovernanceCaseStatus(ctx, tx, *notice.CaseID, platformdomain.CaseStatusRectifying); err != nil {
			return nil, err
		}
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *notice.CaseID, AppID: notice.AppID, Kind: platformdomain.CaseEventNotice,
			ActorAdminID: notice.IssuedByAdminID, ActorName: notice.IssuedByName, Content: notice.Title,
			Data: map[string]any{"noticeId": id, "deadlineAt": notice.DeadlineAt, "items": len(requirements)},
		}); err != nil {
			return nil, err
		}
	}
	saved, err := loadNotice(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// GetGovernanceNotice 读取整改通知（含条目）。
func (r *Repository) GetGovernanceNotice(ctx context.Context, noticeID int64) (*platformdomain.Notice, error) {
	item, err := loadNotice(ctx, r.pool, noticeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// ListGovernanceNotices 整改通知分页（含条目）。
func (r *Repository) ListGovernanceNotices(ctx context.Context, query platformdomain.NoticeQuery, allowedAppIDs []int64) ([]platformdomain.Notice, int64, error) {
	conditions := make([]string, 0, 6)
	args := make([]any, 0, 6)
	add := func(cond string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(cond, len(args)))
	}
	if len(allowedAppIDs) > 0 {
		add("n.appid = ANY($%d)", allowedAppIDs)
	}
	if query.AppID > 0 {
		add("n.appid = $%d", query.AppID)
	}
	if query.CaseID > 0 {
		add("n.case_id = $%d", query.CaseID)
	}
	if query.Status != "" {
		add("n.status = $%d", query.Status)
	}
	if query.Open {
		conditions = append(conditions, "n.status IN ('open', 'submitted')")
	}
	if query.Overdue {
		conditions = append(conditions, "n.status IN ('open', 'overdue') AND n.deadline_at < NOW()")
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_governance_notices n`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []platformdomain.Notice{}, 0, nil
	}
	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := r.pool.Query(ctx, selectNoticeSQL+where+fmt.Sprintf(`
ORDER BY CASE n.status WHEN 'submitted' THEN 0 WHEN 'open' THEN 1 WHEN 'overdue' THEN 2 ELSE 3 END, n.deadline_at ASC, n.id DESC
LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	items := make([]platformdomain.Notice, 0, query.Limit)
	for rows.Next() {
		item, err := scanGovNotice(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, *item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := attachNoticeItems(ctx, r.pool, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// NoticeResponseRecord 应用答复的落库参数。
type NoticeResponseRecord struct {
	AppID     int64
	NoticeID  int64
	Items     []platformdomain.NoticeItemResponse
	AdminID   int64
	AdminName string
}

// RespondGovernanceNotice 应用逐条答复。只有待整改、待验收、逾期（未升级）的通知能答复；
// 已通过的条目不能再改。返回 nil 表示通知不存在或不能答复。
func (r *Repository) RespondGovernanceNotice(ctx context.Context, rec NoticeResponseRecord) (*platformdomain.Notice, error) {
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
	if err := tx.QueryRow(ctx, `SELECT case_id FROM app_governance_notices
WHERE id = $1 AND appid = $2 AND status IN ('open', 'submitted', 'overdue') FOR UPDATE`, rec.NoticeID, rec.AppID).Scan(&caseID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	answered := 0
	for _, item := range rec.Items {
		tag, err := tx.Exec(ctx, `UPDATE app_governance_notice_items SET
    status = 'submitted', response = $3, response_attachments = $4,
    responded_by_admin_id = $5, responded_by_name = $6, responded_at = NOW(),
    review_note = CASE WHEN status = 'rejected' THEN review_note ELSE '' END
WHERE id = $1 AND notice_id = $2 AND status IN ('pending', 'rejected', 'submitted')`,
			item.ID, rec.NoticeID, strings.TrimSpace(item.Response), marshalAttachments(item.Attachments),
			nullableInt64(rec.AdminID), strings.TrimSpace(rec.AdminName))
		if err != nil {
			return nil, err
		}
		answered += int(tag.RowsAffected())
	}
	items, err := loadNoticeItems(ctx, tx, rec.NoticeID)
	if err != nil {
		return nil, err
	}
	status := platformdomain.NoticeStatusAfterResponse(items)
	if _, err := tx.Exec(ctx, `UPDATE app_governance_notices SET
    status = CASE WHEN status = 'overdue' AND $2::text = 'open' THEN 'overdue' ELSE $2::text END, updated_at = NOW()
WHERE id = $1`, rec.NoticeID, status); err != nil {
		return nil, err
	}
	if caseID != nil && answered > 0 {
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *caseID, AppID: rec.AppID, Kind: platformdomain.CaseEventNoticeUpdate,
			ActorAdminID: nullableID(rec.AdminID), ActorName: rec.AdminName,
			Content: fmt.Sprintf("应用答复了 %d 条整改要求", answered), Data: map[string]any{"noticeId": rec.NoticeID, "status": status},
		}); err != nil {
			return nil, err
		}
	}
	saved, err := loadNotice(ctx, tx, rec.NoticeID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// NoticeReviewRecord 平台验收的落库参数。
type NoticeReviewRecord struct {
	NoticeID  int64
	Items     []platformdomain.NoticeItemReview
	AdminID   int64
	AdminName string
}

// ReviewGovernanceNotice 平台逐条验收已答复的条目。返回 nil 表示通知不存在或已结束。
func (r *Repository) ReviewGovernanceNotice(ctx context.Context, rec NoticeReviewRecord) (*platformdomain.Notice, error) {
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
	if err := tx.QueryRow(ctx, `SELECT appid, case_id FROM app_governance_notices
WHERE id = $1 AND status IN ('open', 'submitted', 'overdue') FOR UPDATE`, rec.NoticeID).Scan(&appID, &caseID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	accepted, rejected := 0, 0
	for _, item := range rec.Items {
		tag, err := tx.Exec(ctx, `UPDATE app_governance_notice_items SET
    status = $3, review_note = $4, reviewed_by_admin_id = $5, reviewed_by_name = $6, reviewed_at = NOW()
WHERE id = $1 AND notice_id = $2 AND status = 'submitted'`,
			item.ID, rec.NoticeID, item.Decision, strings.TrimSpace(item.Note), nullableInt64(rec.AdminID), strings.TrimSpace(rec.AdminName))
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			if item.Decision == platformdomain.NoticeItemAccepted {
				accepted++
			} else {
				rejected++
			}
		}
	}
	items, err := loadNoticeItems(ctx, tx, rec.NoticeID)
	if err != nil {
		return nil, err
	}
	status := platformdomain.NoticeStatusAfterReview(items)
	if _, err := tx.Exec(ctx, `UPDATE app_governance_notices SET
    status = $2::text,
    resolved_at = CASE WHEN $2::text = 'accepted' THEN NOW() ELSE resolved_at END,
    updated_at = NOW()
WHERE id = $1`, rec.NoticeID, status); err != nil {
		return nil, err
	}
	if caseID != nil {
		if status == platformdomain.NoticeStatusAccepted {
			if err := reopenCaseAfterNotice(ctx, tx, *caseID); err != nil {
				return nil, err
			}
		}
		if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
			CaseID: *caseID, AppID: appID, Kind: platformdomain.CaseEventNoticeUpdate,
			ActorAdminID: nullableID(rec.AdminID), ActorName: rec.AdminName,
			Content: fmt.Sprintf("验收整改：通过 %d 条，退回 %d 条", accepted, rejected),
			Data:    map[string]any{"noticeId": rec.NoticeID, "status": status},
		}); err != nil {
			return nil, err
		}
	}
	saved, err := loadNotice(ctx, tx, rec.NoticeID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// reopenCaseAfterNotice 案件没有其它未结整改通知时，从「整改中」回到「调查中」。
func reopenCaseAfterNotice(ctx context.Context, q queryExecutor, caseID int64) error {
	_, err := q.Exec(ctx, `UPDATE app_governance_cases SET status = 'open', updated_at = NOW()
WHERE id = $1 AND status = 'rectifying'
  AND NOT EXISTS (SELECT 1 FROM app_governance_notices n WHERE n.case_id = $1 AND n.status IN ('open', 'submitted'))`, caseID)
	return err
}

// CancelGovernanceNotice 撤销整改通知。
func (r *Repository) CancelGovernanceNotice(ctx context.Context, noticeID int64, reason string, actorID int64, actorName string) (*platformdomain.Notice, error) {
	return r.mutateNotice(ctx, noticeID, `UPDATE app_governance_notices SET status = 'cancelled', resolved_at = NOW(), updated_at = NOW()
WHERE id = $1 AND status IN ('open', 'submitted', 'overdue')
RETURNING appid, case_id`, []any{noticeID}, true, platformdomain.CaseEvent{
		Kind: platformdomain.CaseEventNoticeUpdate, ActorAdminID: nullableID(actorID), ActorName: actorName,
		Content: strings.TrimSpace("撤销整改通知 " + reason), Data: map[string]any{"noticeId": noticeID, "status": platformdomain.NoticeStatusCancelled},
	})
}

// ExtendGovernanceNotice 延期：重设截止时间与提醒；逾期未升级的通知回到办理中。
func (r *Repository) ExtendGovernanceNotice(ctx context.Context, noticeID int64, deadline time.Time, actorID int64, actorName string) (*platformdomain.Notice, error) {
	return r.mutateNotice(ctx, noticeID, `UPDATE app_governance_notices SET
    deadline_at = $2, reminded_at = NULL,
    status = CASE WHEN status = 'overdue' THEN
        CASE WHEN EXISTS (SELECT 1 FROM app_governance_notice_items i WHERE i.notice_id = $1 AND i.status IN ('pending', 'rejected'))
             THEN 'open' ELSE 'submitted' END
      ELSE status END,
    updated_at = NOW()
WHERE id = $1 AND status IN ('open', 'submitted', 'overdue')
RETURNING appid, case_id`, []any{noticeID, deadline}, false, platformdomain.CaseEvent{
		Kind: platformdomain.CaseEventNoticeUpdate, ActorAdminID: nullableID(actorID), ActorName: actorName,
		Content: "整改通知延期", Data: map[string]any{"noticeId": noticeID, "deadlineAt": deadline},
	})
}

func (r *Repository) mutateNotice(ctx context.Context, noticeID int64, sql string, args []any, maybeReopenCase bool, event platformdomain.CaseEvent) (*platformdomain.Notice, error) {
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
	if err := tx.QueryRow(ctx, sql, args...).Scan(&appID, &caseID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if caseID != nil {
		if maybeReopenCase {
			if err := reopenCaseAfterNotice(ctx, tx, *caseID); err != nil {
				return nil, err
			}
		}
		event.CaseID, event.AppID = *caseID, appID
		if err := insertCaseEvent(ctx, tx, event); err != nil {
			return nil, err
		}
	}
	saved, err := loadNotice(ctx, tx, noticeID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return saved, nil
}

// NoticeEscalationOutcome 逾期处理结果。
type NoticeEscalationOutcome struct {
	ActionID *int64
	Error    string
}

// ProcessDueGovernanceNotices 认领已到期仍待整改的通知并逐条处理（SKIP LOCKED，多实例不重复）。
// handle 执行升级动作；没有升级动作或升级失败的通知标记为逾期。
func (r *Repository) ProcessDueGovernanceNotices(ctx context.Context, limit int, handle func(platformdomain.Notice) NoticeEscalationOutcome) ([]platformdomain.Notice, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	rows, err := tx.Query(ctx, selectNoticeSQL+`
WHERE n.status = 'open' AND n.deadline_at <= NOW()
ORDER BY n.deadline_at ASC
LIMIT $1
FOR UPDATE OF n SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	due := make([]platformdomain.Notice, 0, limit)
	for rows.Next() {
		item, err := scanGovNotice(rows)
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
	processed := make([]platformdomain.Notice, 0, len(due))
	for _, notice := range due {
		outcome := NoticeEscalationOutcome{}
		if notice.Escalation != nil {
			outcome = handle(notice)
		}
		status := platformdomain.NoticeStatusOverdue
		if outcome.ActionID != nil {
			status = platformdomain.NoticeStatusEscalated
		}
		if _, err := tx.Exec(ctx, `UPDATE app_governance_notices SET
    status = $2::text, escalated_action_id = $3, escalation_error = $4, resolved_at = CASE WHEN $2::text = 'escalated' THEN NOW() ELSE resolved_at END,
    updated_at = NOW()
WHERE id = $1`, notice.ID, status, nullableInt64Ptr(outcome.ActionID), outcome.Error); err != nil {
			return nil, err
		}
		if notice.CaseID != nil {
			content := "整改逾期"
			if status == platformdomain.NoticeStatusEscalated {
				content = "整改逾期，已自动升级处置"
			}
			if err := insertCaseEvent(ctx, tx, platformdomain.CaseEvent{
				CaseID: *notice.CaseID, AppID: notice.AppID, Kind: platformdomain.CaseEventNoticeUpdate, ActorName: "系统",
				Content: content, Data: map[string]any{"noticeId": notice.ID, "status": status, "error": outcome.Error},
			}); err != nil {
				return nil, err
			}
		}
		notice.Status = status
		notice.EscalatedActionID = outcome.ActionID
		notice.EscalationError = outcome.Error
		processed = append(processed, notice)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return processed, nil
}

// ListGovernanceNoticesToRemind 截止前 hours 小时内、还没提醒过的待整改通知。
func (r *Repository) ListGovernanceNoticesToRemind(ctx context.Context, hours int, limit int) ([]platformdomain.Notice, error) {
	rows, err := r.pool.Query(ctx, selectNoticeSQL+`
WHERE n.status = 'open' AND n.reminded_at IS NULL AND n.deadline_at > NOW()
  AND n.deadline_at <= NOW() + make_interval(hours => $1)
ORDER BY n.deadline_at ASC
LIMIT $2`, hours, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.Notice, 0, 4)
	for rows.Next() {
		item, err := scanGovNotice(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// MarkGovernanceNoticeReminded 记下已提醒（条件更新）。
func (r *Repository) MarkGovernanceNoticeReminded(ctx context.Context, noticeID int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE app_governance_notices SET reminded_at = NOW() WHERE id = $1 AND reminded_at IS NULL`, noticeID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func loadNotice(ctx context.Context, q queryExecutor, noticeID int64) (*platformdomain.Notice, error) {
	item, err := scanGovNotice(q.QueryRow(ctx, selectNoticeSQL+` WHERE n.id = $1`, noticeID))
	if err != nil {
		return nil, err
	}
	items, err := loadNoticeItems(ctx, q, noticeID)
	if err != nil {
		return nil, err
	}
	item.Items = items
	return item, nil
}

const noticeItemColumns = `id, notice_id, seq, requirement, status, COALESCE(response, ''), COALESCE(response_attachments, '[]'::jsonb),
    COALESCE(responded_by_name, ''), responded_at, COALESCE(review_note, ''), COALESCE(reviewed_by_name, ''), reviewed_at`

func loadNoticeItems(ctx context.Context, q queryExecutor, noticeID int64) ([]platformdomain.NoticeItem, error) {
	rows, err := q.Query(ctx, `SELECT `+noticeItemColumns+` FROM app_governance_notice_items WHERE notice_id = $1 ORDER BY seq ASC`, noticeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]platformdomain.NoticeItem, 0, 4)
	for rows.Next() {
		item, err := scanNoticeItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// attachNoticeItems 批量给一页通知挂上条目。
func attachNoticeItems(ctx context.Context, q queryExecutor, notices []platformdomain.Notice) error {
	if len(notices) == 0 {
		return nil
	}
	ids := make([]int64, len(notices))
	index := make(map[int64]int, len(notices))
	for i, item := range notices {
		ids[i] = item.ID
		index[item.ID] = i
		notices[i].Items = []platformdomain.NoticeItem{}
	}
	rows, err := q.Query(ctx, `SELECT `+noticeItemColumns+` FROM app_governance_notice_items WHERE notice_id = ANY($1) ORDER BY notice_id, seq ASC`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanNoticeItem(rows)
		if err != nil {
			return err
		}
		if i, ok := index[item.NoticeID]; ok {
			notices[i].Items = append(notices[i].Items, *item)
		}
	}
	return rows.Err()
}

func scanGovNotice(row interface{ Scan(dest ...any) error }) (*platformdomain.Notice, error) {
	var item platformdomain.Notice
	var escalation []byte
	if err := row.Scan(&item.ID, &item.AppID, &item.CaseID, &item.Title, &item.Content, &item.DeadlineAt, &item.Status, &escalation,
		&item.EscalatedActionID, &item.EscalationError, &item.IssuedByAdminID, &item.IssuedByName,
		&item.ResolvedAt, &item.CreatedAt, &item.UpdatedAt, &item.AppName, &item.AppKey); err != nil {
		return nil, err
	}
	if len(escalation) > 0 && string(escalation) != "null" {
		var value platformdomain.NoticeEscalation
		if json.Unmarshal(escalation, &value) == nil {
			item.Escalation = &value
		}
	}
	item.Items = []platformdomain.NoticeItem{}
	return &item, nil
}

func scanNoticeItem(row interface{ Scan(dest ...any) error }) (*platformdomain.NoticeItem, error) {
	var item platformdomain.NoticeItem
	var attachments []byte
	if err := row.Scan(&item.ID, &item.NoticeID, &item.Seq, &item.Requirement, &item.Status, &item.Response, &attachments,
		&item.RespondedByName, &item.RespondedAt, &item.ReviewNote, &item.ReviewedByName, &item.ReviewedAt); err != nil {
		return nil, err
	}
	item.Attachments = unmarshalAttachments(attachments)
	return &item, nil
}
