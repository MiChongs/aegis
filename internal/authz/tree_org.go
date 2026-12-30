package authz

// orgPermissionTree 组织架构的权限目录。
//
// 在平台上持有的权限点对全部组织生效；组织内的角色用的是同一批代码，只在本组织内生效。
// 接口本身不按权限点拦（见 openRoutes），两种来源由 OrgAccessControl 合并判定。
//
// 拆分前的写权限只有 org:write 一个大桶，持有它的授权继续覆盖拆出来的写权限。
// 只读项各自独立；持有任何一项组织权限的人都看得到组织本身（OrgAccessControl.PlatformPermissions）。
func orgPermissionTree() PermissionNode {
	item := func(code, name, legacy string, opts ...actionOpt) PermissionNode {
		return act(code, name, legacy, nil, opts...)
	}
	return dir("org", "组织架构", "building-2", ScopePlatform,
		menu("org.manage", "组织", "building-2", ScopePlatform,
			item(PermOrgRead, "查看所有组织", PermOrgRead),
			item("org:create", "创建顶级组织", "org:create"),
			item("org:suborg:write", "创建与移动下级组织", LegacyOrgWrite),
			item("org:profile:write", "修改资料", LegacyOrgWrite),
			item("org:rules:write", "修改组织规则", LegacyOrgWrite),
			item("org:status:write", "启用、停用与归档", LegacyOrgWrite, danger()),
			item("org:quota", "配额与有效期", LegacyOrgWrite),
			item("org:transfer", "转让所有权", LegacyOrgWrite, danger()),
			item("org:delete", "删除组织", LegacyOrgWrite, danger()),
		),
		menu("org.structure", "部门与岗位", "network", ScopePlatform,
			item(PermOrgDeptRead, "查看部门", PermOrgDeptRead),
			item("org:dept:write", "编辑部门", "org:dept:write"),
			item("org:dept:delete", "删除部门", LegacyOrgWrite, danger()),
			item("org:position:read", "查看岗位", "org:position:read"),
			item("org:position:write", "编辑岗位", LegacyOrgWrite),
		),
		menu("org.member", "成员", "users-2", ScopePlatform,
			item(PermOrgMemberRead, "查看成员", PermOrgMemberRead),
			item("org:member:write", "加入与编辑成员", "org:member:write"),
			item(PermOrgMemberInvite, "邀请成员", PermOrgMemberInvite),
			item("org:member:role", "调整成员角色", LegacyOrgWrite, danger()),
			item("org:member:remove", "移出成员", LegacyOrgWrite, danger()),
		),
		menu("org.role", "组织角色", "shield-check", ScopePlatform,
			item("org:role:read", "查看角色", "org:role:read"),
			item("org:role:write", "编辑角色", LegacyOrgWrite, danger()),
			item("org:role:grant", "授予与收回角色", LegacyOrgWrite, danger()),
		),
		menu("org.flow", "审批与协作", "check-circle", ScopePlatform,
			item("org:approval:read", "查看审批", "org:approval:read"),
			item("org:approval:manage", "管理审批流程", LegacyOrgWrite),
			item("org:collab:read", "查看协作组", "org:collab:read"),
			item("org:collab:write", "编辑协作组", LegacyOrgWrite),
		),
		menu("org.resource", "应用与数据", "blocks", ScopePlatform,
			item("org:app:read", "查看绑定的应用", "org:app:read"),
			item("org:app:bind", "绑定与解绑应用", LegacyOrgWrite),
			item("org:activity:read", "查看操作日志", "org:activity:read"),
			item("org:export", "导出组织架构", LegacyOrgWrite),
			item("org:import", "导入组织架构", LegacyOrgWrite, danger()),
		),
	)
}
