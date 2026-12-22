package httptransport

import (
	"github.com/gin-gonic/gin"
)

// 组织架构 /api/admin/system/organizations/*。
//
// 本文件只做路由注册，由 NewRouter 按原顺序调用；分组规则见 route_groups.go。

// registerOrgRoutes 注册组织架构。
//
// 收的是**已经配好中间件的** adminSystem 组而不是 *gin.Engine：
// 重新建一个同路径的组会另起一条中间件链，鉴权与审计就都对不上了。
func registerOrgRoutes(adminSystem *gin.RouterGroup, h *Handler) {
	// 实体一律用 UUID 定位，且都挂在 /organizations/:orgId 之下：
	// 归属由路径携带，服务层据此判断「这个部门是不是你家的」。
	adminSystem.GET("/org-metadata", h.OrgMetadata)
	adminSystem.GET("/organizations/summary", h.OrganizationSummary)
	adminSystem.GET("/organizations", h.ListOrganizations)
	adminSystem.POST("/organizations", h.CreateOrganization)
	adminSystem.GET("/organizations/tree", h.OrganizationTree)
	adminSystem.POST("/organizations/batch-status", h.BatchOrganizationStatus)
	adminSystem.GET("/organizations/:orgId", h.GetOrganization)
	adminSystem.PUT("/organizations/:orgId", h.UpdateOrganization)
	adminSystem.DELETE("/organizations/:orgId", h.DeleteOrganization)
	adminSystem.POST("/organizations/:orgId/status", h.SetOrganizationStatus)
	adminSystem.POST("/organizations/:orgId/move", h.MoveOrganization)
	adminSystem.POST("/organizations/:orgId/transfer", h.TransferOrganization)
	adminSystem.PUT("/organizations/:orgId/quota", h.UpdateOrganizationQuota)
	adminSystem.PUT("/organizations/:orgId/rules", h.UpdateOrganizationRules)
	adminSystem.POST("/organizations/:orgId/leave", h.LeaveOrganization)
	adminSystem.GET("/organizations/:orgId/overview", h.GetOrgOverview)
	adminSystem.GET("/organizations/:orgId/activity", h.ListOrgActivity)

	// 部门
	adminSystem.GET("/organizations/:orgId/departments", h.GetDepartmentTree)
	adminSystem.POST("/organizations/:orgId/departments", h.CreateDepartment)
	adminSystem.POST("/organizations/:orgId/departments/batch", h.CreateDepartments)
	adminSystem.GET("/organizations/:orgId/departments/:deptId", h.GetDepartment)
	adminSystem.PUT("/organizations/:orgId/departments/:deptId", h.UpdateDepartment)
	adminSystem.DELETE("/organizations/:orgId/departments/:deptId", h.DeleteDepartment)
	adminSystem.PUT("/organizations/:orgId/departments/:deptId/move", h.MoveDepartment)
	adminSystem.POST("/organizations/:orgId/departments/:deptId/merge", h.MergeDepartment)
	adminSystem.GET("/organizations/:orgId/departments/:deptId/members", h.ListDepartmentMembers)
	adminSystem.POST("/organizations/:orgId/departments/:deptId/members", h.AddDepartmentMembers)
	adminSystem.PUT("/organizations/:orgId/departments/:deptId/members/:adminId", h.SetDepartmentMember)
	adminSystem.DELETE("/organizations/:orgId/departments/:deptId/members/:adminId", h.RemoveDepartmentMember)
	adminSystem.GET("/organizations/:orgId/reporting-lines", h.ListReportingLines)

	// 成员
	adminSystem.GET("/organizations/:orgId/members", h.ListOrgMembers)
	adminSystem.POST("/organizations/:orgId/members", h.AddOrgMember)
	adminSystem.POST("/organizations/:orgId/members/batch", h.BatchOrgMembers)
	adminSystem.GET("/organizations/:orgId/members/:adminId", h.GetOrgMember)
	adminSystem.PUT("/organizations/:orgId/members/:adminId", h.UpdateOrgMember)
	adminSystem.DELETE("/organizations/:orgId/members/:adminId", h.RemoveOrgMember)
	adminSystem.GET("/organizations/:orgId/members/:adminId/access", h.GetOrgMemberAccess)
	adminSystem.PUT("/organizations/:orgId/members/:adminId/departments", h.AssignMemberDepartments)
	adminSystem.GET("/organizations/:orgId/assignable-admins", h.SearchAssignableAdmins)

	// 邀请：受邀人此时还不在组织里，答复入口挂在个人维度
	adminSystem.GET("/organizations/:orgId/invitations", h.ListOrgInvitations)
	adminSystem.POST("/organizations/:orgId/invitations", h.InviteOrgMembers)
	adminSystem.POST("/organizations/:orgId/invitations/:inviteId/:action", h.ManageOrgInvitation)
	adminSystem.GET("/org-invitations", h.ListMyInvitations)
	adminSystem.GET("/org-invitations/count", h.CountPendingInvitations)
	adminSystem.POST("/org-invitations/:inviteId/:action", h.RespondInvitation)

	// 岗位
	adminSystem.GET("/organizations/:orgId/positions", h.ListPositions)
	adminSystem.POST("/organizations/:orgId/positions", h.CreatePosition)
	adminSystem.PUT("/organizations/:orgId/positions/:posId", h.UpdatePosition)
	adminSystem.DELETE("/organizations/:orgId/positions/:posId", h.DeletePosition)

	// 角色
	adminSystem.GET("/organizations/:orgId/roles", h.ListOrgRoles)
	adminSystem.POST("/organizations/:orgId/roles", h.CreateOrgRole)
	adminSystem.PUT("/organizations/:orgId/roles/:roleId", h.UpdateOrgRole)
	adminSystem.DELETE("/organizations/:orgId/roles/:roleId", h.DeleteOrgRole)
	adminSystem.GET("/organizations/:orgId/roles/:roleId/grants", h.ListOrgRoleGrants)
	adminSystem.POST("/organizations/:orgId/roles/:roleId/grants", h.GrantOrgRole)
	adminSystem.DELETE("/organizations/:orgId/roles/:roleId/grants/:adminId", h.RevokeOrgRole)

	// 审批：待办跨组织聚合，答复入口挂在个人维度
	adminSystem.GET("/organizations/:orgId/approval-chains", h.ListApprovalChains)
	adminSystem.POST("/organizations/:orgId/approval-chains", h.CreateApprovalChain)
	adminSystem.PUT("/organizations/:orgId/approval-chains/:chainId", h.UpdateApprovalChain)
	adminSystem.DELETE("/organizations/:orgId/approval-chains/:chainId", h.DeleteApprovalChain)
	adminSystem.GET("/organizations/:orgId/approvals", h.ListApprovalInstances)
	adminSystem.GET("/organizations/:orgId/approvals/:instanceId", h.GetApprovalInstance)
	adminSystem.POST("/organizations/:orgId/approvals/:instanceId/reassign", h.ReassignApproval)
	adminSystem.POST("/organizations/:orgId/approvals/:instanceId/retry", h.RetryApproval)
	adminSystem.GET("/org-approvals", h.ListMyApprovals)
	adminSystem.POST("/org-approvals/:instanceId/decision", h.DecideApproval)
	adminSystem.POST("/org-approvals/:instanceId/withdraw", h.WithdrawApproval)

	// 应用
	adminSystem.GET("/organizations/:orgId/apps", h.ListOrgApps)
	adminSystem.POST("/organizations/:orgId/apps", h.BindOrgApp)
	adminSystem.DELETE("/organizations/:orgId/apps/:appId", h.UnbindOrgApp)
	adminSystem.GET("/organizations/:orgId/bindable-apps", h.ListBindableApps)

	// 协作组
	adminSystem.GET("/organizations/:orgId/collab-groups", h.ListCollabGroups)
	adminSystem.POST("/organizations/:orgId/collab-groups", h.CreateCollabGroup)
	adminSystem.PUT("/organizations/:orgId/collab-groups/:groupId", h.UpdateCollabGroup)
	adminSystem.DELETE("/organizations/:orgId/collab-groups/:groupId", h.DeleteCollabGroup)

	// 导入导出（Excel）
	adminSystem.GET("/organizations/:orgId/export", h.ExportOrganization)
	adminSystem.GET("/organizations/:orgId/import-template", h.DownloadImportTemplate)
	adminSystem.POST("/organizations/:orgId/import", h.ImportOrganization)
}
