package httptransport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestCloudImageReferenceDeleteHTTPIntegration(t *testing.T) {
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
	const appID int64 = 31701
	const device = "reference-http"
	if _, err := pg.UpsertStorageConfig(ctx, storage.Config{
		Scope: storage.ScopeGlobal, Provider: storage.ProviderLocal, ConfigName: "reference-http",
		AccessMode: storage.AccessPrivate, Enabled: true, IsDefault: true,
		ConfigData: map[string]any{"root_dir": t.TempDir()},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'reference-http')`, appID); err != nil {
		t.Fatal(err)
	}
	cfg := cloudstorage.DefaultConfig(appID)
	cfg.Enabled, cfg.StorageConfigName, cfg.TrashRetentionDays = true, "reference-http", 7
	if _, err := pg.SaveCloudStorageConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	session := &authdomain.Session{AppID: appID}
	if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account, enabled) VALUES ($1, 'reference-http', TRUE) RETURNING id`, appID).Scan(&session.UserID); err != nil {
		t.Fatal(err)
	}
	userID := session.UserID
	svc := service.NewCloudStorageService(zap.NewNop(), pg, service.NewStorageService(zap.NewNop(), pg, nil, "test"))
	h := &Handler{cloudStorage: svc}
	if _, _, err := svc.RegisterDevice(ctx, appID, userID, service.CloudDeviceInput{DeviceInfo: cloudstorage.DeviceInfo{
		DeviceID: device, Platform: "android", Model: "Test",
	}}); err != nil {
		t.Fatal(err)
	}
	put := func(t *testing.T, namespace, key string) *cloudstorage.Item {
		t.Helper()
		item, err := svc.PutItem(ctx, service.CloudWriteInput{
			AppID: appID, UserID: userID, Namespace: namespace, Key: key,
			Data: []byte("图片"), Encoding: cloudstorage.EncodingText,
		})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	push := func(t *testing.T, collection, id, body string, tick int) {
		t.Helper()
		change := cloudstorage.SyncChange{
			Collection: collection, ID: id, Payload: json.RawMessage(body), UpdatedAt: time.Date(2026, 1, 1, 0, 0, tick, 0, time.UTC),
		}
		ack, err := svc.Push(ctx, appID, userID, device, []cloudstorage.SyncChange{change})
		if err != nil || ack == nil || ack.Accepted != 1 || len(ack.Applied) != 1 {
			t.Fatalf("正文未获确认 %+v，错误 %v", ack, err)
		}
	}
	remove := func(t *testing.T, row *cloudstorage.Item, permanent bool, status, code int) cloudstorage.Item {
		t.Helper()
		data, err := json.Marshal(CloudItemDeleteIfCurrentRequest{ItemID: row.ID, IfRevision: row.Revision, Permanent: &permanent})
		if err != nil {
			t.Fatal(err)
		}
		return deleteCloudRequest(t, h, session, row.Namespace, row.Key, string(data), status, code)
	}

	t.Run("retry", func(t *testing.T) {
		item := put(t, "notes", "Used.A")
		push(t, "notes.items", "note", `{"archived":true,"images":[{"fileId":"Used.A"}]}`, 1)
		stale := *item
		stale.ID++
		remove(t, &stale, true, http.StatusConflict, 40965)
		stale.ID, stale.Revision = item.ID, item.Revision+1
		remove(t, &stale, false, http.StatusConflict, 40965)
		remove(t, item, true, http.StatusConflict, 40971)
		limited := cfg
		plan := cfg.BasePlan()
		plan.Collections = []string{"ledger.entries"}
		limited.Plans = []cloudstorage.Plan{plan}
		if _, err := pg.SaveCloudStorageConfig(ctx, limited); err != nil {
			t.Fatal(err)
		}
		remove(t, item, false, http.StatusConflict, 40971)
		if _, err := pg.SaveCloudStorageConfig(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		push(t, "notes.items", "note", `{"images":[]}`, 2)
		deleted := remove(t, item, true, http.StatusOK, 200)
		if !deleted.Deleted || deleted.RevisionCount != 0 {
			t.Fatalf("解除引用后应按原条件永久清理 %+v", deleted)
		}
	})

	t.Run("manual", func(t *testing.T) {
		item := put(t, "ledger", "manual")
		push(t, "ledger.items", "manual", `{"image":"manual"}`, 1)
		remove(t, item, false, http.StatusConflict, 40971)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("auth.session", session)
		c.Params = gin.Params{{Key: "namespace", Value: item.Namespace}, {Key: "key", Value: item.Key}}
		c.Request = httptest.NewRequest(http.MethodDelete, "/cloud/items/ledger/manual?ifRevision=1", nil)
		h.AppDeleteCloudItem(c)
		if w.Code != http.StatusOK {
			t.Fatalf("用户手动删除应能移入回收站，得到 %d %s", w.Code, w.Body)
		}
		remove(t, item, true, http.StatusConflict, 40965)
		if row, err := svc.AdminDelete(ctx, appID, userID, item.ID, true); err != nil || row == nil || !row.Deleted || row.RevisionCount != 0 {
			t.Fatalf("管理员手动清除回收站失败 %+v，错误 %v", row, err)
		}
	})

	t.Run("typed-fields", func(t *testing.T) {
		item := put(t, "ledger", "123")
		push(t, "ledger.items", "scalar", `{"image":123}`, 1)
		push(t, "ledger.entries", "array", `{"images":[{"fileId":123},{"fileId":null},{"FileId":"123"}]}`, 1)
		remove(t, item, true, http.StatusOK, 200)
	})
}
