package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	storagedomain "aegis/internal/domain/storage"
)

func (r *Repository) ListStorageConfigs(ctx context.Context, query storagedomain.ListQuery) ([]storagedomain.Config, error) {
	args := make([]any, 0, 3)
	sql := `SELECT id, scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, download_mode, COALESCE(base_url, ''), COALESCE(root_path, ''), COALESCE(description, ''), COALESCE(config_data, '{}'::jsonb), redirect_config_id, created_at, updated_at FROM storage_configs WHERE 1=1`
	if scope := strings.TrimSpace(query.Scope); scope != "" {
		sql += fmt.Sprintf(" AND scope = $%d", len(args)+1)
		args = append(args, scope)
	}
	if query.AppID != nil {
		sql += fmt.Sprintf(" AND appid = $%d", len(args)+1)
		args = append(args, *query.AppID)
	} else if strings.TrimSpace(query.Scope) == storagedomain.ScopeGlobal {
		sql += " AND appid IS NULL"
	}
	if provider := strings.TrimSpace(query.Provider); provider != "" {
		sql += fmt.Sprintf(" AND provider = $%d", len(args)+1)
		args = append(args, provider)
	}
	sql += " ORDER BY scope ASC, COALESCE(appid, 0) ASC, is_default DESC, id ASC"

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]storagedomain.Config, 0, 8)
	for rows.Next() {
		item, err := scanStorageConfig(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repository) GetStorageConfigByID(ctx context.Context, id int64) (*storagedomain.Config, error) {
	return scanStorageConfig(r.pool.QueryRow(ctx, `SELECT id, scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, download_mode, COALESCE(base_url, ''), COALESCE(root_path, ''), COALESCE(description, ''), COALESCE(config_data, '{}'::jsonb), redirect_config_id, created_at, updated_at FROM storage_configs WHERE id = $1 LIMIT 1`, id))
}

func (r *Repository) GetStorageConfigByScopeID(ctx context.Context, scope string, appID *int64, id int64) (*storagedomain.Config, error) {
	if strings.TrimSpace(scope) == storagedomain.ScopeGlobal {
		return scanStorageConfig(r.pool.QueryRow(ctx, `SELECT id, scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, download_mode, COALESCE(base_url, ''), COALESCE(root_path, ''), COALESCE(description, ''), COALESCE(config_data, '{}'::jsonb), redirect_config_id, created_at, updated_at FROM storage_configs WHERE id = $1 AND scope = 'global' AND appid IS NULL LIMIT 1`, id))
	}
	if appID == nil || *appID <= 0 {
		return nil, nil
	}
	return scanStorageConfig(r.pool.QueryRow(ctx, `SELECT id, scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, download_mode, COALESCE(base_url, ''), COALESCE(root_path, ''), COALESCE(description, ''), COALESCE(config_data, '{}'::jsonb), redirect_config_id, created_at, updated_at FROM storage_configs WHERE id = $1 AND scope = 'app' AND appid = $2 LIMIT 1`, id, *appID))
}

func (r *Repository) ResolveStorageConfig(ctx context.Context, appID int64, configName string, provider string) (*storagedomain.Config, error) {
	configName = strings.TrimSpace(configName)
	provider = strings.TrimSpace(provider)
	if appID > 0 {
		if item, err := r.resolveStorageConfigByScope(ctx, storagedomain.ScopeApp, &appID, configName, provider); err != nil || item != nil {
			return item, err
		}
	}
	return r.resolveStorageConfigByScope(ctx, storagedomain.ScopeGlobal, nil, configName, provider)
}

func (r *Repository) resolveStorageConfigByScope(ctx context.Context, scope string, appID *int64, configName string, provider string) (*storagedomain.Config, error) {
	args := make([]any, 0, 4)
	sql := `SELECT id, scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, download_mode, COALESCE(base_url, ''), COALESCE(root_path, ''), COALESCE(description, ''), COALESCE(config_data, '{}'::jsonb), redirect_config_id, created_at, updated_at FROM storage_configs WHERE enabled = TRUE`
	if scope == storagedomain.ScopeGlobal {
		sql += " AND scope = 'global' AND appid IS NULL"
	} else {
		sql += " AND scope = 'app' AND appid = $1"
		args = append(args, *appID)
	}
	if configName != "" {
		sql += fmt.Sprintf(" AND config_name = $%d", len(args)+1)
		args = append(args, configName)
	}
	if provider != "" {
		sql += fmt.Sprintf(" AND provider = $%d", len(args)+1)
		args = append(args, provider)
	}
	sql += " ORDER BY is_default DESC, id ASC LIMIT 1"
	return scanStorageConfig(r.pool.QueryRow(ctx, sql, args...))
}

func (r *Repository) UpsertStorageConfig(ctx context.Context, item storagedomain.Config) (*storagedomain.Config, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if item.IsDefault {
		if item.Scope == storagedomain.ScopeGlobal {
			if _, err := tx.Exec(ctx, `UPDATE storage_configs SET is_default = FALSE, updated_at = NOW() WHERE scope = 'global' AND appid IS NULL AND id <> $1`, item.ID); err != nil {
				return nil, err
			}
		} else if item.AppID != nil {
			if _, err := tx.Exec(ctx, `UPDATE storage_configs SET is_default = FALSE, updated_at = NOW() WHERE scope = 'app' AND appid = $1 AND id <> $2`, *item.AppID, item.ID); err != nil {
				return nil, err
			}
		}
	}

	item.NormalizeDownload()
	raw, _ := json.Marshal(item.ConfigData)

	const returningCols = `id, scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, download_mode, COALESCE(base_url, ''), COALESCE(root_path, ''), COALESCE(description, ''), COALESCE(config_data, '{}'::jsonb), redirect_config_id, created_at, updated_at`

	var saved *storagedomain.Config
	if item.ID > 0 {
		// 已有记录：按 id 更新，且归属必须一致 —— 归属不同的 ID 更新不到任何行
		saved, err = scanStorageConfig(tx.QueryRow(ctx, `UPDATE storage_configs SET
	provider = $4, config_name = $5, access_mode = $6,
	enabled = $7, is_default = $8, proxy_download = $9, base_url = $10, root_path = $11,
	description = $12, config_data = $13, download_mode = $14, updated_at = NOW()
WHERE id = $1 AND scope = $2 AND appid IS NOT DISTINCT FROM $3
RETURNING `+returningCols,
			item.ID, item.Scope, item.AppID, item.Provider, item.ConfigName, item.AccessMode,
			item.Enabled, item.IsDefault, item.ProxyDownload,
			nullableString(item.BaseURL), nullableString(item.RootPath), nullableString(item.Description), raw, item.DownloadMode,
		))
	} else {
		// 新记录：不传 id，由 BIGSERIAL 自动生成
		saved, err = scanStorageConfig(tx.QueryRow(ctx, `INSERT INTO storage_configs (scope, appid, provider, config_name, access_mode, enabled, is_default, proxy_download, base_url, root_path, description, config_data, download_mode, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NOW(), NOW())
RETURNING `+returningCols,
			item.Scope, item.AppID, item.Provider, item.ConfigName, item.AccessMode,
			item.Enabled, item.IsDefault, item.ProxyDownload,
			nullableString(item.BaseURL), nullableString(item.RootPath), nullableString(item.Description), raw, item.DownloadMode,
		))
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return saved, nil
}

// PatchStorageConfigData 只在 config_data 里 key 的现值仍是 expected 时合并 patch，返回是否写入。
//
// 网盘的登录凭据会自动续期：续期期间管理员可能刚好换了一份新凭据，或另一个实例已经续过，
// 带着旧值条件更新，后写的一方不会盖掉新的。
func (r *Repository) PatchStorageConfigData(ctx context.Context, id int64, key, expected string, patch map[string]any) (bool, error) {
	raw, err := json.Marshal(patch)
	if err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE storage_configs SET config_data = config_data || $4::jsonb, updated_at = NOW()
WHERE id = $1 AND config_data->>$2 = $3`, id, key, expected, raw)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *Repository) DeleteStorageConfig(ctx context.Context, scope string, appID *int64, id int64) (bool, error) {
	var (
		result any
		err    error
	)
	if strings.TrimSpace(scope) == storagedomain.ScopeGlobal {
		result, err = r.pool.Exec(ctx, `DELETE FROM storage_configs WHERE id = $1 AND scope = 'global' AND appid IS NULL`, id)
	} else if appID != nil && *appID > 0 {
		result, err = r.pool.Exec(ctx, `DELETE FROM storage_configs WHERE id = $1 AND scope = 'app' AND appid = $2`, id, *appID)
	} else {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return result.(interface{ RowsAffected() int64 }).RowsAffected() > 0, nil
}

func scanStorageConfig(row interface{ Scan(dest ...any) error }) (*storagedomain.Config, error) {
	var item storagedomain.Config
	var (
		appID *int64
		raw   []byte
	)
	if err := row.Scan(
		&item.ID,
		&item.Scope,
		&appID,
		&item.Provider,
		&item.ConfigName,
		&item.AccessMode,
		&item.Enabled,
		&item.IsDefault,
		&item.ProxyDownload,
		&item.DownloadMode,
		&item.BaseURL,
		&item.RootPath,
		&item.Description,
		&raw,
		&item.RedirectConfigID,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		return nil, normalizeNotFound(err)
	}
	item.AppID = appID
	item.NormalizeDownload()
	_ = json.Unmarshal(raw, &item.ConfigData)
	if item.ConfigData == nil {
		item.ConfigData = map[string]any{}
	}
	return &item, nil
}

// ResolveScopedStorageConfig 只在一个作用域里解析（应用级或平台级），不做跨作用域回落。
func (r *Repository) ResolveScopedStorageConfig(ctx context.Context, scope string, appID int64, configName string) (*storagedomain.Config, error) {
	if scope == storagedomain.ScopeApp {
		if appID <= 0 {
			return nil, nil
		}
		return r.resolveStorageConfigByScope(ctx, storagedomain.ScopeApp, &appID, configName, "")
	}
	return r.resolveStorageConfigByScope(ctx, storagedomain.ScopeGlobal, nil, configName, "")
}
