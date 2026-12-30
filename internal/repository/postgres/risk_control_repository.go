package postgres

import (
	"context"
	"encoding/json"
	"errors"

	riskcontrol "aegis/services/risk/control"

	"github.com/jackc/pgx/v5"
)

// 应用的风控开关存在 apps.settings.riskControl。写入用 jsonb_set 只动这一个键，不经整份 settings 的读改写。

// ErrAppNotFound 应用不存在
var ErrAppNotFound = errors.New("应用不存在")

// ListAppRiskControls 全部设置过风控开关的应用
func (r *Repository) ListAppRiskControls(ctx context.Context) (map[int64]json.RawMessage, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, settings->$1 FROM apps WHERE settings ? $1`, riskcontrol.SettingsKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]json.RawMessage{}
	for rows.Next() {
		var id int64
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		out[id] = raw
	}
	return out, rows.Err()
}

// GetAppRiskControl 一个应用的开关；没设置过时为空
func (r *Repository) GetAppRiskControl(ctx context.Context, appID int64) (json.RawMessage, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT settings->$2 FROM apps WHERE id = $1`, appID, riskcontrol.SettingsKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAppNotFound
	}
	return raw, err
}

// SaveAppRiskControl 保存一个应用的开关
func (r *Repository) SaveAppRiskControl(ctx context.Context, appID int64, raw json.RawMessage) error {
	tag, err := r.pool.Exec(ctx, `UPDATE apps SET settings = jsonb_set(COALESCE(settings, '{}'::jsonb), ARRAY[$2::text], $3::jsonb, true), updated_at = NOW()
WHERE id = $1`, appID, riskcontrol.SettingsKey, []byte(raw))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrAppNotFound
	}
	return nil
}
