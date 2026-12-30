import { ApiError, apiRequest, buildQuery, joinApiUrl } from "./client";
import type {
  ApprovalChain, ApprovalInstance, ApprovalStep, ApprovalTrigger, CollaborationGroup, Department,
  DepartmentMember, DepartmentNode, DeptOutline, Gated, OrgAccess, OrgActivityLog, OrgAppBinding,
  OrgBatchResult, OrgBindableApp, OrgImportResult, OrgInvitation, OrgMember, OrgMemberAccess,
  OrgMetadata, OrgOverview, OrgPage, OrgQuota, OrgRole, OrgRoleGrant, OrgRules, OrgStatus,
  OrgSummary, Organization, OrganizationNode, Position, ReportingLine,
} from "./organization-types";

export type * from "./organization-types";

// 组织域 API。实体一律用 UUID 定位，子资源都挂在 /organizations/{orgId} 之下，
// 组织归属由路径携带，后端据此做隔离校验。个人维度（我的邀请、我的审批）单列。

const base = "/api/admin/system";
const org = (orgId: string) => `${base}/organizations/${orgId}`;

type Query = Record<string, string | number | boolean | undefined>;
const get = <T>(token: string, path: string, query?: Query) =>
  apiRequest<T>(`${path}${query ? buildQuery(query) : ""}`, { token });
const send = <T>(token: string, method: "POST" | "PUT" | "DELETE", path: string, body?: unknown) =>
  apiRequest<T>(path, { method, token, ...(body === undefined ? {} : { body: JSON.stringify(body) }) });

// ── 元数据与跨组织 ──

export const getOrgMetadata = (token: string) => get<OrgMetadata>(token, `${base}/org-metadata`);
export const getOrgSummary = (token: string) => get<OrgSummary>(token, `${base}/organizations/summary`);

export type OrgListParams = {
  keyword?: string;
  /** active / suspended / archived / expired / expiring（30 天内到期） / near_quota（成员达配额九成） */
  status?: string;
  kind?: string;
  parentId?: string;
  /** 只看顶级组织 */
  rootOnly?: boolean;
  onlyMine?: boolean;
  /** name / created / members / expires，默认按层级 */
  sort?: string;
  page?: number;
  limit?: number;
};
export const listOrganizations = (token: string, params?: OrgListParams) =>
  get<OrgPage<Organization>>(token, `${base}/organizations`, params);
export const getOrganizationTree = (token: string) =>
  get<OrganizationNode[]>(token, `${base}/organizations/tree`);
export const batchOrgStatus = (token: string, payload: { orgIds: string[]; status: OrgStatus; reason?: string }) =>
  send<{ succeeded: string[]; failed: { orgId: string; message: string }[] }>(
    token, "POST", `${base}/organizations/batch-status`, payload);

// ── 组织 ──

export type CreateOrgPayload = {
  name: string;
  kind?: string;
  parentId?: string;
  description?: string;
  logoURL?: string;
  industry?: string;
  region?: string;
  contact?: Partial<Organization["contact"]>;
  /** 留空则创建者为所有者；指定他人需要平台级 org:transfer */
  ownerAdminId?: number;
  /** 需要平台级 org:quota */
  quota?: OrgQuota;
  expiresAt?: string | null;
  /** 复制另一个组织的架构（不含成员） */
  copyFrom?: { orgId: string; departments: boolean; positions: boolean; roles: boolean; approvalChains: boolean };
  /** 直接带一份初始部门 */
  departments?: DeptOutline[];
};
export type UpdateOrgPayload = Partial<
  Pick<Organization, "name" | "kind" | "description" | "logoURL" | "industry" | "region">
> & { contact?: Partial<Organization["contact"]> };

export const getOrganization = (token: string, orgId: string) =>
  get<{ organization: Organization; access: OrgAccess }>(token, org(orgId));
export const createOrganization = (token: string, payload: CreateOrgPayload) =>
  send<Organization>(token, "POST", `${base}/organizations`, payload);
export const updateOrganization = (token: string, orgId: string, payload: UpdateOrgPayload) =>
  send<Organization>(token, "PUT", org(orgId), payload);
export const deleteOrganization = (token: string, orgId: string) => send<void>(token, "DELETE", org(orgId));
export const setOrganizationStatus = (token: string, orgId: string, payload: { status: OrgStatus; reason?: string }) =>
  send<Organization>(token, "POST", `${org(orgId)}/status`, payload);
/** parentId 传空串 = 移为顶级组织 */
export const moveOrganization = (token: string, orgId: string, payload: { parentId: string }) =>
  send<Organization>(token, "POST", `${org(orgId)}/move`, payload);
export const transferOrganization = (token: string, orgId: string, newOwnerAdminId: number) =>
  send<void>(token, "POST", `${org(orgId)}/transfer`, { newOwnerAdminId });
/** 配额与有效期，平台级权限；expiresAt 传 null = 长期有效 */
export const updateOrgQuota = (token: string, orgId: string, payload: OrgQuota & { expiresAt: string | null }) =>
  send<Organization>(token, "PUT", `${org(orgId)}/quota`, payload);
export const updateOrgRules = (token: string, orgId: string, payload: OrgRules) =>
  send<Organization>(token, "PUT", `${org(orgId)}/rules`, payload);
export const leaveOrganization = (token: string, orgId: string) => send<Gated>(token, "POST", `${org(orgId)}/leave`, {});
export const getOrgOverview = (token: string, orgId: string) => get<OrgOverview>(token, `${org(orgId)}/overview`);

export type ActivityParams = { action?: string; actorId?: number; keyword?: string; from?: string; to?: string; page?: number; limit?: number };
export const listOrgActivity = (token: string, orgId: string, params?: ActivityParams) =>
  get<OrgPage<OrgActivityLog>>(token, `${org(orgId)}/activity`, params);

// ── 部门 ──

export type CreateDeptPayload = {
  parentId?: string;
  name: string;
  kind?: string;
  description?: string;
  leaderId?: number;
  memberLimit?: number;
};
export type UpdateDeptPayload = {
  name?: string;
  kind?: string;
  description?: string;
  status?: "active" | "disabled";
  leaderId?: number;
  clearLeader?: boolean;
  memberLimit?: number;
};
export type DeleteDeptStrategy = "restrict" | "reparent" | "cascade";

export const getDepartmentTree = (token: string, orgId: string, status?: string) =>
  get<DepartmentNode[]>(token, `${org(orgId)}/departments`, { status });
export const getDepartment = (token: string, orgId: string, deptId: string) =>
  get<Department>(token, `${org(orgId)}/departments/${deptId}`);
export const createDepartment = (token: string, orgId: string, payload: CreateDeptPayload) =>
  send<Gated<{ department?: Department }>>(token, "POST", `${org(orgId)}/departments`, payload);
export const batchCreateDepartments = (token: string, orgId: string, payload: { parentId?: string; items: DeptOutline[] }) =>
  send<Gated<{ created: number }>>(token, "POST", `${org(orgId)}/departments/batch`, payload);
export const updateDepartment = (token: string, orgId: string, deptId: string, payload: UpdateDeptPayload) =>
  send<Department>(token, "PUT", `${org(orgId)}/departments/${deptId}`, payload);
/** parentId 传空串 = 移到组织根；position 是移动后在同级中的下标，缺省排到末尾 */
export const moveDepartment = (token: string, orgId: string, deptId: string, payload: { parentId: string; position?: number }) =>
  send<void>(token, "PUT", `${org(orgId)}/departments/${deptId}/move`, payload);
/** 把部门的成员与子部门并入目标部门，然后删除自己 */
export const mergeDepartment = (token: string, orgId: string, deptId: string, targetId: string) =>
  send<void>(token, "POST", `${org(orgId)}/departments/${deptId}/merge`, { targetId });
export const deleteDepartment = (token: string, orgId: string, deptId: string, strategy: DeleteDeptStrategy) =>
  send<Gated>(token, "DELETE", `${org(orgId)}/departments/${deptId}${buildQuery({ strategy })}`);

export type SetDeptMemberPayload = {
  isLeader?: boolean;
  /** 空串 = 清除岗位 */
  positionId?: string;
  jobTitle?: string;
  reportingTo?: number;
  clearReporting?: boolean;
  delegateTo?: number;
  delegateExpiresAt?: string;
  clearDelegate?: boolean;
};
export const listDepartmentMembers = (token: string, orgId: string, deptId: string) =>
  get<DepartmentMember[]>(token, `${org(orgId)}/departments/${deptId}/members`);
export const addDepartmentMembers = (token: string, orgId: string, deptId: string, adminIds: number[]) =>
  send<OrgBatchResult>(token, "POST", `${org(orgId)}/departments/${deptId}/members`, { adminIds });
export const setDepartmentMember = (token: string, orgId: string, deptId: string, adminId: number, payload: SetDeptMemberPayload) =>
  send<void>(token, "PUT", `${org(orgId)}/departments/${deptId}/members/${adminId}`, payload);
export const removeDepartmentMember = (token: string, orgId: string, deptId: string, adminId: number) =>
  send<void>(token, "DELETE", `${org(orgId)}/departments/${deptId}/members/${adminId}`);
export const listReportingLines = (token: string, orgId: string) =>
  get<ReportingLine[]>(token, `${org(orgId)}/reporting-lines`);

// ── 成员 ──

export type MemberListParams = {
  keyword?: string;
  orgRole?: string;
  /** 自定义角色 UUID */
  roleId?: string;
  positionId?: string;
  status?: string;
  deptId?: string;
  includeSubDepts?: boolean;
  unassigned?: boolean;
  /** joined / name / employeeNo，默认按角色 */
  sort?: string;
  page?: number;
  limit?: number;
};
export type AddMemberPayload = { adminId: number; orgRole?: string; title?: string; deptIds?: string[]; primaryDeptId?: string };
export type UpdateMemberPayload = {
  orgRole?: string;
  title?: string;
  /** 离开组织走 removeOrgMember */
  status?: "active" | "suspended";
  primaryDeptId?: string;
};
export type MemberBatchPayload =
  | { action: "add"; adminIds: number[]; orgRole?: string; deptIds?: string[] }
  | { action: "remove"; adminIds: number[] }
  | { action: "status"; adminIds: number[]; status: "active" | "suspended" }
  | { action: "role"; adminIds: number[]; orgRole: string }
  | { action: "departments"; adminIds: number[]; deptIds: string[]; replace?: boolean };

export const listOrgMembers = (token: string, orgId: string, params?: MemberListParams) =>
  get<OrgPage<OrgMember>>(token, `${org(orgId)}/members`, params);
export const getOrgMember = (token: string, orgId: string, adminId: number) =>
  get<OrgMember>(token, `${org(orgId)}/members/${adminId}`);
/** 需要 org:role:read */
export const getOrgMemberAccess = (token: string, orgId: string, adminId: number) =>
  get<OrgMemberAccess>(token, `${org(orgId)}/members/${adminId}/access`);
export const addOrgMember = (token: string, orgId: string, payload: AddMemberPayload) =>
  send<Gated<{ member?: OrgMember }>>(token, "POST", `${org(orgId)}/members`, payload);
export const updateOrgMember = (token: string, orgId: string, adminId: number, payload: UpdateMemberPayload) =>
  send<Gated<{ member?: OrgMember }>>(token, "PUT", `${org(orgId)}/members/${adminId}`, payload);
export const removeOrgMember = (token: string, orgId: string, adminId: number) =>
  send<Gated>(token, "DELETE", `${org(orgId)}/members/${adminId}`);
export const batchOrgMembers = (token: string, orgId: string, payload: MemberBatchPayload) =>
  send<OrgBatchResult>(token, "POST", `${org(orgId)}/members/batch`, payload);
export const assignMemberDepartments = (
  token: string, orgId: string, adminId: number,
  payload: { deptIds: string[]; primaryDeptId?: string; replace: boolean },
) => send<void>(token, "PUT", `${org(orgId)}/members/${adminId}/departments`, payload);
/** 搜索可加入组织的管理员；需要 org:member:write 或 org:member:invite */
export const searchAssignableAdmins = (token: string, orgId: string, keyword: string, excludeExisting = true) =>
  get<OrgMember[]>(token, `${org(orgId)}/assignable-admins`, { keyword, excludeExisting, limit: 20 });

// ── 邀请 ──

export type InvitePayload = { adminIds: number[]; deptId?: string; orgRole?: string; isLeader?: boolean; message?: string };
export const inviteOrgMembers = (token: string, orgId: string, payload: InvitePayload) =>
  send<OrgInvitation[]>(token, "POST", `${org(orgId)}/invitations`, payload);
export const listOrgInvitations = (token: string, orgId: string, params?: { status?: string; keyword?: string; page?: number; limit?: number }) =>
  get<OrgPage<OrgInvitation>>(token, `${org(orgId)}/invitations`, params);
/** cancel 撤回待处理的；resend 让已过期 / 待处理的重新计时并再次通知 */
export const manageOrgInvitation = (token: string, orgId: string, inviteId: string, action: "cancel" | "resend") =>
  send<OrgInvitation>(token, "POST", `${org(orgId)}/invitations/${inviteId}/${action}`, {});
export const listMyInvitations = (token: string, params?: { role?: "received" | "sent"; status?: string; page?: number; limit?: number }) =>
  get<OrgPage<OrgInvitation>>(token, `${base}/org-invitations`, params);
export const respondInvitation = (token: string, inviteId: string, action: "accepted" | "rejected" | "cancelled") =>
  send<Gated<{ invitation: OrgInvitation }>>(token, "POST", `${base}/org-invitations/${inviteId}/${action}`, {});

// ── 岗位 ──

export type PositionPayload = { name: string; level?: number; description?: string };
export const listPositions = (token: string, orgId: string) => get<Position[]>(token, `${org(orgId)}/positions`);
export const createPosition = (token: string, orgId: string, payload: PositionPayload) =>
  send<Position>(token, "POST", `${org(orgId)}/positions`, payload);
export const updatePosition = (token: string, orgId: string, positionId: string, payload: PositionPayload) =>
  send<Position>(token, "PUT", `${org(orgId)}/positions/${positionId}`, payload);
export const deletePosition = (token: string, orgId: string, positionId: string) =>
  send<void>(token, "DELETE", `${org(orgId)}/positions/${positionId}`);

// ── 组织角色 ──

export type OrgRolePayload = { name: string; description?: string; permissions: string[]; isDefault?: boolean };
export const listOrgRoles = (token: string, orgId: string) =>
  get<{ roles: OrgRole[]; builtinCounts: Record<string, number> }>(token, `${org(orgId)}/roles`);
export const createOrgRole = (token: string, orgId: string, payload: OrgRolePayload) =>
  send<OrgRole>(token, "POST", `${org(orgId)}/roles`, payload);
export const updateOrgRole = (token: string, orgId: string, roleId: string, payload: OrgRolePayload) =>
  send<OrgRole>(token, "PUT", `${org(orgId)}/roles/${roleId}`, payload);
export const deleteOrgRole = (token: string, orgId: string, roleId: string) =>
  send<void>(token, "DELETE", `${org(orgId)}/roles/${roleId}`);
export const listOrgRoleGrants = (token: string, orgId: string, roleId: string) =>
  get<OrgRoleGrant[]>(token, `${org(orgId)}/roles/${roleId}/grants`);
export const grantOrgRole = (token: string, orgId: string, roleId: string, payload: { adminIds: number[]; scopeDeptId?: string }) =>
  send<Gated<{ granted: number }>>(token, "POST", `${org(orgId)}/roles/${roleId}/grants`, payload);
/** scopeDeptId：undefined 收回该成员的全部授予；"" 只收回全组织的那条；UUID 只收回那个部门的 */
export const revokeOrgRole = (token: string, orgId: string, roleId: string, adminId: number, scopeDeptId?: string) =>
  send<void>(token, "DELETE", `${org(orgId)}/roles/${roleId}/grants/${adminId}${
    scopeDeptId === undefined ? "" : `?scopeDeptId=${encodeURIComponent(scopeDeptId || "org")}`}`);

// ── 审批 ──

export type ApprovalChainPayload = { name: string; triggerType: ApprovalTrigger; steps: ApprovalStep[]; isActive?: boolean };
export const listApprovalChains = (token: string, orgId: string) =>
  get<ApprovalChain[]>(token, `${org(orgId)}/approval-chains`);
export const createApprovalChain = (token: string, orgId: string, payload: ApprovalChainPayload) =>
  send<ApprovalChain>(token, "POST", `${org(orgId)}/approval-chains`, payload);
/** 修改只影响之后发起的审批：进行中的审批带着自己的步骤快照 */
export const updateApprovalChain = (token: string, orgId: string, chainId: string, payload: { name?: string; steps?: ApprovalStep[]; isActive?: boolean }) =>
  send<ApprovalChain>(token, "PUT", `${org(orgId)}/approval-chains/${chainId}`, payload);
export const deleteApprovalChain = (token: string, orgId: string, chainId: string) =>
  send<void>(token, "DELETE", `${org(orgId)}/approval-chains/${chainId}`);

export type ApprovalListParams = { status?: string; triggerType?: string; page?: number; limit?: number };
export const listApprovalInstances = (token: string, orgId: string, params?: ApprovalListParams) =>
  get<OrgPage<ApprovalInstance>>(token, `${org(orgId)}/approvals`, params);
export const getApprovalInstance = (token: string, orgId: string, instanceId: string) =>
  get<ApprovalInstance>(token, `${org(orgId)}/approvals/${instanceId}`);
/** 把当前步骤转交给另一位在职成员；需要 org:approval:manage */
export const reassignApproval = (token: string, orgId: string, instanceId: string, payload: { adminId: number; comment?: string }) =>
  send<ApprovalInstance>(token, "POST", `${org(orgId)}/approvals/${instanceId}/reassign`, payload);
/** 已通过但自动执行失败的重新执行；需要 org:approval:manage */
export const retryApproval = (token: string, orgId: string, instanceId: string) =>
  send<ApprovalInstance>(token, "POST", `${org(orgId)}/approvals/${instanceId}/retry`, {});
/** 跨组织：pending 待我审批 / submitted 我发起的 / handled 我处理过的 */
export const listMyApprovals = (token: string, params?: { box?: "pending" | "submitted" | "handled"; page?: number; limit?: number }) =>
  get<OrgPage<ApprovalInstance>>(token, `${base}/org-approvals`, params);
export const decideApproval = (token: string, instanceId: string, payload: { action: "approved" | "rejected"; comment?: string }) =>
  send<ApprovalInstance>(token, "POST", `${base}/org-approvals/${instanceId}/decision`, payload);
export const withdrawApproval = (token: string, instanceId: string) =>
  send<ApprovalInstance>(token, "POST", `${base}/org-approvals/${instanceId}/withdraw`, {});

// ── 应用 ──

export const listOrgApps = (token: string, orgId: string) => get<OrgAppBinding[]>(token, `${org(orgId)}/apps`);
/** 可以绑定到本组织的应用：平台侧看全部，其余人只看自己有应用编辑权限的 */
export const listBindableApps = (token: string, orgId: string, keyword?: string) =>
  get<OrgBindableApp[]>(token, `${org(orgId)}/bindable-apps`, { keyword });
export const bindOrgApp = (token: string, orgId: string, payload: { appId: number; owned?: boolean }) =>
  send<Gated>(token, "POST", `${org(orgId)}/apps`, payload);
export const unbindOrgApp = (token: string, orgId: string, appId: number) =>
  send<void>(token, "DELETE", `${org(orgId)}/apps/${appId}`);

// ── 协作组 ──

export type CollabGroupPayload = { name: string; description?: string; deptIds: string[]; permissions: string[] };
export const listCollabGroups = (token: string, orgId: string) =>
  get<CollaborationGroup[]>(token, `${org(orgId)}/collab-groups`);
export const createCollabGroup = (token: string, orgId: string, payload: CollabGroupPayload) =>
  send<CollaborationGroup>(token, "POST", `${org(orgId)}/collab-groups`, payload);
export const updateCollabGroup = (token: string, orgId: string, groupId: string, payload: CollabGroupPayload) =>
  send<CollaborationGroup>(token, "PUT", `${org(orgId)}/collab-groups/${groupId}`, payload);
export const deleteCollabGroup = (token: string, orgId: string, groupId: string) =>
  send<void>(token, "DELETE", `${org(orgId)}/collab-groups/${groupId}`);

// ── 导入导出 ──
//
// 导出是 xlsx 二进制，不能走 apiRequest；令牌只在 Authorization 头里，裸 <a href> 会 401。

async function downloadXLSX(token: string, path: string, fallbackName: string) {
  const response = await fetch(joinApiUrl(path), {
    headers: { Authorization: `Bearer ${token}`, "X-Admin-Token": token },
    cache: "no-store",
  });
  if (!response.ok) {
    let message = `导出失败（HTTP ${response.status}）`;
    try {
      const body = await response.json();
      if (body?.message) message = body.message;
    } catch {
      // 响应不是 JSON，保留默认提示
    }
    throw new ApiError(message, { status: response.status });
  }
  const blob = await response.blob();
  const match = /filename\*=UTF-8''([^;]+)/i.exec(response.headers.get("content-disposition") || "");
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = match ? decodeURIComponent(match[1]) : fallbackName;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

export const downloadOrgExport = (token: string, orgId: string) =>
  downloadXLSX(token, `${org(orgId)}/export`, "组织架构.xlsx");
export const downloadImportTemplate = (token: string, orgId: string) =>
  downloadXLSX(token, `${org(orgId)}/import-template`, "组织架构导入模板.xlsx");
export function importOrganization(token: string, orgId: string, file: File, dryRun: boolean) {
  const form = new FormData();
  form.append("file", file);
  form.append("dryRun", String(dryRun));
  return apiRequest<OrgImportResult>(`${org(orgId)}/import`, { method: "POST", token, body: form });
}
