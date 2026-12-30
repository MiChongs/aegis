package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
	"golang.org/x/net/webdav"
)

// 平台级与应用级互不越界：真实 Postgres + 本地磁盘存储，两个应用共用一个平台存储源。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestStorageScopeIntegration
func TestStorageScopeIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	appA, appB := int64(31301), int64(31302)
	for id, name := range map[int64]string{appA: "scope-a", appB: "scope-b"} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, name); err != nil {
			t.Fatal(err)
		}
	}
	roots := map[int64]string{}
	mkConfig := func(name string, appID *int64) *storagedomain.Config {
		t.Helper()
		dir := t.TempDir()
		provider, data := storagedomain.ProviderLocal, map[string]any{"root_dir": dir}
		if appID != nil {
			// 本地磁盘只给平台用，应用自有的走 WebDAV
			server := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()})
			t.Cleanup(server.Close)
			provider, data = storagedomain.ProviderWebDAV, map[string]any{"endpoint": strings.Replace(server.URL, "127.0.0.1", "localhost", 1)}
		}
		cfg, err := pg.UpsertStorageConfig(ctx, storagedomain.Config{
			Scope: storageScopeOf(appID), AppID: appID, Provider: provider, ConfigName: name,
			AccessMode: storagedomain.AccessPrivate, Enabled: true, ProxyDownload: true, ConfigData: data,
		})
		if err != nil {
			t.Fatal(err)
		}
		roots[cfg.ID] = dir
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM storage_configs WHERE id = $1`, cfg.ID) })
		return cfg
	}
	shared := mkConfig("scope-shared", nil)
	ownA, ownA2 := mkConfig("scope-a-1", &appA), mkConfig("scope-a-2", &appA)
	ownB := mkConfig("scope-b-1", &appB)

	storage := NewStorageService(zap.NewNop(), pg, nil, "test")
	storage.SetLinkSigningKey("master")
	// 线上的出站 transport 拦截本机地址，模拟服务恰好在本机
	storage.httpClient.Transport = http.DefaultTransport
	resource := NewStorageResourceService(zap.NewNop(), pg)
	resource.SetObjectRemover(storage)

	wantCode := func(what string, err error, status int) {
		t.Helper()
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != status {
			t.Errorf("%s：得到 %v，应为 HTTP %d", what, err, status)
		}
	}

	// ── 存储源归属 ──
	for _, c := range []struct {
		name  string
		scope *int64
		id    int64
		ok    bool
	}{
		{"应用取自有", &appA, ownA.ID, true}, {"应用取别的应用", &appA, ownB.ID, false}, {"应用取平台", &appA, shared.ID, false},
		{"平台取平台", nil, shared.ID, true}, {"平台取应用", nil, ownA.ID, false},
	} {
		_, err := storage.RequireConfig(ctx, c.scope, c.id)
		if c.ok && err != nil {
			t.Errorf("%s：%v", c.name, err)
		} else if !c.ok {
			wantCode(c.name, err, 404)
		}
	}
	// 拿别人的 ID 保存：不能把平台或其他应用的存储源改写成自己的
	for _, victim := range []*storagedomain.Config{shared, ownB} {
		_, err := storage.Save(ctx, storagedomain.ConfigMutation{ID: victim.ID, Scope: storagedomain.ScopeApp, AppID: &appA, ConfigName: ptr("taken")})
		wantCode("越权保存", err, 404)
		stolen := *victim
		stolen.Scope, stolen.AppID, stolen.ConfigName = storagedomain.ScopeApp, &appA, "taken"
		if saved, _ := pg.UpsertStorageConfig(ctx, stolen); saved != nil {
			t.Errorf("仓储层按别人的 ID 更新成功了：%+v", saved)
		}
		got, err := pg.GetStorageConfigByID(ctx, victim.ID)
		if err != nil || got.ConfigName != victim.ConfigName || got.Scope != victim.Scope {
			t.Errorf("存储源 #%d 被改写：%+v %v", victim.ID, got, err)
		}
	}

	// ── 文件归属 ──
	put := func(cfg *storagedomain.Config, appID int64, key string) int64 {
		t.Helper()
		file := filepath.Join(roots[cfg.ID], filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		obj, err := pg.IndexStorageObject(ctx, storagedomain.StorageObject{ConfigID: cfg.ID, AppID: &appID, ObjectKey: key,
			FileName: filepath.Base(key), ContentType: "text/plain", Size: 4, UploaderType: "admin", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		return obj.ID
	}
	a1, b1 := put(shared, appA, "a/one.txt"), put(shared, appB, "b/one.txt")
	commonA, commonB := put(shared, appA, "common.txt"), put(shared, appB, "common.txt")
	put(ownA, appA, "own.txt")

	list, err := resource.BrowseStorageObjects(ctx, storagedomain.ObjectListQuery{AppID: &appA})
	if err != nil || list.Total != 3 {
		t.Fatalf("应用 A 应看到 3 个文件：%+v %v", list, err)
	}
	result, err := resource.BatchMutateObjects(ctx, &appA, storagedomain.BatchActionDelete, []int64{a1, b1, commonA})
	if err != nil || result.Affected != 2 || result.Skipped != 1 {
		t.Fatalf("应用 A 批量删除应跳过 B 的文件：%+v %v", result, err)
	}
	if obj, _ := pg.GetStorageObject(ctx, b1); obj == nil || obj.Status != "active" {
		t.Fatalf("应用 B 的文件被动过：%+v", obj)
	}
	wantCode("应用彻底删除别人的文件", resource.PermanentDeleteStorageObject(ctx, &appA, b1), 404)
	result, err = resource.BatchMutateObjects(ctx, &appA, storagedomain.BatchActionPurge, []int64{a1, b1, commonA})
	if err != nil || result.Affected != 2 {
		t.Fatalf("应用 A 彻底删除：%+v %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(roots[shared.ID], "a", "one.txt")); !os.IsNotExist(err) {
		t.Errorf("应用 A 的文件应已从存储删除：%v", err)
	}
	for id, key := range map[int64]string{b1: "b/one.txt", commonB: "common.txt"} {
		if _, err := os.Stat(filepath.Join(roots[shared.ID], filepath.FromSlash(key))); err != nil {
			t.Errorf("应用 B 的文件 %s 不应被删：%v", key, err)
		}
		if obj, _ := pg.GetStorageObject(ctx, id); obj == nil {
			t.Errorf("应用 B 的索引 %s 不应被删", key)
		}
	}
	// 清空回收站只清自己的
	if _, err := resource.BatchMutateObjects(ctx, nil, storagedomain.BatchActionDelete, []int64{b1}); err != nil {
		t.Fatal(err)
	}
	if n, err := resource.CleanupDeletedObjects(ctx, &appA, -time.Minute); err != nil || n != 0 {
		t.Errorf("应用 A 清回收站动到了 B：%d %v", n, err)
	}
	if n, err := resource.CleanupDeletedObjects(ctx, &appB, -time.Minute); err != nil || n != 1 {
		t.Errorf("应用 B 清回收站应删 1 个：%d %v", n, err)
	}

	// ── 上传规则 ──
	limit := map[string]any{"maxBytes": 1024}
	platformRule, err := resource.CreateStorageRule(ctx, storagedomain.CreateRuleInput{AppID: &appA, Name: "平台限制", RuleType: "upload_limit", RuleData: limit})
	if err != nil {
		t.Fatal(err)
	}
	mkRule := func(appID int64, configID *int64) (*storagedomain.StorageRule, error) {
		return resource.CreateStorageRule(ctx, storagedomain.CreateRuleInput{Scope: storagedomain.RuleScopeApp, AppID: &appID, ConfigID: configID,
			Name: "应用限制", RuleType: "upload_limit", RuleData: limit})
	}
	ruleA, err := mkRule(appA, &shared.ID)
	if err != nil {
		t.Fatal(err)
	}
	ruleB, err := mkRule(appB, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM storage_rules WHERE id = ANY($1)`, []int64{platformRule.ID, ruleA.ID, ruleB.ID})
	})
	_, err = mkRule(appA, &ownB.ID)
	wantCode("应用规则挂到别人的存储源", err, 404)
	off := false
	wantCode("应用停用平台给它设的规则", resource.UpdateStorageRule(ctx, &appA, platformRule.ID, nil, nil, &off), 404)
	wantCode("应用删除别人的规则", resource.DeleteStorageRule(ctx, &appA, ruleB.ID), 404)
	wantCode("平台改应用自己的规则", resource.DeleteStorageRule(ctx, nil, ruleA.ID), 404)
	if err := resource.UpdateStorageRule(ctx, &appA, ruleA.ID, nil, nil, &off); err != nil {
		t.Fatal(err)
	}
	visible := map[int64]storagedomain.StorageRule{}
	rules, err := resource.ListAppStorageRules(ctx, appA)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		visible[rule.ID] = rule
	}
	if _, leaked := visible[ruleB.ID]; leaked || visible[platformRule.ID].Scope != storagedomain.RuleScopePlatform ||
		visible[ruleA.ID].IsActive || visible[ruleA.ID].Name != "应用限制" || len(visible[ruleA.ID].RuleData) == 0 {
		t.Errorf("应用 A 看到的规则不对：%+v", rules)
	}

	// ── 迁移与转向 ──
	for _, c := range [][2]int64{{ownA.ID, shared.ID}, {shared.ID, ownA.ID}, {ownB.ID, ownA.ID}, {ownA.ID, ownB.ID}} {
		_, err := storage.CreateMigration(ctx, storagedomain.MigrationInput{AppID: &appA, SourceConfigID: c[0], TargetConfigID: c[1]}, "test")
		wantCode("应用跨归属迁移", err, 404)
	}
	migration, err := storage.CreateMigration(ctx, storagedomain.MigrationInput{AppID: &appA, SourceConfigID: ownA.ID, TargetConfigID: ownA2.ID, SetRedirect: true}, "test")
	if err != nil {
		t.Fatal(err)
	}
	waitMigration(t, storage, migration.ID)
	if _, err := storage.RequireMigration(ctx, &appA, migration.ID); err != nil {
		t.Errorf("应用 A 应能看到自己的迁移：%v", err)
	}
	for _, scope := range []*int64{&appB, nil} {
		_, err := storage.RequireMigration(ctx, scope, migration.ID)
		wantCode("其他作用域看应用 A 的迁移", err, 404)
	}
	wantCode("应用 B 撤销 A 的转向", storage.ClearRedirect(ctx, &appB, ownA.ID), 404)
	if err := storage.ClearRedirect(ctx, &appA, ownA.ID); err != nil {
		t.Errorf("应用 A 撤销自己的转向：%v", err)
	}
	if err := pg.SetStorageConfigRedirect(ctx, ownA.ID, &shared.ID); err != nil {
		t.Fatal(err)
	}
	wantCode("应用撤销平台设的转向", storage.ClearRedirect(ctx, &appA, ownA.ID), 403)
	if err := storage.ClearRedirect(ctx, nil, ownA.ID); err != nil {
		t.Errorf("平台撤销自己设的转向：%v", err)
	}

	// ── 事件、总览与用量 ──
	if err := storage.ResetMemberHealth(ctx, ownA.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		scope *int64
		want  bool
	}{{&appA, true}, {&appB, false}, {nil, false}} {
		events, err := storage.ListEvents(ctx, storagedomain.EventQuery{AppID: c.scope, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, event := range events {
			found = found || (event.ConfigID != nil && *event.ConfigID == ownA.ID)
		}
		if found != c.want {
			t.Errorf("作用域 %v 看到应用 A 的事件 = %v，应为 %v", c.scope, found, c.want)
		}
	}
	overview, err := storage.AppOverview(ctx, appA)
	if err != nil {
		t.Fatal(err)
	}
	if len(overview.Configs) != 2 || overview.WriteTarget == nil || overview.WriteTarget.Scope != storagedomain.ScopeApp || overview.Files.TotalFiles != 1 {
		t.Errorf("应用 A 总览不对：%+v", overview)
	}
	for _, option := range overview.Shared {
		if option.Scope != storagedomain.ScopeGlobal || strings.HasPrefix(option.ConfigName, "scope-b") {
			t.Errorf("总览混进了别的应用的存储：%+v", option)
		}
	}
	stats, err := resource.GetUsageStats(ctx, storagedomain.UsageFilter{AppID: &appB})
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalFiles != 1 || len(stats.Daily) != usageDailyDays || stats.Daily[usageDailyDays-1].Count != 1 || len(stats.Configs) != 1 || stats.Apps != nil {
		t.Errorf("应用 B 用量不对：%+v", stats)
	}
	global, err := resource.GetUsageStats(ctx, storagedomain.UsageFilter{ConfigID: &shared.ID})
	if err != nil || len(global.Apps) != 1 || global.Apps[0].Name != "scope-b" {
		t.Errorf("平台按应用分布不对：%+v %v", global, err)
	}
}
