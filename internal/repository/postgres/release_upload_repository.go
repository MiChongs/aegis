package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	appdomain "aegis/internal/domain/app"

	"github.com/jackc/pgx/v5"
)

// 安装包分片上传：会话与分片。分片放数据库而不是本机磁盘，因为 API 有多个副本，
// 同一个文件的分片会落到不同的实例上。

// releaseUploadLockKey 建会话时的事务级咨询锁，让暂存容量的检查与写入不会并发穿透。
const releaseUploadLockKey = 0x72656c7570 // "relup"

const releaseUploadColumns = `id, appid, admin_id, file_name, file_size, content_type, config_name, sha256, status, attempt, error_code, error, result, updated_at`

func scanReleaseUpload(row pgx.Row) (*appdomain.ReleaseUpload, error) {
	var item appdomain.ReleaseUpload
	var result []byte
	err := row.Scan(&item.ID, &item.AppID, &item.AdminID, &item.FileName, &item.FileSize, &item.ContentType, &item.ConfigName,
		&item.SHA256, &item.Status, &item.Attempt, &item.ErrorCode, &item.Error, &result, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item.Result = json.RawMessage(result)
	return &item, nil
}

// OpenReleaseUpload 续上同一个人对同一个文件未完成的上传，没有就新建。
// 未完成会话声明的总大小超过 capacity 时返回 nil。
func (r *Repository) OpenReleaseUpload(ctx context.Context, input appdomain.ReleaseUpload, capacity int64) (*appdomain.ReleaseUpload, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(releaseUploadLockKey)); err != nil {
		return nil, err
	}
	item, err := scanReleaseUpload(tx.QueryRow(ctx, `UPDATE app_release_uploads SET updated_at = NOW() WHERE id = (
SELECT id FROM app_release_uploads WHERE appid = $1 AND sha256 = $2 AND file_size = $3 AND file_name = $4 AND config_name = $5
AND admin_id IS NOT DISTINCT FROM $6 AND status <> 'done' ORDER BY updated_at DESC LIMIT 1) RETURNING `+releaseUploadColumns,
		input.AppID, input.SHA256, input.FileSize, input.FileName, input.ConfigName, input.AdminID))
	if err != nil {
		return nil, err
	}
	if item == nil {
		var reserved int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(file_size), 0)::bigint FROM app_release_uploads WHERE status <> 'done'`).Scan(&reserved); err != nil {
			return nil, err
		}
		if reserved+input.FileSize > capacity {
			return nil, nil
		}
		item, err = scanReleaseUpload(tx.QueryRow(ctx, `INSERT INTO app_release_uploads
(id, appid, admin_id, file_name, file_size, content_type, config_name, sha256) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+releaseUploadColumns,
			input.ID, input.AppID, input.AdminID, input.FileName, input.FileSize, input.ContentType, input.ConfigName, input.SHA256))
		if err != nil {
			return nil, err
		}
	}
	return item, tx.Commit(ctx)
}

func (r *Repository) GetReleaseUpload(ctx context.Context, appID int64, id string) (*appdomain.ReleaseUpload, error) {
	return scanReleaseUpload(r.pool.QueryRow(ctx, `SELECT `+releaseUploadColumns+` FROM app_release_uploads WHERE appid = $1 AND id = $2`, appID, id))
}

// SaveReleaseUploadPart 写入一片；同一位置重传以新内容为准。返回 false 表示会话已不在收分片。
func (r *Repository) SaveReleaseUploadPart(ctx context.Context, id string, offset int64, data []byte) (bool, error) {
	tag, err := r.pool.Exec(ctx, `WITH session AS (
UPDATE app_release_uploads SET updated_at = NOW(), status = 'uploading' WHERE id = $1 AND status IN ('uploading', 'failed') RETURNING id)
INSERT INTO app_release_upload_parts (upload_id, part_offset, size, data) SELECT id, $2, $3, $4 FROM session
ON CONFLICT (upload_id, part_offset) DO UPDATE SET size = EXCLUDED.size, data = EXCLUDED.data`, id, offset, len(data), data)
	return err == nil && tag.RowsAffected() > 0, err
}

// ListReleaseUploadParts 已收到的分片，按位置升序。
func (r *Repository) ListReleaseUploadParts(ctx context.Context, id string) ([]appdomain.ReleaseUploadRange, error) {
	rows, err := r.pool.Query(ctx, `SELECT part_offset, size::bigint FROM app_release_upload_parts WHERE upload_id = $1 ORDER BY part_offset`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[appdomain.ReleaseUploadRange])
}

func (r *Repository) ReadReleaseUploadPart(ctx context.Context, id string, offset int64) ([]byte, error) {
	var data []byte
	err := r.pool.QueryRow(ctx, `SELECT data FROM app_release_upload_parts WHERE upload_id = $1 AND part_offset = $2`, id, offset).Scan(&data)
	return data, err
}

// ClaimReleaseUpload 开始写入存储。心跳停了超过 stale 的视为执行它的实例已退出，可以接管。
// 返回 nil 表示别的请求正在处理或已经完成。
func (r *Repository) ClaimReleaseUpload(ctx context.Context, id string, stale time.Duration) (*appdomain.ReleaseUpload, error) {
	return scanReleaseUpload(r.pool.QueryRow(ctx, `UPDATE app_release_uploads
SET status = 'storing', attempt = attempt + 1, heartbeat_at = NOW(), error = '', error_code = 0, updated_at = NOW()
WHERE id = $1 AND (status IN ('uploading', 'failed') OR (status = 'storing' AND heartbeat_at < NOW() - $2::bigint * INTERVAL '1 millisecond'))
RETURNING `+releaseUploadColumns, id, stale.Milliseconds()))
}

// TouchReleaseUpload 续心跳。返回 false 表示已被接管或取消。
func (r *Repository) TouchReleaseUpload(ctx context.Context, id string, attempt int) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE app_release_uploads SET heartbeat_at = NOW(), updated_at = NOW()
WHERE id = $1 AND attempt = $2 AND status = 'storing'`, id, attempt)
	return err == nil && tag.RowsAffected() > 0, err
}

// ReleaseUploadStalled 入库任务的心跳是否已停。
func (r *Repository) ReleaseUploadStalled(ctx context.Context, id string, stale time.Duration) (bool, error) {
	var stalled bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_release_uploads WHERE id = $1 AND status = 'storing'
AND heartbeat_at < NOW() - $2::bigint * INTERVAL '1 millisecond')`, id, stale.Milliseconds()).Scan(&stalled)
	return stalled, err
}

// FinishReleaseUpload 写入结果。成功即删分片；失败默认保留分片供重试，dropParts 用于内容本身有问题的情形。
func (r *Repository) FinishReleaseUpload(ctx context.Context, item *appdomain.ReleaseUpload, dropParts bool) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var result any
		if len(item.Result) > 0 {
			result = []byte(item.Result)
		}
		tag, err := tx.Exec(ctx, `UPDATE app_release_uploads SET status = $3, result = $4, error_code = $5, error = LEFT($6, 500), updated_at = NOW()
WHERE id = $1 AND attempt = $2 AND status = 'storing'`, item.ID, item.Attempt, item.Status, result, item.ErrorCode, item.Error)
		if err != nil || tag.RowsAffected() == 0 || !dropParts {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM app_release_upload_parts WHERE upload_id = $1`, item.ID)
		return err
	})
}

// DeleteReleaseUpload 取消上传，分片随之删除。正在入库的不能删。
func (r *Repository) DeleteReleaseUpload(ctx context.Context, appID int64, id string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM app_release_uploads WHERE appid = $1 AND id = $2 AND status <> 'storing'`, appID, id)
	return err == nil && tag.RowsAffected() > 0, err
}

// PurgeReleaseUploads 清理很久没有动静的会话。
func (r *Repository) PurgeReleaseUploads(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM app_release_uploads WHERE updated_at < $1`, before)
	return tag.RowsAffected(), err
}
