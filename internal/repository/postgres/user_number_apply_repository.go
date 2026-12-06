package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"aegis/internal/domain/usernumber"
)

// 短号申请（docs/user-number.md「短号申请」）。
//
// 提交：锁用户行 → 判待审核与被拒冷却 → 判号码空闲与配额 → 写申请 → 写一条 apply 占用（主键兜底并发抢号）。
// 发放：锁申请行 → 锁用户行 → 锁占用行并核对仍是这条申请的 → 删占用 → 按管理员指定换号（来源 apply）→ 标已发放。
// 锁的顺序与换号一致：用户行在占用行之前。

var (
	ErrUserNumberApplied       = errors.New("user number: applied by someone, under review")
	ErrUserNumberApplyPending  = errors.New("user number: an application is already pending")
	ErrUserNumberApplyNotFound = errors.New("user number: application not found or already decided")
	// ErrUserNumberApplyLost 申请锁住的号已经不在这条申请名下（被管理员保留或指定给了别人）
	ErrUserNumberApplyLost = errors.New("user number: application hold lost")
)

// UserNumberApplyCooldownError 上一次申请没有发放，Until 之后才能再申请。
type UserNumberApplyCooldownError struct{ Until time.Time }

func (e *UserNumberApplyCooldownError) Error() string {
	return "user number: apply cooldown until " + e.Until.Format(time.RFC3339)
}

const userNumberApplicationColumns = `a.id, a.appid, COALESCE(a.user_id, 0), a.number, a.from_number, a.reason, a.status, a.decision_note,
a.decided_by, a.decided_at, a.expires_at, a.created_at, a.updated_at`

func applicationScanTargets(a *usernumber.Application) []any {
	return []any{&a.ID, &a.AppID, &a.UserID, &a.Number, &a.FromNumber, &a.Reason, &a.Status, &a.DecisionNote,
		&a.DecidedBy, &a.DecidedAt, &a.ExpiresAt, &a.CreatedAt, &a.UpdatedAt}
}

func scanApplication(row pgx.Row) (*usernumber.Application, error) {
	a := &usernumber.Application{}
	if err := row.Scan(applicationScanTargets(a)...); err != nil {
		return nil, err
	}
	a.StatusText = usernumber.ApplyStatusLabel(a.Status)
	return a, nil
}

// UserNumberApplyRequest 提交一条短号申请。Quota 是这个位数的配额（0 不限），待审核的申请也占名额。
type UserNumberApplyRequest struct {
	AppID, UserID int64
	Number        string
	Reason        string
	Policy        usernumber.ApplyPolicy
	Quota         int
}

// CreateUserNumberApplication 提交申请并锁号。
func (r *Repository) CreateUserNumberApplication(ctx context.Context, req UserNumberApplyRequest, now time.Time) (*usernumber.Application, error) {
	var out *usernumber.Application
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		cur, err := lockUserNumberTx(ctx, tx, req.AppID, req.UserID)
		if err != nil {
			return err
		}
		if cur.number == req.Number {
			return ErrUserNumberSame
		}
		var pending int64
		err = tx.QueryRow(ctx, `SELECT id FROM user_number_applications WHERE appid = $1 AND user_id = $2 AND status = 'pending'`,
			req.AppID, req.UserID).Scan(&pending)
		if err == nil {
			return ErrUserNumberApplyPending
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		lastRejected, err := lastRejectedApplicationTx(ctx, tx, req.AppID, req.UserID)
		if err != nil {
			return err
		}
		if until := req.Policy.RejectCooldownUntil(lastRejected, now); until != nil {
			return &UserNumberApplyCooldownError{Until: *until}
		}
		avail, err := checkUserNumber(ctx, tx, req.AppID, req.Number)
		if err != nil {
			return err
		}
		if err := avail.Err(req.UserID, false); err != nil {
			return err
		}
		if err := checkShortQuotaTx(ctx, tx, req.AppID, req.UserID, req.Number, req.Quota); err != nil {
			return err
		}
		expires := req.Policy.HoldUntil(now)
		out, err = scanApplication(tx.QueryRow(ctx, `INSERT INTO user_number_applications AS a
(appid, user_id, number, from_number, reason, status, expires_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, 'pending', $6, $7, $7)
RETURNING `+userNumberApplicationColumns, req.AppID, req.UserID, req.Number, cur.number, req.Reason, expires, now))
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrUserNumberApplyPending
			}
			return err
		}
		// 号码没人用才锁；已有占用时只有过期的、或是申请人自己冻结中的旧号才能被这条申请接手
		tag, err := tx.Exec(ctx, `INSERT INTO user_number_holds (appid, number, kind, tier, user_id, note, expires_at, created_by)
SELECT $1, $2, 'apply', 0, $3, $4, $5, 'apply'
WHERE NOT EXISTS (SELECT 1 FROM users WHERE appid = $1 AND number = $2)
ON CONFLICT (appid, number) DO UPDATE
SET kind = 'apply', tier = 0, user_id = EXCLUDED.user_id, draw_id = NULL, note = EXCLUDED.note,
    expires_at = EXCLUDED.expires_at, created_by = EXCLUDED.created_by, created_at = NOW()
WHERE (user_number_holds.expires_at IS NOT NULL AND user_number_holds.expires_at <= NOW())
   OR (user_number_holds.kind = 'frozen' AND user_number_holds.user_id = EXCLUDED.user_id)`,
			req.AppID, req.Number, req.UserID, "短号申请 #"+strconv.FormatInt(out.ID, 10), expires)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrUserNumberApplied
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func lastRejectedApplicationTx(ctx context.Context, q numberQuerier, appID, userID int64) (*time.Time, error) {
	var decided *time.Time
	err := q.QueryRow(ctx, `SELECT decided_at FROM user_number_applications
WHERE appid = $1 AND user_id = $2 AND status = 'rejected' ORDER BY decided_at DESC NULLS LAST LIMIT 1`, appID, userID).Scan(&decided)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return decided, err
}

// LastRejectedUserNumberApplication 最近一次不发放的时间（没有为 nil）。
func (r *Repository) LastRejectedUserNumberApplication(ctx context.Context, appID, userID int64) (*time.Time, error) {
	return lastRejectedApplicationTx(ctx, r.pool, appID, userID)
}

// WithdrawUserNumberApplication 用户撤回自己待审核的申请，号码放出。
func (r *Repository) WithdrawUserNumberApplication(ctx context.Context, appID, userID, id int64, now time.Time) (*usernumber.Application, error) {
	var out *usernumber.Application
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var err error
		out, err = scanApplication(tx.QueryRow(ctx, `UPDATE user_number_applications AS a
SET status = 'withdrawn', decided_at = $4, updated_at = $4
WHERE a.id = $1 AND a.appid = $2 AND a.user_id = $3 AND a.status = 'pending'
RETURNING `+userNumberApplicationColumns, id, appID, userID, now))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserNumberApplyNotFound
		}
		if err != nil {
			return err
		}
		return releaseApplyHoldTx(ctx, tx, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// releaseApplyHoldTx 删掉这条申请锁的号（只删仍属于它的 apply 占用）。
func releaseApplyHoldTx(ctx context.Context, tx pgx.Tx, a *usernumber.Application) error {
	_, err := tx.Exec(ctx, `DELETE FROM user_number_holds WHERE appid = $1 AND number = $2 AND kind = 'apply' AND user_id = $3`,
		a.AppID, a.Number, a.UserID)
	return err
}

// GetPendingUserNumberApplication 这个人待审核的申请（没有为 nil）。到期没处理的不算（巡检会把它标成已过期）。
func (r *Repository) GetPendingUserNumberApplication(ctx context.Context, appID, userID int64, now time.Time) (*usernumber.Application, error) {
	a, err := scanApplication(r.pool.QueryRow(ctx, `SELECT `+userNumberApplicationColumns+` FROM user_number_applications a
WHERE a.appid = $1 AND a.user_id = $2 AND a.status = 'pending' AND a.expires_at > $3`, appID, userID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return a, err
}

// ListMyUserNumberApplications 这个人最近的申请（新的在前）。
func (r *Repository) ListMyUserNumberApplications(ctx context.Context, appID, userID int64, limit int) ([]usernumber.Application, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+userNumberApplicationColumns+` FROM user_number_applications a
WHERE a.appid = $1 AND a.user_id = $2 ORDER BY a.created_at DESC, a.id DESC LIMIT $3`, appID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []usernumber.Application{}
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// ── 审核 ──

// UserNumberApplicationRow 审核列表的一行：申请本身 + 申请人的资料与历史。
type UserNumberApplicationRow struct {
	usernumber.Application
	Account  string `json:"account"`
	Nickname string `json:"nickname"`
	// AvatarRaw / AvatarEmail 解析头像用的原始引用，由接口层换成出网地址
	AvatarRaw   string `json:"-"`
	AvatarEmail string `json:"-"`
	// CurrentNumber 申请人此刻的号码（用户已删除时为空）
	CurrentNumber string     `json:"currentNumber"`
	Enabled       bool       `json:"enabled"`
	RegisteredAt  *time.Time `json:"registeredAt,omitempty"`
	Level         int        `json:"level"`
	// Applied / Approved / Rejected 这个人在本应用里的申请总数、发放过几次、没发放过几次（含本条）
	Applied  int64 `json:"applied"`
	Approved int64 `json:"approved"`
	Rejected int64 `json:"rejected"`
	// Bans 封禁记录条数（含已解除）；ActiveBan 此刻是否在封禁中
	Bans      int64 `json:"bans"`
	ActiveBan bool  `json:"activeBan"`
	// SameDevicePending 与他用过同一台设备的其他账号里，还有几个人有待审核的申请
	SameDevicePending int64 `json:"sameDevicePending"`
}

// UserNumberApplicationQuery 审核列表的筛选。Keyword 匹配申请的号码、申请人的账号、昵称与当前号码。
type UserNumberApplicationQuery struct {
	AppID   int64
	Status  string
	Keyword string
	Limit   int
	Offset  int
}

// ListUserNumberApplications 审核列表：待审核的按提交先后（先来先审），其余按处理时间新的在前。返回本页、总数。
func (r *Repository) ListUserNumberApplications(ctx context.Context, q UserNumberApplicationQuery) ([]UserNumberApplicationRow, int64, error) {
	where, args := []string{"a.appid = $1"}, []any{q.AppID}
	if q.Status != "" {
		args = append(args, q.Status)
		where = append(where, fmt.Sprintf("a.status = $%d", len(args)))
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		args = append(args, kw, "%"+escapeLike(kw)+"%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(a.number = $%d OR u.number::text = $%d OR u.account ILIKE $%d OR p.nickname ILIKE $%d)`, n-1, n-1, n, n))
	}
	clause := strings.Join(where, " AND ")
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM user_number_applications a
LEFT JOIN users u ON u.id = a.user_id LEFT JOIN user_profiles p ON p.user_id = a.user_id WHERE `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "a.decided_at DESC NULLS LAST, a.id DESC"
	if q.Status == usernumber.ApplyPending {
		order = "a.created_at, a.id"
	} else if q.Status == "" {
		order = "(a.status = 'pending') DESC, CASE WHEN a.status = 'pending' THEN a.created_at END, a.decided_at DESC NULLS LAST, a.id DESC"
	}
	rows, err := r.pool.Query(ctx, `SELECT `+userNumberApplicationColumns+`,
  COALESCE(u.account, ''), COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), COALESCE(p.email, ''),
  COALESCE(u.number::text, ''), COALESCE(u.enabled, FALSE), COALESCE(p.register_time, u.created_at),
  COALESCE(lr.current_level, 0),
  (SELECT COUNT(*) FROM user_number_applications x WHERE x.appid = a.appid AND x.user_id = a.user_id),
  (SELECT COUNT(*) FROM user_number_applications x WHERE x.appid = a.appid AND x.user_id = a.user_id AND x.status = 'approved'),
  (SELECT COUNT(*) FROM user_number_applications x WHERE x.appid = a.appid AND x.user_id = a.user_id AND x.status = 'rejected'),
  (SELECT COUNT(*) FROM user_account_bans b WHERE b.appid = a.appid AND b.user_id = a.user_id),
  EXISTS (SELECT 1 FROM user_account_bans b WHERE b.appid = a.appid AND b.user_id = a.user_id AND b.status = 'active'),
  (SELECT COUNT(DISTINCT o.user_id) FROM user_number_applications o
     JOIN user_login_devices od ON od.appid = o.appid AND od.user_id = o.user_id
     JOIN user_login_devices md ON md.appid = a.appid AND md.user_id = a.user_id AND md.device_key = od.device_key
   WHERE o.appid = a.appid AND o.status = 'pending' AND o.user_id <> a.user_id)
FROM user_number_applications a
LEFT JOIN users u ON u.id = a.user_id
LEFT JOIN user_profiles p ON p.user_id = a.user_id
LEFT JOIN user_level_records lr ON lr.user_id = a.user_id AND lr.appid = a.appid
WHERE `+clause+` ORDER BY `+order+fmt.Sprintf(` LIMIT %d OFFSET %d`, q.Limit, q.Offset), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []UserNumberApplicationRow{}
	for rows.Next() {
		var row UserNumberApplicationRow
		targets := append(applicationScanTargets(&row.Application), &row.Account, &row.Nickname, &row.AvatarRaw, &row.AvatarEmail,
			&row.CurrentNumber, &row.Enabled, &row.RegisteredAt, &row.Level, &row.Applied, &row.Approved, &row.Rejected,
			&row.Bans, &row.ActiveBan, &row.SameDevicePending)
		if err := rows.Scan(targets...); err != nil {
			return nil, 0, err
		}
		row.StatusText = usernumber.ApplyStatusLabel(row.Status)
		out = append(out, row)
	}
	return out, total, rows.Err()
}

// UserNumberApplicationCounts 各状态的申请数（没有的为 0）。
func (r *Repository) UserNumberApplicationCounts(ctx context.Context, appID int64) (map[string]int64, error) {
	out := map[string]int64{}
	for _, status := range usernumber.ApplyStatuses() {
		out[status] = 0
	}
	rows, err := r.pool.Query(ctx, `SELECT status, COUNT(*) FROM user_number_applications WHERE appid = $1 GROUP BY status`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

// lockPendingApplicationTx 锁住一条待审核、还没到期的申请；不存在、已处理或已到期都报 ErrUserNumberApplyNotFound。
func lockPendingApplicationTx(ctx context.Context, tx pgx.Tx, appID, id int64, now time.Time) (*usernumber.Application, error) {
	a, err := scanApplication(tx.QueryRow(ctx, `SELECT `+userNumberApplicationColumns+` FROM user_number_applications a
WHERE a.id = $1 AND a.appid = $2 FOR UPDATE`, id, appID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNumberApplyNotFound
	}
	if err != nil {
		return nil, err
	}
	if a.Status != usernumber.ApplyPending || !now.Before(a.ExpiresAt) || a.UserID == 0 {
		return nil, ErrUserNumberApplyNotFound
	}
	return a, nil
}

// UserNumberApplicationNumber 一条申请的号码（审核前在事务外判等级用）。
func (r *Repository) UserNumberApplicationNumber(ctx context.Context, appID, id int64) (string, error) {
	var number string
	err := r.pool.QueryRow(ctx, `SELECT number FROM user_number_applications WHERE id = $1 AND appid = $2`, id, appID).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrUserNumberApplyNotFound
	}
	return number, err
}

// UserNumberApplyDecision 一次审核。
type UserNumberApplyDecision struct {
	AppID, ID int64
	Operator  string
	Note      string
}

// ApproveUserNumberApplication 发放：等同管理员指定这个号（来源 apply，不扣权益、不看冷却，旧号按设置冻结给本人）。
// tier 是服务层按应用规律判好的等级。
func (r *Repository) ApproveUserNumberApplication(ctx context.Context, d UserNumberApplyDecision, settings usernumber.Settings,
	tier int, now time.Time) (*usernumber.Application, *usernumber.History, error) {
	var app *usernumber.Application
	var history *usernumber.History
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var err error
		if app, err = lockPendingApplicationTx(ctx, tx, d.AppID, d.ID, now); err != nil {
			return err
		}
		if _, err := lockUserNumberTx(ctx, tx, d.AppID, app.UserID); err != nil {
			return err
		}
		var kind string
		var holder *int64
		err = tx.QueryRow(ctx, `SELECT kind, user_id FROM user_number_holds WHERE appid = $1 AND number = $2 FOR UPDATE`,
			d.AppID, app.Number).Scan(&kind, &holder)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (kind != usernumber.HoldApply || holder == nil || *holder != app.UserID)) {
			return ErrUserNumberApplyLost
		}
		if err != nil {
			return err
		}
		if err := releaseApplyHoldTx(ctx, tx, app); err != nil {
			return err
		}
		history, err = assignUserNumberTx(ctx, tx, usernumber.AssignRequest{AppID: d.AppID, UserID: app.UserID, Number: app.Number,
			Source: usernumber.SourceApply, Operator: d.Operator, Note: "短号申请 #" + strconv.FormatInt(app.ID, 10)}, settings, tier, now)
		if err != nil {
			return err
		}
		return decideApplicationTx(ctx, tx, app, usernumber.ApplyApproved, d, now)
	})
	if err != nil {
		return nil, nil, err
	}
	return app, history, nil
}

// RejectUserNumberApplication 不发放：标未发放并写下原因，号码放出。
func (r *Repository) RejectUserNumberApplication(ctx context.Context, d UserNumberApplyDecision, now time.Time) (*usernumber.Application, error) {
	var app *usernumber.Application
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var err error
		if app, err = lockPendingApplicationTx(ctx, tx, d.AppID, d.ID, now); err != nil {
			return err
		}
		if err := decideApplicationTx(ctx, tx, app, usernumber.ApplyRejected, d, now); err != nil {
			return err
		}
		return releaseApplyHoldTx(ctx, tx, app)
	})
	if err != nil {
		return nil, err
	}
	return app, nil
}

func decideApplicationTx(ctx context.Context, tx pgx.Tx, app *usernumber.Application, status string, d UserNumberApplyDecision, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE user_number_applications
SET status = $2, decision_note = $3, decided_by = $4, decided_at = $5, updated_at = $5 WHERE id = $1`,
		app.ID, status, d.Note, truncateColumn(d.Operator, 128), now); err != nil {
		return err
	}
	app.Status, app.StatusText = status, usernumber.ApplyStatusLabel(status)
	app.DecisionNote, app.DecidedBy, app.DecidedAt, app.UpdatedAt = d.Note, d.Operator, &now, now
	return nil
}

// ExpireUserNumberApplications 把到期还没处理的申请标成已过期（一次最多 limit 条），删掉它们锁的号，返回这些申请（发站内信用）。
func (r *Repository) ExpireUserNumberApplications(ctx context.Context, now time.Time, limit int) ([]usernumber.Application, error) {
	out := []usernumber.Application{}
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE user_number_applications AS a SET status = 'expired', decided_at = a.expires_at, updated_at = $1
WHERE a.id IN (SELECT id FROM user_number_applications WHERE status = 'pending' AND expires_at <= $1
               ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED)
RETURNING `+userNumberApplicationColumns, now, limit)
		if err != nil {
			return err
		}
		for rows.Next() {
			a, err := scanApplication(rows)
			if err != nil {
				rows.Close()
				return err
			}
			out = append(out, *a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range out {
			if err := releaseApplyHoldTx(ctx, tx, &out[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// ── 空闲短号 ──

// UserNumberShortStock 一个位数的短号：一共多少个、现在空闲多少个（没人用、没有生效的占用）。
type UserNumberShortStock struct {
	Length int   `json:"length"`
	Total  int64 `json:"total"`
	Free   int64 `json:"free"`
}

// shortCandidatesSQL 列出 lengths 里全部短号（zero 为 false 时不含首位为 0 的）与是否空闲。$1 应用、$2 位数、$3 zero。
// 1–4 位最多 11110 个号，逐个走 users / user_number_holds 的 (appid, number) 索引。
const shortCandidatesSQL = `WITH cand AS (
  SELECT t.l AS len, lpad(g::text, t.l, '0') AS n
  FROM unnest($2::int[]) AS t(l)
  CROSS JOIN LATERAL generate_series(
    CASE WHEN $3::boolean OR t.l = 1 THEN (CASE WHEN $3::boolean THEN 0 ELSE 1 END) ELSE power(10, t.l - 1)::int END,
    power(10, t.l)::int - 1) AS g
), marked AS (
  SELECT c.len, c.n,
    NOT EXISTS (SELECT 1 FROM users u WHERE u.appid = $1 AND u.number::text = c.n)
    AND NOT EXISTS (SELECT 1 FROM user_number_holds h WHERE h.appid = $1 AND h.number::text = c.n
                    AND (h.expires_at IS NULL OR h.expires_at > NOW())) AS free
  FROM cand c
)`

// UserNumberShortStocks 各开放位数的总数与空闲数（按位数从短到长）。
func (r *Repository) UserNumberShortStocks(ctx context.Context, appID int64, lengths []int, zero bool) ([]UserNumberShortStock, error) {
	out := []UserNumberShortStock{}
	if len(lengths) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, shortCandidatesSQL+`
SELECT len, COUNT(*), COUNT(*) FILTER (WHERE free) FROM marked GROUP BY len ORDER BY len`, appID, lengths, zero)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s UserNumberShortStock
		if err := rows.Scan(&s.Length, &s.Total, &s.Free); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SampleFreeShortNumbers 从 lengths 的空闲短号里随机取 count 个（按位数从短到长、同位数按数值排好）。
func (r *Repository) SampleFreeShortNumbers(ctx context.Context, appID int64, lengths []int, zero bool, count int) ([]string, error) {
	out := []string{}
	if len(lengths) == 0 || count <= 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, shortCandidatesSQL+`
SELECT n FROM (SELECT len, n FROM marked WHERE free ORDER BY random() LIMIT $4) s ORDER BY len, n`, appID, lengths, zero, count)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
