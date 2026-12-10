package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aegis/internal/domain/adevent"
)

// 广告事件：每一次广告尝试一行（app_ad_events，迁移 000194），指标都从这里聚合。

// RecordAdEvents 落一批广告事件，返回实际新增了几条（重复的 eventId 不算）。
// 每条挂到哪个账号由服务层定好（Event.UserID / BindSource）。
func (r *Repository) RecordAdEvents(ctx context.Context, appID int64, events []adevent.Event) (int, error) {
	if len(events) == 0 {
		return 0, nil
	}
	batch := &pgx.Batch{}
	for _, e := range events {
		batch.Queue(`INSERT INTO app_ad_events
(appid, user_id, bind_source, event_id, device_id, format, scene, placement_id, outcome, fail_stage,
 loaded, cached, shown, clicked, completed, skipped, rewarded, reward_verified, trans_id, error_code, error_message,
 load_ms, show_ms, network_id, network_name, network_placement_id, ecpm, currency,
 app_version, platform, os_version, device_brand, client_ip, occurred_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,
        $29,$30,$31,$32,$33,$34)
ON CONFLICT (appid, event_id) DO NOTHING`,
			appID, nullableInt64(e.UserID), e.BindSource, e.EventID, e.DeviceID, e.Format, e.Scene, e.PlacementID,
			e.Outcome, e.FailStage, e.Loaded, e.Cached, e.Shown, e.Clicked, e.Completed, e.Skipped, e.Rewarded,
			e.RewardVerified, e.TransID, e.ErrorCode, e.ErrorMessage, e.LoadMs, e.ShowMs, e.NetworkID, e.NetworkName,
			e.NetworkPlacementID, e.ECPM, e.Currency, e.AppVersion, e.Platform, e.OSVersion, e.DeviceBrand,
			e.ClientIP, e.OccurredAt)
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	results := tx.SendBatch(ctx, batch)
	recorded := 0
	for range events {
		tag, err := results.Exec()
		if err != nil {
			_ = results.Close()
			return 0, err
		}
		recorded += int(tag.RowsAffected())
	}
	if err := results.Close(); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return recorded, nil
}

// adEventFrom 指标查询的 FROM：激励视频按交易号带上观看记录（服务端是否已发放）。
// app_rewarded_ad_views 在 (appid, trans_id) 上唯一，连接不会让行数变多。
const adEventFrom = ` FROM app_ad_events e
LEFT JOIN app_rewarded_ad_views v ON e.trans_id <> '' AND v.appid = e.appid AND v.trans_id = e.trans_id `

// adEventAggregates 一组尝试的计数，列顺序与 scanAdCounters 一致。
const adEventAggregates = `COUNT(*),
COUNT(*) FILTER (WHERE e.outcome = 'unavailable'),
COUNT(*) FILTER (WHERE e.outcome <> 'unavailable'),
COUNT(*) FILTER (WHERE e.loaded),
COUNT(*) FILTER (WHERE e.cached),
COUNT(*) FILTER (WHERE e.shown),
COUNT(*) FILTER (WHERE e.clicked),
COUNT(*) FILTER (WHERE e.completed),
COUNT(*) FILTER (WHERE e.skipped),
COUNT(*) FILTER (WHERE e.outcome = 'clicked'),
COUNT(*) FILTER (WHERE e.rewarded),
COUNT(*) FILTER (WHERE e.format = 'rewarded' AND e.skipped AND NOT e.rewarded),
COUNT(*) FILTER (WHERE v.status = 'granted'),
COUNT(*) FILTER (WHERE e.outcome = 'load_failed'),
COUNT(*) FILTER (WHERE e.outcome = 'timeout'),
COUNT(*) FILTER (WHERE e.outcome = 'show_failed'),
COUNT(*) FILTER (WHERE e.outcome = 'cancelled'),
COUNT(DISTINCT COALESCE(e.user_id::text, 'd:' || NULLIF(e.device_id, ''))),
COUNT(DISTINCT e.user_id),
COUNT(DISTINCT NULLIF(e.device_id, '')),
COALESCE(AVG(e.load_ms) FILTER (WHERE e.loaded AND NOT e.cached), 0)::float8,
COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY e.load_ms) FILTER (WHERE e.loaded AND NOT e.cached), 0)::float8,
COALESCE(percentile_cont(0.9) WITHIN GROUP (ORDER BY e.load_ms) FILTER (WHERE e.loaded AND NOT e.cached), 0)::float8,
COALESCE(AVG(e.show_ms) FILTER (WHERE e.shown), 0)::float8,
COALESCE(SUM(e.ecpm) FILTER (WHERE e.shown), 0)::float8,
COUNT(*) FILTER (WHERE e.shown AND e.ecpm > 0)`

func adCountersDest(c *adevent.Counters) []any {
	return []any{&c.Attempts, &c.Unavailable, &c.Requests, &c.Filled, &c.Cached, &c.Impressions, &c.Clicks,
		&c.Completed, &c.Skipped, &c.ClickedOut, &c.Rewarded, &c.SkippedBeforeReward, &c.Granted, &c.LoadFailed,
		&c.Timeouts, &c.ShowFailed, &c.Cancelled, &c.Users, &c.Accounts, &c.Devices, &c.AvgLoadMs, &c.P50LoadMs,
		&c.P90LoadMs, &c.AvgShowMs, &c.ECPMSum, &c.PricedImpressions}
}

// adEventWhere 筛选条件。Start / End 为零值时不限。
func adEventWhere(f adevent.Filter) (string, []any) {
	where := []string{"e.appid = $1"}
	args := []any{f.AppID}
	add := func(expr string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(expr, len(args)))
	}
	if !f.Start.IsZero() {
		add("e.occurred_at >= $%d", f.Start)
	}
	if !f.End.IsZero() {
		add("e.occurred_at < $%d", f.End)
	}
	if f.Format != "" {
		add("e.format = $%d", f.Format)
	}
	if f.Scene != "" {
		add("e.scene = $%d", f.Scene)
	}
	if f.PlacementID != "" {
		add("e.placement_id = $%d", f.PlacementID)
	}
	if f.NetworkName != "" {
		add("COALESCE(NULLIF(e.network_name, ''), e.network_id) = $%d", f.NetworkName)
	}
	if f.AppVersion != "" {
		add("e.app_version = $%d", f.AppVersion)
	}
	if f.Platform != "" {
		add("e.platform = $%d", f.Platform)
	}
	if f.Outcome != "" {
		add("e.outcome = $%d", f.Outcome)
	}
	if f.UserID > 0 {
		add("e.user_id = $%d", f.UserID)
	}
	if f.SignedIn != nil {
		if *f.SignedIn {
			where = append(where, "e.user_id IS NOT NULL")
		} else {
			where = append(where, "e.user_id IS NULL")
		}
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

// AdEventCounters 一个窗口内的汇总计数。
func (r *Repository) AdEventCounters(ctx context.Context, f adevent.Filter) (adevent.Counters, error) {
	var c adevent.Counters
	where, args := adEventWhere(f)
	err := r.pool.QueryRow(ctx, `SELECT `+adEventAggregates+adEventFrom+where, args...).Scan(adCountersDest(&c)...)
	return c, err
}

// AdEventTrend 按天或按小时（timezone 指定的时区）分桶的计数；没有数据的桶由服务层补零。
func (r *Repository) AdEventTrend(ctx context.Context, f adevent.Filter, hourly bool, timezone string) ([]adevent.Bucket, error) {
	where, args := adEventWhere(f)
	args = append(args, timezone)
	layout := "YYYY-MM-DD"
	if hourly {
		layout = `YYYY-MM-DD HH24":00"`
	}
	key := fmt.Sprintf("to_char(e.occurred_at AT TIME ZONE $%d::text, '%s')", len(args), layout)
	rows, err := r.pool.Query(ctx, `SELECT `+key+`, `+adEventAggregates+adEventFrom+where+` GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []adevent.Bucket{}
	for rows.Next() {
		var bucket adevent.Bucket
		var c adevent.Counters
		if err := rows.Scan(append([]any{&bucket.Key}, adCountersDest(&c)...)...); err != nil {
			return nil, err
		}
		bucket.Metrics = adevent.Compute(c)
		out = append(out, bucket)
	}
	return out, rows.Err()
}

// adDimensionExpr 分组维度对应的表达式；timezoneArg 是时区参数的占位序号（只有按小时分组用到）。
func adDimensionExpr(dimension string, timezoneArg int) (string, bool) {
	switch dimension {
	case adevent.DimensionFormat:
		return "e.format", true
	case adevent.DimensionScene:
		return "e.scene", true
	case adevent.DimensionPlacement:
		return "e.placement_id", true
	case adevent.DimensionNetwork:
		return "COALESCE(NULLIF(e.network_name, ''), e.network_id)", true
	case adevent.DimensionAppVersion:
		return "e.app_version", true
	case adevent.DimensionPlatform:
		return "e.platform", true
	case adevent.DimensionBrand:
		return "e.device_brand", true
	case adevent.DimensionOutcome:
		return "e.outcome", true
	case adevent.DimensionSignedIn:
		return "CASE WHEN e.user_id IS NULL THEN 'guest' ELSE 'member' END", true
	case adevent.DimensionHour:
		return fmt.Sprintf("to_char(e.occurred_at AT TIME ZONE $%d::text, 'HH24')", timezoneArg), true
	}
	return "", false
}

// AdEventBreakdown 按一个维度分组，按尝试次数从多到少（按小时分组时按小时顺序），最多 limit 组。
func (r *Repository) AdEventBreakdown(ctx context.Context, f adevent.Filter, dimension, timezone string, limit int) ([]adevent.Group, error) {
	where, args := adEventWhere(f)
	// 只有按小时分组用到时区：没被引用的参数 Postgres 推不出类型，会整条报错
	if dimension == adevent.DimensionHour {
		args = append(args, timezone)
	}
	expr, ok := adDimensionExpr(dimension, len(args))
	if !ok {
		return nil, fmt.Errorf("unknown ad dimension %q", dimension)
	}
	order := "2 DESC, 1"
	if dimension == adevent.DimensionHour {
		order = "1"
	}
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, `SELECT `+expr+`, `+adEventAggregates+adEventFrom+where+
		fmt.Sprintf(` GROUP BY 1 ORDER BY %s LIMIT $%d`, order, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []adevent.Group{}
	for rows.Next() {
		var group adevent.Group
		var c adevent.Counters
		if err := rows.Scan(append([]any{&group.Key}, adCountersDest(&c)...)...); err != nil {
			return nil, err
		}
		group.Metrics = adevent.Compute(c)
		out = append(out, group)
	}
	return out, rows.Err()
}

// AdEventErrors 失败原因排行（加载失败、超时、展示失败）。
func (r *Repository) AdEventErrors(ctx context.Context, f adevent.Filter, limit int) ([]adevent.ErrorRow, error) {
	where, args := adEventWhere(f)
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, `SELECT e.format, e.fail_stage, e.error_code, MAX(e.error_message), COUNT(*),
       COUNT(DISTINCT COALESCE(e.user_id::text, 'd:' || NULLIF(e.device_id, ''))), MAX(e.occurred_at),
       MODE() WITHIN GROUP (ORDER BY e.placement_id)`+adEventFrom+where+
		` AND e.outcome IN ('load_failed', 'timeout', 'show_failed')
GROUP BY e.format, e.fail_stage, e.error_code ORDER BY 5 DESC, 7 DESC`+fmt.Sprintf(" LIMIT $%d", len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []adevent.ErrorRow{}
	for rows.Next() {
		var row adevent.ErrorRow
		if err := rows.Scan(&row.Format, &row.Stage, &row.Code, &row.Message, &row.Count, &row.Users, &row.LastSeen,
			&row.Placement); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AdEventDurations 展示时长与加载耗时的分布（只算展示过的、真正等过加载的）。
func (r *Repository) AdEventDurations(ctx context.Context, f adevent.Filter) ([]adevent.Distribution, []adevent.Distribution, error) {
	where, args := adEventWhere(f)
	var show [9]int64
	var load [6]int64
	err := r.pool.QueryRow(ctx, `SELECT
COUNT(*) FILTER (WHERE e.shown AND e.show_ms < 1000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 1000 AND e.show_ms < 2000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 2000 AND e.show_ms < 3000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 3000 AND e.show_ms < 4000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 4000 AND e.show_ms < 5000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 5000 AND e.show_ms < 10000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 10000 AND e.show_ms < 15000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 15000 AND e.show_ms < 30000),
COUNT(*) FILTER (WHERE e.shown AND e.show_ms >= 30000),
COUNT(*) FILTER (WHERE e.loaded AND NOT e.cached AND e.load_ms < 500),
COUNT(*) FILTER (WHERE e.loaded AND NOT e.cached AND e.load_ms >= 500 AND e.load_ms < 1000),
COUNT(*) FILTER (WHERE e.loaded AND NOT e.cached AND e.load_ms >= 1000 AND e.load_ms < 2000),
COUNT(*) FILTER (WHERE e.loaded AND NOT e.cached AND e.load_ms >= 2000 AND e.load_ms < 3000),
COUNT(*) FILTER (WHERE e.loaded AND NOT e.cached AND e.load_ms >= 3000 AND e.load_ms < 5000),
COUNT(*) FILTER (WHERE e.loaded AND NOT e.cached AND e.load_ms >= 5000)`+adEventFrom+where, args...).Scan(
		&show[0], &show[1], &show[2], &show[3], &show[4], &show[5], &show[6], &show[7], &show[8],
		&load[0], &load[1], &load[2], &load[3], &load[4], &load[5])
	if err != nil {
		return nil, nil, err
	}
	showLabels := []string{"<1s", "1–2s", "2–3s", "3–4s", "4–5s", "5–10s", "10–15s", "15–30s", "≥30s"}
	loadLabels := []string{"<0.5s", "0.5–1s", "1–2s", "2–3s", "3–5s", "≥5s"}
	showOut := make([]adevent.Distribution, len(showLabels))
	for i, label := range showLabels {
		showOut[i] = adevent.Distribution{Bucket: label, Count: show[i]}
	}
	loadOut := make([]adevent.Distribution, len(loadLabels))
	for i, label := range loadLabels {
		loadOut[i] = adevent.Distribution{Bucket: label, Count: load[i]}
	}
	return showOut, loadOut, nil
}

const adEventColumns = `e.id, e.appid, COALESCE(e.user_id, 0), COALESCE(u.account, ''), e.bind_source, e.event_id, e.device_id,
e.format, e.scene, e.placement_id, e.outcome, e.fail_stage, e.loaded, e.cached, e.shown, e.clicked, e.completed,
e.skipped, e.rewarded, e.reward_verified, e.trans_id, e.error_code, e.error_message, e.load_ms, e.show_ms,
e.network_id, e.network_name, e.network_placement_id, e.ecpm, e.currency, e.app_version, e.platform, e.os_version,
e.device_brand, e.client_ip, e.occurred_at, e.created_at, COALESCE(v.status, ''), COALESCE(v.reason, ''), v.granted_at`

func scanAdEvent(row interface{ Scan(dest ...any) error }) (*adevent.Event, error) {
	var e adevent.Event
	err := row.Scan(&e.ID, &e.AppID, &e.UserID, &e.Account, &e.BindSource, &e.EventID, &e.DeviceID, &e.Format,
		&e.Scene, &e.PlacementID, &e.Outcome, &e.FailStage, &e.Loaded, &e.Cached, &e.Shown, &e.Clicked, &e.Completed,
		&e.Skipped, &e.Rewarded, &e.RewardVerified, &e.TransID, &e.ErrorCode, &e.ErrorMessage, &e.LoadMs, &e.ShowMs,
		&e.NetworkID, &e.NetworkName, &e.NetworkPlacementID, &e.ECPM, &e.Currency, &e.AppVersion, &e.Platform,
		&e.OSVersion, &e.DeviceBrand, &e.ClientIP, &e.OccurredAt, &e.CreatedAt, &e.RewardStatus, &e.RewardReason,
		&e.GrantedAt)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// ListAdEvents 广告事件明细，最近的在前。
func (r *Repository) ListAdEvents(ctx context.Context, query adevent.Query) (*adevent.Page[adevent.Event], error) {
	where, args := adEventWhere(query.Filter)
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		args = append(args, "%"+keyword+"%")
		n := len(args)
		where += fmt.Sprintf(` AND (u.account ILIKE $%d OR e.device_id ILIKE $%d OR e.error_code ILIKE $%d
OR e.trans_id ILIKE $%d OR e.event_id ILIKE $%d OR e.network_name ILIKE $%d OR e.client_ip ILIKE $%d)`,
			n, n, n, n, n, n, n)
	}
	from := adEventFrom + ` LEFT JOIN users u ON u.id = e.user_id `
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+from+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	page, limit := adPolicyPaging(query.Page, query.Limit)
	args = append(args, limit, (page-1)*limit)
	rows, err := r.pool.Query(ctx, `SELECT `+adEventColumns+from+where+
		fmt.Sprintf(" ORDER BY e.occurred_at DESC, e.id DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]adevent.Event, 0, limit)
	for rows.Next() {
		event, err := scanAdEvent(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &adevent.Page[adevent.Event]{
		Items: items, Total: total, Page: page, Limit: limit,
		TotalPages: int((total + int64(limit) - 1) / int64(limit)),
	}, nil
}

// UserAdDevices 一个用户的广告记录出自哪些设备（最近用过的在前）与最近一次展示。
func (r *Repository) UserAdDevices(ctx context.Context, appID, userID int64, limit int) ([]string, *time.Time, error) {
	rows, err := r.pool.Query(ctx, `SELECT device_id FROM app_ad_events
WHERE appid = $1 AND user_id = $2 AND device_id <> ''
GROUP BY device_id ORDER BY MAX(occurred_at) DESC LIMIT $3`, appID, userID, limit)
	if err != nil {
		return nil, nil, err
	}
	devices := []string{}
	for rows.Next() {
		var device string
		if err := rows.Scan(&device); err != nil {
			rows.Close()
			return nil, nil, err
		}
		devices = append(devices, device)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var last *time.Time
	if err := r.pool.QueryRow(ctx, `SELECT MAX(occurred_at) FROM app_ad_events
WHERE appid = $1 AND user_id = $2 AND shown`, appID, userID).Scan(&last); err != nil {
		return nil, nil, err
	}
	return devices, last, nil
}
