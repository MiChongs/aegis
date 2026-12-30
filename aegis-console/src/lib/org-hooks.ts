"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useAdminToken } from "@/lib/admin-hooks";
import * as api from "@/lib/api/organization";

// 组织域的 React Query hooks。
//
// 读取面高度交叉（改一个部门同时影响树、成员列表、概览与权限），写操作一律让整个 ["org"] 失效。
// 查询函数第一个参数恒为令牌；orgId 缺失时查询不发出。

type Id = string | null | undefined;
type Opts = { enabled?: boolean };

function useOrgQuery<T>(key: readonly unknown[], fn: (token: string) => Promise<T>, enabled = true, keep = false) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["org", ...key, token],
    queryFn: () => fn(token as string),
    enabled: Boolean(token) && enabled,
    placeholderData: keep ? keepPreviousData : undefined,
  });
}

function useOrgMutation<V, R>(fn: (token: string, vars: V) => Promise<R>) {
  const token = useAdminToken();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (vars: V) => fn(token as string, vars),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["org"] });
    },
  });
}

// ── 元数据与跨组织 ──

export function useOrgMetadataQuery() {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["org-metadata", token],
    queryFn: () => api.getOrgMetadata(token as string),
    enabled: Boolean(token),
    // 枚举与权限目录由后端代码定义，一个会话内不会变
    staleTime: 30 * 60 * 1000,
  });
}
export const useOrgSummaryQuery = () => useOrgQuery(["summary"], api.getOrgSummary);
export const useOrganizationsQuery = (params?: api.OrgListParams, opts?: Opts) =>
  useOrgQuery(["list", params], (t) => api.listOrganizations(t, params), opts?.enabled ?? true, true);
export const useOrganizationTreeQuery = (opts?: Opts) =>
  useOrgQuery(["tree"], api.getOrganizationTree, opts?.enabled ?? true);
export const useBatchOrgStatusMutation = () => useOrgMutation(api.batchOrgStatus);

// ── 组织 ──

export const useOrganizationQuery = (orgId: Id) =>
  useOrgQuery([orgId, "detail"], (t) => api.getOrganization(t, orgId as string), Boolean(orgId));
export const useOrgOverviewQuery = (orgId: Id) =>
  useOrgQuery([orgId, "overview"], (t) => api.getOrgOverview(t, orgId as string), Boolean(orgId));
export const useOrgActivityQuery = (orgId: Id, params?: api.ActivityParams, opts?: Opts) =>
  useOrgQuery([orgId, "activity", params], (t) => api.listOrgActivity(t, orgId as string, params), Boolean(orgId) && (opts?.enabled ?? true), true);
export const useCreateOrganizationMutation = () => useOrgMutation(api.createOrganization);
export const useUpdateOrganizationMutation = (orgId: string) =>
  useOrgMutation((t, p: api.UpdateOrgPayload) => api.updateOrganization(t, orgId, p));
export const useDeleteOrganizationMutation = () => useOrgMutation((t, orgId: string) => api.deleteOrganization(t, orgId));
export const useOrganizationStatusMutation = () =>
  useOrgMutation((t, { orgId, ...p }: { orgId: string; status: api.OrgStatus; reason?: string }) => api.setOrganizationStatus(t, orgId, p));
export const useMoveOrganizationMutation = () =>
  useOrgMutation((t, { orgId, parentId }: { orgId: string; parentId: string }) => api.moveOrganization(t, orgId, { parentId }));
export const useTransferOrganizationMutation = () =>
  useOrgMutation((t, { orgId, adminId }: { orgId: string; adminId: number }) => api.transferOrganization(t, orgId, adminId));
export const useOrgQuotaMutation = () =>
  useOrgMutation((t, { orgId, ...p }: { orgId: string; expiresAt: string | null } & api.OrgQuota) => api.updateOrgQuota(t, orgId, p));
export const useOrgRulesMutation = (orgId: string) => useOrgMutation((t, p: api.OrgRules) => api.updateOrgRules(t, orgId, p));
export const useLeaveOrganizationMutation = () => useOrgMutation((t, orgId: string) => api.leaveOrganization(t, orgId));

// ── 部门 ──

export const useDepartmentTreeQuery = (orgId: Id, opts?: Opts) =>
  useOrgQuery([orgId, "departments"], (t) => api.getDepartmentTree(t, orgId as string), Boolean(orgId) && (opts?.enabled ?? true));
export const useDepartmentMembersQuery = (orgId: Id, deptId: Id) =>
  useOrgQuery([orgId, "dept-members", deptId], (t) => api.listDepartmentMembers(t, orgId as string, deptId as string), Boolean(orgId && deptId));
export const useReportingLinesQuery = (orgId: Id, opts?: Opts) =>
  useOrgQuery([orgId, "reporting-lines"], (t) => api.listReportingLines(t, orgId as string), Boolean(orgId) && (opts?.enabled ?? true));
export const useCreateDepartmentMutation = (orgId: string) =>
  useOrgMutation((t, p: api.CreateDeptPayload) => api.createDepartment(t, orgId, p));
export const useBatchCreateDepartmentsMutation = (orgId: string) =>
  useOrgMutation((t, p: { parentId?: string; items: api.DeptOutline[] }) => api.batchCreateDepartments(t, orgId, p));
export const useUpdateDepartmentMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, ...p }: { deptId: string } & api.UpdateDeptPayload) => api.updateDepartment(t, orgId, deptId, p));
export const useMoveDepartmentMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, ...p }: { deptId: string; parentId: string; position?: number }) => api.moveDepartment(t, orgId, deptId, p));
export const useMergeDepartmentMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, targetId }: { deptId: string; targetId: string }) => api.mergeDepartment(t, orgId, deptId, targetId));
export const useDeleteDepartmentMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, strategy }: { deptId: string; strategy: api.DeleteDeptStrategy }) => api.deleteDepartment(t, orgId, deptId, strategy));
export const useAddDepartmentMembersMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, adminIds }: { deptId: string; adminIds: number[] }) => api.addDepartmentMembers(t, orgId, deptId, adminIds));
export const useSetDepartmentMemberMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, adminId, ...p }: { deptId: string; adminId: number } & api.SetDeptMemberPayload) =>
    api.setDepartmentMember(t, orgId, deptId, adminId, p));
export const useRemoveDepartmentMemberMutation = (orgId: string) =>
  useOrgMutation((t, { deptId, adminId }: { deptId: string; adminId: number }) => api.removeDepartmentMember(t, orgId, deptId, adminId));

// ── 成员 ──

export const useOrgMembersQuery = (orgId: Id, params?: api.MemberListParams, opts?: Opts) =>
  useOrgQuery([orgId, "members", params], (t) => api.listOrgMembers(t, orgId as string, params), Boolean(orgId) && (opts?.enabled ?? true), true);
export const useOrgMemberQuery = (orgId: Id, adminId?: number | null) =>
  useOrgQuery([orgId, "member", adminId], (t) => api.getOrgMember(t, orgId as string, adminId as number), Boolean(orgId && adminId));
export const useOrgMemberAccessQuery = (orgId: Id, adminId?: number | null, opts?: Opts) =>
  useOrgQuery([orgId, "member-access", adminId], (t) => api.getOrgMemberAccess(t, orgId as string, adminId as number),
    Boolean(orgId && adminId) && (opts?.enabled ?? true));
export const useAssignableAdminsQuery = (orgId: Id, keyword: string, opts?: Opts & { excludeExisting?: boolean }) =>
  useOrgQuery([orgId, "assignable", keyword, opts?.excludeExisting ?? true],
    (t) => api.searchAssignableAdmins(t, orgId as string, keyword, opts?.excludeExisting ?? true), Boolean(orgId) && (opts?.enabled ?? true), true);
export const useAddOrgMemberMutation = (orgId: string) => useOrgMutation((t, p: api.AddMemberPayload) => api.addOrgMember(t, orgId, p));
export const useUpdateOrgMemberMutation = (orgId: string) =>
  useOrgMutation((t, { adminId, ...p }: { adminId: number } & api.UpdateMemberPayload) => api.updateOrgMember(t, orgId, adminId, p));
export const useRemoveOrgMemberMutation = (orgId: string) => useOrgMutation((t, adminId: number) => api.removeOrgMember(t, orgId, adminId));
export const useBatchOrgMembersMutation = (orgId: string) => useOrgMutation((t, p: api.MemberBatchPayload) => api.batchOrgMembers(t, orgId, p));
export const useAssignMemberDepartmentsMutation = (orgId: string) =>
  useOrgMutation((t, { adminId, ...p }: { adminId: number; deptIds: string[]; primaryDeptId?: string; replace: boolean }) =>
    api.assignMemberDepartments(t, orgId, adminId, p));

// ── 邀请 ──

export const useOrgInvitationsQuery = (orgId: Id, params?: { status?: string; keyword?: string; page?: number; limit?: number }) =>
  useOrgQuery([orgId, "invitations", params], (t) => api.listOrgInvitations(t, orgId as string, params), Boolean(orgId), true);
export const useInviteOrgMembersMutation = (orgId: string) => useOrgMutation((t, p: api.InvitePayload) => api.inviteOrgMembers(t, orgId, p));
export const useManageOrgInvitationMutation = (orgId: string) =>
  useOrgMutation((t, { inviteId, action }: { inviteId: string; action: "cancel" | "resend" }) => api.manageOrgInvitation(t, orgId, inviteId, action));
export const useMyInvitationsQuery = (params?: { role?: "received" | "sent"; status?: string; page?: number; limit?: number }) =>
  useOrgQuery(["my-invitations", params], (t) => api.listMyInvitations(t, params), true, true);
export const useRespondInvitationMutation = () =>
  useOrgMutation((t, { inviteId, action }: { inviteId: string; action: "accepted" | "rejected" | "cancelled" }) => api.respondInvitation(t, inviteId, action));

// ── 岗位 ──

export const usePositionsQuery = (orgId: Id, opts?: Opts) =>
  useOrgQuery([orgId, "positions"], (t) => api.listPositions(t, orgId as string), Boolean(orgId) && (opts?.enabled ?? true));
export const useCreatePositionMutation = (orgId: string) => useOrgMutation((t, p: api.PositionPayload) => api.createPosition(t, orgId, p));
export const useUpdatePositionMutation = (orgId: string) =>
  useOrgMutation((t, { positionId, ...p }: { positionId: string } & api.PositionPayload) => api.updatePosition(t, orgId, positionId, p));
export const useDeletePositionMutation = (orgId: string) => useOrgMutation((t, id: string) => api.deletePosition(t, orgId, id));

// ── 组织角色 ──

export const useOrgRolesQuery = (orgId: Id, opts?: Opts) =>
  useOrgQuery([orgId, "roles"], (t) => api.listOrgRoles(t, orgId as string), Boolean(orgId) && (opts?.enabled ?? true));
export const useOrgRoleGrantsQuery = (orgId: Id, roleId: Id) =>
  useOrgQuery([orgId, "role-grants", roleId], (t) => api.listOrgRoleGrants(t, orgId as string, roleId as string), Boolean(orgId && roleId));
export const useCreateOrgRoleMutation = (orgId: string) => useOrgMutation((t, p: api.OrgRolePayload) => api.createOrgRole(t, orgId, p));
export const useUpdateOrgRoleMutation = (orgId: string) =>
  useOrgMutation((t, { roleId, ...p }: { roleId: string } & api.OrgRolePayload) => api.updateOrgRole(t, orgId, roleId, p));
export const useDeleteOrgRoleMutation = (orgId: string) => useOrgMutation((t, id: string) => api.deleteOrgRole(t, orgId, id));
export const useGrantOrgRoleMutation = (orgId: string) =>
  useOrgMutation((t, { roleId, ...p }: { roleId: string; adminIds: number[]; scopeDeptId?: string }) => api.grantOrgRole(t, orgId, roleId, p));
export const useRevokeOrgRoleMutation = (orgId: string) =>
  useOrgMutation((t, { roleId, adminId, scopeDeptId }: { roleId: string; adminId: number; scopeDeptId?: string }) =>
    api.revokeOrgRole(t, orgId, roleId, adminId, scopeDeptId));

// ── 审批 ──

export const useApprovalChainsQuery = (orgId: Id, opts?: Opts) =>
  useOrgQuery([orgId, "chains"], (t) => api.listApprovalChains(t, orgId as string), Boolean(orgId) && (opts?.enabled ?? true));
export const useCreateApprovalChainMutation = (orgId: string) =>
  useOrgMutation((t, p: api.ApprovalChainPayload) => api.createApprovalChain(t, orgId, p));
export const useUpdateApprovalChainMutation = (orgId: string) =>
  useOrgMutation((t, { chainId, ...p }: { chainId: string; name?: string; steps?: api.ApprovalStep[]; isActive?: boolean }) =>
    api.updateApprovalChain(t, orgId, chainId, p));
export const useDeleteApprovalChainMutation = (orgId: string) => useOrgMutation((t, id: string) => api.deleteApprovalChain(t, orgId, id));
export const useApprovalInstancesQuery = (orgId: Id, params?: api.ApprovalListParams) =>
  useOrgQuery([orgId, "approvals", params], (t) => api.listApprovalInstances(t, orgId as string, params), Boolean(orgId), true);
export const useReassignApprovalMutation = (orgId: string) =>
  useOrgMutation((t, { instanceId, ...p }: { instanceId: string; adminId: number; comment?: string }) => api.reassignApproval(t, orgId, instanceId, p));
export const useRetryApprovalMutation = (orgId: string) => useOrgMutation((t, id: string) => api.retryApproval(t, orgId, id));
export const useMyApprovalsQuery = (params?: { box?: "pending" | "submitted" | "handled"; page?: number; limit?: number }) =>
  useOrgQuery(["my-approvals", params], (t) => api.listMyApprovals(t, params), true, true);
export const useDecideApprovalMutation = () =>
  useOrgMutation((t, { instanceId, ...p }: { instanceId: string; action: "approved" | "rejected"; comment?: string }) => api.decideApproval(t, instanceId, p));
export const useWithdrawApprovalMutation = () => useOrgMutation((t, id: string) => api.withdrawApproval(t, id));

// ── 应用与协作组 ──

export const useOrgAppsQuery = (orgId: Id) =>
  useOrgQuery([orgId, "apps"], (t) => api.listOrgApps(t, orgId as string), Boolean(orgId));
export const useBindableAppsQuery = (orgId: Id, keyword: string, opts?: Opts) =>
  useOrgQuery([orgId, "bindable-apps", keyword], (t) => api.listBindableApps(t, orgId as string, keyword), Boolean(orgId) && (opts?.enabled ?? true), true);
export const useBindOrgAppMutation = (orgId: string) =>
  useOrgMutation((t, p: { appId: number; owned?: boolean }) => api.bindOrgApp(t, orgId, p));
export const useUnbindOrgAppMutation = (orgId: string) => useOrgMutation((t, appId: number) => api.unbindOrgApp(t, orgId, appId));
export const useCollabGroupsQuery = (orgId: Id) =>
  useOrgQuery([orgId, "collab"], (t) => api.listCollabGroups(t, orgId as string), Boolean(orgId));
export const useSaveCollabGroupMutation = (orgId: string) =>
  useOrgMutation((t, { groupId, ...p }: { groupId?: string } & api.CollabGroupPayload) =>
    groupId ? api.updateCollabGroup(t, orgId, groupId, p) : api.createCollabGroup(t, orgId, p));
export const useDeleteCollabGroupMutation = (orgId: string) => useOrgMutation((t, id: string) => api.deleteCollabGroup(t, orgId, id));

// ── 导入导出 ──

export const useImportOrganizationMutation = (orgId: string) =>
  useOrgMutation((t, { file, dryRun }: { file: File; dryRun: boolean }) => api.importOrganization(t, orgId, file, dryRun));
export function useOrgDownloads(orgId: string) {
  const token = useAdminToken();
  return {
    exportXlsx: () => api.downloadOrgExport(token as string, orgId),
    template: () => api.downloadImportTemplate(token as string, orgId),
  };
}
