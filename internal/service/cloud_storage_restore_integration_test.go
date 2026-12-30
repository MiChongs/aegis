package service

import (
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/zap"

	"aegis/internal/domain/cloudstorage"
	"aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
)

// 恢复前生成的删除请求可能在其他设备恢复原件后才到达服务端。
func TestCloudRestoreInvalidatesDeleteIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID = int64(31500)
	root := t.TempDir()
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'cloud-restore')`, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.UpsertStorageConfig(ctx, storage.Config{
		Scope: storage.ScopeGlobal, Provider: storage.ProviderLocal, ConfigName: "cloud-restore",
		AccessMode: storage.AccessPrivate, Enabled: true, IsDefault: true,
		ConfigData: map[string]any{"root_dir": root},
	}); err != nil {
		t.Fatal(err)
	}
	cfg := cloudstorage.DefaultConfig(appID)
	cfg.Enabled, cfg.StorageConfigName, cfg.MaxRevisions = true, "cloud-restore", 2
	if _, err := pg.SaveCloudStorageConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	svc := NewCloudStorageService(zap.NewNop(), pg, NewStorageService(zap.NewNop(), pg, nil, "test"))
	for _, tc := range []struct {
		name             string
		admin, permanent bool
	}{
		{"user-trash", false, false},
		{"user-purge", false, true},
		{"admin-trash", true, false},
		{"admin-purge", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := insertTestUser(t, ctx, pool, appID, tc.name, "0")
			put := func(content string, revision int64) *cloudstorage.Item {
				t.Helper()
				row, err := svc.PutItem(ctx, CloudWriteInput{
					AppID: appID, UserID: user, Namespace: "ledger", Key: "photo",
					Data: []byte(content), Encoding: cloudstorage.EncodingText, IfRevision: &revision,
				})
				if err != nil {
					t.Fatal(err)
				}
				return row
			}
			old := put("旧版", 0)
			target := put("原件", old.Revision)
			rev, err := pg.GetCloudRevision(ctx, target.ID, target.Revision)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, filepath.FromSlash(rev.ObjectKey))
			remove := func(item *cloudstorage.Item, permanent bool) (*cloudstorage.Item, error) {
				return svc.DeleteItemIfCurrent(ctx, appID, user, item.Namespace, item.Key, item.ID, item.Revision, permanent)
			}
			if _, err := remove(target, false); err != nil {
				t.Fatal(err)
			}
			var restored *cloudstorage.Item
			if tc.admin {
				restored, err = svc.AdminRestore(ctx, appID, user, target.ID)
			} else {
				restored, err = svc.RestoreItem(ctx, appID, user, target.Namespace, target.Key)
			}
			if err != nil {
				t.Fatal(err)
			}
			_, replay := remove(target, tc.permanent)
			if replay == nil && tc.permanent {
				waitFor(t, func() bool { _, err := os.Stat(path); return os.IsNotExist(err) })
			}
			data, diskErr := os.ReadFile(path)
			current, readErr := svc.GetItem(ctx, appID, user, target.Namespace, target.Key, 0)
			state, err := pg.GetCloudUserState(ctx, appID, user)
			if err != nil || state == nil {
				t.Fatalf("读取用量失败 %v", err)
			}
			t.Logf("条目 %d/%d，恢复后 %d/%d，旧请求错误 %v，读取错误 %v，磁盘 %q，可用 %d，回收站 %d，修订 %d，占用 %d",
				target.ID, target.Revision, restored.ID, restored.Revision, replay, readErr, data, state.ItemCount, state.TrashCount, state.RevisionCount, state.UsedBytes)
			if errCode(replay) != errCodeCloudRevisionConflict || restored.ID != target.ID || restored.Revision != target.Revision+1 {
				t.Errorf("恢复后应推进修订并使旧删除条件冲突，得到 %v", replay)
			}
			if readErr != nil || current == nil || current.Revision != restored.Revision || current.ContentRevision != restored.Revision ||
				string(current.Content) != `"原件"` || current.SHA256 != target.SHA256 || diskErr != nil || string(data) != "原件" {
				t.Fatalf("原件或内容修订变化，读取错误 %v，存储错误 %v", readErr, diskErr)
			}
			if state.ItemCount != 1 || state.TrashCount != 0 || state.RevisionCount != 2 || state.UsedBytes != old.Size+target.Size {
				t.Fatalf("恢复与重试后账目不符 %+v", state)
			}
			if _, err := svc.DeleteItem(ctx, appID, user, target.Namespace, target.Key, &target.Revision, tc.permanent); errCode(err) != errCodeCloudRevisionConflict {
				t.Fatalf("旧接口携带原修订也应返回冲突，得到 %v", err)
			}
			result, err := remove(restored, tc.permanent)
			if err != nil || result == nil || !result.Deleted || (result.RevisionCount == 0) != tc.permanent {
				t.Fatalf("重新确认后删除失败，结果 %+v，错误 %v", result, err)
			}
		})
	}

	t.Run("history", func(t *testing.T) {
		user := insertTestUser(t, ctx, pool, appID, "photo-history", "0")
		const ns, key = "notes", "original"
		put := func(parent int64, source string) *cloudstorage.Item {
			t.Helper()
			row, err := svc.PutItem(ctx, CloudWriteInput{
				AppID: appID, UserID: user, Namespace: ns, Key: key, IfRevision: &parent,
				Data: []byte("内容"), Encoding: cloudstorage.EncodingText, Metadata: map[string]any{"source": source},
			})
			if err != nil {
				t.Fatal(err)
			}
			return row
		}
		original := put(0, "original")
		row, err := pg.GetCloudRevision(ctx, original.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		read := func(revision, current int64, source string) {
			t.Helper()
			rev, err := pg.GetCloudRevision(ctx, original.ID, revision)
			if err != nil || rev.Revision != revision || rev.Current != (revision == current) || rev.Metadata["source"] != source {
				t.Fatalf("读取修订 %d 失败 %+v，错误 %v", revision, rev, err)
			}
			if source == "original" && revision <= 3 && (rev.ID != row.ID || rev.ObjectKey != row.ObjectKey) {
				t.Fatal("恢复时替换了原存储对象")
			}
			item, err := svc.GetItem(ctx, appID, user, ns, key, revision)
			if err != nil || item.Revision != current || item.ContentRevision != revision || string(item.Content) != `"内容"` {
				t.Fatalf("用户读取修订 %d 失败 %+v，错误 %v", revision, item, err)
			}
			admin, err := svc.AdminGetItem(ctx, appID, user, original.ID, revision)
			if err != nil || admin.ContentRevision != revision || string(admin.Content) != string(item.Content) {
				t.Fatalf("管理端读取修订 %d 失败 %+v，错误 %v", revision, admin, err)
			}
		}
		missing := func(revision int64) {
			t.Helper()
			if _, err := svc.GetItem(ctx, appID, user, ns, key, revision); errCode(err) != errCodeCloudRevisionNotFound {
				t.Fatalf("修订 %d 应不可用，得到 %v", revision, err)
			}
		}
		latest := original
		for n := int64(2); n <= 3; n++ {
			if _, err := svc.DeleteItemIfCurrent(ctx, appID, user, ns, key, latest.ID, latest.Revision, false); err != nil {
				t.Fatal(err)
			}
			latest, err = svc.RestoreItem(ctx, appID, user, ns, key)
			if err != nil || latest.Revision != n || latest.RevisionCount != 1 || latest.ID != original.ID {
				t.Fatalf("第 %d 版恢复失败 %+v，错误 %v", n, latest, err)
			}
			for i := int64(1); i <= n; i++ {
				read(i, n, "original")
			}
			missing(n + 1)
		}
		if _, err := svc.PutItem(ctx, CloudWriteInput{
			AppID: appID, UserID: user, Namespace: ns, Key: key, IfRevision: &original.Revision,
			Data: []byte("过期更新"), Encoding: cloudstorage.EncodingText,
		}); errCode(err) != errCodeCloudRevisionConflict {
			t.Fatalf("恢复前的更新条件仍然有效，得到 %v", err)
		}
		updated := put(latest.Revision, "new-metadata")
		read(1, 4, "original")
		read(2, 4, "original")
		read(3, 4, "original")
		read(4, 4, "new-metadata")
		list, err := svc.ListRevisions(ctx, appID, user, ns, key)
		if err != nil || len(list) != 2 || list[0].Revision != 4 || !list[0].Current || list[1].Revision != 3 || list[1].Current {
			t.Fatalf("每次内容写入应以最近修订列出一次 %+v，错误 %v", list, err)
		}
		rolled, err := svc.Rollback(ctx, appID, user, ns, key, 2, &updated.Revision, "")
		if err != nil || rolled.Revision != 5 || rolled.RevisionCount != 2 {
			t.Fatalf("恢复历史内容失败 %+v，错误 %v", rolled, err)
		}
		read(4, 5, "new-metadata")
		read(5, 5, "original")
		for _, revision := range []int64{1, 2, 3, 6} {
			missing(revision)
		}
		history, err := svc.AdminRevisions(ctx, appID, user, original.ID)
		if err != nil || len(history) != 2 || history[0].RestoredFrom == nil || *history[0].RestoredFrom != 2 || history[1].Revision != 4 {
			t.Fatalf("管理端历史记录不符 %+v，错误 %v", history, err)
		}
	})
}
