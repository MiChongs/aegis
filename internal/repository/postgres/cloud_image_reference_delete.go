package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"aegis/internal/domain/cloudstorage"
)

// 调用时已持有 PushCloudSync 共用的用户行锁。归档、便签回收站以及当前档位外的正文仍能恢复，
// 只有同步墓碑或移除图片字段才解除引用。JSONB 按字段和完整字符串匹配图片键。
func checkCloudImageReferences(ctx context.Context, tx pgx.Tx, item *cloudstorage.Item) error {
	var collection string
	switch item.Namespace {
	case "ledger":
		collection = "ledger.entries"
	case "notes":
		collection = "notes.items"
	default:
		return nil
	}
	var referenced bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM app_cloud_sync_records
  WHERE user_id = $1 AND appid = $2 AND NOT deleted
    AND ((collection = $3 AND (payload->'images') @> jsonb_build_array(jsonb_build_object('fileId', $4::text)))
      OR ($5::boolean AND collection = 'ledger.items' AND (payload->'image') = to_jsonb($4::text)))
)`, item.UserID, item.AppID, collection, item.Key, item.Namespace == "ledger").Scan(&referenced)
	if err != nil {
		return err
	}
	if referenced {
		return ErrCloudImageReferenced
	}
	return nil
}
