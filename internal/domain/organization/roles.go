package organization

import "slices"

// 组织内置角色。层级自高到低，高位角色天然覆盖低位角色的权限集。
const (
	RoleOwner   = "owner"   // 所有者：组织的唯一主人，可转让、可删组织
	RoleAdmin   = "admin"   // 管理员：除删组织 / 转让外的全部权限
	RoleManager = "manager" // 主管：管人管部门，不碰组织设置与角色
	RoleMember  = "member"  // 普通成员：只读 + 参与协作
	RoleViewer  = "viewer"  // 访客：只读
)

// 组织级权限点。
//
// 同一批代码在两处生效：组织角色在自己的组织里持有它们；平台角色持有时对**全部组织**生效。
// PermOrgCreate 与 PermOrgQuota 只有平台级，组织角色持有不了。
const (
	PermOrgRead         = "org:read"
	PermOrgProfileWrite = "org:profile:write"
	PermOrgRulesWrite   = "org:rules:write"
	PermOrgSuborgWrite  = "org:suborg:write"
	PermOrgStatusWrite  = "org:status:write"
	PermOrgDelete       = "org:delete"
	PermOrgTransfer     = "org:transfer"

	PermDeptRead   = "org:dept:read"
	PermDeptWrite  = "org:dept:write"
	PermDeptDelete = "org:dept:delete"

	PermMemberRead   = "org:member:read"
	PermMemberWrite  = "org:member:write"
	PermMemberInvite = "org:member:invite"
	PermMemberRemove = "org:member:remove"
	PermMemberRole   = "org:member:role"

	PermPositionRead  = "org:position:read"
	PermPositionWrite = "org:position:write"

	PermRoleRead  = "org:role:read"
	PermRoleWrite = "org:role:write"
	PermRoleGrant = "org:role:grant"

	PermAppRead = "org:app:read"
	PermAppBind = "org:app:bind"

	PermCollabRead  = "org:collab:read"
	PermCollabWrite = "org:collab:write"

	PermApprovalRead   = "org:approval:read"
	PermApprovalManage = "org:approval:manage"

	PermImport       = "org:import"
	PermExport       = "org:export"
	PermActivityRead = "org:activity:read"

	// 以下两项只有平台级
	PermOrgCreate = "org:create" // 创建顶级组织
	PermOrgQuota  = "org:quota"  // 配额与有效期
)

// PermissionGroup 权限分组（控制台展示用）
type PermissionGroup struct {
	Key         string           `json:"key"`
	Name        string           `json:"name"`
	Permissions []PermissionItem `json:"permissions"`
}

// PermissionItem 单个权限点
type PermissionItem struct {
	Code string `json:"code"`
	Name string `json:"name"`
	// Scopable 能否限定在部门范围内生效
	Scopable bool `json:"scopable"`
	Danger   bool `json:"danger"`
}

// permissionCatalog 组织权限目录的单一事实源：校验、展开、控制台勾选树都从这里来。
var permissionCatalog = []PermissionGroup{
	{Key: "org", Name: "组织", Permissions: []PermissionItem{
		{Code: PermOrgRead, Name: "查看组织资料"},
		{Code: PermOrgProfileWrite, Name: "修改组织资料"},
		{Code: PermOrgRulesWrite, Name: "修改组织规则"},
		{Code: PermOrgSuborgWrite, Name: "管理下级组织"},
		{Code: PermOrgStatusWrite, Name: "停用、恢复与归档", Danger: true},
		{Code: PermOrgTransfer, Name: "转让所有权", Danger: true},
		{Code: PermOrgDelete, Name: "删除组织", Danger: true},
	}},
	{Key: "dept", Name: "部门", Permissions: []PermissionItem{
		{Code: PermDeptRead, Name: "查看部门", Scopable: true},
		{Code: PermDeptWrite, Name: "创建与修改部门", Scopable: true},
		{Code: PermDeptDelete, Name: "删除与合并部门", Scopable: true, Danger: true},
	}},
	{Key: "member", Name: "成员", Permissions: []PermissionItem{
		{Code: PermMemberRead, Name: "查看成员", Scopable: true},
		{Code: PermMemberWrite, Name: "添加与修改成员", Scopable: true},
		{Code: PermMemberInvite, Name: "邀请成员", Scopable: true},
		{Code: PermMemberRemove, Name: "移除成员", Scopable: true, Danger: true},
		{Code: PermMemberRole, Name: "调整组织角色", Scopable: true, Danger: true},
	}},
	{Key: "position", Name: "岗位", Permissions: []PermissionItem{
		{Code: PermPositionRead, Name: "查看岗位"},
		{Code: PermPositionWrite, Name: "管理岗位"},
	}},
	{Key: "role", Name: "角色权限", Permissions: []PermissionItem{
		{Code: PermRoleRead, Name: "查看角色"},
		{Code: PermRoleWrite, Name: "管理自定义角色", Danger: true},
		{Code: PermRoleGrant, Name: "授予与收回角色", Danger: true},
	}},
	{Key: "app", Name: "应用资源", Permissions: []PermissionItem{
		{Code: PermAppRead, Name: "查看绑定应用"},
		{Code: PermAppBind, Name: "绑定与解绑应用"},
	}},
	{Key: "collab", Name: "协作组", Permissions: []PermissionItem{
		{Code: PermCollabRead, Name: "查看协作组"},
		{Code: PermCollabWrite, Name: "管理协作组"},
	}},
	{Key: "approval", Name: "审批", Permissions: []PermissionItem{
		{Code: PermApprovalRead, Name: "查看审批"},
		{Code: PermApprovalManage, Name: "配置流程与转交"},
	}},
	{Key: "data", Name: "数据", Permissions: []PermissionItem{
		{Code: PermImport, Name: "导入组织架构"},
		{Code: PermExport, Name: "导出组织架构"},
		{Code: PermActivityRead, Name: "查看操作日志"},
	}},
}

var (
	allPermissions      []string
	scopablePermissions = map[string]bool{}
	permissionNames     = map[string]string{}
)

func init() {
	for _, group := range permissionCatalog {
		for _, item := range group.Permissions {
			allPermissions = append(allPermissions, item.Code)
			permissionNames[item.Code] = item.Name
			if item.Scopable {
				scopablePermissions[item.Code] = true
			}
		}
	}
}

// PermissionCatalog 权限目录，前端据此渲染勾选树 —— 新增权限点只改这里
func PermissionCatalog() []PermissionGroup { return permissionCatalog }

// AllPermissions 组织内可以持有的全部权限点，顺序即目录顺序
func AllPermissions() []string { return slices.Clone(allPermissions) }

// PlatformPermissions 平台级可持有的全部组织权限点
func PlatformPermissions() []string {
	return append(AllPermissions(), PermOrgCreate, PermOrgQuota)
}

// IsScopable 权限点能否限定在部门范围内生效
func IsScopable(code string) bool { return scopablePermissions[code] }

// PermissionName 权限点中文名，未知代码原样返回
func PermissionName(code string) string {
	if name, ok := permissionNames[code]; ok {
		return name
	}
	switch code {
	case PermOrgCreate:
		return "创建顶级组织"
	case PermOrgQuota:
		return "配额与有效期"
	}
	return code
}

// NormalizePermissions 去重并按目录顺序排列；unknown 是目录里没有的代码
func NormalizePermissions(codes []string) (valid, unknown []string) {
	want := make(map[string]bool, len(codes))
	for _, code := range codes {
		if _, ok := permissionNames[code]; !ok {
			unknown = append(unknown, code)
			continue
		}
		want[code] = true
	}
	valid = make([]string, 0, len(want))
	for _, code := range allPermissions {
		if want[code] {
			valid = append(valid, code)
		}
	}
	return valid, unknown
}

// LeaderPermissions 部门负责人（及代理人、岗位代管）在所辖子树内自动拥有的权限
func LeaderPermissions() []string {
	return []string{PermDeptRead, PermDeptWrite, PermMemberRead, PermMemberWrite, PermMemberInvite}
}

// BuiltinRolePermissions 内置角色的权限集。
//
// owner 用通配 "*"：它是组织的主人，任何后续新增的权限点都应自动归它，
// 逐条枚举必然在下次加权限点时漏掉。
func BuiltinRolePermissions() map[string][]string {
	admin := slices.DeleteFunc(AllPermissions(), func(code string) bool {
		return code == PermOrgDelete || code == PermOrgTransfer
	})
	return map[string][]string{
		RoleOwner: {"*"},
		RoleAdmin: admin,
		RoleManager: {
			PermOrgRead,
			PermDeptRead, PermDeptWrite, PermDeptDelete,
			PermMemberRead, PermMemberWrite, PermMemberInvite, PermMemberRemove,
			PermPositionRead, PermRoleRead, PermAppRead,
			PermCollabRead, PermCollabWrite,
			PermApprovalRead, PermExport, PermActivityRead,
		},
		RoleMember: {
			PermOrgRead, PermDeptRead, PermMemberRead, PermPositionRead, PermAppRead, PermCollabRead,
		},
		RoleViewer: {
			PermOrgRead, PermDeptRead, PermMemberRead,
		},
	}
}

// RolePreset 新建自定义角色时可选的起点
type RolePreset struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// RolePresets 预设角色
func RolePresets() []RolePreset {
	return []RolePreset{
		{Key: "hr", Name: "人事专员", Description: "管理成员、岗位与邀请", Permissions: []string{
			PermOrgRead, PermDeptRead, PermDeptWrite, PermMemberRead, PermMemberWrite, PermMemberInvite, PermMemberRemove,
			PermPositionRead, PermPositionWrite, PermApprovalRead, PermImport, PermExport}},
		{Key: "dept_admin", Name: "部门管理员", Description: "适合授予到某个部门，管理其下的部门与成员", Permissions: []string{
			PermDeptRead, PermDeptWrite, PermDeptDelete, PermMemberRead, PermMemberWrite, PermMemberInvite, PermMemberRemove}},
		{Key: "recruiter", Name: "招聘专员", Description: "查看成员并发起邀请", Permissions: []string{
			PermOrgRead, PermDeptRead, PermMemberRead, PermMemberInvite, PermPositionRead}},
		{Key: "app_manager", Name: "应用管理员", Description: "管理组织绑定的应用", Permissions: []string{
			PermOrgRead, PermAppRead, PermAppBind}},
		{Key: "auditor", Name: "审计员", Description: "只读查看全部内容与操作日志", Permissions: []string{
			PermOrgRead, PermDeptRead, PermMemberRead, PermPositionRead, PermRoleRead, PermAppRead,
			PermCollabRead, PermApprovalRead, PermExport, PermActivityRead}},
	}
}

// BuiltinRoleMeta 内置角色的展示信息
type BuiltinRoleMeta struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Level       int    `json:"level"`
}

// BuiltinRoles 内置角色定义（按层级从高到低）
func BuiltinRoles() []BuiltinRoleMeta {
	return []BuiltinRoleMeta{
		{Key: RoleOwner, Name: "所有者", Description: "组织的唯一主人，拥有全部权限", Level: 100},
		{Key: RoleAdmin, Name: "管理员", Description: "除转让与删除组织外的全部权限", Level: 80},
		{Key: RoleManager, Name: "主管", Description: "管理全部部门与成员，不涉及组织设置与角色授权", Level: 60},
		{Key: RoleMember, Name: "成员", Description: "查看组织架构并参与协作", Level: 40},
		{Key: RoleViewer, Name: "访客", Description: "只读查看组织架构", Level: 20},
	}
}

// RoleLevel 返回角色权重，未知角色为 0
func RoleLevel(role string) int {
	for _, meta := range BuiltinRoles() {
		if meta.Key == role {
			return meta.Level
		}
	}
	return 0
}

// RoleName 内置角色中文名
func RoleName(role string) string {
	for _, meta := range BuiltinRoles() {
		if meta.Key == role {
			return meta.Name
		}
	}
	if role == "" {
		return "非成员"
	}
	return role
}

// IsValidRole 是否为合法的内置组织角色
func IsValidRole(role string) bool { return RoleLevel(role) > 0 }

// Option 枚举项
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

var (
	OrgKinds           = []Option{{"enterprise", "企业"}, {"subsidiary", "子公司"}, {"branch", "分支机构"}, {"team", "团队"}, {"partner", "合作伙伴"}}
	DeptKinds          = []Option{{"department", "部门"}, {"team", "小组"}, {"group", "项目组"}, {"virtual", "虚拟部门"}}
	OrgStatuses        = []Option{{"active", "正常"}, {"suspended", "已停用"}, {"archived", "已归档"}, {"expired", "已到期"}}
	DeptStatuses       = []Option{{"active", "启用"}, {"disabled", "停用"}}
	MemberStatuses     = []Option{{"active", "在职"}, {"suspended", "停用"}, {"left", "已离开"}}
	InvitationStatuses = []Option{{"pending", "待处理"}, {"accepted", "已接受"}, {"rejected", "已拒绝"}, {"expired", "已过期"}, {"cancelled", "已撤回"}}
	ApprovalTriggers   = []Option{{TriggerMemberJoin, "成员加入"}, {TriggerMemberLeave, "成员离开"}, {TriggerDeptCreate, "新建部门"},
		{TriggerDeptDelete, "删除部门"}, {TriggerRoleChange, "角色变更"}, {TriggerAppBind, "绑定应用"}}
	ApprovalStatuses = []Option{{"pending", "审批中"}, {"approved", "已通过"}, {"rejected", "已驳回"}, {"cancelled", "已撤回"}}
	ApproverTypes    = []Option{{ApproverLeader, "部门负责人"}, {ApproverPosition, "指定岗位"}, {ApproverAdmin, "指定成员"}, {ApproverOrgRole, "组织角色"}}
	DeleteStrategies = []Option{{"restrict", "仅删除空部门"}, {"reparent", "子部门与成员上移一级"}, {"cascade", "连同子部门一起删除"}}
)

// HasOption 取值是否在枚举里
func HasOption(options []Option, value string) bool {
	return slices.ContainsFunc(options, func(o Option) bool { return o.Value == value })
}

// OptionLabel 枚举中文名，未知取值原样返回
func OptionLabel(options []Option, value string) string {
	for _, o := range options {
		if o.Value == value {
			return o.Label
		}
	}
	return value
}

// 操作日志动作。写日志只用这些常量，控制台的筛选项由 ActivityActions 下发。
const (
	ActOrgCreate       = "org.create"
	ActOrgUpdate       = "org.update"
	ActOrgRules        = "org.rules"
	ActOrgQuota        = "org.quota"
	ActOrgStatus       = "org.status"
	ActOrgMove         = "org.move"
	ActOrgTransfer     = "org.transfer"
	ActDeptCreate      = "dept.create"
	ActDeptUpdate      = "dept.update"
	ActDeptMove        = "dept.move"
	ActDeptMerge       = "dept.merge"
	ActDeptDelete      = "dept.delete"
	ActMemberAdd       = "member.add"
	ActMemberUpdate    = "member.update"
	ActMemberRole      = "member.role"
	ActMemberRemove    = "member.remove"
	ActMemberDept      = "member.dept"
	ActInviteSend      = "invite.send"
	ActInviteCancel    = "invite.cancel"
	ActInviteResend    = "invite.resend"
	ActInviteRespond   = "invite.respond"
	ActPositionCreate  = "position.create"
	ActPositionUpdate  = "position.update"
	ActPositionDelete  = "position.delete"
	ActRoleCreate      = "role.create"
	ActRoleUpdate      = "role.update"
	ActRoleDelete      = "role.delete"
	ActRoleGrant       = "role.grant"
	ActRoleRevoke      = "role.revoke"
	ActAppBind         = "app.bind"
	ActAppUnbind       = "app.unbind"
	ActCollabSave      = "collab.save"
	ActCollabDelete    = "collab.delete"
	ActChainSave       = "approval.chain.save"
	ActChainDelete     = "approval.chain.delete"
	ActApprovalSubmit  = "approval.submit"
	ActApprovalDecide  = "approval.decide"
	ActApprovalAssign  = "approval.reassign"
	ActApprovalExecute = "approval.execute"
	ActDataImport      = "data.import"
	ActDataExport      = "data.export"
)

// ActivityActions 操作日志的动作目录
var ActivityActions = []Option{
	{ActOrgCreate, "创建组织"}, {ActOrgUpdate, "修改资料"}, {ActOrgRules, "修改规则"}, {ActOrgQuota, "调整配额"},
	{ActOrgStatus, "变更状态"}, {ActOrgMove, "调整上级"}, {ActOrgTransfer, "转让所有权"},
	{ActDeptCreate, "新建部门"}, {ActDeptUpdate, "修改部门"}, {ActDeptMove, "移动部门"}, {ActDeptMerge, "合并部门"}, {ActDeptDelete, "删除部门"},
	{ActMemberAdd, "添加成员"}, {ActMemberUpdate, "修改成员"}, {ActMemberRole, "调整角色"}, {ActMemberRemove, "移除成员"}, {ActMemberDept, "调整部门"},
	{ActInviteSend, "发出邀请"}, {ActInviteCancel, "撤回邀请"}, {ActInviteResend, "重发邀请"}, {ActInviteRespond, "答复邀请"},
	{ActPositionCreate, "新建岗位"}, {ActPositionUpdate, "修改岗位"}, {ActPositionDelete, "删除岗位"},
	{ActRoleCreate, "新建角色"}, {ActRoleUpdate, "修改角色"}, {ActRoleDelete, "删除角色"}, {ActRoleGrant, "授予角色"}, {ActRoleRevoke, "收回角色"},
	{ActAppBind, "绑定应用"}, {ActAppUnbind, "解绑应用"}, {ActCollabSave, "保存协作组"}, {ActCollabDelete, "删除协作组"},
	{ActChainSave, "保存审批流程"}, {ActChainDelete, "删除审批流程"}, {ActApprovalSubmit, "提交审批"}, {ActApprovalDecide, "处理审批"},
	{ActApprovalAssign, "转交审批"}, {ActApprovalExecute, "执行审批"}, {ActDataImport, "导入架构"}, {ActDataExport, "导出架构"},
}
