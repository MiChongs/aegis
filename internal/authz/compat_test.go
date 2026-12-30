package authz

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	orgdomain "aegis/internal/domain/organization"
)

// 权限拆分的生产安全网。
//
// testdata/legacy_route_permissions.json 是拆分**之前**用旧规则表对全部注册管理端路由跑出来的快照，
// testdata/legacy_builtin_role_definitions.json 是当时的内置角色定义。
// 这几条测试保证：任何持有旧权限点（或旧前缀通配）的角色、策略、MCP 密钥、临时权限，
// 在新规则表 + 新权限树下能进的接口与以前**逐条一致** —— 一项不多、一项不少。

type goldenRoute struct {
	Method string
	Path   string
}

func loadGoldenAdminRoutes(t *testing.T) []routeBaselineRow {
	t.Helper()
	f, err := os.Open("../transport/http/testdata/routes.golden")
	if err != nil {
		t.Fatalf("读取路由表快照失败：%v", err)
	}
	defer f.Close()
	var rows []routeBaselineRow
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		parts := strings.Split(scanner.Text(), "\t")
		if len(parts) < 2 {
			continue
		}
		if !strings.HasPrefix(parts[1], "/api/admin/") && !strings.HasPrefix(parts[1], "/api/app/") {
			continue
		}
		rows = append(rows, routeBaselineRow{Method: parts[0], Path: parts[1]})
	}
	return rows
}

// 旧规则表认得的路由，新规则表都要认得，作用域不变；旧规则不要权限点的，新规则也不要。
func TestLegacyRoutesKeepScopeAndOpenness(t *testing.T) {
	t.Parallel()
	for _, row := range loadRouteBaseline(t) {
		decision, ok := ResolveRoute(row.Method, row.Path)
		if row.Unmapped {
			if ok {
				t.Errorf("%s %s：旧规则按未登记处理（这组路由不经过 AdminAccess），新规则却给出了 %q", row.Method, row.Path, decision.Permission)
			}
			continue
		}
		if !ok {
			t.Errorf("%s %s：新规则表没覆盖到（旧权限 %q）", row.Method, row.Path, row.Permission)
			continue
		}
		if decision.AppScoped() != row.AppScoped {
			t.Errorf("%s %s：作用域从 appScoped=%v 变成了 %v（命中 %q）", row.Method, row.Path, row.AppScoped, decision.AppScoped(), matchedPattern(decision))
		}
		if openedToOrgService(row.Path) && decision.Permission == "" {
			continue
		}
		if (row.Permission == "") != (decision.Permission == "") {
			t.Errorf("%s %s：旧权限 %q，新权限 %q —— 开放接口与鉴权接口不能互换", row.Method, row.Path, row.Permission, decision.Permission)
		}
	}
}

// openedToOrgService 从「中间件按权限点拦」改成「进门即可、OrgAccessControl 逐项判定」的接口。
//
// 旧规则要求平台级 org:write 才能走到 service 层，组织自己的管理员因此一项写操作都做不了。
// 平台侧原有授权在 service 层继续有效（org:write 覆盖全部细分写权限），
// 没有任何组织权限的人在那里被拒绝，由 internal/service 的组织集成测试核对。
func openedToOrgService(path string) bool {
	return strings.HasPrefix(path, "/api/admin/system/organizations") || strings.HasPrefix(path, "/api/admin/system/org-")
}

// 每条路由的新权限点必须「是」或「隶属于」它的旧权限点。
func TestNewPermissionDescendsFromLegacy(t *testing.T) {
	t.Parallel()
	for _, row := range loadRouteBaseline(t) {
		if row.Unmapped || row.Permission == "" || openedToOrgService(row.Path) {
			continue
		}
		decision, ok := ResolveRoute(row.Method, row.Path)
		if !ok {
			continue
		}
		got := decision.Permission
		if got == row.Permission || slices.Contains(LegacyChain(got), row.Permission) {
			continue
		}
		t.Errorf("%s %s：旧权限 %q → 新权限 %q（隶属 %q，命中 %q）",
			row.Method, row.Path, row.Permission, got, LegacyOf(got), matchedPattern(decision))
	}
}

// legacyPatterns 线上可能存在的全部授予写法：旧目录里的每个权限点、它们的每一级前缀通配、`*`。
func legacyPatterns(t *testing.T) []string {
	t.Helper()
	set := map[string]bool{AnyPermission: true}
	for _, row := range loadRouteBaseline(t) {
		if row.Permission != "" {
			set[row.Permission] = true
		}
	}
	raw, err := os.ReadFile("testdata/legacy_builtin_role_definitions.json")
	if err != nil {
		t.Fatalf("读取旧内置角色定义失败：%v", err)
	}
	var roles map[string][]string
	if err := json.Unmarshal(raw, &roles); err != nil {
		t.Fatal(err)
	}
	for _, perms := range roles {
		for _, p := range perms {
			set[p] = true
		}
	}
	for code := range LegacyPermissionNames() {
		// 有上一级的旧权限点是拆分之后才有的，拆分前的授予里不会出现
		if _, later := legacyParents[code]; !later {
			set[code] = true
		}
	}
	// 每一级前缀通配
	for code := range set {
		segments := strings.Split(code, ":")
		for i := 1; i < len(segments); i++ {
			set[strings.Join(segments[:i], ":")+":*"] = true
		}
	}
	items := make([]string, 0, len(set))
	for code := range set {
		items = append(items, code)
	}
	sort.Strings(items)
	return items
}

// 持有某条旧授予模式的主体，在新体系下能进的路由集合与以前完全相同。
func TestLegacyHoldersKeepRouteAccess(t *testing.T) {
	t.Parallel()
	rows := loadRouteBaseline(t)
	for _, pattern := range legacyPatterns(t) {
		engine := newTestEngine(t, []PolicyRule{allow(RoleSubject("holder"), AnyDomain, pattern)})
		subjects := []string{RoleSubject("holder")}
		var gained, lost []string
		for _, row := range rows {
			if row.Unmapped || row.Permission == "" || openedToOrgService(row.Path) {
				continue
			}
			before := patternMatches(pattern, row.Permission)
			decision, _ := ResolveRoute(row.Method, row.Path)
			after := engine.Allow(subjects, AppDomain(1), decision.Permission)
			switch {
			case after && !before:
				gained = append(gained, row.Method+" "+row.Path+" → "+decision.Permission)
			case before && !after:
				lost = append(lost, row.Method+" "+row.Path+" → "+decision.Permission)
			}
		}
		if len(gained) > 0 || len(lost) > 0 {
			t.Errorf("授予 %q 的主体：多出 %d 条 %v，丢失 %d 条 %v", pattern, len(gained), head(gained), len(lost), head(lost))
		}
	}
}

// 显式拒绝旧代码要压住它名下的全部细分项。
func TestLegacyDenyCoversChildren(t *testing.T) {
	t.Parallel()
	engine := newTestEngine(t, []PolicyRule{
		allow(RoleSubject("r"), AnyDomain, AnyPermission),
		deny(RoleSubject("r"), AnyDomain, LegacyAppWrite),
	})
	subjects := []string{RoleSubject("r")}
	for _, child := range LegacyChildren(LegacyAppWrite) {
		if engine.Allow(subjects, AppDomain(1), child) {
			t.Errorf("deny app:write 之后 %s 仍被放行", child)
		}
	}
	if !engine.Allow(subjects, AppDomain(1), "app:lottery:read") {
		t.Error("deny app:write 不该压到读权限")
	}
}

// 组织写权限从 org:write 拆开之后，旧授权必须继续覆盖每一个细分写权限，
// 而只读授权不能因此多出写权限。组织接口开放到 service 层后，这里就是平台侧兼容性的唯一核对点。
func TestLegacyOrgGrantsCoverSplitPermissions(t *testing.T) {
	t.Parallel()
	reads := map[string]bool{}
	all := orgdomain.PlatformPermissions()
	for _, code := range all {
		if strings.HasSuffix(code, ":read") {
			reads[code] = true
		}
	}
	// 这几项在拆分前就是独立的权限点，持有 org:write 的人本来就要另外授予
	separate := []string{PermOrgMemberInvite, "org:dept:write", "org:member:write", "org:create"}
	for _, pattern := range []string{"org:*", LegacyOrgWrite, PermOrgDeptRead, PermOrgMemberRead} {
		engine := newTestEngine(t, []PolicyRule{allow(RoleSubject("holder"), AnyDomain, pattern)})
		for _, code := range all {
			got := engine.Allow([]string{RoleSubject("holder")}, PlatformDomain, code)
			switch {
			case pattern == "org:*" && !got:
				t.Errorf("org:* 应覆盖 %s", code)
			case pattern == LegacyOrgWrite && got == (reads[code] || slices.Contains(separate, code)):
				t.Errorf("org:write 对 %s 的判定为 %v", code, got)
			case strings.HasSuffix(pattern, ":read") && got && !reads[code]:
				t.Errorf("只读授权 %s 不该带出 %s", pattern, code)
			}
		}
	}
}

// 平台目录与组织领域的权限点是同一套代码，两边必须一致。
func TestOrgPermissionsMatchDomainCatalog(t *testing.T) {
	t.Parallel()
	var tree []string
	for _, menu := range orgPermissionTree().Children {
		for _, node := range menu.Children {
			tree = append(tree, node.Code)
		}
	}
	domain := orgdomain.PlatformPermissions()
	sort.Strings(tree)
	sort.Strings(domain)
	if !slices.Equal(tree, domain) {
		t.Errorf("平台目录 %v\n组织领域 %v", tree, domain)
	}
}

// builtinRoleGrants 拆分之后有意加给内置角色的权限点。
var builtinRoleGrants = map[string][]string{
	// 平台管理员管得了平台存储源，也管得了里面的文件、上传规则与分发；彻底删除仍要单独授予。
	"platform_admin": {
		"system:storage:file:read", "system:storage:file:download", "system:storage:file:restore", "system:storage:file:delete",
		"system:storage:rule:read", "system:storage:rule:write", "system:storage:rule:delete",
		"system:storage:cdn:read", "system:storage:cdn:write", "system:storage:cdn:delete", "system:storage:usage:read",
		// 风控平台交给平台管理员，不再只有超管能动
		"system:risk:status:read", "system:risk:maintain", "system:risk_ops:read", "system:risk_ops:release", "system:risk_ops:purge",
	},
}

// 内置角色在新体系下的路由访问与拆分前逐条一致（作用域分平台 / 应用两档判），builtinRoleGrants 登记的除外。
func TestBuiltinRolesKeepRouteAccess(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/legacy_builtin_role_definitions.json")
	if err != nil {
		t.Fatal(err)
	}
	var legacy map[string][]string
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	engine := newTestEngine(t, BuiltinPolicies())
	for roleKey, perms := range legacy {
		subjects := []string{RoleSubject(roleKey)}
		for _, row := range loadRouteBaseline(t) {
			if row.Unmapped || row.Permission == "" || openedToOrgService(row.Path) {
				continue
			}
			before := false
			for _, p := range perms {
				if patternMatches(p, row.Permission) {
					before = true
					break
				}
			}
			decision, _ := ResolveRoute(row.Method, row.Path)
			after := engine.Allow(subjects, AppDomain(1), decision.Permission)
			if after && !before && slices.Contains(builtinRoleGrants[roleKey], decision.Permission) {
				continue
			}
			if before != after {
				t.Errorf("角色 %s 对 %s %s：拆分前 %v，拆分后 %v（%s）", roleKey, row.Method, row.Path, before, after, decision.Permission)
			}
		}
	}
}

// 新注册的管理端路由（不在拆分前快照里的）也必须登记了权限规则。
func TestEveryAdminRouteRegistered(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	for _, row := range loadRouteBaseline(t) {
		known[row.Method+" "+row.Path] = true
	}
	for _, row := range loadGoldenAdminRoutes(t) {
		if known[row.Method+" "+row.Path] {
			continue
		}
		if _, ok := ResolveRoute(row.Method, row.Path); !ok {
			t.Errorf("%s %s：新路由没有登记权限规则（在 tree.go 的某个操作节点里登记）", row.Method, row.Path)
		}
	}
}

// 权限树自身的约束。
func TestPermissionTreeInvariants(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	var walk func(nodes []PermissionNode, depth int)
	walk = func(nodes []PermissionNode, depth int) {
		for _, node := range nodes {
			if node.Key == "" || node.Name == "" {
				t.Errorf("节点缺少 key 或名称：%+v", node)
			}
			if node.Kind != NodeAction {
				if len(node.Children) == 0 {
					t.Errorf("%s：目录 / 菜单下没有任何操作", node.Key)
				}
				walk(node.Children, depth+1)
				continue
			}
			code := node.Code
			if seen[code] {
				t.Errorf("权限点重复登记：%s", code)
			}
			seen[code] = true
			if IsLegacyPermission(code) {
				t.Errorf("%s 既是树上的操作又是旧权限点（兼容组）", code)
			}
			if node.Legacy != "" && !IsLegacyPermission(node.Legacy) {
				t.Errorf("%s 隶属的旧权限点 %s 没有登记在 legacyPermissionNames", code, node.Legacy)
			}
			if node.Name == "查看" && !strings.HasSuffix(code, ":read") {
				t.Errorf("%s：查看类权限点必须以 :read 结尾（只读 MCP 密钥靠这个后缀识别）", code)
			}
			if len(node.routes) == 0 && !serviceLevelPermissions[code] {
				t.Errorf("%s：没有登记任何路由，也不在 serviceLevelPermissions 里", code)
			}
		}
	}
	walk(permissionTree(), 0)
	for code := range serviceLevelPermissions {
		if !seen[code] {
			t.Errorf("serviceLevelPermissions 里的 %s 不在树上", code)
		}
	}
}

// 每个细分权限点都要有至少一条命中的路由（服务层权限点除外）——否则它只是一个勾了也没用的选项。
func TestEveryPermissionReachable(t *testing.T) {
	t.Parallel()
	hit := map[string]bool{}
	for _, row := range loadGoldenAdminRoutes(t) {
		if decision, ok := ResolveRoute(row.Method, row.Path); ok && decision.Permission != "" {
			hit[decision.Permission] = true
		}
	}
	for _, code := range AllPermissionCodes() {
		if !hit[code] && !serviceLevelPermissions[code] {
			t.Errorf("%s 没有任何路由会判到它（被更具体的规则全部截走了？）", code)
		}
	}
}

func head(items []string) []string {
	if len(items) > 6 {
		return items[:6]
	}
	return items
}

// 存储的两个作用域互不越界：应用角色进不了平台存储，平台存储的授权也带不出应用存储。
func TestStorageScopesAreSeparate(t *testing.T) {
	t.Parallel()
	engine := newTestEngine(t, append(BuiltinPolicies(),
		allow(RoleSubject("platform_storage"), AnyDomain, "platform:storage:*"),
		allow(RoleSubject("platform_storage"), AnyDomain, "system:storage:*"),
	))
	appAdmin, platform := []string{RoleSubject("app_admin")}, []string{RoleSubject("platform_storage")}
	var appCodes, platformCodes int
	for _, row := range loadGoldenAdminRoutes(t) {
		decision, ok := ResolveRoute(row.Method, row.Path)
		if !ok {
			continue
		}
		switch {
		case strings.HasPrefix(row.Path, "/api/admin/apps/:appkey/storage/"):
			appCodes++
			if !decision.AppScoped() {
				t.Errorf("%s %s：应用存储接口必须按应用作用域判定", row.Method, row.Path)
			}
			if !engine.Allow(appAdmin, AppDomain(1), decision.Permission) {
				t.Errorf("%s %s：应用管理员应能使用（%s）", row.Method, row.Path, decision.Permission)
			}
			if engine.Allow(platform, AppDomain(1), decision.Permission) {
				t.Errorf("%s %s：平台存储授权不应带出应用存储（%s）", row.Method, row.Path, decision.Permission)
			}
		case strings.HasPrefix(row.Path, "/api/admin/platform/storage"), strings.HasPrefix(row.Path, "/api/admin/system/storage/"):
			platformCodes++
			if decision.AppScoped() {
				t.Errorf("%s %s：平台存储接口必须按平台作用域判定", row.Method, row.Path)
			}
			if engine.Allow(appAdmin, AppDomain(1), decision.Permission) {
				t.Errorf("%s %s：应用管理员不应能使用（%s）", row.Method, row.Path, decision.Permission)
			}
		}
	}
	if appCodes < 40 || platformCodes < 40 {
		t.Fatalf("应用级 %d 条、平台级 %d 条，路由快照不完整", appCodes, platformCodes)
	}
}

// 只看存储源的角色看不到文件内容，只有编辑权的也不能彻底删除。
func TestStorageFilePermissionsAreIndependent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		granted, requested string
		want               bool
	}{
		{LegacyStorageRead, "storage:file:read", false},
		{LegacyStorageRead, "storage:config:read", true},
		{LegacyStorageWrite, "storage:file:delete", true},
		{LegacyStorageWrite, "storage:file:purge", false},
		{"storage:*", "storage:file:purge", true},
		{LegacySystemStorageWrite, PermSystemStoragePurge, false},
		{LegacySystemStorageWrite, "system:storage:file:download", true},
		{LegacySystemAdminManage, "system:storage:file:read", true},
		{"system:storage:*", "system:storage:rule:delete", true},
	} {
		if got := Implies(c.granted, c.requested); got != c.want {
			t.Errorf("Implies(%q, %q) = %v，应为 %v", c.granted, c.requested, got, c.want)
		}
	}
}

// 风控的两个作用域互不越界：应用角色动不了平台风控，平台风控的授权也带不出应用的开关与处置。
func TestRiskScopesAreSeparate(t *testing.T) {
	t.Parallel()
	engine := newTestEngine(t, append(BuiltinPolicies(),
		allow(RoleSubject("platform_risk"), AnyDomain, "system:risk:*"),
		allow(RoleSubject("platform_risk"), AnyDomain, "system:risk_ops:*"),
	))
	appAdmin, platform := []string{RoleSubject("app_admin")}, []string{RoleSubject("platform_risk")}
	var appCodes, platformCodes int
	for _, row := range loadGoldenAdminRoutes(t) {
		decision, ok := ResolveRoute(row.Method, row.Path)
		if !ok || decision.Permission == "" {
			continue
		}
		switch {
		case strings.HasPrefix(row.Path, "/api/admin/apps/:appkey/risk/"), strings.HasPrefix(row.Path, "/api/admin/apps/:appkey/risk-ops/"):
			appCodes++
			if !decision.AppScoped() {
				t.Errorf("%s %s：应用风控接口必须按应用作用域判定", row.Method, row.Path)
			}
			if !engine.Allow(appAdmin, AppDomain(1), decision.Permission) {
				t.Errorf("%s %s：应用管理员应能使用（%s）", row.Method, row.Path, decision.Permission)
			}
			if engine.Allow(platform, AppDomain(1), decision.Permission) {
				t.Errorf("%s %s：平台风控授权不应带出应用风控（%s）", row.Method, row.Path, decision.Permission)
			}
		case strings.HasPrefix(row.Path, "/api/admin/system/risk/"), strings.HasPrefix(row.Path, "/api/admin/system/risk-ops/"):
			platformCodes++
			if decision.AppScoped() {
				t.Errorf("%s %s：平台风控接口必须按平台作用域判定", row.Method, row.Path)
			}
			if engine.Allow(appAdmin, AppDomain(1), decision.Permission) {
				t.Errorf("%s %s：应用管理员不应能使用（%s）", row.Method, row.Path, decision.Permission)
			}
			if !engine.Allow([]string{RoleSubject(RolePlatformAdmin)}, PlatformDomain, decision.Permission) {
				t.Errorf("%s %s：平台管理员应能使用（%s）", row.Method, row.Path, decision.Permission)
			}
		}
	}
	if appCodes < 30 || platformCodes < 80 {
		t.Fatalf("应用级 %d 条、平台级 %d 条，路由快照不完整", appCodes, platformCodes)
	}
}

// 风控的每类动作单独授权：能看的改不了，能编辑的发布不了，能处置的动不了开关；旧的合并权限继续覆盖细分项。
func TestRiskPermissionsAreIndependent(t *testing.T) {
	t.Parallel()
	const sys, app = "/api/admin/system/risk", "/api/admin/apps/:appkey/risk"
	for _, c := range []struct {
		granted, method, path string
		want                  bool
	}{
		{"system:risk:scene:write", "PUT", sys + "/scenes/:key", true},
		{"system:risk:scene:write", "POST", sys + "/scenes/:key/publish", false},
		{"system:risk:scene:read", "POST", sys + "/scenes/:key/simulate", true},
		{"system:risk:geo:write", "POST", sys + "/geo/publish", false},
		{"system:risk:geo:write", "POST", sys + "/geo/rules/batch", true},
		{"system:risk:list:read", "POST", sys + "/lists/check", true},
		{"system:risk:list:read", "POST", sys + "/lists", false},
		{"system:risk:dispose", "PUT", sys + "/control", false},
		{"system:risk:read", "GET", sys + "/decisions", true},
		{"system:risk:read", "POST", sys + "/dispose", false},
		{"system:risk:write", "PUT", sys + "/control", true},
		{"system:risk_ops:manage", "POST", "/api/admin/system/risk-ops/purge", true},
		{"system:admin:manage", "POST", sys + "/scenes/:key/publish", true},
		{"app:user:write", "PUT", app + "/control", false},
		{"app:user:write", "POST", app + "/cases/:id/review", true},
		{"app:risk:list:write", "PUT", app + "/control", false},
		{"app:risk:switch", "PUT", app + "/control", true},
		{"app:risk:switch", "PUT", sys + "/control", false},
		{"app:risk:read", "GET", app + "/decisions/:id", false},
		{"app:user:risk:read", "GET", app + "/decisions/:id", true},
	} {
		engine := newTestEngine(t, []PolicyRule{allow(RoleSubject("r"), AnyDomain, c.granted)})
		decision, ok := ResolveRoute(c.method, c.path)
		if !ok {
			t.Errorf("%s %s 没有登记权限", c.method, c.path)
			continue
		}
		if got := engine.Allow([]string{RoleSubject("r")}, AppDomain(1), decision.Permission); got != c.want {
			t.Errorf("持有 %s 对 %s %s（%s）：%v，应为 %v", c.granted, c.method, c.path, decision.Permission, got, c.want)
		}
	}
}
