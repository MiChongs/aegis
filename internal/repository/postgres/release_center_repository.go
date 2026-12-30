package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	appdomain "aegis/internal/domain/app"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 发布中心第二版的数据访问：状态与放量、历史、人群、批量计数、活跃客户端。

func releaseAssetMetaJSON(meta *appdomain.ReleaseAssetMeta) []byte {
	if meta == nil {
		return nil
	}
	raw, _ := json.Marshal(meta)
	return raw
}

/* ───────────────────── 状态与放量 ───────────────────── */

// SetReleaseStatus 改状态、发布时间与原因。返回 false 表示版本不存在。
func (r *Repository) SetReleaseStatus(ctx context.Context, appID, releaseID int64, status, reason string, publishAt, publishedAt *time.Time) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE app_versions SET status = $3, publish_at = $4,
published_at = COALESCE(published_at, $5), status_reason = $6, updated_at = NOW() WHERE appid = $1 AND id = $2`,
		appID, releaseID, status, publishAt, publishedAt, reason)
	return err == nil && tag.RowsAffected() > 0, err
}

// ReleaseRolloutState 灰度的完整状态，整组写入。
type ReleaseRolloutState struct {
	Bps     int
	Plan    *appdomain.ReleaseRolloutPlan
	Stage   int
	StageAt *time.Time
	NextAt  *time.Time
}

const setReleaseRolloutSQL = `UPDATE app_versions SET rollout_bps = $2, rollout_pct = $3, rollout_plan = $4,
rollout_stage = $5, rollout_stage_at = $6, rollout_next_at = $7, updated_at = NOW()`

func (r *Repository) SetReleaseRollout(ctx context.Context, appID, releaseID int64, state ReleaseRolloutState) (bool, error) {
	tag, err := r.pool.Exec(ctx, setReleaseRolloutSQL+` WHERE id = $1 AND appid = $8`,
		releaseID, state.Bps, appdomain.ReleaseBpsToPct(state.Bps), releasePlanJSON(state.Plan), state.Stage, state.StageAt, state.NextAt, appID)
	return err == nil && tag.RowsAffected() > 0, err
}

// ReleaseRolloutStep 后台对一个版本的处理结论；零值表示什么都不做。
type ReleaseRolloutStep struct {
	State *ReleaseRolloutState
	// PauseReason 非空时暂停下发并写入原因
	PauseReason string
	Action      string
	Detail      map[string]any
}

// ProcessReleaseRollouts 逐个认领有放量计划的版本，交给 decide 判定后在同一事务里写回。
// FOR UPDATE SKIP LOCKED：多个实例同时跑时一个版本只会被其中一个处理。返回有变动的版本。
func (r *Repository) ProcessReleaseRollouts(ctx context.Context, now time.Time,
	decide func(rel *appdomain.Release, outcomes func(sinceDay string) (installed, failed int64, err error)) (ReleaseRolloutStep, error)) ([]appdomain.Release, error) {
	changed := []appdomain.Release{}
	var errs error
	// 只取这一轮可能有动作的：开着熔断的，或计划还没起表、到点该推进的。按主键翻页取完，不设总数上限
	const page = 500
	for after := int64(0); ; {
		rows, err := r.pool.Query(ctx, `SELECT id FROM app_versions WHERE id > $2 AND rollout_plan IS NOT NULL
AND (status = 'published' OR (status = 'scheduled' AND publish_at <= $1))
AND (rollout_plan->'guard'->>'enabled' = 'true'
  OR (rollout_plan->>'enabled' = 'true' AND (rollout_stage_at IS NULL OR rollout_next_at <= $1)))
ORDER BY id LIMIT $3`, now, after, page)
		if err != nil {
			return changed, errors.Join(errs, err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return changed, errors.Join(errs, err)
		}
		for _, id := range ids {
			rel, err := r.processReleaseRollout(ctx, id, now, decide)
			errs = errors.Join(errs, err)
			if rel != nil {
				changed = append(changed, *rel)
			}
		}
		if len(ids) < page || ctx.Err() != nil {
			return changed, errs
		}
		after = ids[len(ids)-1]
	}
}

func (r *Repository) processReleaseRollout(ctx context.Context, id int64, now time.Time,
	decide func(*appdomain.Release, func(string) (int64, int64, error)) (ReleaseRolloutStep, error)) (*appdomain.Release, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rel, err := scanRelease(tx.QueryRow(ctx, `SELECT `+releaseColumns+releaseFrom+`
WHERE v.id = $1 AND v.rollout_plan IS NOT NULL AND (v.status = 'published' OR (v.status = 'scheduled' AND v.publish_at <= $2))
FOR UPDATE OF v SKIP LOCKED`, id, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	step, err := decide(rel, func(sinceDay string) (int64, int64, error) {
		var installed, failed int64
		err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(installed),0), COALESCE(SUM(failed),0) FROM app_version_daily_stats
WHERE version_id = $1 AND day >= $2`, id, sinceDay).Scan(&installed, &failed)
		return installed, failed, err
	})
	if err != nil || (step.State == nil && step.PauseReason == "") {
		return nil, err
	}
	if state := step.State; state != nil {
		if _, err := tx.Exec(ctx, setReleaseRolloutSQL+` WHERE id = $1`, id, state.Bps, appdomain.ReleaseBpsToPct(state.Bps),
			releasePlanJSON(state.Plan), state.Stage, state.StageAt, state.NextAt); err != nil {
			return nil, err
		}
		rel.RolloutBps, rel.RolloutStage = state.Bps, state.Stage
	}
	if step.PauseReason != "" {
		if _, err := tx.Exec(ctx, `UPDATE app_versions SET status = 'paused', status_reason = $2, rollout_next_at = NULL,
published_at = COALESCE(published_at, publish_at), publish_at = NULL, updated_at = NOW() WHERE id = $1`, id, step.PauseReason); err != nil {
			return nil, err
		}
		rel.Status, rel.StatusReason = appdomain.ReleaseStatusPaused, step.PauseReason
	}
	if step.Action != "" {
		if err := insertReleaseHistory(ctx, tx, ReleaseHistoryOf(rel, step.Action, step.Detail)); err != nil {
			return nil, err
		}
	}
	return rel, tx.Commit(ctx)
}

/* ───────────────────── 历史 ───────────────────── */

// ReleaseHistoryOf 由版本拼出一条历史（不含操作人）。
func ReleaseHistoryOf(rel *appdomain.Release, action string, detail map[string]any) appdomain.ReleaseHistoryEntry {
	return appdomain.ReleaseHistoryEntry{
		AppID: rel.AppID, ReleaseID: rel.ID, Version: rel.Version, VersionCode: rel.VersionCode, Platform: rel.Platform,
		Action: action, Detail: detail,
	}
}

type releaseExecer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func insertReleaseHistory(ctx context.Context, q releaseExecer, entry appdomain.ReleaseHistoryEntry) error {
	if entry.Detail == nil {
		entry.Detail = map[string]any{}
	}
	detail, err := json.Marshal(entry.Detail)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO app_release_history (appid, version_id, version, version_code, platform, action, detail, admin_id, admin_name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		entry.AppID, entry.ReleaseID, entry.Version, entry.VersionCode, entry.Platform, entry.Action, detail, entry.AdminID, entry.AdminName)
	return err
}

func (r *Repository) AddReleaseHistory(ctx context.Context, entry appdomain.ReleaseHistoryEntry) error {
	return insertReleaseHistory(ctx, r.pool, entry)
}

// ListReleaseHistory releaseID 为 0 时取整个应用；cursor 为上一页最后一条的 ID。
func (r *Repository) ListReleaseHistory(ctx context.Context, appID, releaseID, cursor int64, limit int) ([]appdomain.ReleaseHistoryEntry, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, appid, version_id, version, version_code, platform, action, detail, admin_id, admin_name, created_at
FROM app_release_history WHERE appid = $1 AND ($2::bigint = 0 OR version_id = $2) AND ($3::bigint = 0 OR id < $3)
ORDER BY id DESC LIMIT $4`, appID, releaseID, cursor, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (appdomain.ReleaseHistoryEntry, error) {
		var e appdomain.ReleaseHistoryEntry
		var detail []byte
		err := row.Scan(&e.ID, &e.AppID, &e.ReleaseID, &e.Version, &e.VersionCode, &e.Platform, &e.Action, &detail, &e.AdminID, &e.AdminName, &e.CreatedAt)
		if err == nil {
			err = json.Unmarshal(detail, &e.Detail)
		}
		return e, err
	})
}

/* ───────────────────── 人群 ───────────────────── */

// ErrReleaseAudienceName 同一应用下人群重名。
var ErrReleaseAudienceName = errors.New("release audience name taken")

func (r *Repository) ListReleaseAudiences(ctx context.Context, appID int64) ([]appdomain.ReleaseAudience, error) {
	rows, err := r.pool.Query(ctx, `SELECT a.id, a.appid, a.name, a.description, a.rule, a.created_at, a.updated_at,
(SELECT COUNT(*) FROM app_versions v WHERE v.appid = a.appid AND v.status <> 'revoked'
  AND (v.targeting->'audienceIds' @> to_jsonb(a.id) OR v.targeting->'excludeAudienceIds' @> to_jsonb(a.id)))
FROM app_release_audiences a WHERE a.appid = $1 ORDER BY a.name, a.id`, appID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (appdomain.ReleaseAudience, error) {
		var a appdomain.ReleaseAudience
		var rule []byte
		err := row.Scan(&a.ID, &a.AppID, &a.Name, &a.Description, &rule, &a.CreatedAt, &a.UpdatedAt, &a.UsedBy)
		if err == nil {
			err = json.Unmarshal(rule, &a.Rule)
		}
		return a, err
	})
}

// SaveReleaseAudience ID 为 0 时新建；更新时不存在返回 pgx.ErrNoRows。
func (r *Repository) SaveReleaseAudience(ctx context.Context, a appdomain.ReleaseAudience) (int64, error) {
	rule, err := json.Marshal(a.Rule)
	if err != nil {
		return 0, err
	}
	var id int64
	if a.ID == 0 {
		err = r.pool.QueryRow(ctx, `INSERT INTO app_release_audiences (appid, name, description, rule) VALUES ($1, $2, $3, $4) RETURNING id`,
			a.AppID, a.Name, a.Description, rule).Scan(&id)
	} else {
		err = r.pool.QueryRow(ctx, `UPDATE app_release_audiences SET name = $3, description = $4, rule = $5, updated_at = NOW()
WHERE appid = $1 AND id = $2 RETURNING id`, a.AppID, a.ID, a.Name, a.Description, rule).Scan(&id)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, ErrReleaseAudienceName
	}
	return id, err
}

func (r *Repository) DeleteReleaseAudience(ctx context.Context, appID, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM app_release_audiences WHERE appid = $1 AND id = $2`, appID, id)
	return err == nil && tag.RowsAffected() > 0, err
}

/* ───────────────────── 批量计数 ───────────────────── */

// ReleaseCountRow 一格漏斗增量。Dimension 为空表示版本当天的总计。
type ReleaseCountRow struct {
	ReleaseID int64
	Day       string
	Dimension string
	Value     string
	appdomain.ReleaseFunnel
}

// ReleaseAssetDownload 一个安装包的下载增量；AssetID 为 0 只计版本。
type ReleaseAssetDownload struct {
	ReleaseID int64
	AssetID   int64
	Count     int64
}

// ReleaseIssueRow 安装问题明细的增量。
type ReleaseIssueRow struct {
	ReleaseID int64
	Day       string
	appdomain.ReleaseInstallIssue
}

// ReleaseCountBatch 一次落库的全部增量。
type ReleaseCountBatch struct {
	Counts    []ReleaseCountRow
	Downloads []ReleaseAssetDownload
	Issues    []ReleaseIssueRow
}

// FlushReleaseCounts 一个事务里写入全部增量。版本在此期间被删掉的行直接略过。
func (r *Repository) FlushReleaseCounts(ctx context.Context, batch ReleaseCountBatch) error {
	const daily = `INSERT INTO app_version_daily_stats AS s (version_id, day, offered, downloaded, installed, failed, dismissed)
SELECT id, $2::date, $3, $4, $5, $6, $7 FROM app_versions WHERE id = $1
ON CONFLICT (version_id, day) DO UPDATE SET offered = s.offered + EXCLUDED.offered, downloaded = s.downloaded + EXCLUDED.downloaded,
installed = s.installed + EXCLUDED.installed, failed = s.failed + EXCLUDED.failed, dismissed = s.dismissed + EXCLUDED.dismissed`
	const dimension = `INSERT INTO app_version_dimension_stats AS s (version_id, day, dimension, value, offered, downloaded, installed, failed, dismissed)
SELECT id, $2::date, $3, $4, $5, $6, $7, $8, $9 FROM app_versions WHERE id = $1
ON CONFLICT (version_id, day, dimension, value) DO UPDATE SET offered = s.offered + EXCLUDED.offered, downloaded = s.downloaded + EXCLUDED.downloaded,
installed = s.installed + EXCLUDED.installed, failed = s.failed + EXCLUDED.failed, dismissed = s.dismissed + EXCLUDED.dismissed`
	b := &pgx.Batch{}
	for _, c := range batch.Counts {
		if c.Dimension == "" {
			b.Queue(daily, c.ReleaseID, c.Day, c.Offered, c.Downloaded, c.Installed, c.Failed, c.Dismissed)
		} else {
			b.Queue(dimension, c.ReleaseID, c.Day, c.Dimension, c.Value, c.Offered, c.Downloaded, c.Installed, c.Failed, c.Dismissed)
		}
	}
	for _, d := range batch.Downloads {
		if d.AssetID > 0 {
			b.Queue(`UPDATE app_version_assets SET download_count = download_count + $3 WHERE id = $1 AND version_id = $2`, d.AssetID, d.ReleaseID, d.Count)
		} else {
			b.Queue(`UPDATE app_versions SET download_count = download_count + $2 WHERE id = $1`, d.ReleaseID, d.Count)
		}
	}
	for _, i := range batch.Issues {
		b.Queue(`INSERT INTO app_version_install_issues AS s (version_id, day, event, method, stage, status, message, sdk, brand, count)
SELECT id, $2::date, $3, $4, $5, $6, $7, $8, $9, $10 FROM app_versions WHERE id = $1
ON CONFLICT (version_id, day, event, method, stage, status, message, sdk, brand) DO UPDATE SET count = s.count + EXCLUDED.count`,
			i.ReleaseID, i.Day, i.Event, i.Method, i.Stage, i.Status, i.Message, i.SDK, i.Brand, i.Count)
	}
	return r.runReleaseBatch(ctx, b)
}

func (r *Repository) runReleaseBatch(ctx context.Context, b *pgx.Batch) error {
	if b.Len() == 0 {
		return nil
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error { return tx.SendBatch(ctx, b).Close() })
}

// releaseDaily 逐日漏斗；cond 只由本包内的常量传入。
func (r *Repository) releaseDaily(ctx context.Context, cond string, id int64, since time.Time) ([]appdomain.ReleaseDailyStat, error) {
	rows, err := r.pool.Query(ctx, `SELECT to_char(s.day, 'YYYY-MM-DD'), SUM(s.offered)::bigint, SUM(s.downloaded)::bigint,
SUM(s.installed)::bigint, SUM(s.failed)::bigint, SUM(s.dismissed)::bigint
FROM app_version_daily_stats s JOIN app_versions v ON v.id = s.version_id WHERE `+cond+` AND s.day >= $2 GROUP BY s.day ORDER BY s.day`,
		id, since.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (appdomain.ReleaseDailyStat, error) {
		var d appdomain.ReleaseDailyStat
		err := row.Scan(&d.Day, &d.Offered, &d.Downloaded, &d.Installed, &d.Failed, &d.Dismissed)
		return d, err
	})
	if out == nil {
		out = []appdomain.ReleaseDailyStat{}
	}
	return out, err
}

// releaseDimensions 每个维度取漏斗量最大的 20 个取值。
func (r *Repository) releaseDimensions(ctx context.Context, releaseID int64, since time.Time) (map[string][]appdomain.ReleaseDimensionStat, error) {
	rows, err := r.pool.Query(ctx, `SELECT dimension, value, o, d, i, f, x FROM (
  SELECT dimension, value, SUM(offered)::bigint o, SUM(downloaded)::bigint d, SUM(installed)::bigint i, SUM(failed)::bigint f, SUM(dismissed)::bigint x,
         ROW_NUMBER() OVER (PARTITION BY dimension ORDER BY SUM(offered) DESC, SUM(downloaded) DESC, value) AS n
  FROM app_version_dimension_stats WHERE version_id = $1 AND day >= $2 GROUP BY dimension, value) t
WHERE n <= 20 ORDER BY dimension, n`, releaseID, since.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]appdomain.ReleaseDimensionStat{}
	for rows.Next() {
		var dimension string
		var s appdomain.ReleaseDimensionStat
		if err := rows.Scan(&dimension, &s.Value, &s.Offered, &s.Downloaded, &s.Installed, &s.Failed, &s.Dismissed); err != nil {
			return nil, err
		}
		out[dimension] = append(out[dimension], s)
	}
	return out, rows.Err()
}

/* ───────────────────── 活跃客户端 ───────────────────── */

// ReleaseClientRow 一个主体最近一次检测时的环境。
type ReleaseClientRow struct {
	AppID   int64
	Subject string
	Client  appdomain.ReleaseClient
	SeenAt  time.Time
}

func (r *Repository) UpsertReleaseClients(ctx context.Context, items []ReleaseClientRow) error {
	b := &pgx.Batch{}
	for _, item := range items {
		c := item.Client
		if c.Attributes == nil {
			c.Attributes = map[string]string{}
		}
		if c.Abis == nil {
			c.Abis = []string{}
		}
		attributes, _ := json.Marshal(c.Attributes)
		b.Queue(`INSERT INTO app_release_clients (appid, subject, user_id, device_id, platform, version_code, version_name, os_name, os_version, os_api,
brand, model, locale, region, country, province, city, isp, abis, attributes, first_seen, last_seen)
SELECT id, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $21 FROM apps WHERE id = $1
ON CONFLICT (appid, subject) DO UPDATE SET user_id = EXCLUDED.user_id, device_id = EXCLUDED.device_id, platform = EXCLUDED.platform,
version_code = EXCLUDED.version_code, version_name = EXCLUDED.version_name, os_name = EXCLUDED.os_name, os_version = EXCLUDED.os_version,
os_api = EXCLUDED.os_api, brand = EXCLUDED.brand, model = EXCLUDED.model, locale = EXCLUDED.locale, region = EXCLUDED.region,
country = EXCLUDED.country, province = EXCLUDED.province, city = EXCLUDED.city, isp = EXCLUDED.isp, abis = EXCLUDED.abis,
attributes = EXCLUDED.attributes, last_seen = EXCLUDED.last_seen`,
			item.AppID, item.Subject, c.UserID, c.DeviceID, c.Platform, c.VersionCode, c.VersionName, c.OSName, c.OSVersionName, c.OSVersion,
			c.Brand, c.DeviceModel, c.Locale, c.Region, c.Country, c.Province, c.City, c.ISP, c.Abis, attributes, item.SeenAt)
	}
	return r.runReleaseBatch(ctx, b)
}

// PurgeReleaseClients 清掉长期没出现的客户端，每次最多一万行。
func (r *Repository) PurgeReleaseClients(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM app_release_clients WHERE (appid, subject) IN
(SELECT appid, subject FROM app_release_clients WHERE last_seen < $1 LIMIT 10000)`, before)
	return tag.RowsAffected(), err
}

// ListReleaseClients 最近活跃的客户端，受众预估用。platform 为空或 all 不限。
func (r *Repository) ListReleaseClients(ctx context.Context, appID int64, platform string, since time.Time, limit int) ([]appdomain.ReleaseClient, int64, error) {
	if platform == "all" {
		platform = ""
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_release_clients WHERE appid = $1 AND last_seen >= $2 AND ($3 = '' OR platform = $3)`,
		appID, since, platform).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT user_id, device_id, platform, version_code, version_name, os_name, os_version, os_api, brand, model,
locale, region, country, province, city, isp, abis, attributes FROM app_release_clients
WHERE appid = $1 AND last_seen >= $2 AND ($3 = '' OR platform = $3) ORDER BY last_seen DESC LIMIT $4`, appID, since, platform, limit)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (appdomain.ReleaseClient, error) {
		var c appdomain.ReleaseClient
		var attributes []byte
		err := row.Scan(&c.UserID, &c.DeviceID, &c.Platform, &c.VersionCode, &c.VersionName, &c.OSName, &c.OSVersionName, &c.OSVersion,
			&c.Brand, &c.DeviceModel, &c.Locale, &c.Region, &c.Country, &c.Province, &c.City, &c.ISP, &c.Abis, &attributes)
		if err == nil {
			err = json.Unmarshal(attributes, &c.Attributes)
		}
		return c, err
	})
	return items, total, err
}

// ReleaseClientStats 活跃客户端按平台、版本、系统、品牌、地区、语言的分布，各取前 30。
func (r *Repository) ReleaseClientStats(ctx context.Context, appID int64, platform string, since time.Time) (*appdomain.ReleaseClientStats, error) {
	stats := &appdomain.ReleaseClientStats{Platform: platform, Platforms: []appdomain.ReleaseClientBucket{}, Versions: []appdomain.ReleaseClientBucket{},
		Systems: []appdomain.ReleaseClientBucket{}, Brands: []appdomain.ReleaseClientBucket{}, Regions: []appdomain.ReleaseClientBucket{}, Locales: []appdomain.ReleaseClientBucket{}}
	rows, err := r.pool.Query(ctx, `WITH c AS MATERIALIZED (
  SELECT platform, version_code::text AS version, version_name, user_id, locale,
    TRIM(COALESCE(NULLIF(os_name, ''), '') || ' ' || COALESCE(NULLIF(os_version, ''), NULLIF(os_api, 0)::text, '')) AS os,
    LOWER(brand) AS brand, COALESCE(NULLIF(region, ''), country) AS region
  FROM app_release_clients WHERE appid = $1 AND last_seen >= $2 AND ($3 = '' OR platform = $3)),
g AS (
  SELECT 'total' AS k, '' AS v, '' AS label, COUNT(*) AS n FROM c
  UNION ALL SELECT 'signedIn', '', '', COUNT(*) FROM c WHERE user_id > 0
  UNION ALL SELECT 'platforms', platform, '', COUNT(*) FROM c GROUP BY platform
  UNION ALL SELECT 'versions', version, MAX(version_name), COUNT(*) FROM c GROUP BY version
  UNION ALL SELECT 'systems', os, '', COUNT(*) FROM c GROUP BY os
  UNION ALL SELECT 'brands', brand, '', COUNT(*) FROM c GROUP BY brand
  UNION ALL SELECT 'regions', region, '', COUNT(*) FROM c GROUP BY region
  UNION ALL SELECT 'locales', locale, '', COUNT(*) FROM c GROUP BY locale)
SELECT k, v, label, n FROM (SELECT *, ROW_NUMBER() OVER (PARTITION BY k ORDER BY n DESC, v) AS rn FROM g) t WHERE rn <= 30 ORDER BY k, rn`,
		appID, since, platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := map[string]*[]appdomain.ReleaseClientBucket{"platforms": &stats.Platforms, "versions": &stats.Versions,
		"systems": &stats.Systems, "brands": &stats.Brands, "regions": &stats.Regions, "locales": &stats.Locales}
	for rows.Next() {
		var kind string
		var b appdomain.ReleaseClientBucket
		if err := rows.Scan(&kind, &b.Value, &b.Label, &b.Count); err != nil {
			return nil, err
		}
		switch kind {
		case "total":
			stats.Total = b.Count
		case "signedIn":
			stats.SignedIn = b.Count
		default:
			*groups[kind] = append(*groups[kind], b)
		}
	}
	return stats, rows.Err()
}

/* ───────────────────── 用户事实 ───────────────────── */

// ReleaseUserFacts 一批用户的注册时间、等级与会员；档位另由 GetVipHoldings 判。
func (r *Repository) ReleaseUserFacts(ctx context.Context, appID int64, userIDs []int64) (map[int64]*appdomain.ReleaseUserFacts, error) {
	rows, err := r.pool.Query(ctx, `SELECT u.id, u.created_at, COALESCE(l.current_level, 1),
u.vip_lifetime_at IS NOT NULL OR COALESCE(u.vip_expire_at > NOW(), FALSE)
FROM users u LEFT JOIN user_level_records l ON l.appid = u.appid AND l.user_id = u.id
WHERE u.appid = $1 AND u.id = ANY($2)`, appID, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]*appdomain.ReleaseUserFacts, len(userIDs))
	for rows.Next() {
		var id int64
		f := &appdomain.ReleaseUserFacts{}
		if err := rows.Scan(&id, &f.RegisteredAt, &f.Level, &f.IsVip); err != nil {
			return nil, err
		}
		out[id] = f
	}
	return out, rows.Err()
}

// PreviousReleaseWithMeta 同平台里最近发布过、且带安装包元信息的另一个版本，发布前核对包名与签名用。
func (r *Repository) PreviousReleaseWithMeta(ctx context.Context, appID int64, platform string, excludeID int64) (*appdomain.Release, error) {
	items, err := r.queryReleases(ctx, `SELECT `+releaseColumns+releaseFrom+`
WHERE v.appid = $1 AND v.platform = $2 AND v.id <> $3 AND v.published_at IS NOT NULL AND v.status <> 'draft'
  AND EXISTS (SELECT 1 FROM app_version_assets a WHERE a.version_id = v.id AND a.meta ->> 'packageName' <> '')
ORDER BY v.published_at DESC LIMIT 1`, appID, platform, excludeID)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// ReleaseClientBySubject 一个主体最近一次检测时的环境，漏斗事件没带环境时用它补维度。
func (r *Repository) ReleaseClientBySubject(ctx context.Context, appID int64, subject string) (*appdomain.ReleaseClient, error) {
	var c appdomain.ReleaseClient
	err := r.pool.QueryRow(ctx, `SELECT platform, version_code, os_name, os_version, os_api, brand, region
FROM app_release_clients WHERE appid = $1 AND subject = $2`, appID, subject).
		Scan(&c.Platform, &c.VersionCode, &c.OSName, &c.OSVersionName, &c.OSVersion, &c.Brand, &c.Region)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

func (r *Repository) ReleaseChannelMemberIDs(ctx context.Context, appID, channelID int64) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT user_id FROM app_version_channel_users WHERE appid = $1 AND channel_id = $2`, appID, channelID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
