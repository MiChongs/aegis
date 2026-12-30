package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/zap"

	"aegis/internal/domain/cloudstorage"
	"aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
)

// 让真实推送在持有用户行锁时等待，确认清理也在排队后再放行推送。
// 先加入引用，再解除引用，分别核对两次提交后的清理结果。
func TestCloudImageReferenceDuringPushIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	root := t.TempDir()
	const appID int64 = 31700
	const device = "reference-writer"
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'image-push')`, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.UpsertStorageConfig(ctx, storage.Config{
		Scope: storage.ScopeGlobal, Provider: storage.ProviderLocal, ConfigName: "image-push",
		AccessMode: storage.AccessPrivate, Enabled: true, IsDefault: true,
		ConfigData: map[string]any{"root_dir": root},
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewCloudStorageService(zap.NewNop(), pg, NewStorageService(zap.NewNop(), pg, nil, "test"))
	if _, err := pool.Exec(ctx, `
CREATE FUNCTION hold_image_parent() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(31700);
    RETURN NEW;
END $$;
CREATE TRIGGER hold_image_parent BEFORE INSERT OR UPDATE ON app_cloud_sync_records
FOR EACH ROW EXECUTE FUNCTION hold_image_parent()`); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, namespace, collection, payload string
		days                                 int
		permanent                            bool
	}{
		{"purge", "ledger", "ledger.entries", `{"images":[{"name":"other"},{"fileId":"Shared.A"}]}`, 7, true},
		{"zero-days", "ledger", "ledger.items", `{"status":"SOLD","image":"Shared.A"}`, 0, false},
		{"trash", "notes", "notes.items", `{"archived":true,"trashedAt":1,"images":[{"fileId":"Shared.A"}]}`, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			cfg := cloudstorage.DefaultConfig(appID)
			cfg.Enabled, cfg.StorageConfigName, cfg.TrashRetentionDays = true, "image-push", tc.days
			if _, err := pg.SaveCloudStorageConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			user := insertTestUser(t, ctx, pool, appID, tc.name, "0")
			if _, _, err := svc.RegisterDevice(ctx, appID, user, CloudDeviceInput{DeviceInfo: cloudstorage.DeviceInfo{
				DeviceID: device, Model: "Test", Platform: "android",
			}}); err != nil {
				t.Fatal(err)
			}
			row, err := svc.PutItem(ctx, CloudWriteInput{
				AppID: appID, UserID: user, Namespace: tc.namespace, Key: "Shared.A",
				Data: []byte("原图"), Encoding: cloudstorage.EncodingText,
			})
			if err != nil {
				t.Fatal(err)
			}
			rev, err := pg.GetCloudRevision(ctx, row.ID, row.Revision)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, filepath.FromSlash(rev.ObjectKey))
			pushThenDelete := func(payload string, tick int) (*cloudstorage.Item, error) {
				t.Helper()
				gate, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer gate.Rollback(context.Background())
				if _, err := gate.Exec(ctx, "SELECT pg_advisory_xact_lock(31700)"); err != nil {
					t.Fatal(err)
				}
				change := cloudstorage.SyncChange{Collection: tc.collection, ID: "parent",
					Payload: json.RawMessage(payload), UpdatedAt: time.Date(2026, 1, 1, 0, 0, tick, 0, time.UTC)}
				pushed := make(chan error, 1)
				var ack *cloudstorage.SyncPushResult
				go func() {
					var pushErr error
					ack, pushErr = svc.Push(ctx, appID, user, device, []cloudstorage.SyncChange{change})
					pushed <- pushErr
				}()
				writer := waitForCloudLock(t, ctx, pool, int32(gate.Conn().PgConn().PID()))
				deleted := make(chan error, 1)
				var result *cloudstorage.Item
				go func() {
					var deleteErr error
					result, deleteErr = svc.DeleteItemIfCurrent(ctx, appID, user, tc.namespace, row.Key, row.ID, row.Revision, tc.permanent)
					deleted <- deleteErr
				}()
				waitForCloudLock(t, ctx, pool, writer)
				if err := gate.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
				pushErr, deleteErr := <-pushed, <-deleted
				if pushErr != nil || ack == nil || ack.Accepted != 1 || len(ack.Applied) != 1 || ack.Seq != int64(tick) {
					t.Fatalf("正文推送未按顺序确认，结果 %+v，错误 %v", ack, pushErr)
				}
				return result, deleteErr
			}

			if got, err := pushThenDelete(tc.payload, 1); got != nil || errCode(err) != 40971 {
				t.Fatalf("正文已持有引用，清理应返回 40971，得到 %+v，错误 %v", got, err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "原图" {
				t.Fatalf("存储原件变化，错误 %v", err)
			}
			current, err := svc.GetItem(ctx, appID, user, tc.namespace, row.Key, 0)
			if err != nil || current == nil || current.ID != row.ID || current.Revision != row.Revision || current.SHA256 != row.SHA256 {
				t.Fatalf("原件已变化，得到 %+v，错误 %v", current, err)
			}
			deleted, err := pushThenDelete(`{"title":"正文保留"}`, 2)
			purged := tc.permanent || tc.days == 0
			if err != nil || deleted == nil || !deleted.Deleted || (deleted.RevisionCount == 0) != purged {
				t.Fatalf("解除引用后原清理条件应生效，得到 %+v，错误 %v", deleted, err)
			}
			if purged {
				waitFor(t, func() bool { _, err := os.Stat(path); return os.IsNotExist(err) })
			} else if data, err := os.ReadFile(path); err != nil || string(data) != "原图" {
				t.Fatalf("回收站应保留原件，错误 %v", err)
			}
		})
	}
}
