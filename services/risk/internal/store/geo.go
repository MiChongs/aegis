package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"aegis/services/risk/geopolicy"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 地理策略的草稿与发布（定义与判定见 services/risk/geopolicy）。
//
// 区域、访问规则、异地判定设置三张表是草稿；发布把它们编成一份 geopolicy.Policy 写进 geo_releases，
// geo_release_state 指向当前生效的那一份，再推到 etcd。整份发布一个版本号：区域与规则互相引用，分开发布会出现
// 「规则引用的区域还没生效」的中间状态。

// GeoZone 一个区域的草稿
type GeoZone struct {
	geopolicy.Zone
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy string    `json:"updatedBy"`
}

// GeoRule 一条访问规则的草稿
type GeoRule struct {
	geopolicy.AccessRule
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy string    `json:"updatedBy"`
}

// GeoRelease 一次地理策略发布
type GeoRelease struct {
	ID          int64            `json:"id"`
	Version     string           `json:"version"`
	Policy      geopolicy.Policy `json:"policy"`
	Checksum    string           `json:"checksum"`
	Note        string           `json:"note"`
	PublishedBy string           `json:"publishedBy"`
	PublishedAt time.Time        `json:"publishedAt"`
}

// GeoState 当前生效的发布（ReleaseID 为空 = 已撤下或从未发布）
type GeoState struct {
	ReleaseID *int64    `json:"releaseId"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy string    `json:"updatedBy"`
}

// ErrGeoZoneInUse 区域还被访问规则引用
var ErrGeoZoneInUse = errors.New("区域还被访问规则引用")

// ListGeoZones 全部区域（按键）
func (s *Store) ListGeoZones(ctx context.Context) ([]GeoZone, error) {
	rows, err := s.pool.Query(ctx, "SELECT zone, created_at, updated_at, updated_by FROM geo_zones ORDER BY key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GeoZone
	for rows.Next() {
		var z GeoZone
		var raw []byte
		if err := rows.Scan(&raw, &z.CreatedAt, &z.UpdatedAt, &z.UpdatedBy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &z.Zone); err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// GetGeoZone 一个区域
func (s *Store) GetGeoZone(ctx context.Context, key string) (*GeoZone, error) {
	var z GeoZone
	var raw []byte
	err := s.pool.QueryRow(ctx, "SELECT zone, created_at, updated_at, updated_by FROM geo_zones WHERE key = $1", key).Scan(&raw, &z.CreatedAt, &z.UpdatedAt, &z.UpdatedBy)
	if err != nil {
		return nil, notFound(err)
	}
	return &z, json.Unmarshal(raw, &z.Zone)
}

// SaveGeoZone 新建或覆盖（调用方先校验）
func (s *Store) SaveGeoZone(ctx context.Context, z geopolicy.Zone, by string) error {
	raw, err := json.Marshal(z)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO geo_zones (key, zone, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET zone = $2, updated_at = now(), updated_by = $3`, z.Key, raw, by)
	return err
}

// DeleteGeoZone 删区域；还被规则引用时拒绝（返回引用它的规则名）
func (s *Store) DeleteGeoZone(ctx context.Context, key string) ([]string, error) {
	rules, err := s.ListGeoRules(ctx)
	if err != nil {
		return nil, err
	}
	var users []string
	for _, r := range rules {
		if r.Target == geopolicy.TargetZone && slices.Contains(r.Zones, key) {
			users = append(users, r.Name)
		}
	}
	if len(users) > 0 {
		return users, ErrGeoZoneInUse
	}
	tag, err := s.pool.Exec(ctx, "DELETE FROM geo_zones WHERE key = $1", key)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return nil, nil
}

// ListGeoRules 全部访问规则（优先级从高到低）
func (s *Store) ListGeoRules(ctx context.Context) ([]GeoRule, error) {
	rows, err := s.pool.Query(ctx, "SELECT rule, created_at, updated_at, updated_by FROM geo_rules ORDER BY (rule->>'priority')::int DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GeoRule
	for rows.Next() {
		var r GeoRule
		var raw []byte
		if err := rows.Scan(&raw, &r.CreatedAt, &r.UpdatedAt, &r.UpdatedBy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &r.AccessRule); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetGeoRule 一条规则
func (s *Store) GetGeoRule(ctx context.Context, id string) (*GeoRule, error) {
	var r GeoRule
	var raw []byte
	err := s.pool.QueryRow(ctx, "SELECT rule, created_at, updated_at, updated_by FROM geo_rules WHERE id = $1", id).Scan(&raw, &r.CreatedAt, &r.UpdatedAt, &r.UpdatedBy)
	if err != nil {
		return nil, notFound(err)
	}
	return &r, json.Unmarshal(raw, &r.AccessRule)
}

// SaveGeoRule 新建或覆盖（调用方先校验）
func (s *Store) SaveGeoRule(ctx context.Context, r geopolicy.AccessRule, by string) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO geo_rules (id, rule, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET rule = $2, updated_at = now(), updated_by = $3`, r.ID, raw, by)
	return err
}

// BatchGeoRules 批量启用、停用、删除，返回实际改动的条数
func (s *Store) BatchGeoRules(ctx context.Context, ids []string, action, by string) (int64, error) {
	var sql string
	switch action {
	case "enable", "disable":
		sql = `UPDATE geo_rules SET rule = jsonb_set(rule, '{enabled}', to_jsonb($2::boolean)), updated_at = now(), updated_by = $3
			WHERE id = ANY($1) AND (rule->>'enabled')::boolean IS DISTINCT FROM $2::boolean`
	case "delete":
		sql = "DELETE FROM geo_rules WHERE id = ANY($1)"
	default:
		return 0, fmt.Errorf("不支持的批量操作 %q", action)
	}
	var (
		tag pgconn.CommandTag
		err error
	)
	if action == "delete" {
		tag, err = s.pool.Exec(ctx, sql, ids)
	} else {
		tag, err = s.pool.Exec(ctx, sql, ids, action == "enable", by)
	}
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// GetGeoAnomaly 异地判定设置；没设置过返回默认值
func (s *Store) GetGeoAnomaly(ctx context.Context) (geopolicy.Anomaly, time.Time, string, error) {
	var raw []byte
	var at time.Time
	var by string
	err := s.pool.QueryRow(ctx, "SELECT anomaly, updated_at, updated_by FROM geo_settings WHERE id = 1").Scan(&raw, &at, &by)
	if errors.Is(err, pgx.ErrNoRows) {
		return geopolicy.DefaultAnomaly(), time.Time{}, "", nil
	}
	if err != nil {
		return geopolicy.Anomaly{}, at, by, err
	}
	a := geopolicy.DefaultAnomaly()
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, at, by, err
	}
	return a.WithDefaults(), at, by, nil
}

// SaveGeoAnomaly 保存异地判定设置
func (s *Store) SaveGeoAnomaly(ctx context.Context, a geopolicy.Anomaly, by string) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO geo_settings (id, anomaly, updated_by) VALUES (1, $1, $2)
		ON CONFLICT (id) DO UPDATE SET anomaly = $1, updated_at = now(), updated_by = $2`, raw, by)
	return err
}

// BuildGeoPolicy 草稿编成一份待发布的策略（不校验，校验交给 geopolicy.Compile）
func (s *Store) BuildGeoPolicy(ctx context.Context) (geopolicy.Policy, error) {
	var p geopolicy.Policy
	zones, err := s.ListGeoZones(ctx)
	if err != nil {
		return p, err
	}
	rules, err := s.ListGeoRules(ctx)
	if err != nil {
		return p, err
	}
	anomaly, _, _, err := s.GetGeoAnomaly(ctx)
	if err != nil {
		return p, err
	}
	p.Zones = make([]geopolicy.Zone, 0, len(zones))
	for _, z := range zones {
		p.Zones = append(p.Zones, z.Zone)
	}
	p.Rules = make([]geopolicy.AccessRule, 0, len(rules))
	for _, r := range rules {
		p.Rules = append(p.Rules, r.AccessRule)
	}
	p.Anomaly = anomaly
	return p, nil
}

// CreateGeoRelease 写入一个新版本（v1、v2……）并设为生效
func (s *Store) CreateGeoRelease(ctx context.Context, p geopolicy.Policy, note, by string) (*GeoRelease, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('risk_geo_release'))"); err != nil {
		return nil, err
	}
	var n int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM geo_releases").Scan(&n); err != nil {
		return nil, err
	}
	p.Version = "v" + strconv.Itoa(n+1)
	p.PublishedAt = time.Now().UTC()
	p.PublishedBy = by
	p.Note = note
	p.Checksum = p.ComputeChecksum()
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	r := &GeoRelease{Version: p.Version, Policy: p, Checksum: p.Checksum, Note: note, PublishedBy: by, PublishedAt: p.PublishedAt}
	if err := tx.QueryRow(ctx, "INSERT INTO geo_releases (version, policy, checksum, note, published_by, published_at) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id",
		r.Version, raw, r.Checksum, note, by, r.PublishedAt).Scan(&r.ID); err != nil {
		return nil, err
	}
	if err := setGeoState(ctx, tx, &r.ID, by); err != nil {
		return nil, err
	}
	return r, tx.Commit(ctx)
}

// GetGeoRelease 一个版本（含正文）
func (s *Store) GetGeoRelease(ctx context.Context, id int64) (*GeoRelease, error) {
	var r GeoRelease
	var raw []byte
	err := s.pool.QueryRow(ctx, "SELECT id, version, policy, checksum, note, published_by, published_at FROM geo_releases WHERE id = $1", id).
		Scan(&r.ID, &r.Version, &raw, &r.Checksum, &r.Note, &r.PublishedBy, &r.PublishedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &r, json.Unmarshal(raw, &r.Policy)
}

// ListGeoReleases 历史版本（不含正文，带区域数与规则数）
func (s *Store) ListGeoReleases(ctx context.Context, limit int) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, version, checksum, note, published_by, published_at,
		jsonb_array_length(coalesce(policy->'zones', '[]')), jsonb_array_length(coalesce(policy->'rules', '[]'))
		FROM geo_releases ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var (
			id                     int64
			version, sum, note, by string
			at                     time.Time
			zones, rules           int
		)
		if err := rows.Scan(&id, &version, &sum, &note, &by, &at, &zones, &rules); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "version": version, "checksum": sum, "note": note, "publishedBy": by, "publishedAt": at,
			"zones": zones, "rules": rules})
	}
	return out, rows.Err()
}

// GetGeoState 当前生效的发布
func (s *Store) GetGeoState(ctx context.Context) (GeoState, error) {
	var st GeoState
	err := s.pool.QueryRow(ctx, "SELECT release_id, updated_at, updated_by FROM geo_release_state WHERE id = 1").Scan(&st.ReleaseID, &st.UpdatedAt, &st.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	return st, err
}

// SetGeoState 切换生效版本（nil = 撤下）
func (s *Store) SetGeoState(ctx context.Context, releaseID *int64, by string) error {
	return setGeoState(ctx, s.pool, releaseID, by)
}

// execer 连接池与事务共有的 Exec
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func setGeoState(ctx context.Context, db execer, releaseID *int64, by string) error {
	_, err := db.Exec(ctx, `INSERT INTO geo_release_state (id, release_id, updated_by) VALUES (1, $1, $2)
		ON CONFLICT (id) DO UPDATE SET release_id = $1, updated_at = now(), updated_by = $2`, releaseID, by)
	return err
}
