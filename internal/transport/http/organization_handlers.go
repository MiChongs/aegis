package httptransport

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	admindomain "aegis/internal/domain/admin"
	orgdomain "aegis/internal/domain/organization"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 组织 Handler 只做三件事：取参数、调服务、写响应。
//
// 权限判定全部在 OrganizationService 内完成。操作审计由审计中间件按 auditcatalog 记录，
// 组织自己的操作日志由服务层在同一个事务里写。

func orgUUIDParam(c *gin.Context) string  { return strings.TrimSpace(c.Param("orgId")) }
func deptUUIDParam(c *gin.Context) string { return strings.TrimSpace(c.Param("deptId")) }

// orgAdmin 当前管理员；未登录时已写好响应
func orgAdmin(c *gin.Context) (*admindomain.AccessContext, bool) {
	access, ok := adminAccessSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40110, "管理员未认证")
	}
	return access, ok
}

// orgIDParam 路径里的数字标识（adminId / appId）
func orgIDParam(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "标识无效")
		return 0, false
	}
	return id, true
}

func orgBadBody(c *gin.Context) {
	response.Error(c, http.StatusBadRequest, 40000, "请求参数格式不正确")
}

func orgPageQuery(c *gin.Context) (page, limit int) {
	return queryInt(c, "page", 1), queryInt(c, "limit", 20)
}

func (h *Handler) orgReply(c *gin.Context, message string, data any, err error) {
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.OKWithMessage(c, message, data)
}

// orgGated 可能触发审批的写操作：approval 非空表示已提交审批、尚未生效
func (h *Handler) orgGated(c *gin.Context, message string, approval *orgdomain.ApprovalInstance, data gin.H, err error) {
	if err != nil {
		h.writeError(c, err)
		return
	}
	if data == nil {
		data = gin.H{}
	}
	data["approval"] = approval
	if approval != nil {
		message = "已提交审批"
	}
	response.OKWithMessage(c, message, data)
}

// ── 跨组织 ──

// OrgMetadata 角色、权限目录与各项枚举，前端据此渲染
func (h *Handler) OrgMetadata(c *gin.Context) {
	if _, ok := orgAdmin(c); !ok {
		return
	}
	response.OK(c, h.org.Metadata())
}

// OrganizationSummary 可见组织的统计
func (h *Handler) OrganizationSummary(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.Summary(c.Request.Context(), access)
	h.orgReply(c, "ok", data, err)
}

// ListOrganizations 组织列表
func (h *Handler) ListOrganizations(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.OrgListQuery{Keyword: c.Query("keyword"), Status: c.Query("status"), Kind: c.Query("kind"), ParentUUID: c.Query("parentId"),
		RootOnly: c.Query("rootOnly") == "true", OnlyMine: c.Query("onlyMine") == "true", Sort: c.Query("sort"), Page: page, Limit: limit}
	data, err := h.org.ListOrganizations(c.Request.Context(), access, q)
	h.orgReply(c, "ok", data, err)
}

// OrganizationTree 组织层级
func (h *Handler) OrganizationTree(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.OrganizationTree(c.Request.Context(), access)
	h.orgReply(c, "ok", data, err)
}

// BatchOrganizationStatus 批量启用、停用或归档
func (h *Handler) BatchOrganizationStatus(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgBatchStatusRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.BatchStatus(c.Request.Context(), access, req.OrgIDs, req.Status, req.Reason)
	h.orgReply(c, "处理完成", data, err)
}

// CreateOrganization 创建组织，代码由系统生成
func (h *Handler) CreateOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.CreateOrgInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.CreateOrganization(c.Request.Context(), access, req)
	h.orgReply(c, "创建成功", data, err)
}

// ── 组织 ──

// GetOrganization 组织详情与当前管理员在其中的权限
func (h *Handler) GetOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	org, can, err := h.org.GetOrganization(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", gin.H{"organization": org, "access": can}, err)
}

// UpdateOrganization 修改资料
func (h *Handler) UpdateOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.UpdateOrgInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdateOrganization(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "已保存", data, err)
}

// DeleteOrganization 删除组织
func (h *Handler) DeleteOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	err := h.org.DeleteOrganization(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "已删除", nil, err)
}

// SetOrganizationStatus 启用、停用或归档
func (h *Handler) SetOrganizationStatus(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgStatusRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.SetStatus(c.Request.Context(), access, orgUUIDParam(c), req.Status, req.Reason)
	h.orgReply(c, "状态已更新", data, err)
}

// MoveOrganization 调整上级组织
func (h *Handler) MoveOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgMoveRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.MoveOrganization(c.Request.Context(), access, orgUUIDParam(c), req.ParentID)
	h.orgReply(c, "已移动", data, err)
}

// TransferOrganization 转让所有权
func (h *Handler) TransferOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgTransferRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.TransferOwnership(c.Request.Context(), access, orgUUIDParam(c), req.NewOwnerAdminID)
	h.orgReply(c, "已转让", data, err)
}

// UpdateOrganizationQuota 配额与有效期
func (h *Handler) UpdateOrganizationQuota(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.QuotaInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdateQuota(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "已保存", data, err)
}

// UpdateOrganizationRules 组织规则
func (h *Handler) UpdateOrganizationRules(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.Rules
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdateRules(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "已保存", data, err)
}

// LeaveOrganization 退出组织
func (h *Handler) LeaveOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	approval, err := h.org.Leave(c.Request.Context(), access, orgUUIDParam(c))
	h.orgGated(c, "已退出组织", approval, nil, err)
}

// GetOrgOverview 组织概览
func (h *Handler) GetOrgOverview(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.Overview(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// ListOrgActivity 操作日志
func (h *Handler) ListOrgActivity(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.ActivityQuery{Action: c.Query("action"), ActorID: queryInt64(c, "actorId"), Keyword: c.Query("keyword"),
		From: queryTime(c, "from"), To: queryTime(c, "to"), Page: page, Limit: limit}
	data, err := h.org.ListActivity(c.Request.Context(), access, orgUUIDParam(c), q)
	h.orgReply(c, "ok", data, err)
}

// ── 部门 ──

// GetDepartmentTree 部门树
func (h *Handler) GetDepartmentTree(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.DepartmentTree(c.Request.Context(), access, orgUUIDParam(c), c.Query("status"))
	h.orgReply(c, "ok", data, err)
}

// GetDepartment 部门详情
func (h *Handler) GetDepartment(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.GetDepartment(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// CreateDepartment 新建部门
func (h *Handler) CreateDepartment(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.CreateDeptInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	dept, approval, err := h.org.CreateDepartment(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgGated(c, "创建成功", approval, gin.H{"department": dept}, err)
}

// CreateDepartments 按大纲批量建部门
func (h *Handler) CreateDepartments(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgDeptBatchRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	created, approval, err := h.org.CreateDepartments(c.Request.Context(), access, orgUUIDParam(c), req.ParentID, req.Items)
	h.orgGated(c, "创建成功", approval, gin.H{"created": created}, err)
}

// UpdateDepartment 修改部门
func (h *Handler) UpdateDepartment(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.UpdateDeptInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdateDepartment(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), req)
	h.orgReply(c, "已保存", data, err)
}

// MoveDepartment 移动部门或调整同级顺序
func (h *Handler) MoveDepartment(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.MoveDeptInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.MoveDepartment(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), req)
	h.orgReply(c, "已移动", data, err)
}

// MergeDepartment 并入另一个部门
func (h *Handler) MergeDepartment(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgDeptMergeRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	err := h.org.MergeDepartment(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), req.TargetID)
	h.orgReply(c, "已合并", nil, err)
}

// DeleteDepartment 删除部门；strategy = restrict / reparent / cascade
func (h *Handler) DeleteDepartment(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	approval, err := h.org.DeleteDepartment(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), c.Query("strategy"))
	h.orgGated(c, "已删除", approval, nil, err)
}

// ListDepartmentMembers 部门直属成员
func (h *Handler) ListDepartmentMembers(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.DepartmentMembers(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// AddDepartmentMembers 把组织成员加进部门
func (h *Handler) AddDepartmentMembers(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgAdminIDsRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.AddDepartmentMembers(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), req.AdminIDs)
	h.orgReply(c, "处理完成", data, err)
}

// SetDepartmentMember 部门内的岗位、负责人、汇报与代理
func (h *Handler) SetDepartmentMember(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	var req orgdomain.SetDeptMemberInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	err := h.org.UpdateDepartmentMember(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), adminID, req)
	h.orgReply(c, "已保存", nil, err)
}

// RemoveDepartmentMember 移出部门，仍留在组织
func (h *Handler) RemoveDepartmentMember(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	err := h.org.RemoveDepartmentMember(c.Request.Context(), access, orgUUIDParam(c), deptUUIDParam(c), adminID)
	h.orgReply(c, "已移出", nil, err)
}

// ListReportingLines 全组织的汇报关系
func (h *Handler) ListReportingLines(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.ReportingLines(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// ── 成员 ──

// ListOrgMembers 成员列表
func (h *Handler) ListOrgMembers(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.MemberListQuery{Keyword: c.Query("keyword"), OrgRole: c.Query("orgRole"), Status: c.Query("status"), RoleUUID: c.Query("roleId"),
		PositionUUID: c.Query("positionId"), DeptUUID: c.Query("deptId"), IncludeSubDept: c.Query("includeSubDepts") == "true",
		Unassigned: c.Query("unassigned") == "true", Sort: c.Query("sort"), Page: page, Limit: limit}
	data, err := h.org.ListMembers(c.Request.Context(), access, orgUUIDParam(c), q)
	h.orgReply(c, "ok", data, err)
}

// AddOrgMember 直接加入一名管理员
func (h *Handler) AddOrgMember(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.AddMemberInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	member, approval, err := h.org.AddMember(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgGated(c, "已加入", approval, gin.H{"member": member}, err)
}

// BatchOrgMembers 批量加入、移出、改状态、改角色或改部门
func (h *Handler) BatchOrgMembers(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.BatchMemberInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.BatchMembers(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "处理完成", data, err)
}

// GetOrgMember 成员档案
func (h *Handler) GetOrgMember(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	data, err := h.org.GetMember(c.Request.Context(), access, orgUUIDParam(c), adminID)
	h.orgReply(c, "ok", data, err)
}

// UpdateOrgMember 修改成员
func (h *Handler) UpdateOrgMember(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	var req orgdomain.UpdateMemberInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	member, approval, err := h.org.UpdateMember(c.Request.Context(), access, orgUUIDParam(c), adminID, req)
	h.orgGated(c, "已保存", approval, gin.H{"member": member}, err)
}

// RemoveOrgMember 移出组织
func (h *Handler) RemoveOrgMember(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	approval, err := h.org.RemoveMember(c.Request.Context(), access, orgUUIDParam(c), adminID)
	h.orgGated(c, "已移出", approval, nil, err)
}

// GetOrgMemberAccess 成员的有效权限与来源
func (h *Handler) GetOrgMemberAccess(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	data, err := h.org.MemberAccess(c.Request.Context(), access, orgUUIDParam(c), adminID)
	h.orgReply(c, "ok", data, err)
}

// AssignMemberDepartments 调整成员所在部门
func (h *Handler) AssignMemberDepartments(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	var req orgdomain.AssignDeptInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.SetMemberDepartments(c.Request.Context(), access, orgUUIDParam(c), adminID, req)
	h.orgReply(c, "已保存", data, err)
}

// SearchAssignableAdmins 可加入组织的管理员
func (h *Handler) SearchAssignableAdmins(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.AssignableAdmins(c.Request.Context(), access, orgUUIDParam(c), c.Query("keyword"), c.Query("excludeExisting") != "false", queryInt(c, "limit", 20))
	h.orgReply(c, "ok", data, err)
}

// ── 邀请 ──

// InviteOrgMembers 邀请管理员加入
func (h *Handler) InviteOrgMembers(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.InviteInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.Invite(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "邀请已发出", data, err)
}

// ListOrgInvitations 组织发出的邀请
func (h *Handler) ListOrgInvitations(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.InvitationQuery{Role: c.Query("role"), Status: c.Query("status"), Keyword: c.Query("keyword"), Page: page, Limit: limit}
	data, err := h.org.ListInvitations(c.Request.Context(), access, orgUUIDParam(c), q)
	h.orgReply(c, "ok", data, err)
}

// ManageOrgInvitation 撤回或重发邀请
func (h *Handler) ManageOrgInvitation(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.ManageInvitation(c.Request.Context(), access, orgUUIDParam(c), c.Param("inviteId"), c.Param("action"))
	h.orgReply(c, "已处理", data, err)
}

// ListMyInvitations 我收到或发出的邀请
func (h *Handler) ListMyInvitations(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.InvitationQuery{Role: c.Query("role"), Status: c.Query("status"), Keyword: c.Query("keyword"), Page: page, Limit: limit}
	data, err := h.org.MyInvitations(c.Request.Context(), access, q)
	h.orgReply(c, "ok", data, err)
}

// CountPendingInvitations 待我答复的邀请数
func (h *Handler) CountPendingInvitations(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	count, err := h.org.CountMyInvitations(c.Request.Context(), access)
	h.orgReply(c, "ok", gin.H{"count": count}, err)
}

// RespondInvitation 接受、拒绝或撤回邀请
func (h *Handler) RespondInvitation(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	invitation, approval, err := h.org.RespondInvitation(c.Request.Context(), access, c.Param("inviteId"), c.Param("action"))
	h.orgGated(c, "已处理", approval, gin.H{"invitation": invitation}, err)
}

// ── 岗位 ──

// ListPositions 岗位列表
func (h *Handler) ListPositions(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.ListPositions(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// CreatePosition 新建岗位
func (h *Handler) CreatePosition(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.CreatePositionInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.CreatePosition(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "创建成功", data, err)
}

// UpdatePosition 修改岗位
func (h *Handler) UpdatePosition(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.UpdatePositionInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdatePosition(c.Request.Context(), access, orgUUIDParam(c), c.Param("posId"), req)
	h.orgReply(c, "已保存", data, err)
}

// DeletePosition 删除岗位
func (h *Handler) DeletePosition(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	err := h.org.DeletePosition(c.Request.Context(), access, orgUUIDParam(c), c.Param("posId"))
	h.orgReply(c, "已删除", nil, err)
}

// ── 角色 ──

// ListOrgRoles 自定义角色与内置角色人数
func (h *Handler) ListOrgRoles(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	roles, counts, err := h.org.ListRoles(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", gin.H{"roles": roles, "builtinCounts": counts}, err)
}

// CreateOrgRole 新建角色
func (h *Handler) CreateOrgRole(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.CreateRoleInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.CreateRole(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "创建成功", data, err)
}

// UpdateOrgRole 修改角色
func (h *Handler) UpdateOrgRole(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.UpdateRoleInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdateRole(c.Request.Context(), access, orgUUIDParam(c), c.Param("roleId"), req)
	h.orgReply(c, "已保存", data, err)
}

// DeleteOrgRole 删除角色
func (h *Handler) DeleteOrgRole(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	err := h.org.DeleteRole(c.Request.Context(), access, orgUUIDParam(c), c.Param("roleId"))
	h.orgReply(c, "已删除", nil, err)
}

// ListOrgRoleGrants 角色授予名单
func (h *Handler) ListOrgRoleGrants(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.RoleGrants(c.Request.Context(), access, orgUUIDParam(c), c.Param("roleId"))
	h.orgReply(c, "ok", data, err)
}

// GrantOrgRole 授予角色，可限定部门
func (h *Handler) GrantOrgRole(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.GrantRoleInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	granted, approval, err := h.org.GrantRole(c.Request.Context(), access, orgUUIDParam(c), c.Param("roleId"), req)
	h.orgGated(c, "已授予", approval, gin.H{"granted": granted}, err)
}

// RevokeOrgRole 收回角色；scopeDeptId 缺省收回全部，org 只收全组织那条
func (h *Handler) RevokeOrgRole(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	adminID, ok := orgIDParam(c, "adminId")
	if !ok {
		return
	}
	err := h.org.RevokeRole(c.Request.Context(), access, orgUUIDParam(c), c.Param("roleId"), adminID, c.Query("scopeDeptId"))
	h.orgReply(c, "已收回", nil, err)
}

// ── 审批 ──

// ListApprovalChains 审批流程
func (h *Handler) ListApprovalChains(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.ListChains(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// CreateApprovalChain 新建审批流程
func (h *Handler) CreateApprovalChain(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.ApprovalChainInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.CreateChain(c.Request.Context(), access, orgUUIDParam(c), req)
	h.orgReply(c, "创建成功", data, err)
}

// UpdateApprovalChain 修改审批流程
func (h *Handler) UpdateApprovalChain(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.UpdateApprovalChainInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.UpdateChain(c.Request.Context(), access, orgUUIDParam(c), c.Param("chainId"), req)
	h.orgReply(c, "已保存", data, err)
}

// DeleteApprovalChain 删除审批流程
func (h *Handler) DeleteApprovalChain(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	err := h.org.DeleteChain(c.Request.Context(), access, orgUUIDParam(c), c.Param("chainId"))
	h.orgReply(c, "已删除", nil, err)
}

// ListApprovalInstances 组织内的审批
func (h *Handler) ListApprovalInstances(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.ApprovalQuery{Box: c.Query("box"), Status: c.Query("status"), TriggerType: c.Query("triggerType"), Page: page, Limit: limit}
	data, err := h.org.ListApprovals(c.Request.Context(), access, orgUUIDParam(c), q)
	h.orgReply(c, "ok", data, err)
}

// GetApprovalInstance 审批详情
func (h *Handler) GetApprovalInstance(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.GetApproval(c.Request.Context(), access, orgUUIDParam(c), c.Param("instanceId"))
	h.orgReply(c, "ok", data, err)
}

// ReassignApproval 转交当前步骤
func (h *Handler) ReassignApproval(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgApprovalReassignRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.Reassign(c.Request.Context(), access, orgUUIDParam(c), c.Param("instanceId"), req.AdminID, req.Comment)
	h.orgReply(c, "已转交", data, err)
}

// RetryApproval 重新执行未生效的审批
func (h *Handler) RetryApproval(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.RetryApproval(c.Request.Context(), access, orgUUIDParam(c), c.Param("instanceId"))
	h.orgReply(c, "已重新执行", data, err)
}

// ListMyApprovals 与我相关的审批；box = pending / submitted / handled
func (h *Handler) ListMyApprovals(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	page, limit := orgPageQuery(c)
	q := orgdomain.ApprovalQuery{Box: c.Query("box"), Status: c.Query("status"), TriggerType: c.Query("triggerType"), Page: page, Limit: limit}
	data, err := h.org.MyApprovals(c.Request.Context(), access, q)
	h.orgReply(c, "ok", data, err)
}

// DecideApproval 通过或驳回
func (h *Handler) DecideApproval(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgApprovalDecisionRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.Decide(c.Request.Context(), access, c.Param("instanceId"), req.Action, req.Comment)
	h.orgReply(c, "已处理", data, err)
}

// WithdrawApproval 撤回我发起的审批
func (h *Handler) WithdrawApproval(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.Withdraw(c.Request.Context(), access, c.Param("instanceId"))
	h.orgReply(c, "已撤回", data, err)
}

// ── 应用 ──

// ListOrgApps 已绑定的应用
func (h *Handler) ListOrgApps(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.ListApps(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// ListBindableApps 可绑定的应用
func (h *Handler) ListBindableApps(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.BindableApps(c.Request.Context(), access, orgUUIDParam(c), c.Query("keyword"))
	h.orgReply(c, "ok", data, err)
}

// BindOrgApp 绑定应用
func (h *Handler) BindOrgApp(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req OrgBindAppRequest
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	approval, err := h.org.BindApp(c.Request.Context(), access, orgUUIDParam(c), req.AppID, req.Owned)
	h.orgGated(c, "已绑定", approval, nil, err)
}

// UnbindOrgApp 解除绑定
func (h *Handler) UnbindOrgApp(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	appID, ok := orgIDParam(c, "appId")
	if !ok {
		return
	}
	err := h.org.UnbindApp(c.Request.Context(), access, orgUUIDParam(c), appID)
	h.orgReply(c, "已解除绑定", nil, err)
}

// ── 协作组 ──

// ListCollabGroups 协作组
func (h *Handler) ListCollabGroups(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, err := h.org.ListCollabGroups(c.Request.Context(), access, orgUUIDParam(c))
	h.orgReply(c, "ok", data, err)
}

// CreateCollabGroup 新建协作组
func (h *Handler) CreateCollabGroup(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.CollabGroupInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.SaveCollabGroup(c.Request.Context(), access, orgUUIDParam(c), "", req)
	h.orgReply(c, "创建成功", data, err)
}

// UpdateCollabGroup 修改协作组
func (h *Handler) UpdateCollabGroup(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	var req orgdomain.CollabGroupInput
	if err := bind(c, &req); err != nil {
		orgBadBody(c)
		return
	}
	data, err := h.org.SaveCollabGroup(c.Request.Context(), access, orgUUIDParam(c), c.Param("groupId"), req)
	h.orgReply(c, "已保存", data, err)
}

// DeleteCollabGroup 删除协作组
func (h *Handler) DeleteCollabGroup(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	err := h.org.DeleteCollabGroup(c.Request.Context(), access, orgUUIDParam(c), c.Param("groupId"))
	h.orgReply(c, "已删除", nil, err)
}

// ── 导入导出 ──

// ExportOrganization 导出组织架构
func (h *Handler) ExportOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, filename, err := h.org.ExportOrganization(c.Request.Context(), access, orgUUIDParam(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	writeXLSX(c, filename, data)
}

// DownloadImportTemplate 下载导入模板
func (h *Handler) DownloadImportTemplate(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	data, filename, err := h.org.ExportTemplate(c.Request.Context(), access, orgUUIDParam(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	writeXLSX(c, filename, data)
}

// ImportOrganization 导入组织架构；dryRun=true 只预检
func (h *Handler) ImportOrganization(c *gin.Context) {
	access, ok := orgAdmin(c)
	if !ok {
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请选择要导入的 Excel 文件")
		return
	}
	if fileHeader.Size > 10<<20 {
		response.Error(c, http.StatusBadRequest, 40000, "文件不能超过 10MB")
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "无法读取上传的文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "无法读取上传的文件")
		return
	}
	dryRun := c.PostForm("dryRun") == "true" || c.Query("dryRun") == "true"
	message := "导入完成"
	if dryRun {
		message = "校验完成"
	}
	result, err := h.org.ImportOrganization(c.Request.Context(), access, orgUUIDParam(c), data, dryRun)
	h.orgReply(c, message, result, err)
}

func writeXLSX(c *gin.Context, filename string, data []byte) {
	// 文件名含中文，必须走 RFC 5987 的 filename*，否则下载下来会是乱码
	c.Header("Content-Disposition", "attachment; filename=export.xlsx; filename*=UTF-8''"+url.PathEscape(filename))
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}
