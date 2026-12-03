package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	appdomain "aegis/internal/domain/app"
	authdomain "aegis/internal/domain/auth"
	"aegis/internal/domain/growth"
	"aegis/internal/domain/levels"
	pointdomain "aegis/internal/domain/points"
	userdomain "aegis/internal/domain/user"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
	// levels 按应用缓存的等级体系（level_repository.go）
	levels levelSchemeCache
	// lotteryTotals 抽奖全站计数的读缓存（lottery_counters_repository.go；只缓存读，计数本身随抽奖事务落库）
	lotteryTotals lotteryTotalsCache
	// riskScore 用户近 30 天最高风险分：风控流水在风控平台的 ClickHouse 里，由装配层注入（未注入为 0）
	riskScore func(ctx context.Context, appID, userID int64) int
}

// SetRiskScorer 注入「用户近 30 天最高风险分」的取法（行为画像的风险信号）
func (r *Repository) SetRiskScorer(fn func(ctx context.Context, appID, userID int64) int) {
	r.riskScore = fn
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// daily_signins 各列的 VARCHAR 上限，与迁移里的宽度一一对应。
//
// 写在这里而不是散在调用点：这几列有四个直接来自请求（来源、UA、IP、位置），
// 任何一个超长都会让整个签到事务以 22001 失败并回滚积分与连签天数。
// 数字与 schema 必须是同一份，改宽度时两处一起改。
const (
	signInSourceMaxLen     = 16
	signInDeviceInfoMaxLen = 512
	signInIPMaxLen         = 64
	signInLocationMaxLen   = 255
	signInBonusTypeMaxLen  = 64
	signInBonusDescMaxLen  = 255
)

var ErrInsufficientIntegral = errors.New("postgres: insufficient integral")

type queryExecutor interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type levelRecordRow struct {
	UserID              int64
	AppID               int64
	CurrentLevel        int
	CurrentExperience   int64
	TotalExperience     int64
	NextLevelExperience *int64
	LevelProgress       float64
	HighestLevel        int
	LevelUpCount        int
	LastLevelUpAt       *time.Time
	// LockedLevel 管理员锁定的保底等级（重算降级也不低于它），0 = 没有锁定
	LockedLevel int
	// CappedLevel 管理员设的等级封顶（成长调控），0 = 不封顶
	CappedLevel int
}

func (r *Repository) GetUserByAppAndAccount(ctx context.Context, appID int64, account string) (*userdomain.User, error) {
	query := `SELECT ` + userColumns + ` FROM users WHERE appid = $1 AND account = $2 LIMIT 1`
	return scanUser(r.pool.QueryRow(ctx, query, appID, account))
}

func (r *Repository) GetAppByID(ctx context.Context, appID int64) (*appdomain.App, error) {
	query := `SELECT id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status, COALESCE(disabled_register_reason, ''), login_status, COALESCE(disabled_login_reason, ''), COALESCE(settings, '{}'::jsonb), created_at, updated_at FROM apps WHERE id = $1 LIMIT 1`
	return scanApp(r.pool.QueryRow(ctx, query, appID))
}

func (r *Repository) GetAppByKey(ctx context.Context, appKey string) (*appdomain.App, error) {
	query := `SELECT id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status, COALESCE(disabled_register_reason, ''), login_status, COALESCE(disabled_login_reason, ''), COALESCE(settings, '{}'::jsonb), created_at, updated_at FROM apps WHERE app_key = $1 LIMIT 1`
	return scanApp(r.pool.QueryRow(ctx, query, appKey))
}

func (r *Repository) ListApps(ctx context.Context) ([]appdomain.App, error) {
	query := `SELECT id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status, COALESCE(disabled_register_reason, ''), login_status, COALESCE(disabled_login_reason, ''), COALESCE(settings, '{}'::jsonb), created_at, updated_at FROM apps ORDER BY id ASC`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]appdomain.App, 0, 8)
	for rows.Next() {
		item, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) UpsertApp(ctx context.Context, item appdomain.App) (*appdomain.App, error) {
	const returnCols = `id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status, COALESCE(disabled_register_reason, ''), login_status, COALESCE(disabled_login_reason, ''), COALESCE(settings, '{}'::jsonb), created_at, updated_at`
	settingsJSON, _ := json.Marshal(item.Settings)

	if item.ID == 0 {
		// 新建：不传 id（BIGSERIAL 自动生成），不传 app_key（DEFAULT gen_random_uuid()）
		return scanApp(r.pool.QueryRow(ctx,
			`INSERT INTO apps (name, status, disabled_reason, register_status, disabled_register_reason, login_status, disabled_login_reason, settings, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW())
			 RETURNING `+returnCols,
			item.Name, item.Status, nullableString(item.DisabledReason), item.RegisterStatus, nullableString(item.DisabledRegisterReason), item.LoginStatus, nullableString(item.DisabledLoginReason), settingsJSON))
	}

	// 更新：按 id 更新，不修改 app_key（不可更改）
	return scanApp(r.pool.QueryRow(ctx,
		`UPDATE apps SET
			name = $2, status = $3, disabled_reason = $4,
			register_status = $5, disabled_register_reason = $6,
			login_status = $7, disabled_login_reason = $8,
			settings = $9, updated_at = NOW()
		 WHERE id = $1
		 RETURNING `+returnCols,
		item.ID, item.Name, item.Status, nullableString(item.DisabledReason), item.RegisterStatus, nullableString(item.DisabledRegisterReason), item.LoginStatus, nullableString(item.DisabledLoginReason), settingsJSON))
}

// CreateAppOwnedBy 新建应用，并在**同一事务**里把创建者登记为该应用的管理员。
//
// 拆成两步（先建应用、再补一条授权）会在中间失败时留下一个孤儿应用：
// 建它的人管不了它，列表里也看不见它（可见范围按授权过滤），
// 除了超管谁也救不回来 —— 而这条链路的调用者恰恰是**还没有任何权限**的新账号。
//
// roleKey 为空表示不登记授权（超管建应用不需要，他本来就什么都能改），
// 但 created_by 仍然写下 —— 那是审计线索，与授权无关。
func (r *Repository) CreateAppOwnedBy(ctx context.Context, item appdomain.App, creatorAdminID int64, roleKey string) (*appdomain.App, error) {
	const returnCols = `id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status, COALESCE(disabled_register_reason, ''), login_status, COALESCE(disabled_login_reason, ''), COALESCE(settings, '{}'::jsonb), created_at, updated_at`
	settingsJSON, _ := json.Marshal(item.Settings)

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	saved, err := scanApp(tx.QueryRow(ctx,
		`INSERT INTO apps (name, status, disabled_reason, register_status, disabled_register_reason, login_status, disabled_login_reason, settings, created_by, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW(), NOW())
		 RETURNING `+returnCols,
		item.Name, item.Status, nullableString(item.DisabledReason), item.RegisterStatus,
		nullableString(item.DisabledRegisterReason), item.LoginStatus, nullableString(item.DisabledLoginReason),
		settingsJSON, nullableInt64Value(positiveInt64OrNil(creatorAdminID))))
	if err != nil {
		return nil, err
	}

	if creatorAdminID > 0 && strings.TrimSpace(roleKey) != "" {
		if _, err := tx.Exec(ctx,
			`INSERT INTO admin_assignments (admin_id, role_key, appid, created_at, updated_at)
			 VALUES ($1, $2, $3, NOW(), NOW())
			 ON CONFLICT (admin_id, role_key, COALESCE(appid, 0)) DO NOTHING`,
			creatorAdminID, strings.TrimSpace(roleKey), saved.ID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return saved, nil
}

// CountAppsCreatedBy 统计某管理员**自己创建**的应用数，用于自助配额判定。
//
// 刻意不数 admin_assignments 里的 app_admin：那记的是"谁在管"。
// 被超管授权去管理 5 个既有应用的人，一个应用都没建过，配额不该被吃掉。
func (r *Repository) CountAppsCreatedBy(ctx context.Context, adminID int64) (int, error) {
	if adminID <= 0 {
		return 0, nil
	}
	var count int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM apps WHERE created_by = $1`, adminID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// GetAppCreator 返回应用的创建者管理员 ID；无记录（存量应用 / 创建者已注销）时返回 nil。
func (r *Repository) GetAppCreator(ctx context.Context, appID int64) (*int64, error) {
	var creator *int64
	if err := r.pool.QueryRow(ctx, `SELECT created_by FROM apps WHERE id = $1`, appID).Scan(&creator); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return creator, nil
}

// positiveInt64OrNil 把非正数折成 nil，供可空外键列使用。
func positiveInt64OrNil(value int64) *int64 {
	if value <= 0 {
		return nil
	}
	return &value
}

// UpdateAppSettings 仅更新应用的 settings JSONB 字段
func (r *Repository) UpdateAppSettings(ctx context.Context, appID int64, settings map[string]any) (*appdomain.App, error) {
	settingsJSON, _ := json.Marshal(settings)
	return scanApp(r.pool.QueryRow(ctx,
		`UPDATE apps SET settings = $2, updated_at = NOW()
		 WHERE id = $1
		 RETURNING id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status, COALESCE(disabled_register_reason, ''), login_status, COALESCE(disabled_login_reason, ''), COALESCE(settings, '{}'::jsonb), created_at, updated_at`,
		appID, settingsJSON))
}

func (r *Repository) GetAppStats(ctx context.Context, appID int64) (*appdomain.Stats, error) {
	today := "date_trunc('day', NOW())"
	query := fmt.Sprintf(`
WITH
  user_stats AS (
    SELECT
      COUNT(*) AS total,
      COUNT(*) FILTER (WHERE enabled = true) AS enabled,
      COUNT(*) FILTER (WHERE enabled = false) AS disabled,
      COUNT(*) FILTER (WHERE created_at >= %s) AS new_today,
      COUNT(*) FILTER (WHERE created_at >= %s - INTERVAL '6 day') AS new_7d,
      COUNT(*) FILTER (WHERE created_at >= %s - INTERVAL '29 day') AS new_30d
    FROM users WHERE appid = $1
  ),
  login_stats AS (
    SELECT
      COUNT(*) FILTER (WHERE status = 'success') AS ok,
      COUNT(*) FILTER (WHERE status <> 'success') AS fail
    FROM login_audit_logs WHERE appid = $1 AND created_at >= %s
  )
SELECT
  u.total, u.enabled, u.disabled,
  (SELECT COUNT(*) FROM banners WHERE appid = $1),
  (SELECT COUNT(*) FROM notices WHERE appid = $1),
  (SELECT COUNT(*) FROM oauth_bindings WHERE appid = $1),
  u.new_today, u.new_7d, u.new_30d,
  l.ok, l.fail
FROM user_stats u, login_stats l`, today, today, today, today)

	item := appdomain.Stats{AppID: appID}
	if err := r.pool.QueryRow(ctx, query, appID).Scan(
		&item.TotalUsers,
		&item.EnabledUsers,
		&item.DisabledUsers,
		&item.BannerCount,
		&item.NoticeCount,
		&item.OAuthBindCount,
		&item.NewUsersToday,
		&item.NewUsersLast7Days,
		&item.NewUsersLast30Days,
		&item.LoginSuccessToday,
		&item.LoginFailureToday,
	); err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repository) GetAppUserTrend(ctx context.Context, appID int64, days int) (*appdomain.UserTrend, error) {
	if days <= 0 {
		days = 7
	}
	query := `WITH days AS (
    SELECT generate_series(
        date_trunc('day', NOW()) - (($2::int - 1) * INTERVAL '1 day'),
        date_trunc('day', NOW()),
        INTERVAL '1 day'
    )::date AS day
),
counts AS (
    SELECT DATE(created_at) AS day, COUNT(*) AS count
    FROM users
    WHERE appid = $1
      AND created_at >= date_trunc('day', NOW()) - (($2::int - 1) * INTERVAL '1 day')
    GROUP BY DATE(created_at)
)
SELECT days.day, COALESCE(counts.count, 0) AS count
FROM days
LEFT JOIN counts ON counts.day = days.day
ORDER BY days.day ASC`
	rows, err := r.pool.Query(ctx, query, appID, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := &appdomain.UserTrend{
		AppID:  appID,
		Days:   days,
		Series: make([]appdomain.UserTrendPoint, 0, days),
	}
	for rows.Next() {
		var day time.Time
		var count int64
		if err := rows.Scan(&day, &count); err != nil {
			return nil, err
		}
		result.TotalNew += count
		result.Series = append(result.Series, appdomain.UserTrendPoint{
			Date:  day.Format("2006-01-02"),
			Count: count,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Repository) GetAppRegionStats(ctx context.Context, appID int64, query appdomain.RegionStatsQuery) (*appdomain.RegionStatsResult, error) {
	regionType := strings.TrimSpace(strings.ToLower(query.Type))
	if regionType == "" {
		regionType = "province"
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	result := &appdomain.RegionStatsResult{
		AppID: appID,
		Type:  regionType,
		Items: make([]appdomain.RegionStatItem, 0, limit),
	}

	if regionType == "country" {
		sql := `SELECT
	COALESCE(
		NULLIF(BTRIM(p.extra->>'register_country'), ''),
		NULLIF(BTRIM(p.extra->>'country'), ''),
		CASE
			WHEN NULLIF(BTRIM(p.extra->>'register_province'), '') IS NOT NULL THEN '中国'
			ELSE '未知'
		END
	) AS country,
	COALESCE(
		NULLIF(UPPER(BTRIM(p.extra->>'register_country_code')), ''),
		NULLIF(UPPER(BTRIM(p.extra->>'countryCode')), ''),
		CASE
			WHEN NULLIF(BTRIM(p.extra->>'register_province'), '') IS NOT NULL THEN 'CN'
			ELSE ''
		END
	) AS country_code,
	COUNT(*) AS count
FROM users u
JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
GROUP BY country, country_code
ORDER BY count DESC, country ASC
LIMIT $2`
		rows, err := r.pool.Query(ctx, sql, appID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var item appdomain.RegionStatItem
			if err := rows.Scan(&item.Region, &item.Code, &item.Count); err != nil {
				return nil, err
			}
			result.Total += item.Count
			result.Items = append(result.Items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return result, nil
	}

	if regionType == "city" {
		sql := `SELECT
	COALESCE(NULLIF(BTRIM(p.extra->>'register_province'), ''), '未知') AS province,
	COALESCE(NULLIF(BTRIM(p.extra->>'register_city'), ''), '未知') AS city,
	COUNT(*) AS count
FROM users u
JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
GROUP BY province, city
ORDER BY count DESC, province ASC, city ASC
LIMIT $2`
		rows, err := r.pool.Query(ctx, sql, appID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var item appdomain.RegionStatItem
			if err := rows.Scan(&item.Parent, &item.Region, &item.Count); err != nil {
				return nil, err
			}
			item.ParentPath = item.Parent
			result.Total += item.Count
			result.Items = append(result.Items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return result, nil
	}

	if regionType == "district" || regionType == "county" {
		sql := `SELECT
	COALESCE(NULLIF(BTRIM(p.extra->>'register_province'), ''), NULLIF(BTRIM(p.extra->>'province'), ''), '未知') AS province,
	COALESCE(NULLIF(BTRIM(p.extra->>'register_city'), ''), NULLIF(BTRIM(p.extra->>'city'), ''), '未知') AS city,
	COALESCE(
		NULLIF(BTRIM(p.extra->>'register_district'), ''),
		NULLIF(BTRIM(p.extra->>'district'), ''),
		NULLIF(BTRIM(p.extra->>'register_county'), ''),
		NULLIF(BTRIM(p.extra->>'county'), ''),
		'未知'
	) AS district,
	COUNT(*) AS count
FROM users u
JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
GROUP BY province, city, district
ORDER BY count DESC, province ASC, city ASC, district ASC
LIMIT $2`
		rows, err := r.pool.Query(ctx, sql, appID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var province string
			var item appdomain.RegionStatItem
			if err := rows.Scan(&province, &item.Parent, &item.Region, &item.Count); err != nil {
				return nil, err
			}
			item.ParentPath = province + "/" + item.Parent
			result.Total += item.Count
			result.Items = append(result.Items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return result, nil
	}

	sql := `SELECT
	COALESCE(NULLIF(BTRIM(p.extra->>'register_province'), ''), '未知') AS province,
	COUNT(*) AS count
FROM users u
JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
GROUP BY province
ORDER BY count DESC, province ASC
LIMIT $2`
	rows, err := r.pool.Query(ctx, sql, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item appdomain.RegionStatItem
		if err := rows.Scan(&item.Region, &item.Count); err != nil {
			return nil, err
		}
		result.Total += item.Count
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Repository) GetAppAuthSourceStats(ctx context.Context, appID int64) (*appdomain.AuthSourceStats, error) {
	query := `SELECT
	(SELECT COUNT(*) FROM users WHERE appid = $1) AS total_users,
	(SELECT COUNT(*) FROM users WHERE appid = $1 AND COALESCE(password_hash, '') <> '') AS password_users,
	(SELECT COUNT(DISTINCT user_id) FROM oauth_bindings WHERE appid = $1) AS oauth_bound_users`
	var result appdomain.AuthSourceStats
	result.AppID = appID
	if err := r.pool.QueryRow(ctx, query, appID).Scan(&result.TotalUsers, &result.PasswordUsers, &result.OAuthBoundUsers); err != nil {
		return nil, err
	}

	rows, err := r.pool.Query(ctx, `SELECT provider, COUNT(*) AS count FROM oauth_bindings WHERE appid = $1 GROUP BY provider ORDER BY count DESC, provider ASC`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result.ProviderBindings = make([]appdomain.AuthSourceStatItem, 0, 4)
	for rows.Next() {
		var item appdomain.AuthSourceStatItem
		if err := rows.Scan(&item.Source, &item.Count); err != nil {
			return nil, err
		}
		result.ProviderBindings = append(result.ProviderBindings, item)
	}
	return &result, rows.Err()
}

func (r *Repository) GetPasswordPolicyStats(ctx context.Context, appID int64, minScore int) (*appdomain.PasswordPolicyStats, error) {
	query := `SELECT
	(SELECT COUNT(*) FROM users WHERE appid = $1) AS total_users,
	(SELECT COUNT(*) FROM users WHERE appid = $1 AND COALESCE(password_hash, '') <> '') AS password_users,
	(SELECT COUNT(*) FROM users u
	 LEFT JOIN user_profiles p ON p.user_id = u.id
	 LEFT JOIN user_password_security_states s ON s.user_id = u.id
	 WHERE u.appid = $1
	   AND COALESCE(u.password_hash, '') <> ''
	   AND COALESCE(s.password_strength_score, (p.extra->>'password_strength_score')::int, 0) >= $2) AS compliant_users,
	(SELECT COUNT(*) FROM users u
	 LEFT JOIN user_profiles p ON p.user_id = u.id
	 LEFT JOIN user_password_security_states s ON s.user_id = u.id
	 WHERE u.appid = $1
	   AND COALESCE(s.password_change_required, (p.extra->>'password_change_required')::boolean, false) = true) AS need_change_users`
	var stats appdomain.PasswordPolicyStats
	if err := r.pool.QueryRow(ctx, query, appID, minScore).Scan(
		&stats.TotalUsers,
		&stats.PasswordUsers,
		&stats.CompliantUsers,
		&stats.NeedChangeUsers,
	); err != nil {
		return nil, err
	}
	if stats.TotalUsers > 0 {
		stats.ComplianceRate = int64(math.Round(float64(stats.CompliantUsers) / float64(stats.TotalUsers) * 100))
		stats.NeedChangeRate = int64(math.Round(float64(stats.NeedChangeUsers) / float64(stats.TotalUsers) * 100))
	}
	return &stats, nil
}

func (r *Repository) ListLoginAuditsByApp(ctx context.Context, appID int64, query appdomain.LoginAuditQuery) ([]appdomain.LoginAuditItem, int64, error) {
	page := query.Page
	if page < 1 {
		page = 1
	}
	limit := query.Limit
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	baseQuery, args := buildLoginAuditFilter(appID, query.Keyword, query.Status)

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	sql := `SELECT
	l.id,
	l.user_id,
	l.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	l.login_type,
	COALESCE(l.provider, ''),
	COALESCE(l.token_jti, ''),
	COALESCE(HOST(l.login_ip), ''),
	COALESCE(l.device_id, ''),
	COALESCE(l.user_agent, ''),
	l.status,
	COALESCE(l.metadata, '{}'::jsonb),
	l.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY l.created_at DESC, l.id DESC
LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]appdomain.LoginAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanLoginAudit(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) ListLoginAuditsByAppForExport(ctx context.Context, appID int64, query appdomain.LoginAuditExportQuery) ([]appdomain.LoginAuditItem, error) {
	limit := query.Limit
	if limit < 1 {
		limit = 5000
	}
	baseQuery, args := buildLoginAuditFilter(appID, query.Keyword, query.Status)
	sql := `SELECT
	l.id,
	l.user_id,
	l.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	l.login_type,
	COALESCE(l.provider, ''),
	COALESCE(l.token_jti, ''),
	COALESCE(HOST(l.login_ip), ''),
	COALESCE(l.device_id, ''),
	COALESCE(l.user_agent, ''),
	l.status,
	COALESCE(l.metadata, '{}'::jsonb),
	l.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY l.created_at DESC, l.id DESC
LIMIT $%d`, len(args)+1)
	args = append(args, limit)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]appdomain.LoginAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanLoginAudit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListSessionAuditsByApp(ctx context.Context, appID int64, query appdomain.SessionAuditQuery) ([]appdomain.SessionAuditItem, int64, error) {
	page := query.Page
	if page < 1 {
		page = 1
	}
	limit := query.Limit
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	baseQuery, args := buildSessionAuditFilter(appID, query.Keyword, query.EventType)

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	sql := `SELECT
	s.id,
	s.user_id,
	s.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	COALESCE(s.token_jti, ''),
	s.event_type,
	COALESCE(s.metadata, '{}'::jsonb),
	s.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY s.created_at DESC, s.id DESC
LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]appdomain.SessionAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanSessionAudit(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) ListSessionAuditsByAppForExport(ctx context.Context, appID int64, query appdomain.SessionAuditExportQuery) ([]appdomain.SessionAuditItem, error) {
	limit := query.Limit
	if limit < 1 {
		limit = 5000
	}
	baseQuery, args := buildSessionAuditFilter(appID, query.Keyword, query.EventType)
	sql := `SELECT
	s.id,
	s.user_id,
	s.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	COALESCE(s.token_jti, ''),
	s.event_type,
	COALESCE(s.metadata, '{}'::jsonb),
	s.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY s.created_at DESC, s.id DESC
LIMIT $%d`, len(args)+1)
	args = append(args, limit)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]appdomain.SessionAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanSessionAudit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListLoginAuditsByUser(ctx context.Context, appID int64, userID int64, query userdomain.LoginAuditQuery) ([]appdomain.LoginAuditItem, int64, error) {
	page := query.Page
	if page < 1 {
		page = 1
	}
	limit := query.Limit
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	baseQuery, args := buildUserLoginAuditFilter(appID, userID, query.Status)
	baseQuery, args = appendAuditRange(baseQuery, args, "l", query.Keyword, query.From, query.To,
		"COALESCE(HOST(l.login_ip), '')", "COALESCE(l.device_id, '')", "COALESCE(l.user_agent, '')", "l.login_type", "COALESCE(l.provider, '')")

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	sql := `SELECT
	l.id,
	l.user_id,
	l.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	l.login_type,
	COALESCE(l.provider, ''),
	COALESCE(l.token_jti, ''),
	COALESCE(HOST(l.login_ip), ''),
	COALESCE(l.device_id, ''),
	COALESCE(l.user_agent, ''),
	l.status,
	COALESCE(l.metadata, '{}'::jsonb),
	l.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY l.created_at DESC, l.id DESC
LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]appdomain.LoginAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanLoginAudit(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) ListLoginAuditsByUserForExport(ctx context.Context, appID int64, userID int64, query userdomain.LoginAuditExportQuery) ([]appdomain.LoginAuditItem, error) {
	limit := query.Limit
	if limit < 1 {
		limit = 5000
	}
	baseQuery, args := buildUserLoginAuditFilter(appID, userID, query.Status)

	sql := `SELECT
	l.id,
	l.user_id,
	l.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	l.login_type,
	COALESCE(l.provider, ''),
	COALESCE(l.token_jti, ''),
	COALESCE(HOST(l.login_ip), ''),
	COALESCE(l.device_id, ''),
	COALESCE(l.user_agent, ''),
	l.status,
	COALESCE(l.metadata, '{}'::jsonb),
	l.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY l.created_at DESC, l.id DESC
LIMIT $%d`, len(args)+1)
	args = append(args, limit)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]appdomain.LoginAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanLoginAudit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListSessionAuditsByUser(ctx context.Context, appID int64, userID int64, query userdomain.SessionAuditQuery) ([]appdomain.SessionAuditItem, int64, error) {
	page := query.Page
	if page < 1 {
		page = 1
	}
	limit := query.Limit
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	baseQuery, args := buildUserSessionAuditFilter(appID, userID, query.EventType)
	baseQuery, args = appendAuditRange(baseQuery, args, "s", query.Keyword, query.From, query.To,
		"COALESCE(s.token_jti, '')", "COALESCE(s.metadata::text, '')")

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	sql := `SELECT
	s.id,
	s.user_id,
	s.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	COALESCE(s.token_jti, ''),
	s.event_type,
	COALESCE(s.metadata, '{}'::jsonb),
	s.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY s.created_at DESC, s.id DESC
LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]appdomain.SessionAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanSessionAudit(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) ListSessionAuditsByUserForExport(ctx context.Context, appID int64, userID int64, query userdomain.SessionAuditExportQuery) ([]appdomain.SessionAuditItem, error) {
	limit := query.Limit
	if limit < 1 {
		limit = 5000
	}
	baseQuery, args := buildUserSessionAuditFilter(appID, userID, query.EventType)

	sql := `SELECT
	s.id,
	s.user_id,
	s.appid,
	COALESCE(u.account, ''),
	COALESCE(p.nickname, ''),
	COALESCE(s.token_jti, ''),
	s.event_type,
	COALESCE(s.metadata, '{}'::jsonb),
	s.created_at` + baseQuery +
		fmt.Sprintf(`
ORDER BY s.created_at DESC, s.id DESC
LIMIT $%d`, len(args)+1)
	args = append(args, limit)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]appdomain.SessionAuditItem, 0, limit)
	for rows.Next() {
		item, err := scanSessionAudit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) GetUserByID(ctx context.Context, userID int64) (*userdomain.User, error) {
	query := `SELECT ` + userColumns + ` FROM users WHERE id = $1 LIMIT 1`
	return scanUser(r.pool.QueryRow(ctx, query, userID))
}

func (r *Repository) GetUserProfileByUserID(ctx context.Context, userID int64) (*userdomain.Profile, error) {
	query := `SELECT
    user_id,
    COALESCE(nickname, ''),
    COALESCE(avatar, ''),
    COALESCE(email, ''),
    COALESCE(phone, ''),
    birthday,
    COALESCE(bio, ''),
    COALESCE(role, ''),
    COALESCE(mark_code, ''),
    COALESCE(custom_id, ''),
    custom_id_count,
    COALESCE(invite_code, ''),
    COALESCE(parent_invite_account, ''),
    COALESCE(register_ip, ''),
    COALESCE(register_isp, ''),
    COALESCE(register_province, ''),
    COALESCE(register_city, ''),
    register_time,
    COALESCE(disabled_reason, ''),
    COALESCE(contacts, '[]'::jsonb),
    COALESCE(extra, '{}'::jsonb),
    updated_at
FROM user_profiles
WHERE user_id = $1
LIMIT 1`
	var profile userdomain.Profile
	var contactsBytes, extraBytes []byte
	if err := r.pool.QueryRow(ctx, query, userID).Scan(
		&profile.UserID,
		&profile.Nickname,
		&profile.Avatar,
		&profile.Email,
		&profile.Phone,
		&profile.Birthday,
		&profile.Bio,
		&profile.Role,
		&profile.MarkCode,
		&profile.CustomID,
		&profile.CustomIDCount,
		&profile.InviteCode,
		&profile.ParentInviteAccount,
		&profile.RegisterIP,
		&profile.RegisterISP,
		&profile.RegisterProvince,
		&profile.RegisterCity,
		&profile.RegisterTime,
		&profile.DisabledReason,
		&contactsBytes,
		&extraBytes,
		&profile.UpdatedAt,
	); err != nil {
		return nil, normalizeNotFound(err)
	}
	_ = json.Unmarshal(contactsBytes, &profile.Contacts)
	_ = json.Unmarshal(extraBytes, &profile.Extra)
	hydrateUserProfileLegacyFields(&profile)
	return &profile, nil
}

func (r *Repository) GetUserSecurityStateByUserID(ctx context.Context, userID int64) (*userdomain.ProfileSecurityState, error) {
	query := `SELECT
    COALESCE(s.user_id, p.user_id),
    s.password_changed_at,
    s.password_expires_at,
    s.password_strength_score,
    s.password_change_required,
    COALESCE(p.extra, '{}'::jsonb)
FROM user_profiles p
FULL OUTER JOIN user_password_security_states s ON s.user_id = p.user_id
WHERE COALESCE(s.user_id, p.user_id) = $1
LIMIT 1`
	var state userdomain.ProfileSecurityState
	var extraBytes []byte
	if err := r.pool.QueryRow(ctx, query, userID).Scan(
		&state.UserID,
		&state.PasswordChangedAt,
		&state.PasswordExpiresAt,
		&state.PasswordStrengthScore,
		&state.PasswordChangeRequired,
		&extraBytes,
	); err != nil {
		return nil, normalizeNotFound(err)
	}

	var extra map[string]any
	_ = json.Unmarshal(extraBytes, &extra)
	hydrateUserSecurityStateFromExtra(&state, extra)
	return &state, nil
}

func (r *Repository) FindUserIDByProfileEmail(ctx context.Context, appID int64, email string) (int64, error) {
	query := `SELECT u.id
FROM users u
JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1 AND LOWER(COALESCE(p.email, '')) = LOWER($2)
LIMIT 1`
	var userID int64
	if err := r.pool.QueryRow(ctx, query, appID, strings.TrimSpace(email)).Scan(&userID); err != nil {
		if err == pgx.ErrNoRows {
			return 0, nil
		}
		return 0, err
	}
	return userID, nil
}

func (r *Repository) FindUserIDByProfilePhone(ctx context.Context, appID int64, phone string) (int64, error) {
	query := `SELECT u.id
FROM users u
JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1 AND COALESCE(p.phone, '') = $2
LIMIT 1`
	var userID int64
	if err := r.pool.QueryRow(ctx, query, appID, strings.TrimSpace(phone)).Scan(&userID); err != nil {
		if err == pgx.ErrNoRows {
			return 0, nil
		}
		return 0, err
	}
	return userID, nil
}

func (r *Repository) HasInviteCode(ctx context.Context, inviteCode string) (bool, error) {
	inviteCode = strings.TrimSpace(inviteCode)
	if inviteCode == "" {
		return false, nil
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(
SELECT 1
FROM user_profiles
WHERE UPPER(COALESCE(invite_code, '')) = UPPER($1)
LIMIT 1
)`, inviteCode).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func (r *Repository) ListAdminUsersByApp(ctx context.Context, appID int64, keyword string, enabled *bool, page int, limit int) ([]userdomain.AdminUserView, int64, error) {
	return r.ListAdminUsersByAppQuery(ctx, appID, userdomain.AdminUserQuery{
		Keyword: keyword,
		Enabled: enabled,
		Page:    page,
		Limit:   limit,
	}, page, limit)
}

func (r *Repository) ListAdminUsersByAppQuery(ctx context.Context, appID int64, adminQuery userdomain.AdminUserQuery, page int, limit int) ([]userdomain.AdminUserView, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	adminQuery.Keyword = strings.TrimSpace(adminQuery.Keyword)

	if isAdminUserFastPath(adminQuery) {
		return r.listAdminUsersByAppFast(ctx, appID, adminQuery.Enabled, adminQuery.Sort, adminQuery.Order, page, limit, offset)
	}

	baseQuery, args := buildAdminUserListBaseQuery(appID, adminQuery)

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT
	u.id,
	u.public_id,
	u.number,
	u.number_tier,
	u.appid,
	u.account,
	u.integral,
	u.experience,
	u.enabled,
	u.disabled_end_time,
	u.vip_expire_at,
	u.vip_lifetime_at,
	u.created_at,
	u.updated_at,
	COALESCE(p.nickname, ''),
	COALESCE(p.avatar, ''),
	COALESCE(p.email, ''),
	COALESCE(p.phone, ''),
	COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')),
	COALESCE(p.register_ip, ''),
	p.register_time,
	COALESCE(p.register_province, ''),
	COALESCE(p.register_city, ''),
	COALESCE(p.register_isp, ''),
	COALESCE(p.disabled_reason, ''),
	COALESCE(p.mark_code, ''),
	COALESCE(p.extra, '{}'::jsonb)` + baseQuery +
		fmt.Sprintf(`
ORDER BY %s
LIMIT $%d OFFSET $%d`,
			buildAdminUserOrderBy(adminQuery.Sort, adminQuery.Order, adminUserSortColumns, "", "u.id"),
			len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]userdomain.AdminUserView, 0, limit)
	for rows.Next() {
		item, err := scanAdminUser(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) listAdminUsersByAppFast(ctx context.Context, appID int64, enabled *bool, sort string, order string, page int, limit int, offset int) ([]userdomain.AdminUserView, int64, error) {
	countQuery := `SELECT COUNT(*) FROM users WHERE appid = $1`
	countArgs := []any{appID}
	if enabled != nil {
		countQuery += " AND enabled = $2"
		countArgs = append(countArgs, *enabled)
	}

	var total int64
	if err := r.pool.QueryRow(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `WITH page_users AS (
    SELECT id, public_id, number, number_tier, appid, account, integral, experience, enabled, disabled_end_time, vip_expire_at, vip_lifetime_at, created_at, updated_at
    FROM users
    WHERE appid = $1`
	args := []any{appID}
	if enabled != nil {
		query += fmt.Sprintf(" AND enabled = $%d", len(args)+1)
		args = append(args, *enabled)
	}
	// CTE 内按裸列排序（那里没有表别名），外层再按同一顺序排一次 ——
	// LEFT JOIN 之后行序不保证，只在 CTE 里排会让最终结果乱序。
	query += fmt.Sprintf(`
    ORDER BY %s
    LIMIT $%d OFFSET $%d
)`,
		buildAdminUserOrderBy(sort, order, adminUserFastSortColumns, "", "id"),
		len(args)+1, len(args)+2)
	query += `
SELECT
    u.id,
    u.public_id,
    u.number,
    u.number_tier,
    u.appid,
    u.account,
    u.integral,
    u.experience,
    u.enabled,
    u.disabled_end_time,
    u.vip_expire_at,
    u.vip_lifetime_at,
    u.created_at,
    u.updated_at,
    COALESCE(p.nickname, ''),
    COALESCE(p.avatar, ''),
    COALESCE(p.email, ''),
    COALESCE(p.phone, ''),
    COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')),
    COALESCE(p.register_ip, ''),
    p.register_time,
    COALESCE(p.register_province, ''),
    COALESCE(p.register_city, ''),
    COALESCE(p.register_isp, ''),
    COALESCE(p.disabled_reason, ''),
    COALESCE(p.mark_code, ''),
    COALESCE(p.extra, '{}'::jsonb)
FROM page_users u
LEFT JOIN user_profiles p ON p.user_id = u.id
ORDER BY ` + buildAdminUserOrderBy(sort, order, adminUserFastSortColumns, "u.", "u.id")
	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]userdomain.AdminUserView, 0, limit)
	for rows.Next() {
		item, err := scanAdminUser(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) GetAdminUserByApp(ctx context.Context, appID int64, userID int64) (*userdomain.AdminUserView, error) {
	query := `SELECT
	u.id,
	u.public_id,
	u.number,
	u.number_tier,
	u.appid,
	u.account,
	u.integral,
	u.experience,
	u.enabled,
	u.disabled_end_time,
	u.vip_expire_at,
	u.vip_lifetime_at,
	u.created_at,
	u.updated_at,
	COALESCE(p.nickname, ''),
	COALESCE(p.avatar, ''),
	COALESCE(p.email, ''),
	COALESCE(p.phone, ''),
	COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')),
	COALESCE(p.register_ip, ''),
	p.register_time,
	COALESCE(p.register_province, ''),
	COALESCE(p.register_city, ''),
	COALESCE(p.register_isp, ''),
	COALESCE(p.disabled_reason, ''),
	COALESCE(p.mark_code, ''),
	COALESCE(p.extra, '{}'::jsonb)
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1 AND u.id = $2
LIMIT 1`
	return scanAdminUser(r.pool.QueryRow(ctx, query, appID, userID))
}

func (r *Repository) ListAdminUsersForExport(ctx context.Context, appID int64, keyword string, enabled *bool, limit int) ([]userdomain.AdminUserView, error) {
	return r.ListAdminUsersForExportQuery(ctx, appID, userdomain.AdminUserQuery{
		Keyword: keyword,
		Enabled: enabled,
		Limit:   limit,
	}, limit)
}

func (r *Repository) ListAdminUsersForExportQuery(ctx context.Context, appID int64, adminQuery userdomain.AdminUserQuery, limit int) ([]userdomain.AdminUserView, error) {
	if limit <= 0 {
		limit = 5000
	}
	baseQuery, args := buildAdminUserListBaseQuery(appID, adminQuery)
	query := `SELECT
	u.id,
	u.public_id,
	u.number,
	u.number_tier,
	u.appid,
	u.account,
	u.integral,
	u.experience,
	u.enabled,
	u.disabled_end_time,
	u.vip_expire_at,
	u.vip_lifetime_at,
	u.created_at,
	u.updated_at,
	COALESCE(p.nickname, ''),
	COALESCE(p.avatar, ''),
	COALESCE(p.email, ''),
	COALESCE(p.phone, ''),
	COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')),
	COALESCE(p.register_ip, ''),
	p.register_time,
	COALESCE(p.register_province, ''),
	COALESCE(p.register_city, ''),
	COALESCE(p.register_isp, ''),
	COALESCE(p.disabled_reason, ''),
	COALESCE(p.mark_code, ''),
	COALESCE(p.extra, '{}'::jsonb)` + baseQuery +
		fmt.Sprintf(`
ORDER BY u.created_at DESC, u.id DESC
LIMIT $%d`, len(args)+1)
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]userdomain.AdminUserView, 0, limit)
	for rows.Next() {
		item, err := scanAdminUser(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListAdminUsersByIDs(ctx context.Context, appID int64, userIDs []int64) ([]userdomain.AdminUserView, error) {
	if len(userIDs) == 0 {
		return []userdomain.AdminUserView{}, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT
	u.id,
	u.public_id,
	u.number,
	u.number_tier,
	u.appid,
	u.account,
	u.integral,
	u.experience,
	u.enabled,
	u.disabled_end_time,
	u.vip_expire_at,
	u.vip_lifetime_at,
	u.created_at,
	u.updated_at,
	COALESCE(p.nickname, ''),
	COALESCE(p.avatar, ''),
	COALESCE(p.email, ''),
	COALESCE(p.phone, ''),
	COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')),
	COALESCE(p.register_ip, ''),
	p.register_time,
	COALESCE(p.register_province, ''),
	COALESCE(p.register_city, ''),
	COALESCE(p.register_isp, ''),
	COALESCE(p.disabled_reason, ''),
	COALESCE(p.mark_code, ''),
	COALESCE(p.extra, '{}'::jsonb)
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1 AND u.id = ANY($2)
ORDER BY array_position($2::bigint[], u.id)`, appID, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]userdomain.AdminUserView, 0, len(userIDs))
	for rows.Next() {
		item, err := scanAdminUser(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListAdminUserSearchSourcesByApp(ctx context.Context, appID int64, afterUpdatedAt time.Time, afterUserID int64, limit int) ([]userdomain.AdminUserSearchSource, error) {
	if limit <= 0 {
		limit = 1000
	}
	rows, err := r.pool.Query(ctx, `SELECT
    u.id,
    u.appid,
    u.account,
    COALESCE(p.nickname, ''),
    COALESCE(p.email, ''),
    COALESCE(p.phone, ''),
    COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')),
    COALESCE(p.register_ip, COALESCE(p.extra->>'register_ip', '')),
    u.enabled,
    u.created_at,
    GREATEST(
      u.updated_at,
      COALESCE(p.updated_at, u.updated_at),
      u.created_at
    ) AS source_updated_at
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
  AND (
    GREATEST(
      u.updated_at,
      COALESCE(p.updated_at, u.updated_at),
      u.created_at
    ) > $2
    OR (
      GREATEST(
        u.updated_at,
        COALESCE(p.updated_at, u.updated_at),
        u.created_at
      ) = $2
      AND u.id > $3
    )
  )
ORDER BY source_updated_at ASC, u.id ASC
LIMIT $4`, appID, afterUpdatedAt.UTC(), afterUserID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]userdomain.AdminUserSearchSource, 0, limit)
	for rows.Next() {
		var item userdomain.AdminUserSearchSource
		if err := rows.Scan(&item.UserID, &item.AppID, &item.Account, &item.Nickname, &item.Email, &item.Phone, &item.InviteCode, &item.RegisterIP, &item.Enabled, &item.CreatedAt, &item.SourceUpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// adminUserSortColumns 排序字段白名单：对外名 → SQL 表达式。
//
// 白名单不是可选项 —— 排序字段最终要拼进 SQL 文本（占位符只能替值不能替标识符），
// 放开等于开一个注入口。非法值一律回落默认排序，不报错：
// 一个拼错的 sort 参数不该让整个用户列表打不开。
var adminUserSortColumns = map[string]string{
	"createdAt":    "u.created_at",
	"updatedAt":    "u.updated_at",
	"id":           "u.id",
	"account":      "u.account",
	"integral":     "u.integral",
	"experience":   "u.experience",
	"vipExpireAt":  "u.vip_expire_at",
	"registerTime": "p.register_time",
	"nickname":     "p.nickname",
	"email":        "p.email",
}

// adminUserFastSortColumns 快路径可用的排序字段。
//
// 快路径的 CTE 只扫 users 不 JOIN user_profiles，因此落在 user_profiles 上的
// 字段（昵称 / 邮箱 / 注册时间）按它排序时必须退回普通路径，否则 ORDER BY 引用不到列。
var adminUserFastSortColumns = map[string]string{
	"createdAt":   "created_at",
	"updatedAt":   "updated_at",
	"id":          "id",
	"account":     "account",
	"integral":    "integral",
	"experience":  "experience",
	"vipExpireAt": "vip_expire_at",
}

// buildAdminUserOrderBy 生成 ORDER BY 子句（不含 "ORDER BY" 关键字）。
//
// 两条必须保证的性质：
//
//   - **NULLS LAST**：vip_expire_at / register_time / nickname 可为空，
//     不指定时 Postgres 对 DESC 默认 NULLS FIRST，一屏全是空值毫无意义。
//   - **末位 id 兜底**：按非唯一列（如 integral，绝大多数用户都是 0）排序时，
//     没有确定性 tiebreaker 会让分页在页与页之间重复或漏掉行 ——
//     这不是排序不好看，是数据错了。
//
// prefix 用于给未限定的列名补表别名（快路径外层查询按 `page_users u` 取列）；
// 列名本就限定过的（普通路径）传空串。
func buildAdminUserOrderBy(sort string, order string, columns map[string]string, prefix string, idColumn string) string {
	column, ok := columns[strings.TrimSpace(sort)]
	if !ok {
		column = columns["createdAt"]
	}
	direction := "DESC"
	if strings.EqualFold(strings.TrimSpace(order), "asc") {
		direction = "ASC"
	}
	return fmt.Sprintf("%s%s %s NULLS LAST, %s %s", prefix, column, direction, idColumn, direction)
}

func isAdminUserFastPath(adminQuery userdomain.AdminUserQuery) bool {
	if sort := strings.TrimSpace(adminQuery.Sort); sort != "" {
		if _, ok := adminUserFastSortColumns[sort]; !ok {
			return false
		}
	}
	return strings.TrimSpace(adminQuery.Keyword) == "" &&
		strings.TrimSpace(adminQuery.Account) == "" &&
		strings.TrimSpace(adminQuery.Nickname) == "" &&
		strings.TrimSpace(adminQuery.Email) == "" &&
		strings.TrimSpace(adminQuery.Phone) == "" &&
		strings.TrimSpace(adminQuery.InviteCode) == "" &&
		strings.TrimSpace(adminQuery.RegisterIP) == "" &&
		strings.TrimSpace(adminQuery.MarkCode) == "" &&
		strings.TrimSpace(adminQuery.CustomID) == "" &&
		adminQuery.UserID == nil &&
		adminQuery.CreatedFrom == nil &&
		adminQuery.CreatedTo == nil &&
		userdomain.NormalizeVIPFilter(adminQuery.VIP) == "" &&
		adminQuery.IntegralMin == nil &&
		adminQuery.IntegralMax == nil &&
		strings.TrimSpace(adminQuery.Region) == ""
}

// adminUserVIPCondition 会员状态筛选的 SQL 条件，与控制台和 `AdminUserVIPFilters` 的定义逐条对应。
// 「当前时刻」用 NOW()：筛选与列表在同一条语句里取时间，不会出现分页之间口径漂移。
func adminUserVIPCondition(filter string) string {
	switch userdomain.NormalizeVIPFilter(filter) {
	case userdomain.VIPFilterMember:
		return "(u.vip_lifetime_at IS NOT NULL OR u.vip_expire_at > NOW())"
	case userdomain.VIPFilterTimed:
		return "(u.vip_lifetime_at IS NULL AND u.vip_expire_at > NOW())"
	case userdomain.VIPFilterLifetime:
		return "u.vip_lifetime_at IS NOT NULL"
	case userdomain.VIPFilterExpired:
		return "(u.vip_lifetime_at IS NULL AND u.vip_expire_at <= NOW())"
	case userdomain.VIPFilterNone:
		return "(u.vip_lifetime_at IS NULL AND u.vip_expire_at IS NULL)"
	}
	return ""
}

// GetAdminUserSummary 一条语句数完全部分段：各分段计数取自同一快照，加起来对得上总数。
func (r *Repository) GetAdminUserSummary(ctx context.Context, appID int64) (*userdomain.AdminUserSummary, error) {
	query := fmt.Sprintf(`SELECT
	COUNT(*),
	COUNT(*) FILTER (WHERE u.enabled),
	COUNT(*) FILTER (WHERE NOT u.enabled),
	COUNT(*) FILTER (WHERE %s),
	COUNT(*) FILTER (WHERE %s),
	COUNT(*) FILTER (WHERE %s),
	COUNT(*) FILTER (WHERE %s),
	COUNT(*) FILTER (WHERE %s)
FROM users u
WHERE u.appid = $1`,
		adminUserVIPCondition(userdomain.VIPFilterMember),
		adminUserVIPCondition(userdomain.VIPFilterTimed),
		adminUserVIPCondition(userdomain.VIPFilterLifetime),
		adminUserVIPCondition(userdomain.VIPFilterExpired),
		adminUserVIPCondition(userdomain.VIPFilterNone),
	)
	var item userdomain.AdminUserSummary
	if err := r.pool.QueryRow(ctx, query, appID).Scan(
		&item.Total, &item.Enabled, &item.Disabled,
		&item.Member, &item.Timed, &item.Lifetime, &item.Expired, &item.NoVIP,
	); err != nil {
		return nil, err
	}
	return &item, nil
}

// parseAdminUserDirectID 识别 `#123` 形态的「按 ID 直达」关键字。
// userPublicIDMin 对外用户 ID 号段的下界（迁移 000112）；主键不会长到这么大。
const userPublicIDMin int64 = 1_000_000_000_000_000

func parseAdminUserDirectID(keyword string) (int64, bool) {
	if !strings.HasPrefix(keyword, "#") {
		// 不带井号的 16 位纯数字只可能是用户报来的对外 ID
		if len(keyword) == 16 {
			if id, err := strconv.ParseInt(keyword, 10, 64); err == nil && id >= userPublicIDMin {
				return id, true
			}
		}
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimSpace(keyword[1:]), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func buildAdminUserListBaseQuery(appID int64, adminQuery userdomain.AdminUserQuery) (string, []any) {
	baseQuery := ` FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1`
	args := []any{appID}

	appendLike := func(expression string, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		baseQuery += fmt.Sprintf(" AND %s ILIKE $%d", expression, len(args)+1)
		args = append(args, "%"+value+"%")
	}

	keyword := strings.TrimSpace(adminQuery.Keyword)
	// `#123` 是「按用户 ID 直达」的显式写法：搜索框里粘一个带井号的 ID，
	// 意图只可能是找这一个人，不该再去模糊撞昵称里的数字。
	if directID, ok := parseAdminUserDirectID(keyword); ok {
		// 对外 ID 是 16 位、主键远小于它：同一个井号写法两种都认，客服拿到用户报的 ID 直接粘进来即可
		column := "u.id"
		if directID >= userPublicIDMin {
			column = "u.public_id"
		}
		baseQuery += fmt.Sprintf(" AND %s = $%d", column, len(args)+1)
		args = append(args, directID)
		keyword = ""
	}
	if keyword != "" {
		baseQuery += fmt.Sprintf(`
  AND (
    u.account ILIKE $%d
    OR COALESCE(p.nickname, '') ILIKE $%d
    OR COALESCE(p.email, '') ILIKE $%d
    OR COALESCE(p.phone, '') ILIKE $%d
    OR COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', '')) ILIKE $%d
    OR COALESCE(p.register_ip, COALESCE(p.extra->>'register_ip', '')) ILIKE $%d
    OR COALESCE(p.mark_code, COALESCE(p.extra->>'markcode', '')) ILIKE $%d
    OR COALESCE(p.custom_id, COALESCE(p.extra->>'custom_id', '')) ILIKE $%d
    OR CAST(u.id AS TEXT) ILIKE $%d
    OR CAST(u.number AS TEXT) ILIKE $%d
  )`, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1)
		args = append(args, "%"+keyword+"%")
	}

	appendLike("u.account", adminQuery.Account)
	appendLike("COALESCE(p.nickname, '')", adminQuery.Nickname)
	appendLike("COALESCE(p.email, '')", adminQuery.Email)
	appendLike("COALESCE(p.phone, '')", adminQuery.Phone)
	appendLike("COALESCE(p.invite_code, COALESCE(p.extra->>'invite_code', ''))", adminQuery.InviteCode)
	appendLike("COALESCE(p.register_ip, COALESCE(p.extra->>'register_ip', ''))", adminQuery.RegisterIP)
	appendLike("COALESCE(p.mark_code, COALESCE(p.extra->>'markcode', ''))", adminQuery.MarkCode)
	appendLike("COALESCE(p.custom_id, COALESCE(p.extra->>'custom_id', ''))", adminQuery.CustomID)

	if adminQuery.UserID != nil && *adminQuery.UserID > 0 {
		baseQuery += fmt.Sprintf(" AND u.id = $%d", len(args)+1)
		args = append(args, *adminQuery.UserID)
	}
	if adminQuery.Enabled != nil {
		baseQuery += fmt.Sprintf(" AND u.enabled = $%d", len(args)+1)
		args = append(args, *adminQuery.Enabled)
	}
	if adminQuery.CreatedFrom != nil {
		baseQuery += fmt.Sprintf(" AND u.created_at >= $%d", len(args)+1)
		args = append(args, *adminQuery.CreatedFrom)
	}
	if adminQuery.CreatedTo != nil {
		baseQuery += fmt.Sprintf(" AND u.created_at <= $%d", len(args)+1)
		args = append(args, *adminQuery.CreatedTo)
	}
	if condition := adminUserVIPCondition(adminQuery.VIP); condition != "" {
		baseQuery += " AND " + condition
	}
	if adminQuery.IntegralMin != nil {
		baseQuery += fmt.Sprintf(" AND u.integral >= $%d", len(args)+1)
		args = append(args, *adminQuery.IntegralMin)
	}
	if adminQuery.IntegralMax != nil {
		baseQuery += fmt.Sprintf(" AND u.integral <= $%d", len(args)+1)
		args = append(args, *adminQuery.IntegralMax)
	}
	if region := strings.TrimSpace(adminQuery.Region); region != "" {
		baseQuery += fmt.Sprintf(" AND (COALESCE(p.register_province, '') ILIKE $%d OR COALESCE(p.register_city, '') ILIKE $%d)", len(args)+1, len(args)+1)
		args = append(args, "%"+region+"%")
	}
	return baseQuery, args
}

func (r *Repository) FilterExistingUserIDsByApp(ctx context.Context, appID int64, userIDs []int64) ([]int64, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT id FROM users WHERE appid = $1 AND id = ANY($2) ORDER BY id ASC`, appID, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]int64, 0, len(userIDs))
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			return nil, err
		}
		items = append(items, userID)
	}
	return items, rows.Err()
}

func (r *Repository) UpdateAdminUserStatus(ctx context.Context, appID int64, userID int64, mutation userdomain.AdminUserStatusMutation) (*userdomain.AdminUserView, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	user, err := scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1 AND appid = $2 FOR UPDATE`, userID, appID))
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, nil
	}

	nextEnabled := user.Enabled
	if mutation.Enabled != nil {
		nextEnabled = *mutation.Enabled
	}
	nextDisabledEndTime := user.DisabledEndTime
	if mutation.ClearDisabledEndTime {
		nextDisabledEndTime = nil
	} else if mutation.DisabledEndTime != nil {
		value := mutation.DisabledEndTime.UTC()
		nextDisabledEndTime = &value
	}

	if _, err := tx.Exec(ctx, `UPDATE users SET enabled = $3, disabled_end_time = $4, updated_at = NOW() WHERE id = $1 AND appid = $2`, userID, appID, nextEnabled, nextDisabledEndTime); err != nil {
		return nil, err
	}

	if mutation.DisabledReason != nil {
		reason := strings.TrimSpace(*mutation.DisabledReason)
		extra := map[string]any{
			"disabled_reason": nil,
		}
		if reason != "" {
			extra["disabled_reason"] = reason
		}
		extraJSON, _ := json.Marshal(extra)
		if _, err := tx.Exec(ctx, `INSERT INTO user_profiles (user_id, disabled_reason, extra, updated_at)
VALUES ($1, NULLIF($2, ''), $3, NOW())
ON CONFLICT (user_id) DO UPDATE SET
    disabled_reason = EXCLUDED.disabled_reason,
    extra = COALESCE(user_profiles.extra, '{}'::jsonb) || EXCLUDED.extra,
    updated_at = NOW()`, userID, reason, extraJSON); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return r.GetAdminUserByApp(ctx, appID, userID)
}

func (r *Repository) BatchUpdateAdminUserStatus(ctx context.Context, appID int64, userIDs []int64, mutation userdomain.AdminUserStatusMutation) (int64, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var nextEnabled any = nil
	if mutation.Enabled != nil {
		nextEnabled = *mutation.Enabled
	}
	var nextDisabledEndTime any = nil
	if mutation.ClearDisabledEndTime {
		nextDisabledEndTime = nil
	} else if mutation.DisabledEndTime != nil {
		nextDisabledEndTime = mutation.DisabledEndTime.UTC()
	}

	query := `UPDATE users
SET enabled = COALESCE($3, enabled),
    disabled_end_time = CASE
        WHEN $4::boolean = true THEN NULL
        WHEN $5::timestamptz IS NOT NULL THEN $5::timestamptz
        ELSE disabled_end_time
    END,
    updated_at = NOW()
WHERE appid = $1 AND id = ANY($2)`
	result, err := tx.Exec(ctx, query, appID, userIDs, nextEnabled, mutation.ClearDisabledEndTime, nextDisabledEndTime)
	if err != nil {
		return 0, err
	}

	if mutation.DisabledReason != nil {
		reason := strings.TrimSpace(*mutation.DisabledReason)
		extra := map[string]any{"disabled_reason": nil}
		if reason != "" {
			extra["disabled_reason"] = reason
		}
		extraJSON, _ := json.Marshal(extra)
		for _, userID := range userIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO user_profiles (user_id, disabled_reason, extra, updated_at)
VALUES ($1, NULLIF($2, ''), $3, NOW())
ON CONFLICT (user_id) DO UPDATE SET
    disabled_reason = EXCLUDED.disabled_reason,
    extra = COALESCE(user_profiles.extra, '{}'::jsonb) || EXCLUDED.extra,
    updated_at = NOW()`, userID, reason, extraJSON); err != nil {
				return 0, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	tx = nil
	return result.RowsAffected(), nil
}

// DeleteUsersByApp 删除指定应用下的所有用户
func (r *Repository) DeleteUsersByApp(ctx context.Context, appID int64) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM users WHERE appid = $1`, appID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// DeleteApp 删除应用（关联的 banners/notices/sites 等通过 CASCADE 自动清理）
func (r *Repository) DeleteApp(ctx context.Context, appID int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM apps WHERE id = $1`, appID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("应用不存在")
	}
	return nil
}

// PurgeTarget 将被删除的账号（删之前取出登录名，给各模块收尾用）
type PurgeTarget struct {
	UserID  int64
	Account string
}

// PurgeTargets 一次查出这些账号里仍存在于该应用的部分（按 id 升序）
func (r *Repository) PurgeTargets(ctx context.Context, appID int64, userIDs []int64) ([]PurgeTarget, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT id, COALESCE(account, '') FROM users WHERE appid = $1 AND id = ANY($2) ORDER BY id`, appID, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PurgeTarget, 0, len(userIDs))
	for rows.Next() {
		var t PurgeTarget
		if err := rows.Scan(&t.UserID, &t.Account); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteUserByApp 删除一个用户，见 DeleteUsersByIDs
func (r *Repository) DeleteUserByApp(ctx context.Context, appID int64, userID int64) error {
	deleted, err := r.DeleteUsersByIDs(ctx, appID, []int64{userID})
	if err != nil {
		return err
	}
	if len(deleted) == 0 {
		return fmt.Errorf("用户不存在或已删除")
	}
	return nil
}

// DeleteUsersByIDs 在一个事务里删除一批用户行，返回实际删掉的 id。关联表随外键 CASCADE / SET NULL 清理
// （每个外键列都有以它开头的索引，见迁移 000179_fk_index_*，级联按索引查而不是整表扫）。
// 工单与会话留档（提单人置空，见迁移 000151），但提单时留下的联系方式属于这个人的个人信息，
// 与删行放在同一事务里清空，避免账号注销后邮箱、手机号仍留在工单上。
// 按 id 升序加锁，几批并发删除时不会互相死锁。
func (r *Repository) DeleteUsersByIDs(ctx context.Context, appID int64, userIDs []int64) ([]int64, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交后回滚是空操作
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE appid = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`, appID, userIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(userIDs))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE tickets SET requester_contact = '' WHERE requester_user_id = ANY($1) AND requester_contact <> ''`,
		ids); err != nil {
		return nil, fmt.Errorf("清理工单联系方式: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM users WHERE appid = $1 AND id = ANY($2)`, appID, ids); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *Repository) HasAnyUserRegisteredFromIP(ctx context.Context, ip string) (bool, error) {
	query := `SELECT EXISTS(
SELECT 1
FROM user_profiles p
JOIN users u ON u.id = p.user_id
WHERE COALESCE(p.register_ip, COALESCE(p.extra->>'register_ip', '')) = $1
LIMIT 1
)`
	var exists bool
	if err := r.pool.QueryRow(ctx, query, ip).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func (r *Repository) GetUserSettings(ctx context.Context, userID int64, category string) (*userdomain.Settings, error) {
	query := `SELECT user_id, category, COALESCE(settings, '{}'::jsonb), version, is_active, created_at, updated_at FROM user_settings WHERE user_id = $1 AND category = $2 LIMIT 1`
	var item userdomain.Settings
	var raw []byte
	if err := r.pool.QueryRow(ctx, query, userID, category).Scan(&item.UserID, &item.Category, &raw, &item.Version, &item.IsActive, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return nil, normalizeNotFound(err)
	}
	_ = json.Unmarshal(raw, &item.Settings)
	return &item, nil
}

func (r *Repository) CountUsersByApp(ctx context.Context, appID int64) (int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE appid = $1`, appID).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (r *Repository) CountUsersWithActiveSettingByCategory(ctx context.Context, appID int64, category string) (int64, error) {
	var total int64
	query := `SELECT COUNT(DISTINCT us.user_id)
FROM user_settings us
JOIN users u ON u.id = us.user_id
WHERE u.appid = $1
  AND us.category = $2
  AND us.is_active = true`
	if err := r.pool.QueryRow(ctx, query, appID, category).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (r *Repository) ListRecentUserSettingsByApp(ctx context.Context, appID int64, limit int) ([]userdomain.RecentSettingRecord, error) {
	if limit <= 0 {
		limit = 10
	}
	query := `SELECT us.user_id, us.category, us.created_at, us.version
FROM user_settings us
JOIN users u ON u.id = us.user_id
WHERE u.appid = $1
  AND us.is_active = true
ORDER BY us.created_at DESC, us.id DESC
LIMIT $2`
	rows, err := r.pool.Query(ctx, query, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]userdomain.RecentSettingRecord, 0, limit)
	for rows.Next() {
		var item userdomain.RecentSettingRecord
		if err := rows.Scan(&item.UserID, &item.Category, &item.CreatedAt, &item.Version); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) ListUserSettingRecordsByApp(ctx context.Context, appID int64) ([]userdomain.SettingRecord, error) {
	query := `SELECT us.id, us.user_id, u.appid, us.category, COALESCE(us.settings, '{}'::jsonb), us.version, us.is_active, us.created_at, us.updated_at
FROM user_settings us
JOIN users u ON u.id = us.user_id
WHERE u.appid = $1
ORDER BY us.user_id ASC, us.category ASC`
	rows, err := r.pool.Query(ctx, query, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]userdomain.SettingRecord, 0, 32)
	for rows.Next() {
		item, err := scanSettingRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListUserSettingRecordsByUser(ctx context.Context, appID int64, userID int64) ([]userdomain.SettingRecord, error) {
	query := `SELECT us.id, us.user_id, u.appid, us.category, COALESCE(us.settings, '{}'::jsonb), us.version, us.is_active, us.created_at, us.updated_at
FROM user_settings us
JOIN users u ON u.id = us.user_id
WHERE u.appid = $1 AND us.user_id = $2
ORDER BY us.category ASC`
	rows, err := r.pool.Query(ctx, query, appID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]userdomain.SettingRecord, 0, 8)
	for rows.Next() {
		item, err := scanSettingRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) ListInvalidUserSettingsByApp(ctx context.Context, appID int64, limit int) ([]userdomain.InvalidSettingRecord, error) {
	if limit <= 0 {
		limit = 1000
	}
	query := `SELECT us.id, us.user_id, us.category, us.is_active
FROM user_settings us
LEFT JOIN users u ON u.id = us.user_id
WHERE (u.appid = $1 AND (us.is_active = false OR us.settings = '{}'::jsonb))
   OR u.id IS NULL
ORDER BY us.id ASC
LIMIT $2`
	rows, err := r.pool.Query(ctx, query, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]userdomain.InvalidSettingRecord, 0, limit)
	for rows.Next() {
		var item userdomain.InvalidSettingRecord
		if err := rows.Scan(&item.ID, &item.UserID, &item.Category, &item.IsActive); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) DeleteUserSettingsByIDs(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result, err := r.pool.Exec(ctx, `DELETE FROM user_settings WHERE id = ANY($1)`, ids)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected(), nil
}

// ListAutoSignCandidatesAfterUserID 按用户 ID 翻页列出开启了自动签到的用户。appID 为 0 时不限应用。
func (r *Repository) ListAutoSignCandidatesAfterUserID(ctx context.Context, appID int64, lastUserID int64, limit int) ([]userdomain.AutoSignCandidate, error) {
	if limit <= 0 {
		limit = 200
	}
	query := `
SELECT u.id, u.appid, u.account, u.enabled, COALESCE(us.settings, '{}'::jsonb)
FROM users u
JOIN user_settings us ON us.user_id = u.id
WHERE u.id > $1
  AND ($3::bigint = 0 OR u.appid = $3)
  AND u.enabled = true
  AND us.category = 'autoSign'
  AND us.is_active = true
  AND COALESCE(us.settings->>'enabled', 'false') = 'true'
ORDER BY u.id ASC
LIMIT $2`
	rows, err := r.pool.Query(ctx, query, lastUserID, limit, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]userdomain.AutoSignCandidate, 0, limit)
	for rows.Next() {
		item, err := scanAutoSignCandidate(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GetAutoSignCandidate 单个用户的自动签到事实；用户不存在返回 nil。没有设置行时按默认设置（未开启）。
func (r *Repository) GetAutoSignCandidate(ctx context.Context, userID int64, appID int64) (*userdomain.AutoSignCandidate, error) {
	query := `
SELECT u.id, u.appid, u.account, u.enabled, COALESCE(us.settings, '{}'::jsonb)
FROM users u
LEFT JOIN user_settings us ON us.user_id = u.id AND us.category = 'autoSign' AND us.is_active = true
WHERE u.id = $1 AND u.appid = $2
LIMIT 1`
	item, err := scanAutoSignCandidate(r.pool.QueryRow(ctx, query, userID, appID))
	if err != nil {
		return nil, normalizeNotFound(err)
	}
	return item, nil
}

func scanAutoSignCandidate(row pgx.Row) (*userdomain.AutoSignCandidate, error) {
	var item userdomain.AutoSignCandidate
	var raw []byte
	if err := row.Scan(&item.UserID, &item.AppID, &item.Account, &item.Enabled, &raw); err != nil {
		return nil, err
	}
	settings := map[string]any{}
	_ = json.Unmarshal(raw, &settings)
	item.Settings = userdomain.AutoSignSettingsFromMap(settings)
	return &item, nil
}

// EnsureDefaultUserSettings 给还没有的设置分类补上默认值，已有的分类原样不动。返回补了几类。
//
// 不用 ON CONFLICT 兜全部：那样每次调用都会为每个已存在的分类白白消耗一个序列值。
// 先排除已有的，只有真正要插的行才取号；并发的两次初始化撞上时由唯一约束兜底。
func (r *Repository) EnsureDefaultUserSettings(ctx context.Context, userID int64, defaults map[string]map[string]any) (int64, error) {
	if userID <= 0 || len(defaults) == 0 {
		return 0, nil
	}
	payload, err := json.Marshal(defaults)
	if err != nil {
		return 0, err
	}
	query := `
INSERT INTO user_settings (user_id, category, settings, version, is_active)
SELECT $1, d.key, d.value, 1, TRUE
FROM jsonb_each($2::jsonb) AS d
WHERE NOT EXISTS (SELECT 1 FROM user_settings us WHERE us.user_id = $1 AND us.category = d.key)
ON CONFLICT (user_id, category) DO NOTHING`
	result, err := r.pool.Exec(ctx, query, userID, payload)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected(), nil
}

// CountAutoSignEnabledUsers 应用内开启了自动签到的（未停用）用户数。
func (r *Repository) CountAutoSignEnabledUsers(ctx context.Context, appID int64) (int64, error) {
	var total int64
	query := `SELECT COUNT(*)
FROM user_settings us
JOIN users u ON u.id = us.user_id
WHERE u.appid = $1
  AND u.enabled = true
  AND us.category = 'autoSign'
  AND us.is_active = true
  AND COALESCE(us.settings->>'enabled', 'false') = 'true'`
	if err := r.pool.QueryRow(ctx, query, appID).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// CountSignInsBySourceSince 应用内自 signDate（含）起按签到来源统计的签到次数，按日期分组。
func (r *Repository) CountSignInsBySourceSince(ctx context.Context, appID int64, source string, signDate string) (map[string]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT sign_date::text, COUNT(*) FROM daily_signins
WHERE appid = $1 AND sign_in_source = $2 AND sign_date >= $3::date
GROUP BY sign_date`, appID, source, signDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var date string
		var count int64
		if err := rows.Scan(&date, &count); err != nil {
			return nil, err
		}
		out[date] = count
	}
	return out, rows.Err()
}

func (r *Repository) CreateUser(ctx context.Context, appID int64, account string, passwordHash string) (*userdomain.User, error) {
	return createUserExec(ctx, r.pool, appID, account, passwordHash)
}

// createUserExec 在指定执行器（连接池或事务）上插入用户。
func createUserExec(ctx context.Context, q queryExecutor, appID int64, account string, passwordHash string) (*userdomain.User, error) {
	query := `INSERT INTO users (appid, account, password_hash, enabled) VALUES ($1, $2, $3, TRUE) RETURNING ` + userColumns
	user, err := scanUser(q.QueryRow(ctx, query, appID, account, nullableString(passwordHash)))
	if isUniqueViolation(err) {
		return nil, ErrAccountAlreadyExists
	}
	return user, err
}

// CreateUserWithProfile 注册专用：用户 + 档案 + 密码安全状态在单个事务中原子创建。
// 任一步失败整体回滚，杜绝「用户已建但档案缺失」的孤儿状态（遵循复杂写操作必须显式事务的项目规范）。
// 错误语义：
//   - 账号唯一冲突 → ErrAccountAlreadyExists
//   - 其他唯一冲突（如邀请码撞码）→ 原样返回，调用方可用 IsUniqueViolation 判定后换码重试
func (r *Repository) CreateUserWithProfile(ctx context.Context, appID int64, account string, passwordHash string, profile userdomain.Profile, security userdomain.ProfileSecurityState) (*userdomain.User, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	user, err := createUserExec(ctx, tx, appID, account, passwordHash)
	if err != nil {
		return nil, err
	}
	profile.UserID = user.ID
	security.UserID = user.ID
	if err := upsertUserProfileExec(ctx, tx, profile); err != nil {
		return nil, err
	}
	if err := upsertUserSecurityStateExec(ctx, tx, security); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return user, nil
}

// UpdateUserPassword 写入新密码并同步密码安全状态。
// expiresAt 为 nil 表示「永不过期」，此处**不能用 COALESCE 兜底**：
// 把 maxAge 从 90 天改成 0（不过期）后，旧的过期时间必须被真正清掉。
func (r *Repository) UpdateUserPassword(ctx context.Context, userID int64, passwordHash string, changedAt time.Time, expiresAt *time.Time) error {
	query := `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`
	_, err := r.pool.Exec(ctx, query, userID, nullableString(passwordHash))
	if err != nil {
		return err
	}

	query = `INSERT INTO user_password_security_states (user_id, password_changed_at, password_expires_at, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (user_id) DO UPDATE SET
    password_changed_at = COALESCE(EXCLUDED.password_changed_at, user_password_security_states.password_changed_at),
    password_expires_at = EXCLUDED.password_expires_at,
    updated_at = NOW()`
	_, err = r.pool.Exec(ctx, query, userID, changedAt.UTC(), nullableTimePtr(expiresAt))
	return err
}

// ListRecentPasswordHashes 取某用户最近 limit 条历史密码哈希（含当前密码之前的）。
// bcrypt 自带 salt，判重只能逐条比较，因此 limit 由策略上限约束。
func (r *Repository) ListRecentPasswordHashes(ctx context.Context, userID int64, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT password_hash FROM user_password_history
		 WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hashes := make([]string, 0, limit)
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		hashes = append(hashes, hash)
	}
	return hashes, rows.Err()
}

// AppendPasswordHistory 追加一条历史密码并把该用户的历史裁剪到 keep 条。
// keep <= 0 表示应用未开启防重用，此时不留任何历史 —— 关掉策略就该停止收集。
func (r *Repository) AppendPasswordHistory(ctx context.Context, userID int64, passwordHash string, keep int) error {
	if strings.TrimSpace(passwordHash) == "" {
		return nil
	}
	if keep <= 0 {
		_, err := r.pool.Exec(ctx, `DELETE FROM user_password_history WHERE user_id = $1`, userID)
		return err
	}
	if _, err := r.pool.Exec(ctx,
		`INSERT INTO user_password_history (user_id, password_hash) VALUES ($1, $2)`,
		userID, passwordHash); err != nil {
		return err
	}
	_, err := r.pool.Exec(ctx,
		`DELETE FROM user_password_history
		 WHERE user_id = $1 AND id NOT IN (
		   SELECT id FROM user_password_history
		   WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2
		 )`, userID, keep)
	return err
}

func (r *Repository) UpsertUserProfile(ctx context.Context, profile userdomain.Profile) error {
	return upsertUserProfileExec(ctx, r.pool, profile)
}

// upsertUserProfileExec 在指定执行器（连接池或事务）上写入用户档案。
func upsertUserProfileExec(ctx context.Context, q queryExecutor, profile userdomain.Profile) error {
	extraJSON, _ := json.Marshal(sanitizeUserProfileExtra(profile.Extra))
	contactsJSON, _ := json.Marshal(profile.Contacts)
	query := `INSERT INTO user_profiles (
    user_id, nickname, avatar, email, phone, birthday, bio,
    role, mark_code, custom_id, custom_id_count, invite_code, parent_invite_account,
    register_ip, register_isp, register_province, register_city, register_time,
    disabled_reason, contacts, extra, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    $8, $9, $10, $11, $12, $13,
    $14, $15, $16, $17, $18,
    $19, $20, $21, NOW()
)
ON CONFLICT (user_id) DO UPDATE SET
    nickname = EXCLUDED.nickname,
    avatar = EXCLUDED.avatar,
    email = EXCLUDED.email,
    phone = EXCLUDED.phone,
    birthday = EXCLUDED.birthday,
    bio = EXCLUDED.bio,
    role = COALESCE(EXCLUDED.role, user_profiles.role),
    mark_code = COALESCE(EXCLUDED.mark_code, user_profiles.mark_code),
    custom_id = COALESCE(EXCLUDED.custom_id, user_profiles.custom_id),
    custom_id_count = COALESCE(EXCLUDED.custom_id_count, user_profiles.custom_id_count),
    invite_code = COALESCE(EXCLUDED.invite_code, user_profiles.invite_code),
    parent_invite_account = COALESCE(EXCLUDED.parent_invite_account, user_profiles.parent_invite_account),
    register_ip = COALESCE(EXCLUDED.register_ip, user_profiles.register_ip),
    register_isp = COALESCE(EXCLUDED.register_isp, user_profiles.register_isp),
    register_province = COALESCE(EXCLUDED.register_province, user_profiles.register_province),
    register_city = COALESCE(EXCLUDED.register_city, user_profiles.register_city),
    register_time = COALESCE(EXCLUDED.register_time, user_profiles.register_time),
    disabled_reason = COALESCE(EXCLUDED.disabled_reason, user_profiles.disabled_reason),
    contacts = EXCLUDED.contacts,
    extra = EXCLUDED.extra,
    updated_at = NOW()`
	_, err := q.Exec(ctx, query,
		profile.UserID,
		nullableString(profile.Nickname),
		nullableString(profile.Avatar),
		nullableString(profile.Email),
		profile.Phone,
		profile.Birthday,
		profile.Bio,
		profileStringValue(profile.Role, profile.Extra, "role"),
		profileStringValue(profile.MarkCode, profile.Extra, "markcode"),
		profileStringValue(profile.CustomID, profile.Extra, "custom_id"),
		profileIntValue(profile.CustomIDCount, profile.Extra, "custom_id_count"),
		profileStringValue(profile.InviteCode, profile.Extra, "invite_code"),
		profileStringValue(profile.ParentInviteAccount, profile.Extra, "parent_invite_account"),
		profileStringValue(profile.RegisterIP, profile.Extra, "register_ip"),
		profileStringValue(profile.RegisterISP, profile.Extra, "register_isp"),
		profileStringValue(profile.RegisterProvince, profile.Extra, "register_province"),
		profileStringValue(profile.RegisterCity, profile.Extra, "register_city"),
		profileTimeValue(profile.RegisterTime, profile.Extra, "register_time"),
		profileStringValue(profile.DisabledReason, profile.Extra, "disabled_reason"),
		contactsJSON,
		extraJSON,
	)
	return err
}

// PatchUserProfileFields 只更新 patch 里带了的列，其余列一概不动。
//
// 与 UpsertUserProfile 的区别是语义级的：那个方法把 nickname/avatar/email/phone/
// birthday/bio 全部按传入值覆盖（没传 = NULL 覆盖），适合「整份档案回写」；
// 管理员编辑走的是「改哪项写哪项」，用它会把没出现在表单里的字段清掉 ——
// 改个昵称丢了头像就是这么来的。
func (r *Repository) PatchUserProfileFields(ctx context.Context, userID int64, patch userdomain.AdminUserProfilePatch) error {
	sets := make([]string, 0, 8)
	args := []any{userID}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.Nickname != nil {
		add("nickname", nullableString(strings.TrimSpace(*patch.Nickname)))
	}
	if patch.Email != nil {
		add("email", nullableString(strings.TrimSpace(*patch.Email)))
	}
	if patch.Phone != nil {
		add("phone", strings.TrimSpace(*patch.Phone))
	}
	if patch.Avatar != nil {
		add("avatar", nullableString(strings.TrimSpace(*patch.Avatar)))
	}
	if patch.ClearBirthday {
		add("birthday", nil)
	} else if patch.Birthday != nil {
		add("birthday", *patch.Birthday)
	}
	if patch.Bio != nil {
		add("bio", strings.TrimSpace(*patch.Bio))
	}
	if len(sets) == 0 {
		return nil
	}

	// 先保证行存在再 UPDATE：老用户可能从没写过档案行。
	// 两步放进一个事务，避免并发下 INSERT 与 UPDATE 之间被删行。
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`INSERT INTO user_profiles (user_id, updated_at) VALUES ($1, NOW())
ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return err
	}
	query := fmt.Sprintf(`UPDATE user_profiles SET %s, updated_at = NOW() WHERE user_id = $1`,
		strings.Join(sets, ", "))
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) PatchUserProfileExtra(ctx context.Context, userID int64, extra map[string]any) error {
	extraJSON, _ := json.Marshal(sanitizeUserProfileExtra(extra))
	query := `INSERT INTO user_profiles (
    user_id, role, mark_code, custom_id, custom_id_count, invite_code, parent_invite_account,
    register_ip, register_isp, register_province, register_city, register_time, disabled_reason,
    extra, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    $8, $9, $10, $11, $12, $13,
    $14, NOW()
)
ON CONFLICT (user_id) DO UPDATE SET
    role = COALESCE(EXCLUDED.role, user_profiles.role),
    mark_code = COALESCE(EXCLUDED.mark_code, user_profiles.mark_code),
    custom_id = COALESCE(EXCLUDED.custom_id, user_profiles.custom_id),
    custom_id_count = COALESCE(EXCLUDED.custom_id_count, user_profiles.custom_id_count),
    invite_code = COALESCE(EXCLUDED.invite_code, user_profiles.invite_code),
    parent_invite_account = COALESCE(EXCLUDED.parent_invite_account, user_profiles.parent_invite_account),
    register_ip = COALESCE(EXCLUDED.register_ip, user_profiles.register_ip),
    register_isp = COALESCE(EXCLUDED.register_isp, user_profiles.register_isp),
    register_province = COALESCE(EXCLUDED.register_province, user_profiles.register_province),
    register_city = COALESCE(EXCLUDED.register_city, user_profiles.register_city),
    register_time = COALESCE(EXCLUDED.register_time, user_profiles.register_time),
    disabled_reason = COALESCE(EXCLUDED.disabled_reason, user_profiles.disabled_reason),
    extra = COALESCE(user_profiles.extra, '{}'::jsonb) || EXCLUDED.extra,
    updated_at = NOW()`
	_, err := r.pool.Exec(ctx, query,
		userID,
		profileStringValue("", extra, "role"),
		profileStringValue("", extra, "markcode"),
		profileStringValue("", extra, "custom_id"),
		intValueFromMap(extra, "custom_id_count"),
		profileStringValue("", extra, "invite_code"),
		profileStringValue("", extra, "parent_invite_account"),
		profileStringValue("", extra, "register_ip"),
		profileStringValue("", extra, "register_isp"),
		profileStringValue("", extra, "register_province"),
		profileStringValue("", extra, "register_city"),
		profileTimeValue(nil, extra, "register_time"),
		profileStringValue("", extra, "disabled_reason"),
		extraJSON,
	)
	return err
}

func (r *Repository) UpsertUserSecurityState(ctx context.Context, state userdomain.ProfileSecurityState) error {
	return upsertUserSecurityStateExec(ctx, r.pool, state)
}

// upsertUserSecurityStateExec 在指定执行器（连接池或事务）上写入密码安全状态。
func upsertUserSecurityStateExec(ctx context.Context, q queryExecutor, state userdomain.ProfileSecurityState) error {
	query := `INSERT INTO user_password_security_states (
    user_id, password_changed_at, password_expires_at,
    password_strength_score, password_change_required, created_at, updated_at
) VALUES (
    $1, $2, $3,
    $4, $5, NOW(), NOW()
)
ON CONFLICT (user_id) DO UPDATE SET
    password_changed_at = COALESCE(EXCLUDED.password_changed_at, user_password_security_states.password_changed_at),
    password_expires_at = COALESCE(EXCLUDED.password_expires_at, user_password_security_states.password_expires_at),
    password_strength_score = COALESCE(EXCLUDED.password_strength_score, user_password_security_states.password_strength_score),
    password_change_required = COALESCE(EXCLUDED.password_change_required, user_password_security_states.password_change_required),
    updated_at = NOW()`
	_, err := q.Exec(ctx, query,
		state.UserID,
		nullableTimePtr(state.PasswordChangedAt),
		nullableTimePtr(state.PasswordExpiresAt),
		nullableIntPtr(state.PasswordStrengthScore),
		nullableBoolPtr(state.PasswordChangeRequired),
	)
	return err
}

func (r *Repository) PatchUserSecurityState(ctx context.Context, userID int64, state map[string]any) error {
	query := `INSERT INTO user_password_security_states (
    user_id, password_changed_at, password_expires_at,
    password_strength_score, password_change_required, created_at, updated_at
) VALUES (
    $1, $2, $3,
    $4, $5, NOW(), NOW()
)
ON CONFLICT (user_id) DO UPDATE SET
    password_changed_at = COALESCE(EXCLUDED.password_changed_at, user_password_security_states.password_changed_at),
    password_expires_at = COALESCE(EXCLUDED.password_expires_at, user_password_security_states.password_expires_at),
    password_strength_score = COALESCE(EXCLUDED.password_strength_score, user_password_security_states.password_strength_score),
    password_change_required = COALESCE(EXCLUDED.password_change_required, user_password_security_states.password_change_required),
    updated_at = NOW()`
	_, err := r.pool.Exec(ctx, query,
		userID,
		profileTimeValue(nil, state, "password_changed_at"),
		profileTimeValue(nil, state, "password_expires_at"),
		intValueFromMap(state, "password_strength_score"),
		boolValueFromMap(state, "password_change_required"),
	)
	return err
}

func (r *Repository) UpsertUserSettings(ctx context.Context, setting userdomain.Settings) error {
	settingsJSON, _ := json.Marshal(setting.Settings)
	query := `INSERT INTO user_settings (user_id, category, settings, version, is_active, updated_at) VALUES ($1, $2, $3, $4, $5, COALESCE($6, NOW())) ON CONFLICT (user_id, category) DO UPDATE SET settings = EXCLUDED.settings, version = EXCLUDED.version, is_active = EXCLUDED.is_active, updated_at = EXCLUDED.updated_at`
	_, err := r.pool.Exec(ctx, query, setting.UserID, setting.Category, settingsJSON, setting.Version, setting.IsActive, nullableTime(setting.UpdatedAt))
	return err
}

func (r *Repository) FindOAuthBinding(ctx context.Context, appID int64, provider string, providerUserID string) (int64, error) {
	query := `SELECT user_id FROM oauth_bindings WHERE appid = $1 AND provider = $2 AND provider_user_id = $3 LIMIT 1`
	var userID int64
	if err := r.pool.QueryRow(ctx, query, appID, provider, providerUserID).Scan(&userID); err != nil {
		if err == pgx.ErrNoRows {
			return 0, nil
		}
		return 0, err
	}
	return userID, nil
}

func (r *Repository) ListOAuthProvidersByUserID(ctx context.Context, appID int64, userID int64) ([]string, error) {
	query := `SELECT DISTINCT provider FROM oauth_bindings WHERE appid = $1 AND user_id = $2 ORDER BY provider ASC`
	rows, err := r.pool.Query(ctx, query, appID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	providers := make([]string, 0, 4)
	for rows.Next() {
		var provider string
		if err := rows.Scan(&provider); err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	return providers, rows.Err()
}

func (r *Repository) UpsertOAuthBinding(ctx context.Context, appID int64, userID int64, profile authdomain.ProviderProfile) error {
	rawJSON, _ := json.Marshal(profile.RawProfile)
	query := `INSERT INTO oauth_bindings (appid, user_id, provider, provider_user_id, union_id, access_token, refresh_token, raw_profile, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW()) ON CONFLICT (appid, provider, provider_user_id) DO UPDATE SET user_id = EXCLUDED.user_id, union_id = EXCLUDED.union_id, access_token = EXCLUDED.access_token, refresh_token = EXCLUDED.refresh_token, raw_profile = EXCLUDED.raw_profile, updated_at = NOW()`
	_, err := r.pool.Exec(ctx, query, appID, userID, profile.Provider, profile.ProviderUserID, nullableString(profile.UnionID), nullableString(profile.Tokens["access_token"]), nullableString(profile.Tokens["refresh_token"]), rawJSON)
	return err
}

func (r *Repository) UpsertImportedUser(ctx context.Context, user userdomain.User) error {
	query := `
INSERT INTO users (id, appid, account, password_hash, integral, experience, enabled, disabled_end_time, vip_expire_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (id) DO UPDATE SET
    appid = EXCLUDED.appid,
    account = EXCLUDED.account,
    password_hash = EXCLUDED.password_hash,
    integral = EXCLUDED.integral,
    experience = EXCLUDED.experience,
    enabled = EXCLUDED.enabled,
    disabled_end_time = EXCLUDED.disabled_end_time,
    vip_expire_at = EXCLUDED.vip_expire_at,
    created_at = EXCLUDED.created_at,
    updated_at = EXCLUDED.updated_at`
	// 导入的旧数据可能带负数或超大值，按余额边界收拢，否则会撞上 chk_users_*_range
	_, err := r.pool.Exec(ctx, query, user.ID, user.AppID, user.Account, nullableString(user.PasswordHash), clampBalance(user.Integral), clampBalance(user.Experience), user.Enabled, user.DisabledEndTime, user.VIPExpireAt, user.CreatedAt, user.UpdatedAt)
	if isUniqueViolation(err) {
		return ErrAccountAlreadyExists
	}
	return err
}

func (r *Repository) GetLatestDailySign(ctx context.Context, userID int64, appID int64) (*userdomain.DailySignIn, error) {
	query := `SELECT id, user_id, appid, signed_at, sign_date, integral_reward, experience_reward, integral_before, integral_after, experience_before, experience_after, consecutive_days, reward_multiplier, COALESCE(bonus_type, ''), COALESCE(bonus_description, ''), sign_in_source, COALESCE(device_info, ''), COALESCE(ip_address, ''), COALESCE(location, ''), created_at FROM daily_signins WHERE user_id = $1 AND appid = $2 ORDER BY sign_date DESC, id DESC LIMIT 1`
	return scanDailySign(r.pool.QueryRow(ctx, query, userID, appID))
}

func (r *Repository) GetDailySignByDate(ctx context.Context, userID int64, appID int64, signDate string) (*userdomain.DailySignIn, error) {
	query := `SELECT id, user_id, appid, signed_at, sign_date, integral_reward, experience_reward, integral_before, integral_after, experience_before, experience_after, consecutive_days, reward_multiplier, COALESCE(bonus_type, ''), COALESCE(bonus_description, ''), sign_in_source, COALESCE(device_info, ''), COALESCE(ip_address, ''), COALESCE(location, ''), created_at FROM daily_signins WHERE user_id = $1 AND appid = $2 AND sign_date = $3 LIMIT 1`
	return scanDailySign(r.pool.QueryRow(ctx, query, userID, appID, signDate))
}

func (r *Repository) ListDailySigns(ctx context.Context, userID int64, appID int64, page int, limit int) ([]userdomain.DailySignIn, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM daily_signins WHERE user_id = $1 AND appid = $2`, userID, appID).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT id, user_id, appid, signed_at, sign_date, integral_reward, experience_reward, integral_before, integral_after, experience_before, experience_after, consecutive_days, reward_multiplier, COALESCE(bonus_type, ''), COALESCE(bonus_description, ''), sign_in_source, COALESCE(device_info, ''), COALESCE(ip_address, ''), COALESCE(location, ''), created_at
FROM daily_signins
WHERE user_id = $1 AND appid = $2
ORDER BY sign_date DESC, id DESC
LIMIT $3 OFFSET $4`
	rows, err := r.pool.Query(ctx, query, userID, appID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]userdomain.DailySignIn, 0, limit)
	for rows.Next() {
		item, err := scanDailySign(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) ListDailySignsForExport(ctx context.Context, userID int64, appID int64, limit int) ([]userdomain.DailySignIn, error) {
	if limit < 1 {
		limit = 5000
	}

	query := `SELECT id, user_id, appid, signed_at, sign_date, integral_reward, experience_reward, integral_before, integral_after, experience_before, experience_after, consecutive_days, reward_multiplier, COALESCE(bonus_type, ''), COALESCE(bonus_description, ''), sign_in_source, COALESCE(device_info, ''), COALESCE(ip_address, ''), COALESCE(location, ''), created_at
FROM daily_signins
WHERE user_id = $1 AND appid = $2
ORDER BY sign_date DESC, id DESC
LIMIT $3`
	rows, err := r.pool.Query(ctx, query, userID, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]userdomain.DailySignIn, 0, limit)
	for rows.Next() {
		item, err := scanDailySign(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) GetAppSignInStats(ctx context.Context, appID int64, today time.Time, startDate time.Time, endDate time.Time) (*appdomain.AppSignInStats, error) {
	item := &appdomain.AppSignInStats{
		AppID:            appID,
		Days:             int(endDate.Sub(startDate).Hours()/24) + 1,
		Trend:            make([]appdomain.AppSignInTrendPoint, 0),
		HourDistribution: make([]int64, 24),
		Timezone:         today.Location().String(),
	}
	todayDate := today.Format("2006-01-02")
	yesterdayDate := today.AddDate(0, 0, -1).Format("2006-01-02")
	startDay := startDate.Format("2006-01-02")
	endDay := endDate.Format("2006-01-02")

	if err := r.pool.QueryRow(ctx, `SELECT
    COUNT(*) AS total_sign_records,
    COUNT(DISTINCT ds.user_id) AS unique_signed_users,
    COALESCE(SUM(ds.integral_reward), 0) AS total_integral_reward,
    COALESCE(SUM(ds.experience_reward), 0) AS total_experience_reward,
    COALESCE(AVG(ds.consecutive_days)::float8, 0) AS avg_consecutive_days,
    COALESCE(MAX(ds.consecutive_days), 0) AS max_consecutive_days,
    COUNT(*) FILTER (WHERE ds.sign_date = $2::date) AS today_sign_count,
    COUNT(*) FILTER (WHERE ds.sign_date = $3::date) AS yesterday_sign_count,
    COUNT(*) FILTER (WHERE ds.sign_date BETWEEN $4::date AND $5::date) AS window_sign_count,
    COUNT(DISTINCT ds.user_id) FILTER (WHERE ds.sign_date BETWEEN $4::date AND $5::date) AS window_unique_users,
    COALESCE(SUM(ds.integral_reward) FILTER (WHERE ds.sign_date BETWEEN $4::date AND $5::date), 0) AS window_integral,
    COALESCE(SUM(ds.experience_reward) FILTER (WHERE ds.sign_date BETWEEN $4::date AND $5::date), 0) AS window_experience
FROM daily_signins ds
WHERE ds.appid = $1`, appID, todayDate, yesterdayDate, startDay, endDay).Scan(
		&item.TotalSignRecords,
		&item.UniqueSignedUsers,
		&item.TotalIntegralReward,
		&item.TotalExperienceReward,
		&item.AvgConsecutiveDays,
		&item.MaxConsecutiveDays,
		&item.TodaySignCount,
		&item.YesterdaySignCount,
		&item.WindowSignCount,
		&item.WindowUniqueUsers,
		&item.WindowIntegralReward,
		&item.WindowExperienceReward,
	); err != nil {
		return nil, err
	}

	// 趋势：同一用户同一天只能签一次（唯一约束），所以 count 同时就是当天签到人数
	rows, err := r.pool.Query(ctx, `SELECT sign_date, COUNT(*), COALESCE(SUM(integral_reward), 0), COALESCE(SUM(experience_reward), 0)
FROM daily_signins
WHERE appid = $1
  AND sign_date BETWEEN $2::date AND $3::date
GROUP BY sign_date
ORDER BY sign_date ASC`, appID, startDay, endDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	trendMap := make(map[string]appdomain.AppSignInTrendPoint, item.Days)
	for rows.Next() {
		var signDate time.Time
		var point appdomain.AppSignInTrendPoint
		if err := rows.Scan(&signDate, &point.Count, &point.IntegralReward, &point.ExperienceReward); err != nil {
			return nil, err
		}
		trendMap[signDate.Format("2006-01-02")] = point
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for cursor := startDate; !cursor.After(endDate); cursor = cursor.AddDate(0, 0, 1) {
		day := cursor.Format("2006-01-02")
		point := trendMap[day]
		point.Date = day
		item.Trend = append(item.Trend, point)
	}

	sourceRows, err := r.pool.Query(ctx, `SELECT
    COALESCE(NULLIF(sign_in_source, ''), 'manual') AS source,
    COUNT(*) AS total
FROM daily_signins
WHERE appid = $1
GROUP BY COALESCE(NULLIF(sign_in_source, ''), 'manual')
ORDER BY total DESC, source ASC`, appID)
	if err != nil {
		return nil, err
	}
	defer sourceRows.Close()

	item.Sources = make([]appdomain.AppSignInSourceStat, 0, 8)
	for sourceRows.Next() {
		var stat appdomain.AppSignInSourceStat
		if err := sourceRows.Scan(&stat.Source, &stat.Count); err != nil {
			return nil, err
		}
		item.Sources = append(item.Sources, stat)
	}
	if err := sourceRows.Err(); err != nil {
		return nil, err
	}

	// 签到时段：signed_at 存的是绝对时刻，按统计时区的固定偏移折算成本地小时
	_, offsetSeconds := today.Zone()
	hourRows, err := r.pool.Query(ctx, `SELECT
    EXTRACT(HOUR FROM (signed_at AT TIME ZONE 'UTC') + make_interval(secs => $4))::int AS hour,
    COUNT(*)
FROM daily_signins
WHERE appid = $1
  AND sign_date BETWEEN $2::date AND $3::date
GROUP BY 1`, appID, startDay, endDay, float64(offsetSeconds))
	if err != nil {
		return nil, err
	}
	defer hourRows.Close()
	for hourRows.Next() {
		var hour int
		var count int64
		if err := hourRows.Scan(&hour, &count); err != nil {
			return nil, err
		}
		if hour >= 0 && hour < 24 {
			item.HourDistribution[hour] = count
		}
	}
	if err := hourRows.Err(); err != nil {
		return nil, err
	}

	bonusRows, err := r.pool.Query(ctx, `SELECT COALESCE(NULLIF(bonus_type, ''), 'normal') AS bonus_type, COUNT(*)
FROM daily_signins
WHERE appid = $1
  AND sign_date BETWEEN $2::date AND $3::date
GROUP BY 1
ORDER BY 2 DESC, 1 ASC
LIMIT 12`, appID, startDay, endDay)
	if err != nil {
		return nil, err
	}
	defer bonusRows.Close()
	item.BonusTypes = make([]appdomain.AppSignInBonusTypeStat, 0, 12)
	for bonusRows.Next() {
		var stat appdomain.AppSignInBonusTypeStat
		if err := bonusRows.Scan(&stat.BonusType, &stat.Count); err != nil {
			return nil, err
		}
		item.BonusTypes = append(item.BonusTypes, stat)
	}
	if err := bonusRows.Err(); err != nil {
		return nil, err
	}

	// 连签仍在延续的用户：今天或昨天签过（昨天签过的人今天还有机会续上）
	var b1, b2, b3, b4, b5, b6 int64
	if err := r.pool.QueryRow(ctx, `SELECT
    COUNT(*),
    COUNT(*) FILTER (WHERE consecutive_days <= 1),
    COUNT(*) FILTER (WHERE consecutive_days BETWEEN 2 AND 6),
    COUNT(*) FILTER (WHERE consecutive_days BETWEEN 7 AND 13),
    COUNT(*) FILTER (WHERE consecutive_days BETWEEN 14 AND 29),
    COUNT(*) FILTER (WHERE consecutive_days BETWEEN 30 AND 89),
    COUNT(*) FILTER (WHERE consecutive_days >= 90)
FROM sign_stats
WHERE appid = $1 AND last_sign_date >= $2::date`, appID, yesterdayDate).Scan(
		&item.ActiveStreakUsers, &b1, &b2, &b3, &b4, &b5, &b6,
	); err != nil {
		return nil, err
	}
	item.StreakBuckets = []appdomain.AppSignInStreakBucket{
		{Label: "1 天", Min: 1, Max: 1, Count: b1},
		{Label: "2-6 天", Min: 2, Max: 6, Count: b2},
		{Label: "7-13 天", Min: 7, Max: 13, Count: b3},
		{Label: "14-29 天", Min: 14, Max: 29, Count: b4},
		{Label: "30-89 天", Min: 30, Max: 89, Count: b5},
		{Label: "90 天以上", Min: 90, Max: 0, Count: b6},
	}

	topRows, err := r.pool.Query(ctx, `SELECT ss.user_id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''),
    ss.consecutive_days, ss.total_sign_days, ss.last_sign_date
FROM sign_stats ss
JOIN users u ON u.id = ss.user_id AND u.appid = ss.appid
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE ss.appid = $1 AND ss.last_sign_date >= $2::date AND ss.consecutive_days > 0
ORDER BY ss.consecutive_days DESC, ss.total_sign_days DESC, ss.user_id ASC
LIMIT 8`, appID, yesterdayDate)
	if err != nil {
		return nil, err
	}
	defer topRows.Close()
	item.TopStreaks = make([]appdomain.AppSignInStreakUser, 0, 8)
	for topRows.Next() {
		var user appdomain.AppSignInStreakUser
		var lastSign time.Time
		if err := topRows.Scan(&user.UserID, &user.Account, &user.Nickname, &user.Avatar, &user.ConsecutiveDays, &user.TotalSignDays, &lastSign); err != nil {
			return nil, err
		}
		user.LastSignDate = lastSign.Format("2006-01-02")
		item.TopStreaks = append(item.TopStreaks, user)
	}
	return item, topRows.Err()
}

func (r *Repository) ListAppSignInRecords(ctx context.Context, appID int64, query appdomain.AppSignInRecordQuery) ([]appdomain.AppSignInRecordItem, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = 20
	}
	offset := (query.Page - 1) * query.Limit

	baseQuery := ` FROM daily_signins ds
JOIN users u ON u.id = ds.user_id AND u.appid = ds.appid
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE ds.appid = $1`
	args := []any{appID}

	if query.UserID > 0 {
		baseQuery += fmt.Sprintf(" AND ds.user_id = $%d", len(args)+1)
		args = append(args, query.UserID)
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		baseQuery += fmt.Sprintf(`
  AND (
    u.account ILIKE $%d
    OR COALESCE(p.nickname, '') ILIKE $%d
    OR COALESCE(p.email, '') ILIKE $%d
    OR COALESCE(p.phone, '') ILIKE $%d
    OR COALESCE(ds.ip_address, '') ILIKE $%d
    OR CAST(u.id AS TEXT) ILIKE $%d
  )`, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1)
		args = append(args, "%"+keyword+"%")
	}
	if source := strings.TrimSpace(query.Source); source != "" && source != "all" {
		baseQuery += fmt.Sprintf(" AND COALESCE(NULLIF(ds.sign_in_source, ''), 'manual') = $%d", len(args)+1)
		args = append(args, source)
	}
	if bonusType := strings.TrimSpace(query.BonusType); bonusType != "" && bonusType != "all" {
		if bonusType == "normal" {
			baseQuery += fmt.Sprintf(" AND COALESCE(NULLIF(ds.bonus_type, ''), 'normal') = $%d", len(args)+1)
		} else {
			baseQuery += fmt.Sprintf(" AND ds.bonus_type = $%d", len(args)+1)
		}
		args = append(args, bonusType)
	}
	if query.DateFrom != nil {
		baseQuery += fmt.Sprintf(" AND ds.sign_date >= $%d::date", len(args)+1)
		args = append(args, query.DateFrom.Format("2006-01-02"))
	}
	if query.DateTo != nil {
		baseQuery += fmt.Sprintf(" AND ds.sign_date <= $%d::date", len(args)+1)
		args = append(args, query.DateTo.Format("2006-01-02"))
	}

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx, `SELECT
    ds.id,
    ds.user_id,
    ds.appid,
    u.account,
    COALESCE(p.nickname, ''),
    COALESCE(p.avatar, ''),
    COALESCE(p.email, ''),
    COALESCE(p.phone, ''),
    ds.sign_date,
    ds.signed_at,
    ds.integral_reward,
    ds.experience_reward,
    ds.consecutive_days,
    ds.reward_multiplier,
    COALESCE(ds.bonus_type, ''),
    COALESCE(ds.bonus_description, ''),
    COALESCE(NULLIF(ds.sign_in_source, ''), 'manual'),
    COALESCE(ds.device_info, ''),
    COALESCE(ds.ip_address, ''),
    COALESCE(ds.location, ''),
    ds.created_at`+baseQuery+fmt.Sprintf(`
ORDER BY ds.sign_date DESC, ds.id DESC
LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2), append(args, query.Limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]appdomain.AppSignInRecordItem, 0, query.Limit)
	for rows.Next() {
		item, err := scanAppSignInRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) GetSignStats(ctx context.Context, userID int64, appID int64) (*userdomain.SignStats, error) {
	query := `SELECT user_id, appid, last_sign_date, last_sign_at, consecutive_days, total_sign_days, total_integral_reward, total_experience_reward, updated_at FROM sign_stats WHERE user_id = $1 AND appid = $2 LIMIT 1`
	return scanSignStats(r.pool.QueryRow(ctx, query, userID, appID))
}

func (r *Repository) CountDailySigns(ctx context.Context, userID int64, appID int64) (int64, error) {
	stats, err := r.GetSignStats(ctx, userID, appID)
	if err != nil {
		return 0, err
	}
	if stats == nil {
		return 0, nil
	}
	return stats.TotalSignDays, nil
}

func (r *Repository) SumDailyRewards(ctx context.Context, userID int64, appID int64) (int64, int64, error) {
	stats, err := r.GetSignStats(ctx, userID, appID)
	if err != nil {
		return 0, 0, err
	}
	if stats == nil {
		return 0, 0, nil
	}
	return stats.TotalIntegralReward, stats.TotalExperienceReward, nil
}

func (r *Repository) CreateDailySign(ctx context.Context, userID int64, appID int64, reward userdomain.SignInReward, signDate time.Time, source, deviceInfo, ipAddress, location string) (*userdomain.SignInResult, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	user, err := scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1 AND appid = $2 FOR UPDATE`, userID, appID))
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotFound
	}

	var existingID int64
	err = tx.QueryRow(ctx, `SELECT id FROM daily_signins WHERE user_id = $1 AND appid = $2 AND sign_date = $3 LIMIT 1`, userID, appID, signDate.Format("2006-01-02")).Scan(&existingID)
	if err == nil {
		return nil, ErrAlreadySigned
	}
	if err != nil && err != pgx.ErrNoRows {
		return nil, err
	}

	consecutiveDays := 1
	stats, err := scanSignStats(tx.QueryRow(ctx, `SELECT user_id, appid, last_sign_date, last_sign_at, consecutive_days, total_sign_days, total_integral_reward, total_experience_reward, updated_at FROM sign_stats WHERE user_id = $1 AND appid = $2 FOR UPDATE`, userID, appID))
	if err != nil {
		return nil, err
	}
	if stats != nil && stats.LastSignDate != "" {
		dayDelta, parseErr := signDateDelta(stats.LastSignDate, signDate)
		if parseErr != nil {
			return nil, parseErr
		}
		switch dayDelta {
		case 0:
			return nil, ErrAlreadySigned
		case 1:
			consecutiveDays = stats.ConsecutiveDays + 1
		default:
			consecutiveDays = 1
		}
	}

	// 成长调控：签到奖励按规则换算（在等级签到加成之后）；结果写进两条签到流水的 extra_data.growth
	growthOutcomes := map[growth.Kind]growth.Outcome{}
	for _, item := range []struct {
		kind   growth.Kind
		amount *int64
	}{{growth.KindIntegral, &reward.IntegralReward}, {growth.KindExperience, &reward.ExperienceReward}} {
		outcome, touched, growthErr := applyGrowthTx(ctx, tx, appID, userID, item.kind, growth.SourceSignin, *item.amount)
		if growthErr != nil {
			return nil, growthErr
		}
		if touched {
			*item.amount = outcome.Granted
			growthOutcomes[item.kind] = outcome
		}
	}

	integralBefore := user.Integral
	experienceBefore := user.Experience
	// 签到奖励同样走 ApplyDelta：余额接近上限时拒绝，而不是让 int64 回绕
	integralAfter, err := pointdomain.ApplyDelta(integralBefore, reward.IntegralReward)
	if err != nil {
		return nil, &BalanceError{Err: err, Kind: pointdomain.KindIntegral, Balance: integralBefore}
	}
	experienceAfter, err := pointdomain.ApplyDelta(experienceBefore, reward.ExperienceReward)
	if err != nil {
		return nil, &BalanceError{Err: pointdomain.ErrBalanceOverflow, Kind: pointdomain.KindExperience, Balance: experienceBefore}
	}

	if _, err = tx.Exec(ctx, `UPDATE users SET integral = $2, experience = $3, updated_at = NOW() WHERE id = $1`, userID, integralAfter, experienceAfter); err != nil {
		return nil, err
	}

	// 这条记录里有四个字段直接来自请求（来源、UA、IP、位置），它们各自有 VARCHAR
	// 上限。任何一个超长都会让整个签到事务以 22001 失败并回滚积分与连签天数，
	// 而用户只看到「签到失败」—— 与 UA 长度扯不上任何关系。
	// 这些字段是留痕用的，截断后依然可读；为了它们丢掉一次真实的签到并不划算。
	record := userdomain.DailySignIn{
		UserID:           userID,
		AppID:            appID,
		SignedAt:         signDate.UTC(),
		SignDate:         signDate.Format("2006-01-02"),
		IntegralReward:   reward.IntegralReward,
		ExperienceReward: reward.ExperienceReward,
		IntegralBefore:   integralBefore,
		IntegralAfter:    integralAfter,
		ExperienceBefore: experienceBefore,
		ExperienceAfter:  experienceAfter,
		ConsecutiveDays:  consecutiveDays,
		RewardMultiplier: reward.RewardMultiplier,
		BonusType:        truncateColumn(reward.BonusType, signInBonusTypeMaxLen),
		BonusDescription: truncateColumn(reward.BonusDescription, signInBonusDescMaxLen),
		SignInSource:     truncateColumn(source, signInSourceMaxLen),
		DeviceInfo:       truncateColumn(deviceInfo, signInDeviceInfoMaxLen),
		IPAddress:        truncateColumn(ipAddress, signInIPMaxLen),
		Location:         truncateColumn(location, signInLocationMaxLen),
	}

	insertQuery := `INSERT INTO daily_signins (user_id, appid, signed_at, sign_date, integral_reward, experience_reward, integral_before, integral_after, experience_before, experience_after, consecutive_days, reward_multiplier, bonus_type, bonus_description, sign_in_source, device_info, ip_address, location, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, NOW(), NOW()) RETURNING id, created_at`
	if err = tx.QueryRow(ctx, insertQuery, record.UserID, record.AppID, record.SignedAt, record.SignDate, record.IntegralReward, record.ExperienceReward, record.IntegralBefore, record.IntegralAfter, record.ExperienceBefore, record.ExperienceAfter, record.ConsecutiveDays, record.RewardMultiplier, nullableString(record.BonusType), nullableString(record.BonusDescription), record.SignInSource, nullableString(record.DeviceInfo), nullableString(record.IPAddress), nullableString(record.Location)).Scan(&record.ID, &record.CreatedAt); err != nil {
		if isUniqueViolation(err) {
			return nil, ErrAlreadySigned
		}
		return nil, err
	}

	var totalSignIns int64 = 1
	var totalIntegralReward int64 = record.IntegralReward
	var totalExperienceReward int64 = record.ExperienceReward
	if stats != nil {
		totalSignIns = stats.TotalSignDays + 1
		totalIntegralReward = stats.TotalIntegralReward + record.IntegralReward
		totalExperienceReward = stats.TotalExperienceReward + record.ExperienceReward
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sign_stats (user_id, appid, last_sign_date, last_sign_at, consecutive_days, total_sign_days, total_integral_reward, total_experience_reward, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
ON CONFLICT (user_id, appid) DO UPDATE SET
    last_sign_date = EXCLUDED.last_sign_date,
    last_sign_at = EXCLUDED.last_sign_at,
    consecutive_days = EXCLUDED.consecutive_days,
    total_sign_days = EXCLUDED.total_sign_days,
    total_integral_reward = EXCLUDED.total_integral_reward,
    total_experience_reward = EXCLUDED.total_experience_reward,
    updated_at = NOW()`,
		record.UserID,
		record.AppID,
		record.SignDate,
		record.SignedAt,
		record.ConsecutiveDays,
		totalSignIns,
		totalIntegralReward,
		totalExperienceReward,
	); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sign_daily_rollups (appid, rollup_date, sign_user_count, total_integral_reward, total_experience_reward, updated_at)
VALUES ($1, $2, 1, $3, $4, NOW())
ON CONFLICT (appid, rollup_date) DO UPDATE SET
    sign_user_count = sign_daily_rollups.sign_user_count + 1,
    total_integral_reward = sign_daily_rollups.total_integral_reward + EXCLUDED.total_integral_reward,
    total_experience_reward = sign_daily_rollups.total_experience_reward + EXCLUDED.total_experience_reward,
    updated_at = NOW()`,
		record.AppID,
		record.SignDate,
		record.IntegralReward,
		record.ExperienceReward,
	); err != nil {
		return nil, err
	}
	monthKey := time.Date(signDate.Year(), signDate.Month(), 1, 0, 0, 0, 0, signDate.Location()).Format("2006-01-02")
	if _, err = tx.Exec(ctx, `INSERT INTO sign_monthly_stats (month_key, appid, user_id, sign_days, total_integral_reward, total_experience_reward, last_sign_at, updated_at)
VALUES ($1, $2, $3, 1, $4, $5, $6, NOW())
ON CONFLICT (month_key, appid, user_id) DO UPDATE SET
    sign_days = sign_monthly_stats.sign_days + 1,
    total_integral_reward = sign_monthly_stats.total_integral_reward + EXCLUDED.total_integral_reward,
    total_experience_reward = sign_monthly_stats.total_experience_reward + EXCLUDED.total_experience_reward,
    last_sign_at = EXCLUDED.last_sign_at,
    updated_at = NOW()`,
		monthKey,
		record.AppID,
		record.UserID,
		record.IntegralReward,
		record.ExperienceReward,
		record.SignedAt,
	); err != nil {
		return nil, err
	}

	integralExtraMap := map[string]any{
		"sign_date":         record.SignDate,
		"consecutive_days":  record.ConsecutiveDays,
		"bonus_type":        record.BonusType,
		"bonus_description": record.BonusDescription,
		"source":            record.SignInSource,
	}
	if outcome, ok := growthOutcomes[growth.KindIntegral]; ok {
		integralExtraMap["growth"] = outcome
	}
	integralExtra, _ := json.Marshal(integralExtraMap)
	if _, err = tx.Exec(ctx, `INSERT INTO integral_transactions (transaction_no, user_id, appid, type, category, amount, balance_before, balance_after, status, title, description, source_id, source_type, multiplier, client_ip, user_agent, extra_data, created_at, updated_at) VALUES ($1, $2, $3, 'earn', 'daily_signin', $4, $5, $6, 'completed', $7, $8, $9, 'daily_signin', $10, $11, $12, $13, NOW(), NOW())`,
		generateTransactionNo("INT"),
		record.UserID,
		record.AppID,
		record.IntegralReward,
		record.IntegralBefore,
		record.IntegralAfter,
		"每日签到奖励",
		record.BonusDescription,
		record.ID,
		record.RewardMultiplier,
		nullableString(record.IPAddress),
		nullableString(record.DeviceInfo),
		integralExtra,
	); err != nil {
		return nil, err
	}

	levelBefore, scheme, err := r.userLevelQ(ctx, tx, appID, userID, record.ExperienceBefore)
	if err != nil {
		return nil, err
	}
	levelAfterInfo, err := r.syncUserLevelRecord(ctx, tx, userID, appID, record.ExperienceAfter, signDate.UTC())
	if err != nil {
		return nil, err
	}
	isLevelUp := levelAfterInfo.CurrentLevel > levelBefore
	levelRewards := []map[string]any{}
	for _, reward := range scheme.RewardsBetween(levelBefore, levelAfterInfo.CurrentLevel) {
		levelRewards = append(levelRewards, map[string]any{"level": reward.Level, "label": reward.Label, "claim": reward.Claim})
	}
	experienceExtraMap := map[string]any{
		"sign_date":         record.SignDate,
		"consecutive_days":  record.ConsecutiveDays,
		"bonus_type":        record.BonusType,
		"bonus_description": record.BonusDescription,
		"source":            record.SignInSource,
		"level_before":      levelBefore,
		"level_after":       levelAfterInfo.CurrentLevel,
		"level_rewards":     levelRewards,
	}
	if outcome, ok := growthOutcomes[growth.KindExperience]; ok {
		experienceExtraMap["growth"] = outcome
	}
	experienceExtra, _ := json.Marshal(experienceExtraMap)
	experienceTitle := "每日签到经验奖励"
	if isLevelUp {
		experienceTitle = "每日签到经验奖励（等级提升）"
	}
	if _, err = tx.Exec(ctx, `INSERT INTO experience_transactions (transaction_no, user_id, appid, type, category, amount, balance_before, balance_after, level_before, level_after, status, title, description, source_id, source_type, multiplier, is_level_up, client_ip, user_agent, extra_data, created_at, updated_at) VALUES ($1, $2, $3, 'earn', 'daily_signin', $4, $5, $6, $7, $8, 'completed', $9, $10, $11, 'daily_signin', $12, $13, $14, $15, $16, NOW(), NOW())`,
		generateTransactionNo("EXP"),
		record.UserID,
		record.AppID,
		record.ExperienceReward,
		record.ExperienceBefore,
		record.ExperienceAfter,
		levelBefore,
		levelAfterInfo.CurrentLevel,
		experienceTitle,
		record.BonusDescription,
		record.ID,
		scheme.Multiplier(levelBefore, levels.PrivilegeExpBoost),
		isLevelUp,
		nullableString(record.IPAddress),
		nullableString(record.DeviceInfo),
		experienceExtra,
	); err != nil {
		return nil, err
	}

	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil

	return &userdomain.SignInResult{
		Record:       record,
		Reward:       reward,
		TotalSignIns: totalSignIns,
	}, nil
}

func (r *Repository) ListIntegralTransactions(ctx context.Context, userID int64, appID int64, page int, limit int) ([]pointdomain.Transaction, int64, error) {
	return r.listTransactions(ctx, `SELECT id, transaction_no, user_id, appid, type, category, amount, balance_before, balance_after, 0 AS level_before, 0 AS level_after, status, title, COALESCE(description, ''), source_id, COALESCE(source_type, ''), multiplier, false AS is_level_up, COALESCE(client_ip, ''), COALESCE(user_agent, ''), COALESCE(extra_data, '{}'::jsonb), created_at FROM integral_transactions WHERE user_id = $1 AND appid = $2 ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, "integral_transactions", userID, appID, page, limit)
}

func (r *Repository) ListExperienceTransactions(ctx context.Context, userID int64, appID int64, page int, limit int) ([]pointdomain.Transaction, int64, error) {
	return r.listTransactions(ctx, `SELECT id, transaction_no, user_id, appid, type, category, amount, balance_before, balance_after, level_before, level_after, status, title, COALESCE(description, ''), source_id, COALESCE(source_type, ''), multiplier, is_level_up, COALESCE(client_ip, ''), COALESCE(user_agent, ''), COALESCE(extra_data, '{}'::jsonb), created_at FROM experience_transactions WHERE user_id = $1 AND appid = $2 ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, "experience_transactions", userID, appID, page, limit)
}

func (r *Repository) listTransactions(ctx context.Context, query string, table string, userID int64, appID int64, page int, limit int) ([]pointdomain.Transaction, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit

	var total int64
	countQuery := `SELECT COUNT(*) FROM ` + table + ` WHERE user_id = $1 AND appid = $2`
	if err := r.pool.QueryRow(ctx, countQuery, userID, appID).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx, query, userID, appID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]pointdomain.Transaction, 0, limit)
	for rows.Next() {
		item, err := scanTransaction(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *Repository) GetPointsOverview(ctx context.Context, userID int64, appID int64) (*pointdomain.Overview, error) {
	user, err := r.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user == nil || user.AppID != appID {
		return nil, nil
	}

	stats, err := r.GetSignStats(ctx, userID, appID)
	if err != nil {
		return nil, err
	}
	recentIntegral, _, err := r.ListIntegralTransactions(ctx, userID, appID, 1, 5)
	if err != nil {
		return nil, err
	}
	recentExperience, _, err := r.ListExperienceTransactions(ctx, userID, appID, 1, 5)
	if err != nil {
		return nil, err
	}

	levelProfile, err := r.GetUserLevelProfile(ctx, userID, appID)
	if err != nil {
		return nil, err
	}

	var levelInfo *pointdomain.LevelInfo
	if levelProfile != nil {
		levelInfo = &levelProfile.LevelInfo
	}

	totalSignIns := int64(0)
	totalIntegral := int64(0)
	totalExperience := int64(0)
	if stats != nil {
		totalSignIns = stats.TotalSignDays
		totalIntegral = stats.TotalIntegralReward
		totalExperience = stats.TotalExperienceReward
	}

	return &pointdomain.Overview{
		Integral:                user.Integral,
		Experience:              user.Experience,
		TotalSignIns:            totalSignIns,
		TotalIntegralEarned:     totalIntegral,
		TotalExperienceEarned:   totalExperience,
		LevelInfo:               levelInfo,
		RecentIntegralRecords:   recentIntegral,
		RecentExperienceRecords: recentExperience,
	}, nil
}

func (r *Repository) GetAppPointsStatistics(ctx context.Context, appID int64, timeRange int, startDate time.Time, timezone string) (*pointdomain.AppStatistics, error) {
	if timeRange <= 0 {
		timeRange = 30
	}
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}

	result := &pointdomain.AppStatistics{
		AppID: appID,
		Overview: pointdomain.AppStatsOverview{
			TimeRange: timeRange,
		},
		Integral: pointdomain.AppIntegralStatistics{
			Stats:    make([]pointdomain.AppTransactionCategoryStat, 0, 8),
			TopUsers: make([]pointdomain.AppTopUser, 0, 10),
		},
		Experience: pointdomain.AppExperienceStatistics{
			Stats:    make([]pointdomain.AppTransactionCategoryStat, 0, 8),
			TopUsers: make([]pointdomain.AppTopUser, 0, 10),
		},
		DailyStats: make([]pointdomain.AppDailyTransactionStat, 0, timeRange),
	}

	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE appid = $1`, appID).Scan(&result.Overview.TotalUsers); err != nil {
		return nil, err
	}
	if err := r.pool.QueryRow(ctx, `
SELECT COUNT(*) FROM (
	SELECT DISTINCT user_id
	FROM integral_transactions
	WHERE appid = $1 AND created_at >= $2
	UNION
	SELECT DISTINCT user_id
	FROM experience_transactions
	WHERE appid = $1 AND created_at >= $2
) active_users`, appID, startDate.UTC()).Scan(&result.Overview.ActiveUsers); err != nil {
		return nil, err
	}
	if result.Overview.TotalUsers > 0 {
		result.Overview.ActiveRate = fmt.Sprintf("%.2f%%", float64(result.Overview.ActiveUsers)/float64(result.Overview.TotalUsers)*100)
	} else {
		result.Overview.ActiveRate = "0.00%"
	}

	integralRows, err := r.pool.Query(ctx, `
SELECT type, category, COUNT(*) AS count, COALESCE(SUM(amount), 0) AS total_amount
FROM integral_transactions
WHERE appid = $1 AND status = 'completed' AND created_at >= $2
GROUP BY type, category
ORDER BY type ASC, category ASC`, appID, startDate.UTC())
	if err != nil {
		return nil, err
	}
	defer integralRows.Close()

	for integralRows.Next() {
		var item pointdomain.AppTransactionCategoryStat
		if err := integralRows.Scan(&item.Type, &item.Category, &item.Count, &item.TotalAmount); err != nil {
			return nil, err
		}
		result.Integral.Stats = append(result.Integral.Stats, item)
	}
	if err := integralRows.Err(); err != nil {
		return nil, err
	}

	experienceRows, err := r.pool.Query(ctx, `
SELECT type, category, COUNT(*) AS count, COALESCE(SUM(amount), 0) AS total_amount, COALESCE(SUM(CASE WHEN is_level_up THEN 1 ELSE 0 END), 0) AS level_ups
FROM experience_transactions
WHERE appid = $1 AND status = 'completed' AND created_at >= $2
GROUP BY type, category
ORDER BY type ASC, category ASC`, appID, startDate.UTC())
	if err != nil {
		return nil, err
	}
	defer experienceRows.Close()

	for experienceRows.Next() {
		var item pointdomain.AppTransactionCategoryStat
		if err := experienceRows.Scan(&item.Type, &item.Category, &item.Count, &item.TotalAmount, &item.LevelUps); err != nil {
			return nil, err
		}
		result.Experience.Stats = append(result.Experience.Stats, item)
	}
	if err := experienceRows.Err(); err != nil {
		return nil, err
	}

	topIntegralRows, err := r.pool.Query(ctx, `
SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), u.integral
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
ORDER BY u.integral DESC, u.id ASC
LIMIT 10`, appID)
	if err != nil {
		return nil, err
	}
	defer topIntegralRows.Close()

	for topIntegralRows.Next() {
		var item pointdomain.AppTopUser
		if err := topIntegralRows.Scan(&item.ID, &item.Account, &item.Nickname, &item.Avatar, &item.Integral); err != nil {
			return nil, err
		}
		result.Integral.TopUsers = append(result.Integral.TopUsers, item)
	}
	if err := topIntegralRows.Err(); err != nil {
		return nil, err
	}

	topExperienceRows, err := r.pool.Query(ctx, `
SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), u.experience
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1
ORDER BY u.experience DESC, u.id ASC
LIMIT 10`, appID)
	if err != nil {
		return nil, err
	}
	defer topExperienceRows.Close()

	for topExperienceRows.Next() {
		var item pointdomain.AppTopUser
		if err := topExperienceRows.Scan(&item.ID, &item.Account, &item.Nickname, &item.Avatar, &item.Experience); err != nil {
			return nil, err
		}
		result.Experience.TopUsers = append(result.Experience.TopUsers, item)
	}
	if err := topExperienceRows.Err(); err != nil {
		return nil, err
	}

	dailyByDate := make(map[string]*pointdomain.AppDailyTransactionStat, timeRange)
	integralDailyRows, err := r.pool.Query(ctx, `
SELECT TIMEZONE($3, created_at)::date AS day,
	COUNT(*) AS transaction_count,
	COALESCE(SUM(CASE WHEN amount > 0 THEN amount ELSE 0 END), 0) AS earned,
	COALESCE(SUM(CASE WHEN amount < 0 THEN ABS(amount) ELSE 0 END), 0) AS consumed,
	COUNT(DISTINCT user_id) AS active_users
FROM integral_transactions
WHERE appid = $1 AND status = 'completed' AND created_at >= $2
GROUP BY day
ORDER BY day ASC`, appID, startDate.UTC(), timezone)
	if err != nil {
		return nil, err
	}
	defer integralDailyRows.Close()

	for integralDailyRows.Next() {
		var day time.Time
		var item pointdomain.AppDailyTransactionStat
		if err := integralDailyRows.Scan(&day, &item.IntegralTransactionCount, &item.IntegralEarned, &item.IntegralConsumed, &item.IntegralActiveUsers); err != nil {
			return nil, err
		}
		item.Date = day.Format("2006-01-02")
		dailyByDate[item.Date] = &item
	}
	if err := integralDailyRows.Err(); err != nil {
		return nil, err
	}

	experienceDailyRows, err := r.pool.Query(ctx, `
SELECT TIMEZONE($3, created_at)::date AS day,
	COUNT(*) AS transaction_count,
	COALESCE(SUM(amount), 0) AS experience_gained,
	COALESCE(SUM(CASE WHEN is_level_up THEN 1 ELSE 0 END), 0) AS level_ups,
	COUNT(DISTINCT user_id) AS active_users
FROM experience_transactions
WHERE appid = $1 AND status = 'completed' AND created_at >= $2
GROUP BY day
ORDER BY day ASC`, appID, startDate.UTC(), timezone)
	if err != nil {
		return nil, err
	}
	defer experienceDailyRows.Close()

	for experienceDailyRows.Next() {
		var day time.Time
		var count int64
		var gained int64
		var levelUps int64
		var activeUsers int64
		if err := experienceDailyRows.Scan(&day, &count, &gained, &levelUps, &activeUsers); err != nil {
			return nil, err
		}
		dateKey := day.Format("2006-01-02")
		item, ok := dailyByDate[dateKey]
		if !ok {
			item = &pointdomain.AppDailyTransactionStat{Date: dateKey}
			dailyByDate[dateKey] = item
		}
		item.ExperienceTransactionCount = count
		item.ExperienceGained = gained
		item.ExperienceLevelUps = levelUps
		item.ExperienceActiveUsers = activeUsers
	}
	if err := experienceDailyRows.Err(); err != nil {
		return nil, err
	}

	dates := make([]string, 0, len(dailyByDate))
	for date := range dailyByDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		result.DailyStats = append(result.DailyStats, *dailyByDate[date])
	}

	return result, nil
}

func (r *Repository) GetIntegralRankings(ctx context.Context, appID int64, page int, limit int, currentUserID int64) (*pointdomain.RankingResponse, error) {
	return r.getUserMetricRankings(ctx, appID, page, limit, currentUserID, "integral")
}

func (r *Repository) GetExperienceRankings(ctx context.Context, appID int64, page int, limit int, currentUserID int64) (*pointdomain.RankingResponse, error) {
	return r.getUserMetricRankings(ctx, appID, page, limit, currentUserID, "experience")
}

func (r *Repository) GetLevelRankings(ctx context.Context, appID int64, page int, limit int, currentUserID int64) (*pointdomain.RankingResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE appid = $1 AND enabled = true AND (disabled_end_time IS NULL OR disabled_end_time <= NOW())`, appID).Scan(&total); err != nil {
		return nil, err
	}

	query := `
SELECT u.id, u.account, COALESCE(lr.current_level, 1), u.experience, COALESCE(p.nickname, ''), COALESCE(p.avatar, '')
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
LEFT JOIN user_level_records lr ON lr.user_id = u.id AND lr.appid = u.appid
WHERE u.appid = $1 AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
ORDER BY COALESCE(lr.current_level, 1) DESC, u.experience DESC, u.id ASC
LIMIT $2 OFFSET $3`

	scheme, _, err := r.LevelScheme(ctx, appID)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, query, appID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]pointdomain.RankingItem, 0, limit)
	for rows.Next() {
		var item pointdomain.RankingItem
		var currentLevel int
		if err := rows.Scan(&item.UserID, &item.Account, &currentLevel, &item.Experience, &item.Nickname, &item.Avatar); err != nil {
			return nil, err
		}
		state := scheme.StateOf(currentLevel, item.Experience)
		item.LevelName = state.Config.Name
		item.Progress = state.Progress
		item.Type = "level"
		item.Value = int64(state.Level)
		item.Rank = offset + len(items) + 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	response := &pointdomain.RankingResponse{
		Type:       "level",
		Page:       page,
		Limit:      limit,
		Total:      total,
		Items:      items,
		TotalPages: int(math.Ceil(float64(total) / float64(limit))),
	}
	if currentUserID > 0 {
		myRank, err := r.getMyLevelRank(ctx, appID, currentUserID)
		if err != nil {
			return nil, err
		}
		response.MyRank = myRank
	}
	return response, nil
}

func (r *Repository) GetTodaySignRankings(ctx context.Context, appID int64, now time.Time, page int, limit int, currentUserID int64) (*pointdomain.RankingResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	signDate := now.Format("2006-01-02")

	var total int64
	countQuery := `SELECT COUNT(*) FROM daily_signins ds JOIN users u ON u.id = ds.user_id WHERE ds.appid = $1 AND ds.sign_date = $2 AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())`
	if err := r.pool.QueryRow(ctx, countQuery, appID, signDate).Scan(&total); err != nil {
		return nil, err
	}

	query := `SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), ds.signed_at, ds.consecutive_days
FROM daily_signins ds
JOIN users u ON u.id = ds.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE ds.appid = $1 AND ds.sign_date = $2
ORDER BY ds.signed_at ASC, ds.id ASC
LIMIT $3 OFFSET $4`
	rows, err := r.pool.Query(ctx, query, appID, signDate, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]pointdomain.RankingItem, 0, limit)
	for rows.Next() {
		var item pointdomain.RankingItem
		var signedAt time.Time
		if err := rows.Scan(&item.UserID, &item.Account, &item.Nickname, &item.Avatar, &signedAt, &item.ConsecutiveDays); err != nil {
			return nil, err
		}
		item.Type = "sign_today"
		item.Value = int64(item.ConsecutiveDays)
		item.SignedAt = &signedAt
		item.Period = signDate
		item.Rank = offset + len(items) + 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	response := &pointdomain.RankingResponse{
		Type:       "sign_today",
		Page:       page,
		Limit:      limit,
		Total:      total,
		Items:      items,
		TotalPages: int(math.Ceil(float64(total) / float64(limit))),
	}
	if currentUserID > 0 {
		myRank, err := r.GetMyTodaySignRank(ctx, appID, currentUserID, now)
		if err != nil {
			return nil, err
		}
		response.MyRank = myRank
	}
	return response, nil
}

func (r *Repository) GetConsecutiveSignRankings(ctx context.Context, appID int64, page int, limit int, currentUserID int64) (*pointdomain.RankingResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit

	var total int64
	countQuery := `SELECT COUNT(*) FROM sign_stats ss JOIN users u ON u.id = ss.user_id WHERE ss.appid = $1 AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())`
	if err := r.pool.QueryRow(ctx, countQuery, appID).Scan(&total); err != nil {
		return nil, err
	}

	query := `SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), ss.consecutive_days, ss.total_sign_days, ss.last_sign_date, ss.last_sign_at
FROM sign_stats ss
JOIN users u ON u.id = ss.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE ss.appid = $1
ORDER BY ss.consecutive_days DESC, ss.total_sign_days DESC, ss.user_id ASC
LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, query, appID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]pointdomain.RankingItem, 0, limit)
	for rows.Next() {
		var item pointdomain.RankingItem
		var lastSignDate *time.Time
		if err := rows.Scan(&item.UserID, &item.Account, &item.Nickname, &item.Avatar, &item.ConsecutiveDays, &item.TotalSignDays, &lastSignDate, &item.LastSignAt); err != nil {
			return nil, err
		}
		item.Type = "sign_consecutive"
		item.Value = int64(item.ConsecutiveDays)
		if lastSignDate != nil {
			item.LastSignDate = lastSignDate.Format("2006-01-02")
		}
		item.Rank = offset + len(items) + 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	response := &pointdomain.RankingResponse{
		Type:       "sign_consecutive",
		Page:       page,
		Limit:      limit,
		Total:      total,
		Items:      items,
		TotalPages: int(math.Ceil(float64(total) / float64(limit))),
	}
	if currentUserID > 0 {
		myRank, err := r.GetMyConsecutiveSignRank(ctx, appID, currentUserID)
		if err != nil {
			return nil, err
		}
		response.MyRank = myRank
	}
	return response, nil
}

func (r *Repository) GetMonthlySignRankings(ctx context.Context, appID int64, now time.Time, page int, limit int, currentUserID int64) (*pointdomain.RankingResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	monthKey := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	period := now.Format("2006-01")

	var total int64
	countQuery := `SELECT COUNT(*) FROM sign_monthly_stats sms JOIN users u ON u.id = sms.user_id WHERE sms.appid = $1 AND sms.month_key = $2 AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())`
	if err := r.pool.QueryRow(ctx, countQuery, appID, monthKey).Scan(&total); err != nil {
		return nil, err
	}

	query := `SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), sms.sign_days, sms.total_integral_reward, sms.total_experience_reward, sms.last_sign_at
FROM sign_monthly_stats sms
JOIN users u ON u.id = sms.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE sms.appid = $1 AND sms.month_key = $2
ORDER BY sms.sign_days DESC, sms.last_sign_at ASC, sms.user_id ASC
LIMIT $3 OFFSET $4`
	rows, err := r.pool.Query(ctx, query, appID, monthKey, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]pointdomain.RankingItem, 0, limit)
	for rows.Next() {
		var item pointdomain.RankingItem
		var totalIntegral int64
		var totalExperience int64
		if err := rows.Scan(&item.UserID, &item.Account, &item.Nickname, &item.Avatar, &item.TotalSignDays, &totalIntegral, &totalExperience, &item.LastSignAt); err != nil {
			return nil, err
		}
		item.Type = "sign_monthly"
		item.Value = item.TotalSignDays
		item.Period = period
		item.Rank = offset + len(items) + 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	response := &pointdomain.RankingResponse{
		Type:       "sign_monthly",
		Page:       page,
		Limit:      limit,
		Total:      total,
		Items:      items,
		TotalPages: int(math.Ceil(float64(total) / float64(limit))),
	}
	if currentUserID > 0 {
		myRank, err := r.GetMyMonthlySignRank(ctx, appID, currentUserID, now)
		if err != nil {
			return nil, err
		}
		response.MyRank = myRank
	}
	return response, nil
}

// GetMyIntegralRank 公开：查询当前用户的积分排名（供 service 层单独刷新 myRank 使用，不走排行榜列表缓存）
func (r *Repository) GetMyIntegralRank(ctx context.Context, appID int64, userID int64) (*pointdomain.RankingItem, error) {
	return r.getMyMetricRank(ctx, appID, userID, "integral")
}

// GetMyExperienceRank 公开：查询当前用户的经验排名
func (r *Repository) GetMyExperienceRank(ctx context.Context, appID int64, userID int64) (*pointdomain.RankingItem, error) {
	return r.getMyMetricRank(ctx, appID, userID, "experience")
}

// GetMyLevelRank 公开：查询当前用户的等级排名
func (r *Repository) GetMyLevelRank(ctx context.Context, appID int64, userID int64) (*pointdomain.RankingItem, error) {
	return r.getMyLevelRank(ctx, appID, userID)
}

func (r *Repository) getUserMetricRankings(ctx context.Context, appID int64, page int, limit int, currentUserID int64, metric string) (*pointdomain.RankingResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE appid = $1 AND enabled = true AND (disabled_end_time IS NULL OR disabled_end_time <= NOW())`, appID).Scan(&total); err != nil {
		return nil, err
	}

	query := `SELECT u.id, u.account, ` + metric + `, COALESCE(p.nickname, ''), COALESCE(p.avatar, '') FROM users u LEFT JOIN user_profiles p ON p.user_id = u.id WHERE u.appid = $1 AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW()) ORDER BY ` + metric + ` DESC, u.id ASC LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, query, appID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]pointdomain.RankingItem, 0, limit)
	for rows.Next() {
		var item pointdomain.RankingItem
		var value int64
		if err := rows.Scan(&item.UserID, &item.Account, &value, &item.Nickname, &item.Avatar); err != nil {
			return nil, err
		}
		item.Type = metric
		item.Value = value
		item.Rank = offset + len(items) + 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	response := &pointdomain.RankingResponse{
		Type:       metric,
		Page:       page,
		Limit:      limit,
		Total:      total,
		Items:      items,
		TotalPages: int(math.Ceil(float64(total) / float64(limit))),
	}
	if currentUserID > 0 {
		myRank, err := r.getMyMetricRank(ctx, appID, currentUserID, metric)
		if err != nil {
			return nil, err
		}
		response.MyRank = myRank
	}
	return response, nil
}

func (r *Repository) getMyMetricRank(ctx context.Context, appID int64, userID int64, metric string) (*pointdomain.RankingItem, error) {
	query := `SELECT u.id, u.account, ` + metric + `, COALESCE(p.nickname, ''), COALESCE(p.avatar, '') FROM users u LEFT JOIN user_profiles p ON p.user_id = u.id WHERE u.id = $1 AND u.appid = $2 LIMIT 1`
	var item pointdomain.RankingItem
	if err := r.pool.QueryRow(ctx, query, userID, appID).Scan(&item.UserID, &item.Account, &item.Value, &item.Nickname, &item.Avatar); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	rankQuery := `SELECT COUNT(*) + 1 FROM users WHERE appid = $1 AND enabled = true AND (disabled_end_time IS NULL OR disabled_end_time <= NOW()) AND ` + metric + ` > (SELECT ` + metric + ` FROM users WHERE id = $2 AND appid = $1)`
	var rank int64
	if err := r.pool.QueryRow(ctx, rankQuery, appID, userID).Scan(&rank); err != nil {
		return nil, err
	}
	item.Rank = int(rank)
	item.Type = metric
	return &item, nil
}

func (r *Repository) getMyLevelRank(ctx context.Context, appID int64, userID int64) (*pointdomain.RankingItem, error) {
	scheme, _, err := r.LevelScheme(ctx, appID)
	if err != nil {
		return nil, err
	}
	var item pointdomain.RankingItem
	var currentLevel int
	if err := r.pool.QueryRow(ctx, `SELECT u.id, u.account, COALESCE(lr.current_level, 1), u.experience, COALESCE(p.nickname, ''), COALESCE(p.avatar, '')
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
LEFT JOIN user_level_records lr ON lr.user_id = u.id AND lr.appid = u.appid
WHERE u.id = $2 AND u.appid = $1`, appID, userID).Scan(&item.UserID, &item.Account, &currentLevel, &item.Experience, &item.Nickname, &item.Avatar); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	var rank int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) + 1
FROM users u
LEFT JOIN user_level_records lr ON lr.user_id = u.id AND lr.appid = u.appid
WHERE u.appid = $1 AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
  AND (COALESCE(lr.current_level, 1) > $2 OR (COALESCE(lr.current_level, 1) = $2 AND u.experience > $3))`,
		appID, currentLevel, item.Experience).Scan(&rank); err != nil {
		return nil, err
	}

	state := scheme.StateOf(currentLevel, item.Experience)
	item.LevelName = state.Config.Name
	item.Progress = state.Progress
	item.Rank = int(rank)
	item.Type = "level"
	item.Value = int64(state.Level)
	return &item, nil
}

func (r *Repository) GetMyTodaySignRank(ctx context.Context, appID int64, userID int64, now time.Time) (*pointdomain.RankingItem, error) {
	signDate := now.Format("2006-01-02")
	query := `SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), ds.signed_at, ds.consecutive_days, ds.id
FROM daily_signins ds
JOIN users u ON u.id = ds.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE ds.appid = $1 AND ds.user_id = $2 AND ds.sign_date = $3
LIMIT 1`
	var item pointdomain.RankingItem
	var signedAt time.Time
	var consecutiveDays int
	var signID int64
	if err := r.pool.QueryRow(ctx, query, appID, userID, signDate).Scan(&item.UserID, &item.Account, &item.Nickname, &item.Avatar, &signedAt, &consecutiveDays, &signID); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	rankQuery := `SELECT COUNT(*) + 1
FROM daily_signins ds
JOIN users u ON u.id = ds.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
WHERE ds.appid = $1 AND ds.sign_date = $2
  AND (ds.signed_at < $3 OR (ds.signed_at = $3 AND ds.id < $4))`
	var rank int64
	if err := r.pool.QueryRow(ctx, rankQuery, appID, signDate, signedAt, signID).Scan(&rank); err != nil {
		return nil, err
	}
	item.Rank = int(rank)
	item.Type = "sign_today"
	item.Value = int64(consecutiveDays)
	item.ConsecutiveDays = consecutiveDays
	item.SignedAt = &signedAt
	item.Period = signDate
	return &item, nil
}

func (r *Repository) GetMyConsecutiveSignRank(ctx context.Context, appID int64, userID int64) (*pointdomain.RankingItem, error) {
	query := `SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), ss.consecutive_days, ss.total_sign_days, ss.last_sign_date, ss.last_sign_at
FROM sign_stats ss
JOIN users u ON u.id = ss.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE ss.appid = $1 AND ss.user_id = $2
LIMIT 1`
	var item pointdomain.RankingItem
	var lastSignDate *time.Time
	if err := r.pool.QueryRow(ctx, query, appID, userID).Scan(&item.UserID, &item.Account, &item.Nickname, &item.Avatar, &item.ConsecutiveDays, &item.TotalSignDays, &lastSignDate, &item.LastSignAt); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	rankQuery := `SELECT COUNT(*) + 1
FROM sign_stats ss
JOIN users u ON u.id = ss.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
WHERE ss.appid = $1
  AND (ss.consecutive_days > $2 OR (ss.consecutive_days = $2 AND ss.total_sign_days > $3) OR (ss.consecutive_days = $2 AND ss.total_sign_days = $3 AND ss.user_id < $4))`
	var rank int64
	if err := r.pool.QueryRow(ctx, rankQuery, appID, item.ConsecutiveDays, item.TotalSignDays, userID).Scan(&rank); err != nil {
		return nil, err
	}
	item.Rank = int(rank)
	item.Type = "sign_consecutive"
	item.Value = int64(item.ConsecutiveDays)
	if lastSignDate != nil {
		item.LastSignDate = lastSignDate.Format("2006-01-02")
	}
	return &item, nil
}

func (r *Repository) GetMyMonthlySignRank(ctx context.Context, appID int64, userID int64, now time.Time) (*pointdomain.RankingItem, error) {
	monthKey := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	period := now.Format("2006-01")
	query := `SELECT u.id, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''), sms.sign_days, sms.last_sign_at
FROM sign_monthly_stats sms
JOIN users u ON u.id = sms.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE sms.appid = $1 AND sms.month_key = $2 AND sms.user_id = $3
LIMIT 1`
	var item pointdomain.RankingItem
	if err := r.pool.QueryRow(ctx, query, appID, monthKey, userID).Scan(&item.UserID, &item.Account, &item.Nickname, &item.Avatar, &item.TotalSignDays, &item.LastSignAt); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	rankQuery := `SELECT COUNT(*) + 1
FROM sign_monthly_stats sms
JOIN users u ON u.id = sms.user_id AND u.enabled = true AND (u.disabled_end_time IS NULL OR u.disabled_end_time <= NOW())
WHERE sms.appid = $1 AND sms.month_key = $2
  AND (sms.sign_days > $3 OR (sms.sign_days = $3 AND sms.last_sign_at < $4) OR (sms.sign_days = $3 AND sms.last_sign_at = $4 AND sms.user_id < $5))`
	var rank int64
	if err := r.pool.QueryRow(ctx, rankQuery, appID, monthKey, item.TotalSignDays, item.LastSignAt, userID).Scan(&rank); err != nil {
		return nil, err
	}
	item.Rank = int(rank)
	item.Type = "sign_monthly"
	item.Value = item.TotalSignDays
	item.Period = period
	return &item, nil
}

func (r *Repository) ResetUserIDSequence(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `SELECT setval(pg_get_serial_sequence('users', 'id'), COALESCE((SELECT MAX(id) FROM users), 1), true)`)
	return err
}

func (r *Repository) InsertLoginAudit(ctx context.Context, appID int64, userID int64, loginType string, provider string, tokenJTI string, ip string, deviceID string, userAgent string, status string, metadata map[string]any) error {
	metadataJSON, _ := json.Marshal(metadata)
	query := `INSERT INTO login_audit_logs (user_id, appid, login_type, provider, token_jti, login_ip, device_id, user_agent, status, metadata) VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::inet, $7, $8, $9, $10)`
	_, err := r.pool.Exec(ctx, query, nullableInt64(userID), appID, loginType, nullableString(provider), nullableString(tokenJTI), nullableString(ip), nullableString(deviceID), nullableString(userAgent), status, metadataJSON)
	return err
}

func (r *Repository) InsertSessionAudit(ctx context.Context, appID int64, userID int64, tokenJTI string, eventType string, metadata map[string]any) error {
	metadataJSON, _ := json.Marshal(metadata)
	query := `INSERT INTO session_audit_logs (user_id, appid, token_jti, event_type, metadata) VALUES ($1, $2, $3, $4, $5)`
	_, err := r.pool.Exec(ctx, query, nullableInt64(userID), appID, tokenJTI, eventType, metadataJSON)
	return err
}

// userColumns 是 scanUser 读取的列，顺序与 Scan 的参数一一对应。
// 凡是交给 scanUser 的查询都必须用它拼 SELECT / RETURNING：手写列清单在加列时会漏改，
// 漏一处就是运行时的「number of field descriptions must equal number of destinations」。
const userColumns = `id, public_id, appid, account, COALESCE(password_hash, ''), integral, experience, enabled, disabled_end_time, vip_expire_at, vip_lifetime_at, created_at, updated_at, number, number_tier`

func scanUser(row interface{ Scan(dest ...any) error }) (*userdomain.User, error) {
	var user userdomain.User
	if err := row.Scan(&user.ID, &user.PublicID, &user.AppID, &user.Account, &user.PasswordHash, &user.Integral, &user.Experience, &user.Enabled, &user.DisabledEndTime, &user.VIPExpireAt, &user.VIPLifetimeAt, &user.CreatedAt, &user.UpdatedAt, &user.Number, &user.NumberTier); err != nil {
		return nil, normalizeNotFound(err)
	}
	return &user, nil
}

func scanAdminUser(row interface{ Scan(dest ...any) error }) (*userdomain.AdminUserView, error) {
	var item userdomain.AdminUserView
	var extraBytes []byte
	if err := row.Scan(
		&item.ID,
		&item.PublicID,
		&item.Number,
		&item.NumberTier,
		&item.AppID,
		&item.Account,
		&item.Integral,
		&item.Experience,
		&item.Enabled,
		&item.DisabledEndTime,
		&item.VIPExpireAt,
		&item.VIPLifetimeAt,
		&item.CreatedAt,
		&item.UpdatedAt,
		&item.Nickname,
		&item.Avatar,
		&item.Email,
		&item.Phone,
		&item.InviteCode,
		&item.RegisterIP,
		&item.RegisterTime,
		&item.RegisterProvince,
		&item.RegisterCity,
		&item.RegisterISP,
		&item.DisabledReason,
		&item.MarkCode,
		&extraBytes,
	); err != nil {
		return nil, normalizeNotFound(err)
	}
	_ = json.Unmarshal(extraBytes, &item.Extra)
	hydrateAdminUserLegacyFields(&item)
	return &item, nil
}

func hydrateAdminUserLegacyFields(item *userdomain.AdminUserView) {
	if item == nil {
		return
	}
	item.RegisterIP = firstNonEmpty(item.RegisterIP, stringFromMap(item.Extra, "register_ip"))
	item.InviteCode = firstNonEmpty(item.InviteCode, stringFromMap(item.Extra, "invite_code"))
	item.RegisterProvince = firstNonEmpty(item.RegisterProvince, stringFromMap(item.Extra, "register_province"))
	item.RegisterCity = firstNonEmpty(item.RegisterCity, stringFromMap(item.Extra, "register_city"))
	item.RegisterISP = firstNonEmpty(item.RegisterISP, stringFromMap(item.Extra, "register_isp"))
	item.DisabledReason = firstNonEmpty(item.DisabledReason, stringFromMap(item.Extra, "disabled_reason"))
	item.MarkCode = firstNonEmpty(item.MarkCode, stringFromMap(item.Extra, "markcode"))

	if item.RegisterTime == nil {
		item.RegisterTime = timeFromMap(item.Extra, "register_time")
	}
	if item.RegisterTime == nil {
		createdAt := item.CreatedAt.UTC()
		item.RegisterTime = &createdAt
	}
	// 永久会员的到期时间在迁移时被有意清空（见 000091），不能再从老系统的原始字段里补回来
	if item.VIPExpireAt == nil && item.VIPLifetimeAt == nil {
		item.VIPExpireAt = timeFromMap(item.Extra, "legacy_vip_time")
	}
	if item.VIPExpireAt == nil && item.VIPLifetimeAt == nil {
		item.VIPExpireAt = timeFromMap(item.Extra, "vip_expire_at")
	}
}

func hydrateUserProfileLegacyFields(profile *userdomain.Profile) {
	if profile == nil {
		return
	}
	if profile.Extra == nil {
		profile.Extra = map[string]any{}
	}
	profile.Phone = firstNonEmpty(profile.Phone, stringFromMap(profile.Extra, "phone"))
	profile.Role = firstNonEmpty(profile.Role, stringFromMap(profile.Extra, "role"))
	profile.MarkCode = firstNonEmpty(profile.MarkCode, stringFromMap(profile.Extra, "markcode"))
	profile.CustomID = firstNonEmpty(profile.CustomID, stringFromMap(profile.Extra, "custom_id"))
	if profile.CustomIDCount == nil {
		profile.CustomIDCount = intPtrFromMap(profile.Extra, "custom_id_count")
	}
	profile.InviteCode = firstNonEmpty(profile.InviteCode, stringFromMap(profile.Extra, "invite_code"))
	profile.ParentInviteAccount = firstNonEmpty(profile.ParentInviteAccount, stringFromMap(profile.Extra, "parent_invite_account"))
	profile.RegisterIP = firstNonEmpty(profile.RegisterIP, stringFromMap(profile.Extra, "register_ip"))
	profile.RegisterISP = firstNonEmpty(profile.RegisterISP, stringFromMap(profile.Extra, "register_isp"))
	profile.RegisterProvince = firstNonEmpty(profile.RegisterProvince, stringFromMap(profile.Extra, "register_province"))
	profile.RegisterCity = firstNonEmpty(profile.RegisterCity, stringFromMap(profile.Extra, "register_city"))
	profile.DisabledReason = firstNonEmpty(profile.DisabledReason, stringFromMap(profile.Extra, "disabled_reason"))
	if profile.RegisterTime == nil {
		profile.RegisterTime = timeFromMap(profile.Extra, "register_time")
	}
}

func hydrateUserSecurityStateFromExtra(state *userdomain.ProfileSecurityState, extra map[string]any) {
	if state == nil || len(extra) == 0 {
		return
	}
	if state.PasswordChangedAt == nil {
		state.PasswordChangedAt = timeFromMap(extra, "password_changed_at")
	}
	if state.PasswordExpiresAt == nil {
		state.PasswordExpiresAt = timeFromMap(extra, "password_expires_at")
	}
	if state.PasswordStrengthScore == nil {
		state.PasswordStrengthScore = intPtrFromMap(extra, "password_strength_score")
	}
	if state.PasswordChangeRequired == nil {
		state.PasswordChangeRequired = boolPtrFromMap(extra, "password_change_required")
	}
}

func scanApp(row interface{ Scan(dest ...any) error }) (*appdomain.App, error) {
	var item appdomain.App
	var settings []byte
	if err := row.Scan(&item.ID, &item.Name, &item.AppKey, &item.Status, &item.DisabledReason, &item.RegisterStatus, &item.DisabledRegisterReason, &item.LoginStatus, &item.DisabledLoginReason, &settings, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return nil, normalizeNotFound(err)
	}
	_ = json.Unmarshal(settings, &item.Settings)
	return &item, nil
}

func scanDailySign(row interface{ Scan(dest ...any) error }) (*userdomain.DailySignIn, error) {
	var sign userdomain.DailySignIn
	var signDate time.Time
	if err := row.Scan(&sign.ID, &sign.UserID, &sign.AppID, &sign.SignedAt, &signDate, &sign.IntegralReward, &sign.ExperienceReward, &sign.IntegralBefore, &sign.IntegralAfter, &sign.ExperienceBefore, &sign.ExperienceAfter, &sign.ConsecutiveDays, &sign.RewardMultiplier, &sign.BonusType, &sign.BonusDescription, &sign.SignInSource, &sign.DeviceInfo, &sign.IPAddress, &sign.Location, &sign.CreatedAt); err != nil {
		return nil, normalizeNotFound(err)
	}
	sign.SignDate = signDate.Format("2006-01-02")
	return &sign, nil
}

func scanAppSignInRecord(row interface{ Scan(dest ...any) error }) (*appdomain.AppSignInRecordItem, error) {
	var item appdomain.AppSignInRecordItem
	var signDate time.Time
	if err := row.Scan(
		&item.ID,
		&item.UserID,
		&item.AppID,
		&item.Account,
		&item.Nickname,
		&item.Avatar,
		&item.Email,
		&item.Phone,
		&signDate,
		&item.SignedAt,
		&item.IntegralReward,
		&item.ExperienceReward,
		&item.ConsecutiveDays,
		&item.RewardMultiplier,
		&item.BonusType,
		&item.BonusDescription,
		&item.SignInSource,
		&item.DeviceInfo,
		&item.IPAddress,
		&item.Location,
		&item.CreatedAt,
	); err != nil {
		return nil, err
	}
	item.SignDate = signDate.Format("2006-01-02")
	return &item, nil
}

func scanSignStats(row interface{ Scan(dest ...any) error }) (*userdomain.SignStats, error) {
	var item userdomain.SignStats
	var lastSignDate *time.Time
	if err := row.Scan(&item.UserID, &item.AppID, &lastSignDate, &item.LastSignAt, &item.ConsecutiveDays, &item.TotalSignDays, &item.TotalIntegralReward, &item.TotalExperienceReward, &item.UpdatedAt); err != nil {
		return nil, normalizeNotFound(err)
	}
	if lastSignDate != nil {
		item.LastSignDate = lastSignDate.Format("2006-01-02")
	}
	return &item, nil
}

func scanSettingRecord(row interface{ Scan(dest ...any) error }) (*userdomain.SettingRecord, error) {
	var item userdomain.SettingRecord
	var raw []byte
	if err := row.Scan(&item.ID, &item.UserID, &item.AppID, &item.Category, &raw, &item.Version, &item.IsActive, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return nil, normalizeNotFound(err)
	}
	_ = json.Unmarshal(raw, &item.Settings)
	return &item, nil
}

func scanTransaction(row interface{ Scan(dest ...any) error }) (*pointdomain.Transaction, error) {
	var item pointdomain.Transaction
	var sourceID *int64
	var extra []byte
	if err := row.Scan(&item.ID, &item.TransactionNo, &item.UserID, &item.AppID, &item.Type, &item.Category, &item.Amount, &item.BalanceBefore, &item.BalanceAfter, &item.LevelBefore, &item.LevelAfter, &item.Status, &item.Title, &item.Description, &sourceID, &item.SourceType, &item.Multiplier, &item.IsLevelUp, &item.ClientIP, &item.UserAgent, &extra, &item.CreatedAt); err != nil {
		return nil, err
	}
	item.SourceID = sourceID
	_ = json.Unmarshal(extra, &item.ExtraData)
	return &item, nil
}

func scanLoginAudit(row interface{ Scan(dest ...any) error }) (*appdomain.LoginAuditItem, error) {
	var item appdomain.LoginAuditItem
	var userID *int64
	var metadata []byte
	if err := row.Scan(
		&item.ID,
		&userID,
		&item.AppID,
		&item.Account,
		&item.Nickname,
		&item.LoginType,
		&item.Provider,
		&item.TokenJTI,
		&item.LoginIP,
		&item.DeviceID,
		&item.UserAgent,
		&item.Status,
		&metadata,
		&item.CreatedAt,
	); err != nil {
		return nil, err
	}
	item.UserID = userID
	_ = json.Unmarshal(metadata, &item.Metadata)
	return &item, nil
}

func scanSessionAudit(row interface{ Scan(dest ...any) error }) (*appdomain.SessionAuditItem, error) {
	var item appdomain.SessionAuditItem
	var userID *int64
	var metadata []byte
	if err := row.Scan(
		&item.ID,
		&userID,
		&item.AppID,
		&item.Account,
		&item.Nickname,
		&item.TokenJTI,
		&item.EventType,
		&metadata,
		&item.CreatedAt,
	); err != nil {
		return nil, err
	}
	item.UserID = userID
	_ = json.Unmarshal(metadata, &item.Metadata)
	return &item, nil
}

func buildLoginAuditFilter(appID int64, keyword string, status string) (string, []any) {
	status = strings.TrimSpace(status)
	keyword = strings.TrimSpace(keyword)

	baseQuery := ` FROM login_audit_logs l
LEFT JOIN users u ON u.id = l.user_id
LEFT JOIN user_profiles p ON p.user_id = l.user_id
WHERE l.appid = $1`
	args := []any{appID}

	if status != "" && status != "all" {
		baseQuery += fmt.Sprintf(" AND l.status = $%d", len(args)+1)
		args = append(args, status)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		baseQuery += fmt.Sprintf(`
  AND (
    COALESCE(u.account, '') ILIKE $%d
    OR COALESCE(p.nickname, '') ILIKE $%d
    OR COALESCE(HOST(l.login_ip), '') ILIKE $%d
    OR COALESCE(l.device_id, '') ILIKE $%d
    OR COALESCE(l.user_agent, '') ILIKE $%d
    OR COALESCE(l.provider, '') ILIKE $%d
  )`, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1)
		args = append(args, like)
	}
	return baseQuery, args
}

func buildSessionAuditFilter(appID int64, keyword string, eventType string) (string, []any) {
	eventType = strings.TrimSpace(eventType)
	keyword = strings.TrimSpace(keyword)

	baseQuery := ` FROM session_audit_logs s
LEFT JOIN users u ON u.id = s.user_id
LEFT JOIN user_profiles p ON p.user_id = s.user_id
WHERE s.appid = $1`
	args := []any{appID}

	if eventType != "" && eventType != "all" {
		baseQuery += fmt.Sprintf(" AND s.event_type = $%d", len(args)+1)
		args = append(args, eventType)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		baseQuery += fmt.Sprintf(`
  AND (
    COALESCE(u.account, '') ILIKE $%d
    OR COALESCE(p.nickname, '') ILIKE $%d
    OR COALESCE(s.token_jti, '') ILIKE $%d
    OR COALESCE(s.event_type, '') ILIKE $%d
    OR COALESCE(s.metadata->>'ip', '') ILIKE $%d
    OR COALESCE(s.metadata->>'device_id', '') ILIKE $%d
    OR COALESCE(s.metadata->>'user_agent', '') ILIKE $%d
  )`, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1, len(args)+1)
		args = append(args, like)
	}
	return baseQuery, args
}

func buildUserLoginAuditFilter(appID int64, userID int64, status string) (string, []any) {
	status = strings.TrimSpace(status)

	baseQuery := ` FROM login_audit_logs l
LEFT JOIN users u ON u.id = l.user_id
LEFT JOIN user_profiles p ON p.user_id = l.user_id
WHERE l.appid = $1 AND l.user_id = $2`
	args := []any{appID, userID}
	if status != "" && status != "all" {
		baseQuery += fmt.Sprintf(" AND l.status = $%d", len(args)+1)
		args = append(args, status)
	}
	return baseQuery, args
}

// appendAuditRange 给单用户审计查询追加关键词（在给定列里 ILIKE）与时间区间（左闭右开）。
func appendAuditRange(baseQuery string, args []any, alias string, keyword string, from, to *time.Time, columns ...string) (string, []any) {
	if keyword = strings.TrimSpace(keyword); keyword != "" && len(columns) > 0 {
		args = append(args, "%"+escapeLikePattern(keyword)+"%")
		placeholder := fmt.Sprintf("$%d", len(args))
		parts := make([]string, len(columns))
		for i, column := range columns {
			parts[i] = column + " ILIKE " + placeholder
		}
		baseQuery += " AND (" + strings.Join(parts, " OR ") + ")"
	}
	if from != nil {
		args = append(args, *from)
		baseQuery += fmt.Sprintf(" AND %s.created_at >= $%d", alias, len(args))
	}
	if to != nil {
		args = append(args, *to)
		baseQuery += fmt.Sprintf(" AND %s.created_at < $%d", alias, len(args))
	}
	return baseQuery, args
}

func buildUserSessionAuditFilter(appID int64, userID int64, eventType string) (string, []any) {
	eventType = strings.TrimSpace(eventType)

	baseQuery := ` FROM session_audit_logs s
LEFT JOIN users u ON u.id = s.user_id
LEFT JOIN user_profiles p ON p.user_id = s.user_id
WHERE s.appid = $1 AND s.user_id = $2`
	args := []any{appID, userID}
	if eventType != "" && eventType != "all" {
		baseQuery += fmt.Sprintf(" AND s.event_type = $%d", len(args)+1)
		args = append(args, eventType)
	}
	return baseQuery, args
}

func scanLevelRecord(row interface{ Scan(dest ...any) error }) (*levelRecordRow, error) {
	var item levelRecordRow
	if err := row.Scan(
		&item.UserID,
		&item.AppID,
		&item.CurrentLevel,
		&item.CurrentExperience,
		&item.TotalExperience,
		&item.NextLevelExperience,
		&item.LevelProgress,
		&item.HighestLevel,
		&item.LevelUpCount,
		&item.LastLevelUpAt,
		&item.LockedLevel,
		&item.CappedLevel,
	); err != nil {
		return nil, normalizeNotFound(err)
	}
	return &item, nil
}

func normalizeNotFound(err error) error {
	if err == nil {
		return nil
	}
	if err == pgx.ErrNoRows {
		return nil
	}
	return err
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func IsUniqueViolation(err error) bool {
	return isUniqueViolation(err)
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableInt64(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func nullableTimePtr(value *time.Time) any {
	if value == nil || value.IsZero() {
		return nil
	}
	return value.UTC()
}

func nullableBoolPtr(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableIntPtr(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func signDateDelta(lastSignDate string, signDate time.Time) (int, error) {
	location := signDate.Location()
	if location == nil {
		location = time.UTC
	}
	lastDate, err := time.ParseInLocation("2006-01-02", lastSignDate, location)
	if err != nil {
		return 0, err
	}
	currentDate := time.Date(signDate.Year(), signDate.Month(), signDate.Day(), 0, 0, 0, 0, location)
	lastDate = time.Date(lastDate.Year(), lastDate.Month(), lastDate.Day(), 0, 0, 0, 0, location)
	return int(currentDate.Sub(lastDate) / (24 * time.Hour)), nil
}

func stringFromMap(data map[string]any, key string) string {
	if data == nil {
		return ""
	}
	value, ok := data[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%v", value))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

var migratedUserProfileExtraKeys = []string{
	"phone",
	"role",
	"markcode",
	"integral",
	"experience",
	"register_ip",
	"register_time",
	"register_province",
	"register_city",
	"register_isp",
	"disabled_reason",
	"parent_invite_account",
	"invite_code",
	"custom_id",
	"custom_id_count",
	"two_factor_enabled",
	"two_factor_method",
	"two_factor_enabled_at",
	"two_factor_disabled_at",
	"passkey_enabled",
	"passkey_enabled_at",
	"password_changed_at",
	"password_expires_at",
	"password_change_required",
	"password_strength_score",
	"legacy_vip_time",
}

func sanitizeUserProfileExtra(extra map[string]any) map[string]any {
	if len(extra) == 0 {
		return map[string]any{}
	}
	result := make(map[string]any, len(extra))
	for key, value := range extra {
		result[key] = value
	}
	for _, key := range migratedUserProfileExtraKeys {
		delete(result, key)
	}
	return result
}

func profileStringValue(explicit string, extra map[string]any, key string) any {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if extra == nil {
		return nil
	}
	value, ok := extra[key]
	if !ok || value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(fmt.Sprintf("%v", value))
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func profileBoolValue(explicit *bool, extra map[string]any, key string) any {
	if explicit != nil {
		return *explicit
	}
	return boolValueFromMap(extra, key)
}

func profileIntValue(explicit *int, extra map[string]any, key string) any {
	if explicit != nil {
		return *explicit
	}
	return intValueFromMap(extra, key)
}

func profileTimeValue(explicit *time.Time, extra map[string]any, key string) any {
	if explicit != nil {
		value := explicit.UTC()
		return value
	}
	parsed := timeFromMap(extra, key)
	if parsed == nil {
		return nil
	}
	return *parsed
}

func boolValueFromMap(data map[string]any, key string) any {
	if data == nil {
		return nil
	}
	value, ok := data[key]
	if !ok || value == nil {
		return nil
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil
		}
		return strings.EqualFold(trimmed, "true") || trimmed == "1"
	case float64:
		return typed != 0
	case int:
		return typed != 0
	case int64:
		return typed != 0
	default:
		return nil
	}
}

func boolPtrFromMap(data map[string]any, key string) *bool {
	value := boolValueFromMap(data, key)
	if value == nil {
		return nil
	}
	typed, ok := value.(bool)
	if !ok {
		return nil
	}
	result := typed
	return &result
}

func intValueFromMap(data map[string]any, key string) any {
	if data == nil {
		return nil
	}
	value, ok := data[key]
	if !ok || value == nil {
		return nil
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case int32:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil
		}
		if parsed, err := strconv.Atoi(trimmed); err == nil {
			return parsed
		}
	}
	return nil
}

func intPtrFromMap(data map[string]any, key string) *int {
	value := intValueFromMap(data, key)
	if value == nil {
		return nil
	}
	typed, ok := value.(int)
	if !ok {
		return nil
	}
	result := typed
	return &result
}

func timeFromMap(data map[string]any, key string) *time.Time {
	if data == nil {
		return nil
	}
	value, ok := data[key]
	if !ok || value == nil {
		return nil
	}
	switch typed := value.(type) {
	case time.Time:
		v := typed.UTC()
		return &v
	case string:
		return parseFlexibleTime(strings.TrimSpace(typed))
	case float64:
		return unixTimeFromFloat64(typed)
	case float32:
		return unixTimeFromFloat64(float64(typed))
	case int64:
		return unixTimeFromInt64(typed)
	case int32:
		return unixTimeFromInt64(int64(typed))
	case int:
		return unixTimeFromInt64(int64(typed))
	case json.Number:
		if intValue, err := typed.Int64(); err == nil {
			return unixTimeFromInt64(intValue)
		}
		if floatValue, err := typed.Float64(); err == nil {
			return unixTimeFromFloat64(floatValue)
		}
	}
	return nil
}

func parseFlexibleTime(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if intValue, err := strconv.ParseInt(value, 10, 64); err == nil {
		return unixTimeFromInt64(intValue)
	}
	if floatValue, err := strconv.ParseFloat(value, 64); err == nil && !math.IsNaN(floatValue) && !math.IsInf(floatValue, 0) {
		return unixTimeFromFloat64(floatValue)
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			v := parsed.UTC()
			return &v
		}
	}
	return nil
}

func unixTimeFromFloat64(value float64) *time.Time {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	seconds := math.Round(value)
	if math.Abs(value-seconds) > 1e-9 {
		return nil
	}
	return unixTimeFromInt64(int64(seconds))
}

func unixTimeFromInt64(value int64) *time.Time {
	if value <= 0 {
		return nil
	}
	switch {
	case value >= 1_000_000_000_000_000_000:
		value = value / 1_000_000_000
	case value >= 1_000_000_000_000_000:
		value = value / 1_000_000
	case value >= 1_000_000_000_000:
		value = value / 1_000
	}
	tm := time.Unix(value, 0).UTC()
	return &tm
}

// transactionSeq 是流水号尾部 6 位的进程内序列，起点随机。
// 尾部若取随机数，同一秒内几百笔流水就有可观的生日碰撞概率（批量发放曾因此撞
// uq_integral_transactions_no 整笔回滚）；改为逐次加一后，同一进程每秒一百万笔以内不会重复，
// 多实例之间靠随机起点错开。
var transactionSeq atomic.Uint64

func init() {
	transactionSeq.Store(rand.Uint64N(1_000_000))
}

// generateTransactionNo 生成「前缀 + 14 位 UTC 时间 + 6 位序号」的流水号，并发安全。
//
// 进程分到了节点槽位（ReserveTransactionNoNode，多副本部署）时，6 位序号拆成「2 位槽位 + 4 位秒内序号」，
// 不同副本在同一秒内的号段互不相交；没分到时沿用进程内随机起点的 6 位序号（单实例语义，与改造前一致）。
// 两种情况下长度与「全是数字」的格式都不变，各流水号列（VARCHAR(40) / (64)）与对账导出都不受影响。
func generateTransactionNo(prefix string) string {
	if node := transactionNoNode.Load(); node >= 0 {
		return prefix + nodeScopedSerial(int(node))
	}
	seq := transactionSeq.Add(1) % 1_000_000
	return prefix + time.Now().UTC().Format("20060102150405") + fmt.Sprintf("%06d", seq)
}

// transactionNoNodeSlots 节点槽位数：6 位序号里拿出 2 位给槽位。
const transactionNoNodeSlots = 100

// transactionNoPerSecond 每个进程每秒能发的流水号数（4 位秒内序号）。
const transactionNoPerSecond = 10_000

// transactionNoNode 本进程的节点槽位；-1 表示没分配（单实例）。
var transactionNoNode atomic.Int32

// transactionNoClock 节点模式下的「逻辑秒 + 秒内序号」。
//
// 一秒内发满 1 万个号时不回绕（回绕就撞号），而是把逻辑秒往前借一秒接着发 ——
// 流水号里的时间短暂地比墙上时钟快一点，换来同一进程内绝不重复；突发过去后墙上时钟追上来，逻辑秒随之对齐。
// 逻辑秒只增不减，系统时钟往回调也不会重复发号。
var transactionNoClock struct {
	sync.Mutex
	sec int64
	n   int
}

// transactionNoNow 当前时间（单测替换）。
var transactionNoNow = time.Now

func init() {
	transactionNoNode.Store(-1)
}

// nodeScopedSerial 节点模式下的「14 位时间 + 2 位槽位 + 4 位秒内序号」。
func nodeScopedSerial(node int) string {
	now := transactionNoNow().UTC().Unix()
	transactionNoClock.Lock()
	switch {
	case now > transactionNoClock.sec:
		transactionNoClock.sec, transactionNoClock.n = now, 0
	case transactionNoClock.n+1 >= transactionNoPerSecond:
		transactionNoClock.sec, transactionNoClock.n = transactionNoClock.sec+1, 0
	default:
		transactionNoClock.n++
	}
	sec, n := transactionNoClock.sec, transactionNoClock.n
	transactionNoClock.Unlock()
	return time.Unix(sec, 0).UTC().Format("20060102150405") + fmt.Sprintf("%02d%04d", node, n)
}

// ReserveTransactionNoNode 为本进程分配流水号的节点槽位（多副本部署时由 bootstrap 在迁移之后调用一次）。
//
// 为什么不是每次发号都去数据库取序列：流水号大多在事务里生成，再去池里借一条连接取号，
// 高并发下所有连接都被事务占着、都在等取号的那条连接 —— 连接池自锁。启动时取一次槽位，之后纯内存发号。
//
// 槽位取自 Postgres 序列 transaction_no_node_seq 模 100：同时在线的进程只要不是恰好隔了 100 次启动，
// 槽位就不会相同；就算相同，也还要在同一秒里撞上同一个秒内序号才会冲突（这时唯一约束会拦下，整笔回滚）。
func (r *Repository) ReserveTransactionNoNode(ctx context.Context) (int, error) {
	if r == nil || r.pool == nil {
		return -1, errors.New("流水号节点槽位需要 Postgres 连接")
	}
	var seq int64
	if err := r.pool.QueryRow(ctx, `SELECT nextval('transaction_no_node_seq')`).Scan(&seq); err != nil {
		return -1, err
	}
	node := int(seq % transactionNoNodeSlots)
	transactionNoNode.Store(int32(node))
	return node, nil
}

// randomDigits 返回指定长度的随机数字串。math/rand/v2 的全局源并发安全、由系统熵播种，
// 不能再像以前那样按纳秒时间新建随机源。
func randomDigits(length int) string {
	const digits = "0123456789"
	buf := make([]byte, length)
	for i := range buf {
		buf[i] = digits[rand.IntN(len(digits))]
	}
	return string(buf)
}

func maxInt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxInt64(a int64, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func LegacyOAuthAccount(provider string, providerUserID string) string {
	base := provider + "_" + providerUserID
	if len(base) <= 128 {
		return base
	}
	return base[:128]
}

var ErrAccountAlreadyExists = errors.New("account already exists")
var ErrAlreadySigned = errors.New("already signed today")
var ErrUserNotFound = errors.New("user not found")

// ── 工作台聚合查询 ──

func (r *Repository) CountPendingRoleApplications(ctx context.Context) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM role_applications WHERE status = 'pending'`).Scan(&count)
	return count, err
}

type DashboardAuditLog struct {
	Action    string
	Detail    string
	IP        string
	CreatedAt time.Time
}

func (r *Repository) ListRecentAuditLogs(ctx context.Context, adminID int64, limit int) ([]DashboardAuditLog, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT action, COALESCE(detail,''), COALESCE(ip,''), created_at FROM admin_audit_logs WHERE admin_id = $1 ORDER BY created_at DESC LIMIT $2`,
		adminID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []DashboardAuditLog
	for rows.Next() {
		var l DashboardAuditLog
		if err := rows.Scan(&l.Action, &l.Detail, &l.IP, &l.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return items, rows.Err()
}

func (r *Repository) CountRecentFirewallBlocks(ctx context.Context, dur time.Duration) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM firewall_logs WHERE blocked_at > $1 AND action = 'block'`, time.Now().Add(-dur)).Scan(&count)
	return count, err
}

func (r *Repository) CountRecentLoginFailures(ctx context.Context, dur time.Duration) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM admin_audit_logs WHERE action = 'admin.login_failed' AND created_at > $1`, time.Now().Add(-dur)).Scan(&count)
	return count, err
}

func (r *Repository) CountApps(ctx context.Context) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM apps`).Scan(&count)
	return count, err
}

func (r *Repository) CountUsers(ctx context.Context) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&count)
	return count, err
}

// CountLoginsSince 统计 since 之后的管理员登录次数。「今日」的零点由调用方按时区算好传入。
func (r *Repository) CountLoginsSince(ctx context.Context, since time.Time) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM admin_audit_logs WHERE action = 'admin.login' AND created_at >= $1`, since).Scan(&count)
	return count, err
}

// clampBalance 把余额收拢到 [0, pointdomain.MaxBalance]。
func clampBalance(v int64) int64 {
	return max(0, min(v, pointdomain.MaxBalance))
}
