package service

import (
	"errors"
	"os"
	"testing"
	"time"

	"aegis/internal/authz"
	"aegis/internal/config"
	admindomain "aegis/internal/domain/admin"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"
	apperrors "aegis/pkg/errors"

	"github.com/alicebob/miniredis/v2"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// 超级管理员应用范围的真库验证：迁移、读写、会话收窄与档位变更时的清空。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55499/postgres go test ./internal/service -run TestAdminAppScopeIntegration
func TestAdminAppScopeIntegration(t *testing.T) {
	if os.Getenv("AEGIS_TEST_PG_DSN") == "" {
		t.Skip("未设置 AEGIS_TEST_PG_DSN")
	}
	ctx, pool := openTestDatabase(t)
	for _, id := range []int64{201, 202} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1::bigint, 'scope-test-'||$1::bigint::text) ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}

	mr := miniredis.RunT(t)
	rdb := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cfg := config.Config{AdminSessionTTL: time.Hour}
	cfg.JWT.Secret = "admin-app-scope-integration-secret"
	cfg.JWT.Issuer = "aegis-test"
	pg := pgrepo.New(pool)
	engine, err := authz.New(ctx, zap.NewNop(), pg, authz.BuiltinPolicies())
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewAdminService(cfg, zap.NewNop(), pg, redisrepo.NewSessionRepository(rdb, "t"), engine)
	if err != nil {
		t.Fatal(err)
	}
	wantCode := func(err error, code int, what string) {
		t.Helper()
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) || appErr.Code != code {
			t.Fatalf("%s：期望错误码 %d，得到 %v", what, code, err)
		}
	}
	load := func(id int64) (*admindomain.Profile, *admindomain.AccessContext) {
		t.Helper()
		profile, err := svc.GetProfile(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return profile, svc.accessFromProfile(ctx, profile)
	}

	system, err := svc.CreateAdmin(ctx, nil, admindomain.CreateInput{
		Account: "scope-root", Password: "Kv9#mT2pLx7qWz4", Tier: admindomain.TierSystem,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, systemAccess := load(system.Account.ID)

	// 新建时直接限定应用范围
	scoped, err := svc.CreateAdmin(ctx, systemAccess, admindomain.CreateInput{
		Account: "scope-super", Password: "Rb8@nH3sQy6dFj1", Tier: admindomain.TierSuper,
		AppScope: []int64{202, 201, 201},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, access := load(scoped.Account.ID)
	if got := profile.Account.AppScope; len(got) != 2 || got[0] != 201 || got[1] != 202 {
		t.Fatalf("应用范围应有序去重后落库，实际 %v", got)
	}
	if access.IsSuperAdmin || access.Tier != admindomain.TierSuper || len(access.Assignments) != 2 {
		t.Fatalf("会话应按应用范围收窄：%+v", access)
	}
	in, out := int64(201), int64(999)
	if err := svc.Authorize(ctx, access, "app:user:delete", &in); err != nil {
		t.Fatalf("范围内应用应放行：%v", err)
	}
	wantCode(svc.Authorize(ctx, access, "app:user:delete", &out), 40311, "范围外应用")
	wantCode(svc.Authorize(ctx, access, "system:config:write", nil), 40311, "平台级权限点")

	// 不传应用范围：保持现状
	if err := svc.UpdateAdminAccess(ctx, systemAccess, scoped.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierSuper}); err != nil {
		t.Fatal(err)
	}
	if profile, _ = load(scoped.Account.ID); len(profile.Account.AppScope) != 2 {
		t.Fatalf("未传应用范围时应保持现状，实际 %v", profile.Account.AppScope)
	}
	// 改成只限一个应用
	only := []int64{202}
	if err := svc.UpdateAdminAccess(ctx, systemAccess, scoped.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierSuper, AppScope: &only}); err != nil {
		t.Fatal(err)
	}
	if profile, _ = load(scoped.Account.ID); len(profile.Account.AppScope) != 1 || profile.Account.AppScope[0] != 202 {
		t.Fatalf("应用范围应更新为 [202]，实际 %v", profile.Account.AppScope)
	}
	// 不存在的应用
	missing := []int64{202, 404404}
	wantCode(svc.UpdateAdminAccess(ctx, systemAccess, scoped.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierSuper, AppScope: &missing}),
		40077, "不存在的应用")
	// 受限超管不能调整其他超管
	other, err := svc.CreateAdmin(ctx, systemAccess, admindomain.CreateInput{
		Account: "scope-other", Password: "Zc5%wE7uPa2kLm9", Tier: admindomain.TierSuper,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, access = load(scoped.Account.ID)
	wantCode(svc.UpdateAdminAccess(ctx, access, other.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierSuper, AppScope: &only}),
		40395, "受限超管调整其他超管")
	// 普通管理员不能设应用范围
	wantCode(svc.UpdateAdminAccess(ctx, systemAccess, other.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierAdmin, AppScope: &only}),
		40076, "普通管理员档位设置应用范围")
	// 降为普通管理员：范围清空
	if err := svc.UpdateAdminAccess(ctx, systemAccess, scoped.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierAdmin}); err != nil {
		t.Fatal(err)
	}
	if profile, _ = load(scoped.Account.ID); len(profile.Account.AppScope) != 0 || profile.Account.IsSuperAdmin {
		t.Fatalf("降为普通管理员后应用范围应清空，实际 %+v", profile.Account)
	}
	// 再升回超管：不限应用
	if err := svc.UpdateAdminAccess(ctx, systemAccess, scoped.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierSuper}); err != nil {
		t.Fatal(err)
	}
	if _, access = load(scoped.Account.ID); !access.IsSuperAdmin || len(access.AppScope) != 0 {
		t.Fatalf("重新升为超管后应不限应用：%+v", access)
	}
	// 管理员列表带出应用范围
	if err := svc.UpdateAdminAccess(ctx, systemAccess, scoped.Account.ID, admindomain.UpdateAccessInput{Tier: admindomain.TierSuper, AppScope: &only}); err != nil {
		t.Fatal(err)
	}
	items, err := pg.ListAdminAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.Account.ID == scoped.Account.ID {
			found = len(item.Account.AppScope) == 1 && item.Account.AppScope[0] == 202
		}
	}
	if !found {
		t.Fatal("管理员列表应带出应用范围")
	}
	// 提升为系统管理员时清空应用范围
	if err := pg.PromoteSystemAdmin(ctx, scoped.Account.ID); err != nil {
		t.Fatal(err)
	}
	if profile, _ = load(scoped.Account.ID); len(profile.Account.AppScope) != 0 || !profile.Account.IsSystemAdmin {
		t.Fatalf("提升为系统管理员后应用范围应清空，实际 %+v", profile.Account)
	}
}
