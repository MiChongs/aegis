package service

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"aegis/internal/authz"
	admindomain "aegis/internal/domain/admin"
	apperrors "aegis/pkg/errors"
	"go.uber.org/zap"
)

// newAppScopeTestService 在内置策略之上叠加个人授权，覆盖「平台级按个人授权逐项放开」与「禁止压过应用范围」。
func newAppScopeTestService(t *testing.T, grants ...authz.PolicyRule) *AdminService {
	t.Helper()
	policies := append(authz.BuiltinPolicies(), grants...)
	engine, err := authz.New(context.Background(), zap.NewNop(), nil, policies)
	if err != nil {
		t.Fatalf("构造授权引擎失败：%v", err)
	}
	return &AdminService{log: zap.NewNop(), authz: engine, roles: authz.BuiltinRoles()}
}

func adminGrant(adminID int64, domain, permission, effect string) authz.PolicyRule {
	return authz.PolicyRule{
		PType:  "p",
		Values: []string{authz.AdminSubject(adminID), domain, permission, effect},
		Source: authz.SourceGrant,
		Owner:  authz.AdminSubject(adminID),
	}
}

func scopedSuperAccount(id int64, apps ...int64) admindomain.Account {
	account := accountOf(id, admindomain.TierSuper)
	account.AppScope = apps
	return account
}

func requireDenied(t *testing.T, err error, what string) {
	t.Helper()
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != 40311 {
		t.Fatalf("%s应被拒绝（40311），实际 %v", what, err)
	}
}

func TestAccountAppScoped(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		account admindomain.Account
		want    bool
	}{
		{"超管带应用范围", scopedSuperAccount(27, 10000), true},
		{"超管不带应用范围", accountOf(27, admindomain.TierSuper), false},
		{"系统管理员即便库里有范围也不收窄", func() admindomain.Account {
			a := accountOf(1, admindomain.TierSystem)
			a.AppScope = []int64{10000}
			return a
		}(), false},
		{"普通管理员不适用", func() admindomain.Account {
			a := accountOf(9, admindomain.TierAdmin)
			a.AppScope = []int64{10000}
			return a
		}(), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.account.AppScoped(); got != tc.want {
				t.Fatalf("AppScoped() = %v，期望 %v", got, tc.want)
			}
		})
	}
}

func TestAppScopedSuperAccessShape(t *testing.T) {
	t.Parallel()
	access := appScopedSuperAccess(scopedSuperAccount(27, 10000, 10003))
	if access.IsSuperAdmin || access.IsSystemAdmin {
		t.Fatal("限定应用范围的超管不能保留超管短路")
	}
	if access.Tier != admindomain.TierSuper || tierOfAccess(access) != admindomain.TierSuper {
		t.Fatalf("档位应仍为 super，实际 %q / %q", access.Tier, tierOfAccess(access))
	}
	if len(access.Assignments) != 2 {
		t.Fatalf("每个范围内应用各一条分配，实际 %d 条", len(access.Assignments))
	}
	for _, item := range access.Assignments {
		if item.AppID == nil || item.RoleKey != authz.RoleSuperAdmin {
			t.Fatalf("分配必须是绑定应用的 super_admin，实际 %+v", item)
		}
	}
	if *access.Assignments[0].AppID == *access.Assignments[1].AppID {
		t.Fatal("两条分配不能指向同一个应用（循环变量取址错误）")
	}
}

func TestAppScopedSuperAuthorize(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	inScope, outScope := int64(10000), int64(10004)
	svc := newAppScopeTestService(t,
		adminGrant(27, authz.PlatformDomain, authz.PermSystemAdminRead, authz.EffectAllow),
		adminGrant(27, authz.AppDomain(inScope), "app:user:delete", authz.EffectDeny),
	)
	access := appScopedSuperAccess(scopedSuperAccount(27, inScope))

	for _, permission := range []string{"app:user:edit", "app:vip:grant", "ticket:delete", "app:info:delete"} {
		if err := svc.Authorize(ctx, access, permission, &inScope); err != nil {
			t.Fatalf("范围内应用的 %s 应放行：%v", permission, err)
		}
	}
	requireDenied(t, svc.Authorize(ctx, access, "app:user:edit", &outScope), "范围外应用")
	requireDenied(t, svc.Authorize(ctx, access, "system:config:write", nil), "未授权的平台级权限点")
	if err := svc.Authorize(ctx, access, authz.PermSystemAdminRead, nil); err != nil {
		t.Fatalf("个人授权放开的平台级权限点应放行：%v", err)
	}
	requireDenied(t, svc.Authorize(ctx, access, "app:user:delete", &inScope), "个人授权禁止的权限点")
}

func TestAppScopedSuperSnapshot(t *testing.T) {
	t.Parallel()
	inScope := int64(10000)
	svc := newAppScopeTestService(t)
	snapshot := svc.expandPermissions(appScopedSuperAccess(scopedSuperAccount(27, inScope)), nil)
	if snapshot.All {
		t.Fatal("受限超管的快照不能标记为全部权限")
	}
	if len(snapshot.Global) != 0 || len(snapshot.AnyApp) != 0 {
		t.Fatalf("没有个人授权时平台级与任意应用都应为空，实际 global=%d anyApp=%d", len(snapshot.Global), len(snapshot.AnyApp))
	}
	apps := snapshot.Apps[strconv.FormatInt(inScope, 10)]
	if len(apps) != len(authz.AllPermissionCodes()) {
		t.Fatalf("范围内应用应拥有全部权限点，实际 %d / %d", len(apps), len(authz.AllPermissionCodes()))
	}
	if len(snapshot.Apps) != 1 {
		t.Fatalf("快照只应包含范围内的应用，实际 %v", snapshot.Apps)
	}
}

func TestAppScopedSuperManageDecision(t *testing.T) {
	t.Parallel()
	actor := appScopedSuperAccess(scopedSuperAccount(27, 10000))
	if ok, code, _ := manageDecision(actor, accountOf(26, admindomain.TierSuper), AdminActionAccess); ok || code != 40395 {
		t.Fatalf("受限超管不能管理其他超管，得到 ok=%v code=%d", ok, code)
	}
	if ok, _, message := manageDecision(actor, accountOf(9, admindomain.TierAdmin), AdminActionAccess); !ok {
		t.Fatalf("档位层面仍高于普通管理员：%s", message)
	}
	// 被管理的一方：系统管理员仍能管理受限超管
	if ok, _, message := manageDecision(accessOf(1, admindomain.TierSystem), scopedSuperAccount(27, 10000), AdminActionAccess); !ok {
		t.Fatalf("系统管理员应能调整受限超管：%s", message)
	}
}

func TestNormalizeAppScopeRejectsOtherTiers(t *testing.T) {
	t.Parallel()
	svc := newAppScopeTestService(t)
	ctx := context.Background()
	for _, tier := range []string{admindomain.TierAdmin, admindomain.TierSystem} {
		_, err := svc.normalizeAppScope(ctx, tier, []int64{10000})
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) || appErr.Code != 40076 {
			t.Fatalf("%s 设置应用范围应返回 40076，实际 %v", tier, err)
		}
	}
	scope, err := svc.normalizeAppScope(ctx, admindomain.TierAdmin, []int64{0, -3})
	if err != nil || len(scope) != 0 {
		t.Fatalf("无效 ID 被丢弃后为空范围，不应报错：%v %v", scope, err)
	}
	scope, err = svc.resolveAppScope(ctx, scopedSuperAccount(27, 10000), admindomain.TierAdmin, nil)
	if err != nil || len(scope) != 0 {
		t.Fatalf("降为普通管理员时应清空范围：%v %v", scope, err)
	}
	scope, err = svc.resolveAppScope(ctx, scopedSuperAccount(27, 10000), admindomain.TierSuper, nil)
	if err != nil || len(scope) != 1 || scope[0] != 10000 {
		t.Fatalf("未传范围时沿用现有范围：%v %v", scope, err)
	}
	empty := []int64{}
	scope, err = svc.resolveAppScope(ctx, scopedSuperAccount(27, 10000), admindomain.TierSuper, &empty)
	if err != nil || len(scope) != 0 {
		t.Fatalf("传空数组表示不限应用：%v %v", scope, err)
	}
}
