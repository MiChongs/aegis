package httptransport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	authdomain "aegis/internal/domain/auth"
	"aegis/internal/domain/cloudstorage"
	"aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	"aegis/internal/service"
)

// 使用专用空库和本地存储，从登录会话、JSON 请求一直核对到原件和用量账目。
func TestCloudDeleteIfCurrentIntegration(t *testing.T) {
	dsn := os.Getenv("AEGIS_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("未设置 AEGIS_TEST_PG_DSN")
	}
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	resetRelayTestDatabase(t, ctx, pool)
	pg := pgrepo.New(pool)
	root := t.TempDir()
	if _, err := pg.UpsertStorageConfig(ctx, storage.Config{
		Scope: storage.ScopeGlobal, Provider: storage.ProviderLocal, ConfigName: "cloud-delete",
		AccessMode: storage.AccessPrivate, Enabled: true, IsDefault: true,
		ConfigData: map[string]any{"root_dir": root},
	}); err != nil {
		t.Fatal(err)
	}
	for _, app := range []int64{31400, 31401} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, $2)`, app, fmt.Sprintf("delete-%d", app)); err != nil {
			t.Fatal(err)
		}
		cfg := cloudstorage.DefaultConfig(app)
		cfg.Enabled = true
		cfg.StorageConfigName = "cloud-delete"
		if app == 31401 {
			cfg.TrashRetentionDays = 0
		}
		if _, err := pg.SaveCloudStorageConfig(ctx, cfg); err != nil {
			t.Fatal(err)
		}
	}
	user := func(app int64, name string) *authdomain.Session {
		t.Helper()
		s := &authdomain.Session{AppID: app}
		if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account, enabled) VALUES ($1, $2, TRUE) RETURNING id`, app, name).Scan(&s.UserID); err != nil {
			t.Fatal(err)
		}
		return s
	}
	first, other, zeroDays := user(31400, "first"), user(31400, "other"), user(31401, "empty-trash")
	svc := service.NewCloudStorageService(zap.NewNop(), pg, service.NewStorageService(zap.NewNop(), pg, nil, "test"))
	h := &Handler{cloudStorage: svc}
	put := func(t *testing.T, s *authdomain.Session, namespace, key, data string, revision int64) *cloudstorage.Item {
		t.Helper()
		row, err := svc.PutItem(ctx, service.CloudWriteInput{
			AppID: s.AppID, UserID: s.UserID, Namespace: namespace, Key: key,
			Data: []byte(data), Encoding: cloudstorage.EncodingText, IfRevision: &revision,
		})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	check := func(t *testing.T, s *authdomain.Session, row *cloudstorage.Item, data string) {
		t.Helper()
		got, err := svc.GetItem(ctx, s.AppID, s.UserID, row.Namespace, row.Key, 0)
		var actual string
		if err != nil || got == nil || got.ID != row.ID || got.Revision != row.Revision || got.SHA256 != row.SHA256 || json.Unmarshal(got.Content, &actual) != nil || actual != data {
			t.Fatalf("原件已变化，得到 %+v，错误 %v", got, err)
		}
	}
	remove := func(t *testing.T, s *authdomain.Session, target *cloudstorage.Item, permanent bool, status, code int) cloudstorage.Item {
		t.Helper()
		body, err := json.Marshal(CloudItemDeleteIfCurrentRequest{ItemID: target.ID, IfRevision: target.Revision, Permanent: &permanent})
		if err != nil {
			t.Fatal(err)
		}
		return deleteCloudRequest(t, h, s, target.Namespace, target.Key, string(body), status, code)
	}

	t.Run("recreated", func(t *testing.T) {
		old := put(t, first, "notes", "photo", "原始图片", 0)
		deleted := remove(t, first, old, true, http.StatusOK, 200)
		if deleted.ID != old.ID || deleted.Revision != old.Revision || !deleted.Deleted || deleted.PurgeAt == nil || deleted.RevisionCount != 0 {
			t.Fatalf("永久删除结果不符 %+v", deleted)
		}
		remove(t, first, old, true, http.StatusNotFound, 40465)
		fresh := put(t, first, "notes", "photo", "重建图片", 0)
		if fresh.ID == old.ID || fresh.Revision != old.Revision {
			t.Fatalf("重建应分配新编号并从同一修订开始 %+v", fresh)
		}
		remove(t, first, old, true, http.StatusConflict, 40965)
		remove(t, first, old, false, http.StatusConflict, 40965)
		check(t, first, fresh, "重建图片")
		current := put(t, first, "notes", "photo", "修订图片", fresh.Revision)
		remove(t, first, fresh, true, http.StatusConflict, 40965)
		remove(t, first, fresh, false, http.StatusConflict, 40965)
		check(t, first, current, "修订图片")
		state, err := pg.GetCloudUserState(ctx, first.AppID, first.UserID)
		if err != nil || state == nil || state.ItemCount != 1 || state.TrashCount != 0 || state.RevisionCount != 2 || state.UsedBytes != current.Size+fresh.Size {
			t.Fatalf("冲突导致账目变化 %+v，错误 %v", state, err)
		}
	})

	t.Run("scoped", func(t *testing.T) {
		mine := put(t, first, "ledger", "same", "本机图片", 0)
		peer := put(t, other, "ledger", "same", "其他账号图片", 0)
		alt := put(t, zeroDays, "ledger", "same", "其他应用图片", 0)
		notes := put(t, first, "notes", "same", "同名便签图片", 0)
		remove(t, other, mine, true, http.StatusConflict, 40965)
		remove(t, zeroDays, mine, false, http.StatusConflict, 40965)
		changed := *mine
		changed.Namespace = "notes"
		remove(t, first, &changed, true, http.StatusConflict, 40965)
		changed.Key = "missing"
		remove(t, first, &changed, true, http.StatusNotFound, 40465)
		changed.Key = "!invalid"
		remove(t, first, &changed, true, http.StatusUnprocessableEntity, 42261)
		changed.Namespace, changed.Key = "!invalid", mine.Key
		remove(t, first, &changed, true, http.StatusUnprocessableEntity, 42260)
		check(t, first, mine, "本机图片")
		check(t, other, peer, "其他账号图片")
		check(t, zeroDays, alt, "其他应用图片")
		check(t, first, notes, "同名便签图片")
		deleted := remove(t, zeroDays, alt, false, http.StatusOK, 200)
		if !deleted.Deleted || deleted.RevisionCount != 0 {
			t.Fatalf("零保留期应立即清理 %+v", deleted)
		}
		remove(t, zeroDays, alt, true, http.StatusNotFound, 40465)
	})

	t.Run("trash", func(t *testing.T) {
		row := put(t, first, "ledger", "item", "物品图片", 0)
		trashed := remove(t, first, row, false, http.StatusOK, 200)
		if !trashed.Deleted || trashed.DeletedAt == nil || trashed.PurgeAt == nil || trashed.RevisionCount != 1 {
			t.Fatalf("移入回收站结果不符 %+v", trashed)
		}
		remove(t, first, row, true, http.StatusConflict, 40965)
		remove(t, first, row, false, http.StatusConflict, 40965)
		if _, err := svc.DeleteItem(ctx, first.AppID, first.UserID, row.Namespace, row.Key, nil, false); err != nil {
			t.Fatal(err)
		}
		restored, err := svc.RestoreItem(ctx, first.AppID, first.UserID, row.Namespace, row.Key)
		if err != nil {
			t.Fatal(err)
		}
		if restored.ID != row.ID || restored.Revision != row.Revision+1 {
			t.Fatalf("恢复后修订不符 %+v", restored)
		}
		if blobs, err := pg.PurgeExpiredCloudItem(ctx, first.AppID, first.UserID, row.ID, time.Now()); err != nil || blobs != nil {
			t.Fatalf("过期清理应保留已恢复的记录 %+v，错误 %v", blobs, err)
		}
		remove(t, first, row, false, http.StatusConflict, 40965)
		remove(t, first, row, true, http.StatusConflict, 40965)
		check(t, first, restored, "物品图片")
		remove(t, first, restored, false, http.StatusOK, 200)
		current := put(t, first, "ledger", "item", "重新上传", 0)
		remove(t, first, row, true, http.StatusConflict, 40965)
		check(t, first, current, "重新上传")
	})

	t.Run("commit-failure", func(t *testing.T) {
		row := put(t, first, "ledger", "commit", "原件", 0)
		rev, err := pg.GetCloudRevision(ctx, row.ID, row.Revision)
		if err != nil {
			t.Fatal(err)
		}
		// 让事务直到提交时才失败，确认数据库副本与本地存储中的原件都得以保留。
		if _, err := pool.Exec(ctx, `
CREATE FUNCTION fail_cloud_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'cloud_delete_commit_failed';
END $$;
CREATE CONSTRAINT TRIGGER fail_cloud_delete AFTER DELETE ON app_cloud_items
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_cloud_delete()`); err != nil {
			t.Fatal(err)
		}
		_, err = svc.DeleteItemIfCurrent(ctx, first.AppID, first.UserID, row.Namespace, row.Key, row.ID, row.Revision, true)
		if _, dropErr := pool.Exec(ctx, "DROP TRIGGER fail_cloud_delete ON app_cloud_items"); dropErr != nil {
			t.Fatal(dropErr)
		}
		if err == nil || !strings.Contains(err.Error(), "cloud_delete_commit_failed") {
			t.Fatalf("应在事务提交时收到指定异常，得到 %v", err)
		}
		check(t, first, row, "原件")
		path := filepath.Join(root, filepath.FromSlash(rev.ObjectKey))
		if data, err := os.ReadFile(path); err != nil || string(data) != "原件" {
			t.Fatalf("提交失败后原件应保持可读，错误 %v", err)
		}
		remove(t, first, row, true, http.StatusOK, 200)
		// 存储清理由后台执行，接口响应只表示数据库事务已提交。
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, err := os.Stat(path)
			if os.IsNotExist(err) {
				break
			}
			if err != nil || time.Now().After(deadline) {
				t.Fatalf("永久删除成功后应清理原件，错误 %v", err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	t.Run("frozen", func(t *testing.T) {
		row := put(t, other, "notes", "frozen", "冻结前图片", 0)
		if _, err := pg.SaveCloudUserOverrides(ctx, other.AppID, other.UserID, nil, true, "只读测试", "", "test"); err != nil {
			t.Fatal(err)
		}
		remove(t, other, row, true, http.StatusForbidden, 40361)
		check(t, other, row, "冻结前图片")
		if item, err := svc.AdminDelete(ctx, other.AppID, other.UserID, row.ID, false); err != nil || item == nil || !item.Deleted {
			t.Fatalf("管理员移入回收站失败 %+v，错误 %v", item, err)
		}
	})
}
