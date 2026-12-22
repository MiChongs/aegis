// 组织域类型。
//
// 实体 id 一律是后端下发的 UUID 字符串；只有 adminId / appId 是数字，
// 它们属于管理员与应用两个既有主键空间。
// 组织、部门、岗位、角色的代码与工号全部由系统生成，前端没有录入入口。

export type OrgContact = { name: string; email: string; phone: string };
export type OrgQuota = { memberLimit: number; deptLimit: number; appLimit: number };
export type OrgStats = { memberCount: number; deptCount: number; appCount: number; childCount: number };

/** 库里存的状态 */
export type OrgStatus = "active" | "suspended" | "archived";
/** 实际生效的状态：到期后即便 status 仍是 active 也按 expired 处理 */
export type OrgEffectiveStatus = OrgStatus | "expired";

/** 组织规则：每一项都在服务端有执行点 */
export type OrgRules = {
  /** 加入时自动发放工号：前缀 + 补零流水 */
  employeeNo: { auto: boolean; prefix: string; digits: number };
  /** 部门负责人（及其代理人）自动拥有所辖子树的部门与成员管理权限 */
  leaderManage: boolean;
  /** 邀请有效天数，1–90 */
  inviteExpireDays: number;
  /** 成员能否自行退出组织 */
  allowSelfLeave: boolean;
  /** 普通成员与访客看得到的范围：all 全组织，dept 仅所在部门子树 */
  memberVisibility: "all" | "dept";
};

export type Organization = {
  id: string;
  parentId?: string;
  parentName?: string;
  depth: number;
  name: string;
  code: string;
  kind: string;
  description: string;
  logoURL: string;
  status: OrgStatus;
  effectiveStatus: OrgEffectiveStatus;
  statusReason?: string;
  statusChangedAt?: string | null;
  ownerId?: number | null;
  ownerName?: string;
  ownerAccount?: string;
  ownerAvatar?: string;
  contact: OrgContact;
  industry: string;
  region: string;
  quota: OrgQuota;
  expiresAt?: string | null;
  rules: OrgRules;
  stats: OrgStats;
  createdBy?: number | null;
  createdAt: string;
  updatedAt: string;
  /** 当前查看者在该组织中的角色；不是成员时缺省 */
  viewerRole?: string;
};

export type OrganizationNode = Organization & { children: OrganizationNode[] };

/**
 * 调用者在某组织内的有效权限，按钮显隐一律读它，与服务端判定同源。
 * permissions 是「在任意范围内持有」的并集；wide 是对整个组织生效的部分；
 * 只在某些部门内生效的在 scopes 里（deptIds 已展开到子部门）。
 */
export type OrgAccess = {
  orgId: string;
  adminId: number;
  isSuperAdmin: boolean;
  /** 持有任意平台级组织权限（跨组织管理） */
  isPlatformAdmin: boolean;
  /** 由平台级授权直接带来的权限 */
  platformPermissions: string[];
  orgRole: string;
  customRoles: string[];
  permissions: string[];
  wide: string[];
  scopes: OrgAccessScope[];
};

export type OrgAccessScope = {
  /** role 部门范围的角色授予 / leader 部门负责人 / delegate 代理 / collab 协作组 / visibility 所在部门可见 */
  source: "role" | "leader" | "delegate" | "collab" | "visibility";
  label: string;
  permissions: string[];
  deptIds: string[];
};

/** 目录页顶部的跨组织统计，范围是调用者看得到的组织 */
export type OrgSummary = {
  /** 当前调用者是否能看到全部组织 */
  allOrganizations: boolean;
  /** 能否创建顶级组织 */
  canCreateRoot: boolean;
  /** 平台级组织权限（对全部组织生效），用于列表上的行内操作 */
  platformPermissions: string[];
  total: number;
  active: number;
  suspended: number;
  archived: number;
  expired: number;
  /** 30 天内到期 */
  expiringSoon: number;
  members: number;
  departments: number;
  apps: number;
  /** 成员数达到配额 90% 及以上的组织数 */
  nearQuota: number;
  myPendingApprovals: number;
  myPendingInvitations: number;
};

export type Department = {
  id: string;
  orgId: string;
  parentId?: string;
  depth: number;
  name: string;
  code: string;
  kind: string;
  description: string;
  sortOrder: number;
  leaderId?: number | null;
  leaderName?: string;
  leaderAvatar?: string;
  status: "active" | "disabled";
  memberLimit: number;
  memberCount: number;
  totalMemberCount: number;
  childCount: number;
  createdAt: string;
  updatedAt: string;
};
export type DepartmentNode = Department & { children: DepartmentNode[] };
export type DeptRef = { id: string; name: string; fullName?: string; isLeader?: boolean; memberCount?: number };

/** 批量建部门的一个节点，可嵌套 */
export type DeptOutline = { name: string; kind?: string; children?: DeptOutline[] };

export type OrgMemberStatus = "active" | "suspended" | "left";
export type OrgMember = {
  id: string;
  orgId: string;
  adminId: number;
  account: string;
  displayName: string;
  email: string;
  avatar: string;
  orgRole: string;
  primaryDept?: DeptRef;
  departments: DeptRef[];
  /** 自定义角色（列表与详情都带） */
  roles: { id: string; name: string; scopeDept?: DeptRef }[];
  employeeNo: string;
  title: string;
  status: OrgMemberStatus;
  joinedAt: string;
  leftAt?: string | null;
  invitedBy?: number | null;
  isSuperAdmin?: boolean;
};

export type DepartmentMember = {
  adminId: number;
  account: string;
  displayName: string;
  avatar: string;
  orgRole: string;
  isLeader: boolean;
  joinedAt: string;
  positionId?: string;
  positionName?: string;
  jobTitle?: string;
  reportingTo?: number | null;
  reportingName?: string;
  delegateTo?: number | null;
  delegateName?: string;
  delegateExpiresAt?: string | null;
};

/** 全组织的汇报关系，一次取齐（架构图用） */
export type ReportingLine = {
  deptId: string;
  adminId: number;
  account: string;
  displayName: string;
  avatar: string;
  jobTitle: string;
  positionName?: string;
  isLeader: boolean;
  reportingTo?: number | null;
};

/** 「这个人为什么有 / 没有这些权限」 */
export type OrgMemberAccess = {
  member: OrgMember;
  access: OrgAccess;
  /** 每项权限的来源，按权限目录顺序，未持有的 sources 为空 */
  items: { code: string; name: string; group: string; wide: boolean; sources: string[] }[];
};

export type Position = {
  id: string;
  orgId: string;
  name: string;
  code: string;
  level: number;
  description: string;
  memberCount: number;
  createdAt: string;
};

export type OrgRole = {
  id: string;
  orgId: string;
  roleKey: string;
  name: string;
  description: string;
  permissions: string[];
  /** 新成员加入时自动授予 */
  isDefault: boolean;
  memberCount: number;
  createdAt: string;
  updatedAt: string;
};
export type OrgRoleGrant = {
  id: string;
  roleId: string;
  roleName: string;
  adminId: number;
  account: string;
  displayName: string;
  avatar: string;
  scopeDept?: DeptRef;
  grantedBy?: number | null;
  grantedByName?: string;
  grantedAt: string;
};

export type OrgInvitationStatus = "pending" | "accepted" | "rejected" | "expired" | "cancelled";
export type OrgInvitation = {
  id: string;
  orgId: string;
  orgName: string;
  deptId?: string;
  deptName?: string;
  inviterId: number;
  inviterName: string;
  inviteeId: number;
  inviteeName: string;
  inviteeAccount: string;
  inviteeAvatar: string;
  orgRole: string;
  isLeader: boolean;
  status: OrgInvitationStatus;
  message: string;
  respondedAt?: string | null;
  expiresAt: string;
  createdAt: string;
};

export type OrgActivityLog = {
  id: string;
  orgId: string;
  actorId?: number | null;
  actorName?: string;
  actorAvatar?: string;
  action: string;
  targetType?: string;
  targetId?: string;
  summary: string;
  detail?: Record<string, unknown>;
  createdAt: string;
};

export type OrgAppBinding = {
  orgId: string;
  appId: number;
  appName: string;
  appKey?: string;
  /** true 归该组织所有；false 只是授权访问 */
  owned: boolean;
  createdAt: string;
};
export type OrgBindableApp = { appId: number; appName: string; appKey?: string; ownerOrgName?: string };

export type OrgOverviewStats = {
  memberTotal: number;
  memberActive: number;
  memberSuspended: number;
  /** 近 30 天加入 */
  memberJoined30d: number;
  deptTotal: number;
  deptMaxDepth: number;
  /** 没有负责人的部门数（仅启用中的） */
  deptNoLeader: number;
  positionTotal: number;
  roleTotal: number;
  appTotal: number;
  pendingInvites: number;
  pendingApprovals: number;
  unassignedMembers: number;
  childOrgs: number;
};
export type OrgOverview = {
  organization: Organization;
  stats: OrgOverviewStats;
  roleBreakdown: Record<string, number>;
  /** 人数最多的部门，memberCount 含子部门 */
  topDepartments: DeptRef[];
  /** 近 12 周每周加入人数，旧 → 新 */
  joinTrend: { week: string; count: number }[];
  children: { id: string; name: string; code: string; kind: string; status: string; memberCount: number }[];
  recentActivity: OrgActivityLog[];
};

export type OrgPage<T> = { items: T[]; page: number; limit: number; total: number; totalPages: number };

// ── 审批 ──

export type ApprovalTrigger =
  | "member_join" | "member_leave" | "dept_create" | "dept_delete" | "role_change" | "app_bind";

export type ApprovalStep = {
  name?: string;
  approverType: "leader" | "position" | "admin" | "org_role";
  /** admin */
  approverId?: number;
  approverName?: string;
  /** position：岗位 UUID */
  positionId?: string;
  positionName?: string;
  /** org_role：owner / admin / manager … */
  approverRole?: string;
};
export type ApprovalChain = {
  id: string;
  orgId: string;
  name: string;
  triggerType: ApprovalTrigger;
  steps: ApprovalStep[];
  isActive: boolean;
  createdAt: string;
  updatedAt: string;
};
export type ApproverRef = { adminId: number; account: string; displayName: string; avatar: string };
export type ApprovalStepResult = {
  step: number;
  approverId: number;
  approverName?: string;
  action: "approved" | "rejected" | "auto" | "reassigned";
  comment: string;
  at: string;
};
export type ApprovalInstance = {
  id: string;
  chainId?: string;
  chainName: string;
  orgId: string;
  orgName: string;
  triggerType: ApprovalTrigger;
  /** 一句话说明申请内容，如「将 张三 加入组织」 */
  summary: string;
  requesterId: number;
  requesterName: string;
  requesterAvatar: string;
  subjectData: Record<string, unknown>;
  steps: ApprovalStep[];
  currentStep: number;
  totalSteps: number;
  status: "pending" | "approved" | "rejected" | "cancelled";
  stepsResult: ApprovalStepResult[];
  /** 当前步骤待处理的人 */
  pendingApprovers: ApproverRef[];
  /** 通过之后的自动执行结果；未通过时为空串 */
  executeStatus: "" | "pending" | "running" | "done" | "failed";
  executeError?: string;
  finishedAt?: string | null;
  createdAt: string;
  updatedAt: string;
};

export type CollaborationGroup = {
  id: string;
  orgId: string;
  name: string;
  description: string;
  departments: DeptRef[];
  /** 组内部门的成员在组内全部部门里互相拥有的权限（只含 scopable 的权限点） */
  permissions: string[];
  memberCount: number;
  createdAt: string;
};

/** 可能被审批拦下的写操作统一返回这个形状：approval 非空 = 已提交审批、尚未生效 */
export type Gated<T extends object = object> = T & { approval?: ApprovalInstance | null };

export type OrgBatchResult = {
  succeeded: number[];
  /** 进入审批的成员 */
  pending: number[];
  failed: { adminId: number; message: string }[];
};

export type OrgImportIssue = { rowNo: number; field: string; value: string; message: string; fatal: boolean };
export type OrgImportResult = {
  dryRun: boolean;
  totalRows: number;
  deptCreated: number;
  memberAdded: number;
  memberUpdated: number;
  skipped: number;
  issues: OrgImportIssue[];
};

// ── 元数据 ──

export type OrgOption = { value: string; label: string };
export type OrgBuiltinRole = { key: string; name: string; description: string; level: number };
export type OrgPermissionItem = {
  code: string;
  name: string;
  /** 能否限定在部门范围内生效 */
  scopable: boolean;
  danger: boolean;
};
export type OrgPermissionGroup = { key: string; name: string; permissions: OrgPermissionItem[] };
export type OrgRolePreset = { key: string; name: string; description: string; permissions: string[] };
export type OrgMetadata = {
  builtinRoles: OrgBuiltinRole[];
  permissionCatalog: OrgPermissionGroup[];
  /** owner 是 ["*"] */
  rolePermissions: Record<string, string[]>;
  /** 新建自定义角色时可选的起点 */
  rolePresets: OrgRolePreset[];
  orgKinds: OrgOption[];
  deptKinds: OrgOption[];
  orgStatuses: OrgOption[];
  deptStatuses: OrgOption[];
  memberStatuses: OrgOption[];
  invitationStatuses: OrgOption[];
  approvalTriggers: OrgOption[];
  approvalStatuses: OrgOption[];
  approverTypes: OrgOption[];
  deleteStrategies: OrgOption[];
  /** 操作日志的动作代码 → 中文 */
  activityActions: OrgOption[];
  defaultRules: OrgRules;
};
