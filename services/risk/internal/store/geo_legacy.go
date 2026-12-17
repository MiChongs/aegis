package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aegis/services/risk/geopolicy"
	"aegis/services/risk/netgeo"

	"github.com/jackc/pgx/v5"
)

// 主服务以前在自己的库里存地域封禁（geo_bans）与地理围栏（geo_fences），由防火墙直接判定。
// 地理风控并入风控平台后，risk-admin 启动时把这两张表导成草稿里的访问规则与区域（只导一次，记在 geo_settings），
// 不自动发布：属地写法换成了 netgeo 的口径，导进来的规则先停用，管理员核对后再启用发布。
// 主服务的迁移随后删掉这两张表；表已经不存在时什么都不做。

// LegacyGeoResult 导入结果
type LegacyGeoResult struct {
	Rules   int      `json:"rules"`
	Zones   int      `json:"zones"`
	Skipped []string `json:"skipped"`
}

// ImportLegacyGeo 从主库导入旧的地域封禁与地理围栏（只执行一次）
func (s *Store) ImportLegacyGeo(ctx context.Context, mainDSN string) (*LegacyGeoResult, error) {
	if mainDSN == "" {
		return nil, nil
	}
	var done bool
	err := s.pool.QueryRow(ctx, "SELECT legacy_imported FROM geo_settings WHERE id = 1").Scan(&done)
	if err != nil && err != pgx.ErrNoRows {
		return nil, err
	}
	if done {
		return nil, nil
	}
	conn, err := pgx.Connect(ctx, mainDSN)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	res := &LegacyGeoResult{Skipped: []string{}}
	var bans, fences *string
	if err := conn.QueryRow(ctx, "SELECT to_regclass('geo_bans')::text, to_regclass('geo_fences')::text").Scan(&bans, &fences); err != nil {
		return nil, err
	}
	if fences != nil {
		if err := s.importLegacyFences(ctx, conn, res); err != nil {
			return nil, err
		}
	}
	if bans != nil {
		if err := s.importLegacyBans(ctx, conn, res); err != nil {
			return nil, err
		}
	}
	anomaly, _, _, err := s.GetGeoAnomaly(ctx)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(anomaly)
	if _, err := s.pool.Exec(ctx, `INSERT INTO geo_settings (id, anomaly, legacy_imported, updated_by) VALUES (1, $1, true, 'system')
		ON CONFLICT (id) DO UPDATE SET legacy_imported = true`, raw); err != nil {
		return nil, err
	}
	if res.Rules+res.Zones+len(res.Skipped) > 0 {
		s.Audit(ctx, "system", "geo.import_legacy", "", res)
	}
	return res, nil
}

func legacyAction(mode string) string {
	switch mode {
	case "allow":
		return geopolicy.ActionAllow
	case "review":
		return geopolicy.ActionMonitor
	}
	return geopolicy.ActionBlock
}

func (s *Store) importLegacyFences(ctx context.Context, conn *pgx.Conn, res *LegacyGeoResult) error {
	rows, err := conn.Query(ctx, `SELECT id, name, mode, coalesce(ST_AsGeoJSON(fence::geometry), ''),
		coalesce(ST_Y(center::geometry), 0), coalesce(ST_X(center::geometry), 0), coalesce(radius_m, 0), ban_mode, reason, expires_at
		FROM geo_fences ORDER BY id`)
	if err != nil {
		return err
	}
	type fence struct {
		id                   int64
		name, mode, geometry string
		lat, lng, radius     float64
		banMode, reason      string
		expires              *time.Time
	}
	var fs []fence
	for rows.Next() {
		var f fence
		if err := rows.Scan(&f.id, &f.name, &f.mode, &f.geometry, &f.lat, &f.lng, &f.radius, &f.banMode, &f.reason, &f.expires); err != nil {
			rows.Close()
			return err
		}
		fs = append(fs, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range fs {
		z := geopolicy.Zone{Key: "legacy_fence_" + strconv.FormatInt(f.id, 10), Name: f.name, Note: "由旧地理围栏导入"}
		if f.geometry != "" {
			z.Kind, z.Geometry = geopolicy.ZonePolygon, json.RawMessage(f.geometry)
		} else {
			z.Kind, z.CenterLat, z.CenterLng, z.RadiusKM = geopolicy.ZoneCircle, f.lat, f.lng, f.radius/1000
		}
		if _, err := geopolicy.Compile(geopolicy.Policy{Zones: []geopolicy.Zone{z}}); err != nil {
			res.Skipped = append(res.Skipped, fmt.Sprintf("围栏 %s：%v", f.name, err))
			continue
		}
		if err := s.SaveGeoZone(ctx, z, "system"); err != nil {
			return err
		}
		res.Zones++
		r := geopolicy.AccessRule{ID: "legacy-fence-" + strconv.FormatInt(f.id, 10), Name: f.name, Target: geopolicy.TargetZone, Zones: []string{z.Key},
			Action: legacyAction(f.mode), Mode: f.banMode, Reason: f.reason, ExpiresAt: f.expires}
		if err := s.SaveGeoRule(ctx, r, "system"); err != nil {
			return err
		}
		res.Rules++
	}
	return nil
}

func (s *Store) importLegacyBans(ctx context.Context, conn *pgx.Conn, res *LegacyGeoResult) error {
	rows, err := conn.Query(ctx, "SELECT id, scope_type, scope_value, mode, reason, expires_at FROM geo_bans ORDER BY id")
	if err != nil {
		return err
	}
	type ban struct {
		id                         int64
		scope, value, mode, reason string
		expires                    *time.Time
	}
	var bs []ban
	for rows.Next() {
		var b ban
		if err := rows.Scan(&b.id, &b.scope, &b.value, &b.mode, &b.reason, &b.expires); err != nil {
			rows.Close()
			return err
		}
		bs = append(bs, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, b := range bs {
		r := geopolicy.AccessRule{ID: "legacy-ban-" + strconv.FormatInt(b.id, 10), Name: b.scope + " " + b.value, Action: geopolicy.ActionBlock,
			Mode: b.mode, Reason: b.reason, ExpiresAt: b.expires}
		value := strings.TrimSpace(b.value)
		switch b.scope {
		case "country":
			r.Target, r.Regions = geopolicy.TargetRegion, []geopolicy.Region{{Country: strings.ToUpper(value)}}
		case "region":
			if reg, ok := legacyRegion(value, false); ok {
				r.Target, r.Regions = geopolicy.TargetRegion, []geopolicy.Region{reg}
			}
		case "city":
			if reg, ok := legacyRegion(value, true); ok {
				r.Target, r.Regions = geopolicy.TargetRegion, []geopolicy.Region{reg}
			}
		case "asn":
			if n, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(value), "AS"), 10, 64); err == nil {
				r.Target, r.ASNs = geopolicy.TargetASN, []int64{n}
			}
		case "isp":
			r.Target, r.ISPs = geopolicy.TargetISP, []string{value}
		}
		if r.Target == "" {
			res.Skipped = append(res.Skipped, fmt.Sprintf("地域封禁 %s %s：属地写法认不出", b.scope, b.value))
			continue
		}
		if err := s.SaveGeoRule(ctx, r, "system"); err != nil {
			return err
		}
		res.Rules++
	}
	return nil
}

// legacyRegion 旧规则的省份（「CN-北京」或单写省名）与城市名换成 netgeo 的写法：在属地目录里找名称一致或去掉行政后缀后一致的那一项
func legacyRegion(value string, city bool) (geopolicy.Region, bool) {
	country := ""
	if cc, rest, ok := strings.Cut(value, "-"); ok && len(cc) == 2 {
		country, value = strings.ToUpper(cc), rest
	}
	trim := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		for _, suf := range []string{"特别行政区", "自治区", "省", "市"} {
			s = strings.TrimSuffix(s, suf)
		}
		return s
	}
	want := trim(value)
	if want == "" {
		return geopolicy.Region{}, false
	}
	for _, a := range netgeo.Areas() {
		if country != "" && a.Country != country {
			continue
		}
		if city && a.City != "" && trim(a.City) == want {
			return geopolicy.Region{Country: a.Country, Province: a.Province, City: a.City}, true
		}
		if !city && a.Province != "" && trim(a.Province) == want {
			return geopolicy.Region{Country: a.Country, Province: a.Province}, true
		}
	}
	return geopolicy.Region{}, false
}
