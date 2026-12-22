package service

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"aegis/internal/authz"
	admindomain "aegis/internal/domain/admin"
	orgdomain "aegis/internal/domain/organization"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// OrgAccessControl 组织域权限判定。
//
// 判定走 internal/authz 的同一个引擎，靠域（org:N）与主体前缀（orgrole:）区分：
//
//	组织内置角色  sub = orgrole:<key>           dom = *
//	自定义角色    sub = orgrole:<orgID>:<key>   dom = org:N
//
// 「谁有哪个角色、负责哪个部门」每次请求现查，撤销立即生效；
// 「角色有哪些权限」随引擎内存里的策略走，展开结果按主体集缓存，策略重载时整体作废。
type OrgAccessControl struct {
	log   *zap.Logger
	pg    *pgrepo.Repository
	admin *AdminService
	authz *authz.Engine
	// cache 换代而不是清空：正在展开的请求写进的是旧的那一份，不会把旧结果留给新一代
	cache atomic.Pointer[sync.Map]
}

// NewOrgAccessControl 创建组织权限判定器
func NewOrgAccessControl(log *zap.Logger, pg *pgrepo.Repository, admin *AdminService, engine *authz.Engine) (*OrgAccessControl, error) {
	if log == nil {
		log = zap.NewNop()
	}
	c := &OrgAccessControl{log: log, pg: pg, admin: admin, authz: engine}
	c.cache.Store(&sync.Map{})
	if engine != nil {
		engine.OnReload(func() { c.cache.Store(&sync.Map{}) })
	}
	return c, nil
}

// OrgBuiltinPolicies 组织内置角色的策略（对所有组织通用，域取 *），启动时整组重刷。
func OrgBuiltinPolicies() []authz.PolicyRule {
	rules := make([]authz.PolicyRule, 0, 64)
	for roleKey, permissions := range orgdomain.BuiltinRolePermissions() {
		subject := authz.OrgRoleSubject(roleKey)
		for _, permission := range permissions {
			rules = append(rules, authz.PolicyRule{
				PType:  "p",
				Values: []string{subject, authz.AnyDomain, permission, authz.EffectAllow},
				Source: authz.SourceBuiltin,
				Owner:  subject,
			})
		}
	}
	return rules
}

// Reload 让策略表与库里的自定义角色一致：只写有差异的，清掉已经不存在的
func (c *OrgAccessControl) Reload(ctx context.Context) error {
	if c == nil || c.pg == nil {
		return nil
	}
	roles, err := c.pg.Org().AllRoles(ctx)
	if err != nil {
		return err
	}
	return c.reconcile(ctx, roles, 0)
}

// SyncOrg 只对账一个组织的角色，角色增删改、复制组织、删除组织之后调用
func (c *OrgAccessControl) SyncOrg(ctx context.Context, orgID int64) error {
	if c == nil || c.pg == nil {
		return nil
	}
	roles, err := c.pg.Org().ListRoles(ctx, orgID)
	if err != nil {
		return err
	}
	return c.reconcile(ctx, roles, orgID)
}

func (c *OrgAccessControl) reconcile(ctx context.Context, roles []orgdomain.Role, onlyOrg int64) error {
	current := map[string][]string{}
	for _, row := range c.authz.Policies() {
		if len(row) < 4 {
			continue
		}
		orgID, ok := customRoleOrg(row[0])
		if !ok || (onlyOrg > 0 && orgID != onlyOrg) || row[3] != authz.EffectAllow {
			continue
		}
		current[row[0]] = append(current[row[0]], row[2])
	}
	changed := 0
	for _, role := range roles {
		subject := authz.OrgCustomRoleSubject(role.OrgID, role.RoleKey)
		have := current[subject]
		delete(current, subject)
		want := slices.Clone(role.Permissions)
		slices.Sort(want)
		slices.Sort(have)
		if slices.Equal(slices.Compact(want), slices.Compact(have)) {
			continue
		}
		if err := c.authz.SetRolePolicy(ctx, authz.SourceOrg, subject, authz.RolePolicy{Allow: role.Permissions, Domain: authz.OrgDomain(role.OrgID)}, nil); err != nil {
			return err
		}
		changed++
	}
	for subject := range current {
		if err := c.authz.RemoveRolePolicy(ctx, authz.SourceOrg, subject); err != nil {
			return err
		}
		changed++
	}
	if changed > 0 {
		c.log.Info("组织角色策略已同步", zap.Int("changed", changed), zap.Int("roles", len(roles)))
	}
	return nil
}

// customRoleOrg 从 orgrole:<orgID>:<key> 里取出组织；内置角色 orgrole:<key> 返回 false
func customRoleOrg(subject string) (int64, bool) {
	rest, ok := strings.CutPrefix(subject, authz.OrgRoleSubject(""))
	if !ok {
		return 0, false
	}
	id, _, ok := strings.Cut(rest, ":")
	if !ok {
		return 0, false
	}
	orgID, err := strconv.ParseInt(id, 10, 64)
	return orgID, err == nil
}

// expand 主体集在域里的权限，结果缓存到下次策略重载
func (c *OrgAccessControl) expand(domain string, subjects ...string) []string {
	cache := c.cache.Load()
	key := domain + "|" + strings.Join(subjects, "|")
	if v, ok := cache.Load(key); ok {
		return v.([]string)
	}
	perms := c.authz.PermissionsFor(subjects, domain, orgdomain.AllPermissions())
	cache.Store(key, perms)
	return perms
}

// PlatformPermissions 平台级授权带来的组织权限，对全部组织生效
func (c *OrgAccessControl) PlatformPermissions(ctx context.Context, access *admindomain.AccessContext) []string {
	if access == nil || c.admin == nil {
		return []string{}
	}
	snapshot := c.admin.EffectivePermissions(ctx, access)
	all := orgdomain.PlatformPermissions()
	if snapshot.All {
		return keyAllowed(access, all)
	}
	held := slices.DeleteFunc(all, func(code string) bool { return !slices.Contains(snapshot.Global, code) })
	// 能查看部门或修改组织的人必然看得到组织本身；只有「创建顶级组织」的人不因此看到别人的组织
	if !slices.Contains(held, orgdomain.PermOrgRead) && slices.ContainsFunc(held, func(code string) bool { return code != orgdomain.PermOrgCreate }) {
		held = append([]string{orgdomain.PermOrgRead}, held...)
	}
	return keyAllowed(access, held)
}

// keyAllowed 叠加 MCP 密钥的范围：密钥能做的恒为「签发人的权限 ∩ 密钥范围」
func keyAllowed(access *admindomain.AccessContext, perms []string) []string {
	if access.MCPKey == nil {
		return perms
	}
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		if access.MCPKey.AllowsPermission(p) && (!access.MCPKey.ReadOnly || strings.HasSuffix(p, ":read") || p == orgdomain.PermExport) {
			out = append(out, p)
		}
	}
	return out
}

// Resolve 解析管理员在组织内的有效权限。
//
// 三层来源叠加：平台级授权 → 组织角色（内置 + 全组织授予的自定义）→ 部门范围
// （限定部门的授予、负责人、代理人、协作组、成员可见范围）。
func (c *OrgAccessControl) Resolve(ctx context.Context, access *admindomain.AccessContext, org *pgrepo.OrgCore) (*orgdomain.Access, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	facts, err := c.pg.Org().AccessFacts(ctx, org.ID, access.AdminID)
	if err != nil {
		return nil, err
	}
	out := &orgdomain.Access{
		OrgID: org.ID, OrgUUID: org.UUID, AdminID: access.AdminID, IsSuperAdmin: access.IsSuperAdmin,
		OrgRole: facts.OrgRole, CustomRoles: []string{}, RoleSources: map[string][]string{},
	}
	out.PlatformPermissions = c.PlatformPermissions(ctx, access)
	out.IsPlatform = len(out.PlatformPermissions) > 0

	domain, self := authz.OrgDomain(org.ID), authz.AdminSubject(access.AdminID)
	subjects := []string{self}
	limited := false // 成员与访客只看得到自己所在的部门
	if facts.OrgRole != "" {
		limited = org.Rules.MemberVisibility == "dept" && orgdomain.RoleLevel(facts.OrgRole) <= orgdomain.RoleLevel(orgdomain.RoleMember)
		builtin := c.expand(domain, self, authz.OrgRoleSubject(facts.OrgRole))
		for _, p := range builtin {
			if limited && orgdomain.IsScopable(p) {
				continue
			}
			out.Wide = append(out.Wide, p)
			out.RoleSources[p] = append(out.RoleSources[p], orgdomain.RoleName(facts.OrgRole))
		}
	} else {
		out.Wide = append(out.Wide, c.expand(domain, self)...)
	}
	for _, grant := range facts.Grants {
		if !slices.Contains(out.CustomRoles, grant.RoleName) {
			out.CustomRoles = append(out.CustomRoles, grant.RoleName)
		}
		if grant.ScopeDeptID == nil && facts.OrgRole != "" {
			subject := authz.OrgCustomRoleSubject(org.ID, grant.RoleKey)
			subjects = append(subjects, subject)
			for _, p := range c.expand(domain, self, subject) {
				out.RoleSources[p] = append(out.RoleSources[p], "角色「"+grant.RoleName+"」")
			}
		}
	}
	if len(subjects) > 1 {
		out.Wide = append(out.Wide, c.expand(domain, subjects...)...)
	}
	if facts.OrgRole != "" {
		out.Scopes = c.scopes(org, facts, domain, self, limited)
	}
	out.Wide = keyAllowed(access, out.Wide)
	for i := range out.Scopes {
		out.Scopes[i].Permissions = keyAllowed(access, out.Scopes[i].Permissions)
	}
	return out.Seal(), nil
}

// scopes 把部门范围的事实换成权限；停职与已离开的成员走不到这里
func (c *OrgAccessControl) scopes(org *pgrepo.OrgCore, facts *pgrepo.OrgAccessFacts, domain, self string, limited bool) []orgdomain.AccessScope {
	allowed := func(perms []string) []string { // 只留可限定部门的，并让对本人的显式拒绝压过来
		out := make([]string, 0, len(perms))
		for _, p := range perms {
			if orgdomain.IsScopable(p) && c.authz.Decide([]string{self}, domain, p).Effect != authz.EffectDeny {
				out = append(out, p)
			}
		}
		return out
	}
	byRoot := map[int64]pgrepo.OrgScopeFact{}
	out := make([]orgdomain.AccessScope, 0, len(facts.Scopes))
	add := func(source, label string, perms []string, fact pgrepo.OrgScopeFact) {
		out = append(out, orgdomain.AccessScope{Source: source, Label: label, Permissions: perms, DeptIDs: fact.DeptIDs, DeptUUIDs: fact.DeptUUIDs})
	}
	for _, fact := range facts.Scopes {
		switch fact.Kind {
		case orgdomain.ScopeRole:
			byRoot[fact.RootID] = fact
		case orgdomain.ScopeLeader:
			if org.Rules.LeaderManage {
				add(fact.Kind, "「"+fact.Name+"」负责人", allowed(orgdomain.LeaderPermissions()), fact)
			}
		case orgdomain.ScopeDelegate:
			if org.Rules.LeaderManage {
				add(fact.Kind, "「"+fact.Name+"」代理负责人", allowed(orgdomain.LeaderPermissions()), fact)
			}
		case orgdomain.ScopeCollab:
			add(fact.Kind, "协作组「"+fact.Name+"」", allowed(fact.Permissions), fact)
		case orgdomain.ScopeVisibility:
			if limited {
				add(fact.Kind, "所在部门「"+fact.Name+"」", allowed(c.expand(domain, self, authz.OrgRoleSubject(facts.OrgRole))), fact)
			}
		}
	}
	for _, grant := range facts.Grants {
		if grant.ScopeDeptID == nil {
			continue
		}
		perms := c.expand(domain, self, authz.OrgCustomRoleSubject(org.ID, grant.RoleKey))
		add(orgdomain.ScopeRole, "角色「"+grant.RoleName+"」· "+grant.ScopeName, allowed(perms), byRoot[*grant.ScopeDeptID])
	}
	return out
}

// denyOrg 说清缺哪一项权限的 403
func denyOrg(access *orgdomain.Access, permission string) error {
	if !access.IsMember() && !access.IsPlatform {
		return apperrors.New(40394, http.StatusForbidden, "你不是该组织的成员")
	}
	return apperrors.New(40395, http.StatusForbidden, "缺少权限「"+orgdomain.PermissionName(permission)+"」（"+permission+"）")
}

// actingLevel 操作他人时的层级。持有权限却没有高位角色的人（自定义角色、部门负责人）
// 按介于主管与成员之间算：管得到普通成员，管不到主管。
func actingLevel(access *orgdomain.Access) int {
	return max(orgdomain.RoleLevel(access.OrgRole), 50)
}

// checkTarget 能否对目标成员做 permission 这件事
func checkTarget(access *orgdomain.Access, permission string, targetID int64, targetRole string) error {
	if targetRole == orgdomain.RoleOwner {
		return apperrors.New(40397, http.StatusForbidden, "不能操作组织所有者")
	}
	if access.CanPlatform(permission) {
		return nil
	}
	if targetID == access.AdminID {
		return apperrors.New(40398, http.StatusForbidden, "不能对自己进行这项操作")
	}
	if orgdomain.RoleLevel(targetRole) >= actingLevel(access) {
		return apperrors.New(40398, http.StatusForbidden, "不能操作与自己同级或更高级别的成员")
	}
	return nil
}

// checkAssignRole 能否把别人设为 role
func checkAssignRole(access *orgdomain.Access, role string) error {
	if !orgdomain.IsValidRole(role) {
		return apperrors.New(40063, http.StatusBadRequest, "组织角色取值无效")
	}
	if role == orgdomain.RoleOwner {
		return apperrors.New(40049, http.StatusBadRequest, "所有者只能通过转让产生")
	}
	if role == orgdomain.RoleMember || role == orgdomain.RoleViewer || access.CanPlatform(orgdomain.PermMemberRole) {
		return nil
	}
	if !access.CanWide(orgdomain.PermMemberRole) {
		return denyOrg(access, orgdomain.PermMemberRole)
	}
	if orgdomain.RoleLevel(role) >= actingLevel(access) {
		return apperrors.New(40396, http.StatusForbidden, "不能授予与自己同级或更高的角色")
	}
	return nil
}

// permAppInfoEdit 绑定应用要求对它有编辑权限
const permAppInfoEdit = "app:info:edit"

// editableApps 有编辑权限的应用；nil 表示不限
func (c *OrgAccessControl) editableApps(ctx context.Context, access *admindomain.AccessContext, all bool) []int64 {
	if all {
		return nil
	}
	snapshot := c.admin.EffectivePermissions(ctx, access)
	if snapshot.All || slices.Contains(snapshot.AnyApp, permAppInfoEdit) {
		return nil
	}
	out := []int64{}
	for id, perms := range snapshot.Apps {
		if appID, err := strconv.ParseInt(id, 10, 64); err == nil && slices.Contains(perms, permAppInfoEdit) {
			out = append(out, appID)
		}
	}
	return out
}

// Explain 按权限点列出某人在组织里的权限来源；platform 是他自己的平台授权上下文
func (c *OrgAccessControl) Explain(ctx context.Context, org *pgrepo.OrgCore, adminID int64) (*orgdomain.Access, error) {
	access, err := c.admin.AccessForAdmin(ctx, adminID)
	if err != nil {
		return nil, err
	}
	return c.Resolve(ctx, access, org)
}
