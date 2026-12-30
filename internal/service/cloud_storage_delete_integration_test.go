package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"aegis/internal/domain/cloudstorage"
	"aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 让新修订持有用户行锁，旧版客户端在等锁前读到旧修订。通过数据库锁关系确认交错顺序。
func TestCloudDeleteDuringWriteIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID = int64(31300)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'cloud-race')`, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.UpsertStorageConfig(ctx, storage.Config{
		Scope: storage.ScopeGlobal, Provider: storage.ProviderLocal, ConfigName: "cloud-race",
		AccessMode: storage.AccessPrivate, Enabled: true, IsDefault: true,
		ConfigData: map[string]any{"root_dir": t.TempDir()},
	}); err != nil {
		t.Fatal(err)
	}
	userID := insertTestUser(t, ctx, pool, appID, "cloud-race", "0")
	svc := NewCloudStorageService(zap.NewNop(), pg, NewStorageService(zap.NewNop(), pg, nil, "test"))
	if _, err := pool.Exec(ctx, `
CREATE FUNCTION hold_cloud_write() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(31300);
    RETURN NEW;
END $$;
CREATE TRIGGER hold_write BEFORE UPDATE OF revision ON app_cloud_items
FOR EACH ROW EXECUTE FUNCTION hold_cloud_write()`); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		key       string
		permanent bool
		days      int
	}{
		{"purge", true, 7},
		{"zero-days", false, 0},
		{"trash", false, 7},
	} {
		t.Run(tc.key, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			cfg := cloudstorage.DefaultConfig(appID)
			cfg.Enabled = true
			cfg.StorageConfigName = "cloud-race"
			cfg.TrashRetentionDays = tc.days
			if _, err := pg.SaveCloudStorageConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			put := func(content string) (*cloudstorage.Item, error) {
				return svc.PutItem(ctx, CloudWriteInput{
					AppID: appID, UserID: userID, Namespace: "notes", Key: tc.key,
					Data: []byte(content), Encoding: cloudstorage.EncodingText,
				})
			}
			first, err := put("旧图")
			if err != nil {
				t.Fatal(err)
			}
			gate, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, "SELECT pg_advisory_xact_lock(31300)"); err != nil {
				t.Fatal(err)
			}
			written := make(chan error, 1)
			go func() {
				_, err := put("新图")
				written <- err
			}()
			writer := waitForCloudLock(t, ctx, pool, int32(gate.Conn().PgConn().PID()))
			deleted := make(chan error, 1)
			go func() {
				_, err := svc.DeleteItem(ctx, appID, userID, first.Namespace, tc.key, &first.Revision, tc.permanent)
				deleted <- err
			}()
			waitForCloudLock(t, ctx, pool, writer)
			if err := gate.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-written; err != nil {
				t.Fatal(err)
			}
			err = <-deleted
			if conflict, ok := errors.AsType[*apperrors.AppError](err); !ok || conflict.Code != errCodeCloudRevisionConflict {
				t.Errorf("旧修订删除应返回 40965，得到 %v", err)
			}
			current, err := svc.GetItem(ctx, appID, userID, first.Namespace, tc.key, 0)
			if err != nil || current.ID != first.ID || current.Revision != first.Revision+1 || string(current.Content) != `"新图"` {
				t.Fatalf("删除请求影响了新图，得到 %+v，错误 %v", current, err)
			}
		})
	}
}

func waitForCloudLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool, holder int32) int32 {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pid int32
		err := pool.QueryRow(ctx, `SELECT pid FROM pg_stat_activity
WHERE datname = current_database() AND $1::integer = ANY(pg_blocking_pids(pid)) LIMIT 1`, holder).Scan(&pid)
		if err == nil {
			return pid
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("等待数据库锁超时，持有者 %d", holder)
		case <-ticker.C:
		}
	}
}
