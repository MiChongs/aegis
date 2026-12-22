package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	storagedomain "aegis/internal/domain/storage"

	"github.com/jackc/pgx/v5"
)

// ════════════════════════════════════════════════════════════
//  文件管理
// ════════════════════════════════════════════════════════════

// IndexStorageObject 索引一条存储对象记录
func (r *Repository) IndexStorageObject(ctx context.Context, obj storagedomain.StorageObject) (*storagedomain.StorageObject, error) {
	metaRaw, _ := json.Marshal(obj.Metadata)
	if obj.Metadata == nil {
		metaRaw = []byte("{}")
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO storage_objects (config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, metadata, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NOW())
RETURNING id, config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, COALESCE(metadata,'{}'::jsonb), created_at, deleted_at`,
		obj.ConfigID, obj.AppID, obj.ObjectKey, obj.FileName, obj.ContentType, obj.Size, obj.ETag, obj.UploadedBy, obj.UploaderType, obj.Status, metaRaw)
	return scanStorageObject(row)
}

// ListStorageObjects 分页查询存储对象，支持多条件过滤
func (r *Repository) ListStorageObjects(ctx context.Context, query storagedomain.ObjectListQuery) ([]storagedomain.StorageObject, int64, error) {
	args := make([]any, 0, 16)
	where := buildObjectWhere(query, &args, objectWhereOptions{IncludeStatus: true, DirectChildrenOnly: query.FolderView})

	// 计数
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM storage_objects WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page, limit := normalizeObjectPaging(query.Page, query.Limit)
	offset := (page - 1) * limit
	args = append(args, limit, offset)

	sql := fmt.Sprintf(`SELECT id, config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, COALESCE(metadata,'{}'::jsonb), created_at, deleted_at
FROM storage_objects WHERE %s ORDER BY %s LIMIT $%d OFFSET $%d`, where, objectOrderBy(query.Sort, query.Order), len(args)-1, len(args))

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]storagedomain.StorageObject, 0, limit)
	for rows.Next() {
		obj, err := scanStorageObject(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *obj)
	}
	return items, total, rows.Err()
}

// ListObjectFolders 聚合当前目录下的**直接**子目录。
// 存储服务没有目录实体，这里是按 object_key 的斜杠分段现算的视图：
// 取当前目录之后的剩余串，凡是还含 `/` 的就属于某个子目录，按第一段归并。
func (r *Repository) ListObjectFolders(ctx context.Context, query storagedomain.ObjectListQuery) ([]storagedomain.ObjectFolder, error) {
	args := make([]any, 0, 16)
	// 子目录本身不是直接子文件，因此这里用递归口径的 where（不加"不含更多斜杠"的限制）
	where := buildObjectWhere(query, &args, objectWhereOptions{IncludeStatus: true, DirectChildrenOnly: false})

	folder := normalizeFolderPath(query.Folder)
	offsetExpr := "1"
	if folder != "" {
		args = append(args, folder)
		offsetExpr = fmt.Sprintf("length($%d) + 2", len(args))
	}

	sql := fmt.Sprintf(`SELECT part, COUNT(*)::bigint, COALESCE(SUM(size), 0)::bigint
FROM (
	SELECT split_part(rest, '/', 1) AS part, size
	FROM (SELECT substr(object_key, %s) AS rest, size FROM storage_objects WHERE %s) AS scoped
	WHERE strpos(rest, '/') > 0
) AS parts
WHERE part <> ''
GROUP BY part
ORDER BY part
LIMIT 500`, offsetExpr, where)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]storagedomain.ObjectFolder, 0, 16)
	for rows.Next() {
		var f storagedomain.ObjectFolder
		if err := rows.Scan(&f.Name, &f.FileCount, &f.TotalSize); err != nil {
			return nil, err
		}
		if folder == "" {
			f.Path = f.Name
		} else {
			f.Path = folder + "/" + f.Name
		}
		items = append(items, f)
	}
	return items, rows.Err()
}

// SummarizeStorageObjects 统计当前筛选下的文件数与容量。
// 刻意忽略 status 条件：这一栏要同时说出「活跃多少 / 回收站多少」，
// 带上 status 会让其中一档恒为 0。
func (r *Repository) SummarizeStorageObjects(ctx context.Context, query storagedomain.ObjectListQuery) (*storagedomain.ObjectListSummary, error) {
	args := make([]any, 0, 16)
	where := buildObjectWhere(query, &args, objectWhereOptions{IncludeStatus: false, DirectChildrenOnly: query.FolderView})

	var s storagedomain.ObjectListSummary
	err := r.pool.QueryRow(ctx, `SELECT
	COUNT(*)::bigint,
	COALESCE(SUM(size), 0)::bigint,
	COUNT(*) FILTER (WHERE status = 'active')::bigint,
	COALESCE(SUM(size) FILTER (WHERE status = 'active'), 0)::bigint,
	COUNT(*) FILTER (WHERE status = 'deleted')::bigint,
	COALESCE(SUM(size) FILTER (WHERE status = 'deleted'), 0)::bigint
FROM storage_objects WHERE `+where, args...).
		Scan(&s.TotalFiles, &s.TotalSize, &s.ActiveFiles, &s.ActiveSize, &s.DeletedFiles, &s.DeletedSize)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// BatchSetObjectStatus 批量软删 / 恢复。
// 一次 UPDATE 而不是循环 N 次单条：批量删 200 个文件走前者是一个事务，
// 走后者是 200 个事务且中途失败会留下一半已删一半没删的状态。
func (r *Repository) BatchSetObjectStatus(ctx context.Context, ids []int64, toStatus string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var sql string
	switch toStatus {
	case "deleted":
		sql = `UPDATE storage_objects SET status = 'deleted', deleted_at = NOW() WHERE id = ANY($1) AND status <> 'deleted'`
	case "active":
		sql = `UPDATE storage_objects SET status = 'active', deleted_at = NULL WHERE id = ANY($1) AND status = 'deleted'`
	default:
		return 0, fmt.Errorf("不支持的目标状态: %s", toStatus)
	}
	tag, err := r.pool.Exec(ctx, sql, ids)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// BatchPermanentDeleteObjects 批量永久删除索引记录
func (r *Repository) BatchPermanentDeleteObjects(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM storage_objects WHERE id = ANY($1)`, ids)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ListStorageObjectsByIDs 按 ID 批量取对象（批量操作前的存在性与归属核对）
func (r *Repository) ListStorageObjectsByIDs(ctx context.Context, ids []int64) ([]storagedomain.StorageObject, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT id, config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, COALESCE(metadata,'{}'::jsonb), created_at, deleted_at
FROM storage_objects WHERE id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]storagedomain.StorageObject, 0, len(ids))
	for rows.Next() {
		obj, err := scanStorageObject(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *obj)
	}
	return items, rows.Err()
}

// GetStorageObject 根据 ID 获取存储对象
func (r *Repository) GetStorageObject(ctx context.Context, id int64) (*storagedomain.StorageObject, error) {
	return scanStorageObject(r.pool.QueryRow(ctx, `SELECT id, config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, COALESCE(metadata,'{}'::jsonb), created_at, deleted_at
FROM storage_objects WHERE id = $1`, id))
}

// GetStorageObjectByKey 按配置与应用归属查找活动对象，防止跨应用猜测对象键。
func (r *Repository) GetStorageObjectByKey(ctx context.Context, configID int64, appID int64, objectKey string) (*storagedomain.StorageObject, error) {
	return scanStorageObject(r.pool.QueryRow(ctx, `SELECT id, config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, COALESCE(metadata,'{}'::jsonb), created_at, deleted_at
FROM storage_objects
WHERE config_id = $1 AND app_id = $2 AND object_key = $3 AND status = 'active'
ORDER BY id DESC
LIMIT 1`, configID, appID, objectKey))
}

// SoftDeleteStorageObject 软删除存储对象
func (r *Repository) SoftDeleteStorageObject(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE storage_objects SET status = 'deleted', deleted_at = NOW() WHERE id = $1 AND status <> 'deleted'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("对象不存在或已删除")
	}
	return nil
}

// RestoreStorageObject 恢复已软删除的对象
func (r *Repository) RestoreStorageObject(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE storage_objects SET status = 'active', deleted_at = NULL WHERE id = $1 AND status = 'deleted'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("对象不存在或未处于已删除状态")
	}
	return nil
}

// PermanentDeleteStorageObject 永久删除存储对象
func (r *Repository) PermanentDeleteStorageObject(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM storage_objects WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("对象不存在")
	}
	return nil
}

// ListDeletedObjects 查询回收站中的对象
func (r *Repository) ListDeletedObjects(ctx context.Context, configID, appID *int64, page, limit int) ([]storagedomain.StorageObject, int64, error) {
	args := make([]any, 0, 4)
	where := "status = 'deleted'"
	if configID != nil {
		args = append(args, *configID)
		where += fmt.Sprintf(" AND config_id = $%d", len(args))
	}
	if appID != nil {
		args = append(args, *appID)
		where += fmt.Sprintf(" AND app_id = $%d", len(args))
	}

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM storage_objects WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 20
	}
	offset := (page - 1) * limit
	args = append(args, limit, offset)

	sql := fmt.Sprintf(`SELECT id, config_id, app_id, object_key, file_name, content_type, size, etag, uploaded_by, uploader_type, status, COALESCE(metadata,'{}'::jsonb), created_at, deleted_at
FROM storage_objects WHERE %s ORDER BY deleted_at DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args))

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]storagedomain.StorageObject, 0, limit)
	for rows.Next() {
		obj, err := scanStorageObject(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *obj)
	}
	return items, total, rows.Err()
}

// CleanupDeletedObjects 清理超过指定时间的已删除对象；appID 非空时只清该应用的。
func (r *Repository) CleanupDeletedObjects(ctx context.Context, appID *int64, olderThan time.Duration) (int64, error) {
	cutoff := time.Now().Add(-olderThan)
	tag, err := r.pool.Exec(ctx, `DELETE FROM storage_objects
WHERE status = 'deleted' AND deleted_at < $1 AND ($2::BIGINT IS NULL OR app_id = $2)`, cutoff, appID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ════════════════════════════════════════════════════════════
//  规则管理
// ════════════════════════════════════════════════════════════

// CreateStorageRule 创建存储规则
func (r *Repository) CreateStorageRule(ctx context.Context, input storagedomain.CreateRuleInput) (*storagedomain.StorageRule, error) {
	ruleRaw, _ := json.Marshal(input.RuleData)
	if input.RuleData == nil {
		ruleRaw = []byte("{}")
	}
	scope := input.Scope
	if scope == "" {
		scope = storagedomain.RuleScopePlatform
	}
	var rule storagedomain.StorageRule
	var ruleDataRaw []byte
	err := r.pool.QueryRow(ctx, `INSERT INTO storage_rules (config_id, app_id, name, rule_type, rule_data, scope, is_active, created_at)
VALUES ($1,$2,$3,$4,$5,$6,TRUE,NOW())
RETURNING `+storageRuleColumns,
		input.ConfigID, input.AppID, input.Name, input.RuleType, ruleRaw, scope).
		Scan(&rule.ID, &rule.Scope, &rule.ConfigID, &rule.AppID, &rule.Name, &rule.RuleType, &ruleDataRaw, &rule.IsActive, &rule.CreatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(ruleDataRaw, &rule.RuleData)
	if rule.RuleData == nil {
		rule.RuleData = map[string]any{}
	}
	return &rule, nil
}

const storageRuleColumns = `id, scope, config_id, app_id, name, rule_type, COALESCE(rule_data,'{}'::jsonb), is_active, created_at`

// StorageRuleFilter 规则列表的筛选。
type StorageRuleFilter struct {
	// Scope platform / app，空为不限。
	Scope    string
	ConfigID *int64
	AppID    *int64
	// EffectiveForApp 对该应用生效的规则：它自己的，加上作用于它或全部应用的平台规则。
	EffectiveForApp *int64
}

// ListStorageRules 查询存储规则
func (r *Repository) ListStorageRules(ctx context.Context, filter StorageRuleFilter) ([]storagedomain.StorageRule, error) {
	args := make([]any, 0, 4)
	where := []string{"TRUE"}
	add := func(format string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(format, len(args)))
	}
	if filter.Scope != "" {
		add("scope = $%d", filter.Scope)
	}
	if filter.ConfigID != nil {
		add("config_id = $%d", *filter.ConfigID)
	}
	if filter.AppID != nil {
		add("app_id = $%d", *filter.AppID)
	}
	if filter.EffectiveForApp != nil {
		add("(app_id = $%d OR (scope = 'platform' AND app_id IS NULL))", *filter.EffectiveForApp)
	}
	rows, err := r.pool.Query(ctx, `SELECT `+storageRuleColumns+` FROM storage_rules WHERE `+strings.Join(where, " AND ")+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStorageRules(rows)
}

// GetStorageRule 一条规则，不存在返回 nil。
func (r *Repository) GetStorageRule(ctx context.Context, id int64) (*storagedomain.StorageRule, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+storageRuleColumns+` FROM storage_rules WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanStorageRules(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// UpdateStorageRule 更新存储规则
func (r *Repository) UpdateStorageRule(ctx context.Context, id int64, name string, ruleData map[string]any, isActive bool) error {
	ruleRaw, _ := json.Marshal(ruleData)
	if ruleData == nil {
		ruleRaw = []byte("{}")
	}
	tag, err := r.pool.Exec(ctx, `UPDATE storage_rules SET name = $2, rule_data = $3, is_active = $4 WHERE id = $1`, id, name, ruleRaw, isActive)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("规则不存在")
	}
	return nil
}

// DeleteStorageRule 删除存储规则
func (r *Repository) DeleteStorageRule(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM storage_rules WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("规则不存在")
	}
	return nil
}

// GetActiveUploadRules 获取指定存储配置的激活上传规则
func (r *Repository) GetActiveUploadRules(ctx context.Context, configID int64, appID *int64) ([]storagedomain.StorageRule, error) {
	args := []any{configID}
	where := "is_active = TRUE AND (config_id = $1 OR config_id IS NULL)"
	if appID != nil {
		args = append(args, *appID)
		where += fmt.Sprintf(" AND (app_id = $%d OR app_id IS NULL)", len(args))
	}
	rows, err := r.pool.Query(ctx, `SELECT `+storageRuleColumns+` FROM storage_rules WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStorageRules(rows)
}

// ════════════════════════════════════════════════════════════
//  CDN 配置
// ════════════════════════════════════════════════════════════

// UpsertCDNConfig 创建或更新 CDN 配置（按 config_id 唯一）
func (r *Repository) UpsertCDNConfig(ctx context.Context, configID int64, input storagedomain.UpsertCDNConfigInput) (*storagedomain.CDNConfig, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// 尝试查找现有记录
	var existingID int64
	err = tx.QueryRow(ctx, `SELECT id FROM storage_cdn_configs WHERE config_id = $1 LIMIT 1`, configID).Scan(&existingID)

	var cdn storagedomain.CDNConfig
	if err == pgx.ErrNoRows {
		// 插入新记录
		err = tx.QueryRow(ctx, `INSERT INTO storage_cdn_configs (config_id, cdn_domain, cdn_protocol, cache_max_age, referer_whitelist, referer_blacklist, ip_whitelist, sign_url_enabled, sign_url_secret, sign_url_ttl, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NOW(),NOW())
RETURNING id, config_id, cdn_domain, cdn_protocol, cache_max_age, referer_whitelist, referer_blacklist, ip_whitelist, sign_url_enabled, sign_url_secret, sign_url_ttl, created_at, updated_at`,
			configID, input.CDNDomain, input.CDNProtocol, input.CacheMaxAge,
			ensureStringSlice(input.RefererWhitelist), ensureStringSlice(input.RefererBlacklist), ensureStringSlice(input.IPWhitelist),
			input.SignURLEnabled, input.SignURLSecret, input.SignURLTTL).
			Scan(&cdn.ID, &cdn.ConfigID, &cdn.CDNDomain, &cdn.CDNProtocol, &cdn.CacheMaxAge,
				&cdn.RefererWhitelist, &cdn.RefererBlacklist, &cdn.IPWhitelist,
				&cdn.SignURLEnabled, &cdn.SignURLSecret, &cdn.SignURLTTL, &cdn.CreatedAt, &cdn.UpdatedAt)
	} else if err == nil {
		// 更新已有记录
		err = tx.QueryRow(ctx, `UPDATE storage_cdn_configs SET cdn_domain=$2, cdn_protocol=$3, cache_max_age=$4, referer_whitelist=$5, referer_blacklist=$6, ip_whitelist=$7, sign_url_enabled=$8, sign_url_secret=$9, sign_url_ttl=$10, updated_at=NOW()
WHERE id = $1
RETURNING id, config_id, cdn_domain, cdn_protocol, cache_max_age, referer_whitelist, referer_blacklist, ip_whitelist, sign_url_enabled, sign_url_secret, sign_url_ttl, created_at, updated_at`,
			existingID, input.CDNDomain, input.CDNProtocol, input.CacheMaxAge,
			ensureStringSlice(input.RefererWhitelist), ensureStringSlice(input.RefererBlacklist), ensureStringSlice(input.IPWhitelist),
			input.SignURLEnabled, input.SignURLSecret, input.SignURLTTL).
			Scan(&cdn.ID, &cdn.ConfigID, &cdn.CDNDomain, &cdn.CDNProtocol, &cdn.CacheMaxAge,
				&cdn.RefererWhitelist, &cdn.RefererBlacklist, &cdn.IPWhitelist,
				&cdn.SignURLEnabled, &cdn.SignURLSecret, &cdn.SignURLTTL, &cdn.CreatedAt, &cdn.UpdatedAt)
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &cdn, nil
}

// GetCDNConfig 获取 CDN 配置
func (r *Repository) GetCDNConfig(ctx context.Context, configID int64) (*storagedomain.CDNConfig, error) {
	var cdn storagedomain.CDNConfig
	err := r.pool.QueryRow(ctx, `SELECT id, config_id, cdn_domain, cdn_protocol, cache_max_age, referer_whitelist, referer_blacklist, ip_whitelist, sign_url_enabled, sign_url_secret, sign_url_ttl, created_at, updated_at
FROM storage_cdn_configs WHERE config_id = $1`, configID).
		Scan(&cdn.ID, &cdn.ConfigID, &cdn.CDNDomain, &cdn.CDNProtocol, &cdn.CacheMaxAge,
			&cdn.RefererWhitelist, &cdn.RefererBlacklist, &cdn.IPWhitelist,
			&cdn.SignURLEnabled, &cdn.SignURLSecret, &cdn.SignURLTTL, &cdn.CreatedAt, &cdn.UpdatedAt)
	if err != nil {
		return nil, normalizeNotFound(err)
	}
	return &cdn, nil
}

// DeleteCDNConfig 删除 CDN 配置
func (r *Repository) DeleteCDNConfig(ctx context.Context, configID int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM storage_cdn_configs WHERE config_id = $1`, configID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("CDN 配置不存在")
	}
	return nil
}

// ════════════════════════════════════════════════════════════
//  图片规则
// ════════════════════════════════════════════════════════════

// CreateImageRule 创建图片处理规则
func (r *Repository) CreateImageRule(ctx context.Context, input storagedomain.CreateImageRuleInput) (*storagedomain.ImageRule, error) {
	ruleRaw, _ := json.Marshal(input.RuleData)
	if input.RuleData == nil {
		ruleRaw = []byte("{}")
	}
	var rule storagedomain.ImageRule
	var ruleDataRaw []byte
	err := r.pool.QueryRow(ctx, `INSERT INTO storage_image_rules (config_id, name, rule_type, rule_data, is_active, created_at)
VALUES ($1,$2,$3,$4,TRUE,NOW())
RETURNING id, config_id, name, rule_type, COALESCE(rule_data,'{}'::jsonb), is_active, created_at`,
		input.ConfigID, input.Name, input.RuleType, ruleRaw).
		Scan(&rule.ID, &rule.ConfigID, &rule.Name, &rule.RuleType, &ruleDataRaw, &rule.IsActive, &rule.CreatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(ruleDataRaw, &rule.RuleData)
	if rule.RuleData == nil {
		rule.RuleData = map[string]any{}
	}
	return &rule, nil
}

// ListImageRules 查询图片处理规则
func (r *Repository) ListImageRules(ctx context.Context, configID *int64) ([]storagedomain.ImageRule, error) {
	args := make([]any, 0, 1)
	where := "1=1"
	if configID != nil {
		args = append(args, *configID)
		where += fmt.Sprintf(" AND config_id = $%d", len(args))
	}
	rows, err := r.pool.Query(ctx, `SELECT id, config_id, name, rule_type, COALESCE(rule_data,'{}'::jsonb), is_active, created_at FROM storage_image_rules WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []storagedomain.ImageRule
	for rows.Next() {
		var rule storagedomain.ImageRule
		var ruleDataRaw []byte
		if err := rows.Scan(&rule.ID, &rule.ConfigID, &rule.Name, &rule.RuleType, &ruleDataRaw, &rule.IsActive, &rule.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(ruleDataRaw, &rule.RuleData)
		if rule.RuleData == nil {
			rule.RuleData = map[string]any{}
		}
		items = append(items, rule)
	}
	return items, rows.Err()
}

// DeleteImageRule 删除图片处理规则
func (r *Repository) DeleteImageRule(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM storage_image_rules WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("图片规则不存在")
	}
	return nil
}

// ════════════════════════════════════════════════════════════
//  用量统计
// ════════════════════════════════════════════════════════════

// CreateUsageSnapshot 写入一条用量快照
func (r *Repository) CreateUsageSnapshot(ctx context.Context, snapshot storagedomain.UsageSnapshot) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO storage_usage_snapshots (config_id, app_id, total_files, total_size, active_files, deleted_files, snapshot_at)
VALUES ($1,$2,$3,$4,$5,$6,NOW())`,
		snapshot.ConfigID, snapshot.AppID, snapshot.TotalFiles, snapshot.TotalSize, snapshot.ActiveFiles, snapshot.DeletedFiles)
	return err
}

// GetLatestUsageSnapshot 获取最新用量快照
func (r *Repository) GetLatestUsageSnapshot(ctx context.Context, configID int64) (*storagedomain.UsageSnapshot, error) {
	var s storagedomain.UsageSnapshot
	err := r.pool.QueryRow(ctx, `SELECT id, config_id, app_id, total_files, total_size, active_files, deleted_files, snapshot_at
FROM storage_usage_snapshots WHERE config_id = $1 ORDER BY snapshot_at DESC LIMIT 1`, configID).
		Scan(&s.ID, &s.ConfigID, &s.AppID, &s.TotalFiles, &s.TotalSize, &s.ActiveFiles, &s.DeletedFiles, &s.SnapshotAt)
	if err != nil {
		return nil, normalizeNotFound(err)
	}
	return &s, nil
}

// GetUsageHistory 获取用量历史（最近 N 天）
func (r *Repository) GetUsageHistory(ctx context.Context, configID int64, days int) ([]storagedomain.UsageSnapshot, error) {
	cutoff := time.Now().AddDate(0, 0, -days)
	rows, err := r.pool.Query(ctx, `SELECT id, config_id, app_id, total_files, total_size, active_files, deleted_files, snapshot_at
FROM storage_usage_snapshots WHERE config_id = $1 AND snapshot_at > $2 ORDER BY snapshot_at`, configID, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []storagedomain.UsageSnapshot
	for rows.Next() {
		var s storagedomain.UsageSnapshot
		if err := rows.Scan(&s.ID, &s.ConfigID, &s.AppID, &s.TotalFiles, &s.TotalSize, &s.ActiveFiles, &s.DeletedFiles, &s.SnapshotAt); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// usageFilterWhere 用量统计的筛选条件。列名带 o. 前缀，查询里 storage_objects 的别名须是 o。
func usageFilterWhere(filter storagedomain.UsageFilter, args *[]any) string {
	where := "TRUE"
	if filter.ConfigID != nil {
		*args = append(*args, *filter.ConfigID)
		where += fmt.Sprintf(" AND o.config_id = $%d", len(*args))
	}
	if filter.AppID != nil {
		*args = append(*args, *filter.AppID)
		where += fmt.Sprintf(" AND o.app_id = $%d", len(*args))
	}
	return where
}

// GetRealtimeUsageStats 从 storage_objects 实时聚合用量
func (r *Repository) GetRealtimeUsageStats(ctx context.Context, filter storagedomain.UsageFilter) (*storagedomain.UsageStats, error) {
	args := make([]any, 0, 2)
	var stats storagedomain.UsageStats
	if filter.ConfigID != nil {
		stats.ConfigID = *filter.ConfigID
	}
	if err := r.pool.QueryRow(ctx, `SELECT
		COUNT(*), COALESCE(SUM(o.size), 0),
		COUNT(*) FILTER (WHERE o.status = 'active'),
		COUNT(*) FILTER (WHERE o.status = 'deleted')
	FROM storage_objects o WHERE `+usageFilterWhere(filter, &args), args...).
		Scan(&stats.TotalFiles, &stats.TotalSize, &stats.ActiveFiles, &stats.DeletedFiles); err != nil {
		return nil, err
	}
	return &stats, nil
}

// GetObjectTypeStats 按文件类型统计对象数量和大小
func (r *Repository) GetObjectTypeStats(ctx context.Context, filter storagedomain.UsageFilter) ([]storagedomain.TypeStat, error) {
	args := make([]any, 0, 2)
	rows, err := r.pool.Query(ctx, `SELECT o.content_type, COUNT(*), COALESCE(SUM(o.size),0) FROM storage_objects o
WHERE o.status = 'active' AND `+usageFilterWhere(filter, &args)+` GROUP BY o.content_type ORDER BY COUNT(*) DESC LIMIT 50`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []storagedomain.TypeStat{}
	for rows.Next() {
		var t storagedomain.TypeStat
		if err := rows.Scan(&t.ContentType, &t.Count, &t.Size); err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

// GetDailyUploadStats 最近 days 天每天新增的文件，没有上传的日子补 0。
func (r *Repository) GetDailyUploadStats(ctx context.Context, filter storagedomain.UsageFilter, days int) ([]storagedomain.DailyUploadStat, error) {
	args := []any{days}
	rows, err := r.pool.Query(ctx, `SELECT to_char(d.day, 'YYYY-MM-DD'), COALESCE(u.files, 0), COALESCE(u.bytes, 0)
FROM generate_series(CURRENT_DATE - ($1::int - 1), CURRENT_DATE, INTERVAL '1 day') AS d(day)
LEFT JOIN (
	SELECT o.created_at::date AS day, COUNT(*) AS files, SUM(o.size) AS bytes FROM storage_objects o
	WHERE o.created_at >= CURRENT_DATE - ($1::int - 1) AND `+usageFilterWhere(filter, &args)+`
	GROUP BY 1
) u ON u.day = d.day::date
ORDER BY d.day`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]storagedomain.DailyUploadStat, 0, days)
	for rows.Next() {
		var item storagedomain.DailyUploadStat
		if err := rows.Scan(&item.Date, &item.Count, &item.Size); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetUsageByConfig 按存储源的占用分布。
func (r *Repository) GetUsageByConfig(ctx context.Context, filter storagedomain.UsageFilter) ([]storagedomain.UsageShare, error) {
	args := make([]any, 0, 2)
	return r.usageShares(ctx, `SELECT o.config_id, COALESCE(MAX(c.config_name), ''), COUNT(*), COALESCE(SUM(o.size), 0)::bigint
FROM storage_objects o LEFT JOIN storage_configs c ON c.id = o.config_id
WHERE `+usageFilterWhere(filter, &args)+` GROUP BY o.config_id ORDER BY 4 DESC LIMIT 50`, args)
}

// GetUsageByApp 按应用的占用分布。
func (r *Repository) GetUsageByApp(ctx context.Context, filter storagedomain.UsageFilter) ([]storagedomain.UsageShare, error) {
	args := make([]any, 0, 2)
	return r.usageShares(ctx, `SELECT COALESCE(o.app_id, 0), COALESCE(MAX(a.name), ''), COUNT(*), COALESCE(SUM(o.size), 0)::bigint
FROM storage_objects o LEFT JOIN apps a ON a.id = o.app_id
WHERE `+usageFilterWhere(filter, &args)+` GROUP BY COALESCE(o.app_id, 0) ORDER BY 4 DESC LIMIT 50`, args)
}

func (r *Repository) usageShares(ctx context.Context, sql string, args []any) ([]storagedomain.UsageShare, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []storagedomain.UsageShare{}
	for rows.Next() {
		var item storagedomain.UsageShare
		if err := rows.Scan(&item.ID, &item.Name, &item.Count, &item.Size); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// StorageKeySharedWithOtherApp 同一个存储源的同一个键是否还被别的应用（或平台）引用。
// 应用级彻底删除前核对：引用仍在时只移除本应用的索引，不删实际文件。
func (r *Repository) StorageKeySharedWithOtherApp(ctx context.Context, configID, appID int64, objectKey string) (bool, error) {
	var shared bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM storage_objects
WHERE config_id = $1 AND object_key = $2 AND app_id IS DISTINCT FROM $3)`, configID, objectKey, appID).Scan(&shared)
	return shared, err
}

// ════════════════════════════════════════════════════════════
//  内部辅助
// ════════════════════════════════════════════════════════════

type objectWhereOptions struct {
	// IncludeStatus 为 false 时忽略状态条件（汇总用，见 SummarizeStorageObjects）
	IncludeStatus bool
	// DirectChildrenOnly 只保留当前目录下的直接子文件（目录浏览模式）
	DirectChildrenOnly bool
}

func buildObjectWhere(query storagedomain.ObjectListQuery, args *[]any, opts objectWhereOptions) string {
	parts := []string{"1=1"}
	add := func(format string, value any) {
		*args = append(*args, value)
		parts = append(parts, fmt.Sprintf(format, len(*args)))
	}

	if query.ConfigID != nil {
		add("config_id = $%d", *query.ConfigID)
	}
	if query.AppID != nil {
		add("app_id = $%d", *query.AppID)
	}
	if p := strings.TrimSpace(query.Prefix); p != "" {
		add(`object_key LIKE $%d`, escapeLikePattern(p)+"%")
	}

	// 目录定位：先把范围收敛到该目录之下，再按是否递归决定要不要排除子目录里的文件。
	if folder := normalizeFolderPath(query.Folder); folder != "" {
		add(`object_key LIKE $%d`, escapeLikePattern(folder)+"/%")
		if opts.DirectChildrenOnly {
			add(`strpos(substr(object_key, length($%d) + 2), '/') = 0`, folder)
		}
	} else if opts.DirectChildrenOnly {
		parts = append(parts, `strpos(object_key, '/') = 0`)
	}

	if kw := strings.TrimSpace(query.Keyword); kw != "" {
		*args = append(*args, "%"+escapeLikePattern(kw)+"%")
		parts = append(parts, fmt.Sprintf("(file_name ILIKE $%d OR object_key ILIKE $%d)", len(*args), len(*args)))
	}

	// contentType 支持两种写法：`image/` 这样以斜杠结尾的是大类，按前缀匹配；
	// 其余按完整类型精确匹配。控制台的类型下拉发的正是前者 ——
	// 重构前这里只有精确匹配，于是「筛选图片」永远是空列表。
	if ct := strings.TrimSpace(query.ContentType); ct != "" {
		if strings.HasSuffix(ct, "/") {
			add("content_type LIKE $%d", escapeLikePattern(ct)+"%")
		} else {
			// 实际存储的类型可能带参数（text/plain; charset=utf-8），
			// 因此精确匹配也要放过参数部分
			add("split_part(content_type, ';', 1) = $%d", ct)
		}
	}

	if opts.IncludeStatus {
		statuses := make([]string, 0, len(query.Statuses)+1)
		for _, s := range query.Statuses {
			if s = strings.TrimSpace(s); s != "" {
				statuses = append(statuses, s)
			}
		}
		if s := strings.TrimSpace(query.Status); s != "" {
			statuses = append(statuses, s)
		}
		if len(statuses) == 1 {
			add("status = $%d", statuses[0])
		} else if len(statuses) > 1 {
			add("status = ANY($%d)", statuses)
		}
	}

	if ut := strings.TrimSpace(query.UploaderType); ut != "" {
		add("uploader_type = $%d", ut)
	}
	if query.UploadedBy != nil {
		add("uploaded_by = $%d", *query.UploadedBy)
	}
	if query.MinSize != nil {
		add("size >= $%d", *query.MinSize)
	}
	if query.MaxSize != nil {
		add("size <= $%d", *query.MaxSize)
	}
	if query.CreatedFrom != nil {
		add("created_at >= $%d", *query.CreatedFrom)
	}
	if query.CreatedTo != nil {
		add("created_at <= $%d", *query.CreatedTo)
	}
	return strings.Join(parts, " AND ")
}

// objectOrderBy 把前端的排序键映射成列名。
// 白名单式映射而不是拼接调用方给的字符串 —— 后者等于把 ORDER BY 开放给外部。
// 末尾恒补 id：排序列有重复值时（size、created_at 都会），没有 tie-breaker
// 的分页会在翻页时重复或漏掉记录。
func objectOrderBy(sort string, order string) string {
	column := "created_at"
	switch strings.TrimSpace(sort) {
	case storagedomain.ObjectSortSize:
		column = "size"
	case storagedomain.ObjectSortFileName:
		column = "file_name"
	case storagedomain.ObjectSortObjectKey:
		column = "object_key"
	case storagedomain.ObjectSortDeletedAt:
		column = "deleted_at"
	}
	direction := "DESC"
	if strings.EqualFold(strings.TrimSpace(order), "asc") {
		direction = "ASC"
	}
	return fmt.Sprintf("%s %s NULLS LAST, id %s", column, direction, direction)
}

func normalizeObjectPaging(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 20
	}
	return page, limit
}

// normalizeFolderPath 归一化目录路径：去掉首尾斜杠与多余空白，根目录为空串
func normalizeFolderPath(folder string) string {
	folder = strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
	return strings.Trim(folder, "/")
}

// escapeLikePattern 转义 LIKE 通配符。
// 不转义的话，对象键里一个 `%` 就会让前缀匹配变成全表匹配 ——
// 目录浏览时点进 `2026%` 会列出所有文件。Postgres 的 LIKE 默认转义符即反斜杠。
func escapeLikePattern(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func scanStorageObject(row interface{ Scan(dest ...any) error }) (*storagedomain.StorageObject, error) {
	var obj storagedomain.StorageObject
	var metaRaw []byte
	if err := row.Scan(&obj.ID, &obj.ConfigID, &obj.AppID, &obj.ObjectKey, &obj.FileName, &obj.ContentType,
		&obj.Size, &obj.ETag, &obj.UploadedBy, &obj.UploaderType, &obj.Status, &metaRaw, &obj.CreatedAt, &obj.DeletedAt); err != nil {
		return nil, normalizeNotFound(err)
	}
	_ = json.Unmarshal(metaRaw, &obj.Metadata)
	if obj.Metadata == nil {
		obj.Metadata = map[string]any{}
	}
	return &obj, nil
}

func scanStorageRules(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]storagedomain.StorageRule, error) {
	items := []storagedomain.StorageRule{}
	for rows.Next() {
		var rule storagedomain.StorageRule
		var ruleDataRaw []byte
		if err := rows.Scan(&rule.ID, &rule.Scope, &rule.ConfigID, &rule.AppID, &rule.Name, &rule.RuleType, &ruleDataRaw, &rule.IsActive, &rule.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(ruleDataRaw, &rule.RuleData)
		if rule.RuleData == nil {
			rule.RuleData = map[string]any{}
		}
		items = append(items, rule)
	}
	return items, rows.Err()
}

// ensureStringSlice 确保 []string 不为 nil（pgx 写入 TEXT[] 时需要非 nil 切片）
func ensureStringSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
