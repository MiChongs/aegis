package organization

import "slices"

// 部门范围权限的来源
const (
	ScopeRole       = "role"       // 限定部门的角色授予
	ScopeLeader     = "leader"     // 部门负责人
	ScopeDelegate   = "delegate"   // 负责人的代理
	ScopeCollab     = "collab"     // 协作组
	ScopeVisibility = "visibility" // 所在部门可见
)

// AccessScope 一组只在某些部门内生效的权限；部门已展开到子部门
type AccessScope struct {
	Source      string         `json:"source"`
	Label       string         `json:"label"`
	Permissions []string       `json:"permissions"`
	DeptUUIDs   []string       `json:"deptIds"`
	DeptIDs     map[int64]bool `json:"-"`
}

// Access 调用者在某个组织内的有效权限。
//
// 三层叠加：平台级（对全部组织生效）→ 全组织（内置角色与全组织授予的自定义角色）→ 部门范围。
// 前端按钮显隐与服务端判定读的是同一个对象。
type Access struct {
	OrgID               int64         `json:"-"`
	OrgUUID             string        `json:"orgId"`
	AdminID             int64         `json:"adminId"`
	IsSuperAdmin        bool          `json:"isSuperAdmin"`
	IsPlatform          bool          `json:"isPlatformAdmin"`
	PlatformPermissions []string      `json:"platformPermissions"`
	OrgRole             string        `json:"orgRole"`
	CustomRoles         []string      `json:"customRoles"`
	Permissions         []string      `json:"permissions"`
	Wide                []string      `json:"wide"`
	Scopes              []AccessScope `json:"scopes"`

	// RoleSources 全组织权限的来源（权限点 → 角色名），排查「为什么有这项权限」用
	RoleSources map[string][]string `json:"-"`
}

// Seal 由平台级、全组织与部门范围三部分算出并集，并保证列表字段非空
func (a *Access) Seal() *Access {
	wide := map[string]bool{}
	for _, p := range a.PlatformPermissions {
		wide[p] = true
	}
	for _, p := range a.Wide {
		wide[p] = true
	}
	a.Wide = ordered(wide)
	union := map[string]bool{}
	for p := range wide {
		union[p] = true
	}
	scopes := make([]AccessScope, 0, len(a.Scopes))
	for _, scope := range a.Scopes {
		if len(scope.DeptIDs) == 0 || len(scope.Permissions) == 0 {
			continue
		}
		for _, p := range scope.Permissions {
			union[p] = true
		}
		if scope.DeptUUIDs == nil {
			scope.DeptUUIDs = []string{}
		}
		scopes = append(scopes, scope)
	}
	a.Scopes = scopes
	a.Permissions = ordered(union)
	if a.PlatformPermissions == nil {
		a.PlatformPermissions = []string{}
	}
	if a.CustomRoles == nil {
		a.CustomRoles = []string{}
	}
	return a
}

func ordered(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for _, code := range PlatformPermissions() {
		if set[code] {
			out = append(out, code)
		}
	}
	return out
}

// Can 在任意范围内持有
func (a *Access) Can(permission string) bool {
	return a != nil && slices.Contains(a.Permissions, permission)
}

// CanWide 对整个组织持有
func (a *Access) CanWide(permission string) bool {
	return a != nil && slices.Contains(a.Wide, permission)
}

// CanPlatform 由平台级授权直接持有
func (a *Access) CanPlatform(permission string) bool {
	return a != nil && slices.Contains(a.PlatformPermissions, permission)
}

// CanDept 对某个部门持有
func (a *Access) CanDept(permission string, deptID int64) bool {
	if a.CanWide(permission) {
		return true
	}
	return a.scopedHas(permission, deptID)
}

func (a *Access) scopedHas(permission string, deptID int64) bool {
	if a == nil {
		return false
	}
	for _, scope := range a.Scopes {
		if scope.DeptIDs[deptID] && slices.Contains(scope.Permissions, permission) {
			return true
		}
	}
	return false
}

// CanAnyDept 对其中至少一个部门持有（改部门内资料这类影响面限于本部门的动作）
func (a *Access) CanAnyDept(permission string, deptIDs []int64) bool {
	return a.CanWide(permission) || slices.ContainsFunc(deptIDs, func(id int64) bool { return a.scopedHas(permission, id) })
}

// CanAllDepts 对全部部门都持有（停用、移除这类影响整个人的动作）；没有部门的人只有全组织权限管得到
func (a *Access) CanAllDepts(permission string, deptIDs []int64) bool {
	if a.CanWide(permission) {
		return true
	}
	return len(deptIDs) > 0 && !slices.ContainsFunc(deptIDs, func(id int64) bool { return !a.scopedHas(permission, id) })
}

// DeptFilter 列表查询用的部门范围：nil = 不限；空切片 = 一个部门也看不到
func (a *Access) DeptFilter(permission string) []int64 {
	if a.CanWide(permission) {
		return nil
	}
	seen := map[int64]bool{}
	for _, scope := range a.Scopes {
		if slices.Contains(scope.Permissions, permission) {
			for id := range scope.DeptIDs {
				seen[id] = true
			}
		}
	}
	out := make([]int64, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// IsMember 是否为在职成员
func (a *Access) IsMember() bool { return a != nil && a.OrgRole != "" }

// MissingFrom 列出 permissions 里自己没有全组织持有的部分：授予、建角色时不得超出自己
func (a *Access) MissingFrom(permissions []string) []string {
	var out []string
	for _, p := range permissions {
		if !a.CanWide(p) {
			out = append(out, p)
		}
	}
	return out
}

// MemberAccessItem 某项权限的来源
type MemberAccessItem struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Group   string   `json:"group"`
	Wide    bool     `json:"wide"`
	Sources []string `json:"sources"`
}

// MemberAccess 「这个人为什么有 / 没有这些权限」
type MemberAccess struct {
	Member *Member            `json:"member"`
	Access *Access            `json:"access"`
	Items  []MemberAccessItem `json:"items"`
}

// ExplainAccess 按权限目录逐项列出来源
func ExplainAccess(a *Access) []MemberAccessItem {
	items := make([]MemberAccessItem, 0, len(allPermissions))
	for _, group := range permissionCatalog {
		for _, perm := range group.Permissions {
			item := MemberAccessItem{Code: perm.Code, Name: perm.Name, Group: group.Name, Wide: a.CanWide(perm.Code), Sources: []string{}}
			if a.IsSuperAdmin {
				item.Sources = append(item.Sources, "超级管理员")
			} else if a.CanPlatform(perm.Code) {
				item.Sources = append(item.Sources, "平台授权")
			}
			item.Sources = append(item.Sources, a.RoleSources[perm.Code]...)
			for _, scope := range a.Scopes {
				if slices.Contains(scope.Permissions, perm.Code) {
					item.Sources = append(item.Sources, scope.Label)
				}
			}
			items = append(items, item)
		}
	}
	return items
}
