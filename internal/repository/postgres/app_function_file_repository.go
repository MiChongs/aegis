package postgres

import (
	"context"
	"errors"

	functiondomain "aegis/internal/domain/appfunction"

	"github.com/jackc/pgx/v5"
)

const appFunctionFileColumns = `name, url, sha256, size, content_type, storage_ref, created_at, updated_at`

func scanAppFunctionFile(row pgx.Row) (*functiondomain.File, error) {
	var file functiondomain.File
	if err := row.Scan(&file.Name, &file.URL, &file.SHA256, &file.Size, &file.ContentType, &file.StorageRef, &file.CreatedAt, &file.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &file, nil
}

// ListAppFunctionFiles 一个函数下的全部文件，按名称排序。
func (r *Repository) ListAppFunctionFiles(ctx context.Context, appID, functionID int64) ([]functiondomain.File, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+appFunctionFileColumns+` FROM app_function_files
		WHERE appid = $1 AND function_id = $2 ORDER BY name`, appID, functionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := make([]functiondomain.File, 0)
	for rows.Next() {
		file, err := scanAppFunctionFile(rows)
		if err != nil {
			return nil, err
		}
		files = append(files, *file)
	}
	return files, rows.Err()
}

// GetAppFunctionFile 按名称取一个文件；没有时返回 nil。
func (r *Repository) GetAppFunctionFile(ctx context.Context, appID, functionID int64, name string) (*functiondomain.File, error) {
	return scanAppFunctionFile(r.pool.QueryRow(ctx, `SELECT `+appFunctionFileColumns+` FROM app_function_files
		WHERE appid = $1 AND function_id = $2 AND name = $3`, appID, functionID, name))
}

// CountAppFunctionFiles 一个函数下的文件数。
func (r *Repository) CountAppFunctionFiles(ctx context.Context, appID, functionID int64) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_function_files WHERE appid = $1 AND function_id = $2`, appID, functionID).Scan(&count)
	return count, err
}

// UpsertAppFunctionFile 写入或替换同名文件，返回被替换掉的旧对象引用（没有旧文件时为空）。
func (r *Repository) UpsertAppFunctionFile(ctx context.Context, appID, functionID int64, file functiondomain.File, uploadedBy *int64) (*functiondomain.File, string, error) {
	var previous string
	err := r.pool.QueryRow(ctx, `SELECT storage_ref FROM app_function_files WHERE appid = $1 AND function_id = $2 AND name = $3`,
		appID, functionID, file.Name).Scan(&previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	saved, err := scanAppFunctionFile(r.pool.QueryRow(ctx, `INSERT INTO app_function_files
		(appid, function_id, name, storage_ref, url, sha256, size, content_type, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (function_id, name) DO UPDATE SET
			storage_ref = EXCLUDED.storage_ref, url = EXCLUDED.url, sha256 = EXCLUDED.sha256, size = EXCLUDED.size,
			content_type = EXCLUDED.content_type, uploaded_by = EXCLUDED.uploaded_by, updated_at = NOW()
		RETURNING `+appFunctionFileColumns,
		appID, functionID, file.Name, file.StorageRef, file.URL, file.SHA256, file.Size, file.ContentType, uploadedBy))
	if err != nil {
		return nil, "", err
	}
	if previous == file.StorageRef {
		previous = ""
	}
	return saved, previous, nil
}

// DeleteAppFunctionFile 删除一个文件，返回它的对象引用；没有这个文件时返回空串。
func (r *Repository) DeleteAppFunctionFile(ctx context.Context, appID, functionID int64, name string) (string, error) {
	var ref string
	err := r.pool.QueryRow(ctx, `DELETE FROM app_function_files WHERE appid = $1 AND function_id = $2 AND name = $3 RETURNING storage_ref`,
		appID, functionID, name).Scan(&ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return ref, err
}
