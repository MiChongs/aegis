import { ApiError, apiRequest, buildQuery, joinApiUrl } from "./client";

// 平台治理 API（/api/admin/platform/*）与应用侧治理中心（/api/admin/apps/{appKey}/governance*）。
//
// 与 /api/admin/apps/{appKey}/* 的分工：那一组是**应用作用域**（应用管理员改自己的配置），
// /api/admin/platform/ 这一组是**全局作用域**（平台管理员改治理结论）。后端对 platform 前缀
// 恒按全局作用域鉴权，因此应用级管理员即使被授了 platform:app:govern 也进不来 ——
// 不存在「被冻结的应用自己给自己解封」。

export type GovernanceState = "active" | "restricted" | "frozen" | "suspended" | "banned" | "archived";

export type GovernanceAction =
  | "restrict"
  | "freeze"
  | "suspend"
  | "ban"
  | "archive"
  | "restore"
  | "update"
  | "expire"
  | "appeal_approved"
  | "appeal_partial"
  | "escalate"
  | "revoke_sessions";

export type GovernanceAppealStatus =
  | "none"
  | "pending"
  | "reviewing"
  | "need_info"
  | "approved"
  | "partial"
  | "rejected"
  | "withdrawn";

export type GovernanceRestrictions = {
  blockLogin: boolean;
  blockRegister: boolean;
  blockApi: boolean;
  blockPayment: boolean;
  blockStorage: boolean;
  blockNotification: boolean;
  blockAdminWrite: boolean;
};

export type GovernanceAttachment = {
  ref: string;
  name: string;
  contentType?: string;
  size?: number;
  url?: string;
};

export type Governance = {
  appid: number;
  appName?: string;
  appKey?: string;
  state: GovernanceState;
  reason?: string;
  restrictions: GovernanceRestrictions;
  evidence?: Record<string, unknown>;
  startAt?: string;
  endAt?: string;
  operatorAdminId?: number;
  operatorName?: string;
  lastAction?: string;
  appealStatus: GovernanceAppealStatus;
  caseId?: number;
  createdAt?: string;
  updatedAt?: string;
};

export type GovernanceActionRecord = {
  id: number;
  appid: number;
  appName?: string;
  appKey?: string;
  action: GovernanceAction;
  fromState: GovernanceState;
  toState: GovernanceState;
  reason?: string;
  restrictions: GovernanceRestrictions;
  evidence?: Record<string, unknown>;
  endAt?: string;
  operatorAdminId?: number;
  operatorName?: string;
  operatorIp?: string;
  revokedSessions: number;
  caseId?: number;
  note?: string;
  createdAt: string;
};

export type PartialRelief = {
  state: GovernanceState;
  restrictions?: GovernanceRestrictions;
  endAt?: string;
  durationSeconds?: number;
};

export type GovernanceAppeal = {
  id: number;
  appid: number;
  appName?: string;
  appKey?: string;
  actionId?: number;
  caseId?: number;
  stateSnapshot?: string;
  content: string;
  attachments: GovernanceAttachment[];
  submittedByAdminId?: number;
  submittedByName?: string;
  status: GovernanceAppealStatus;
  level: number;
  parentAppealId?: number;
  assigneeAdminId?: number;
  assigneeName?: string;
  claimedAt?: string;
  dueAt?: string;
  overdue: boolean;
  reviewAdminId?: number;
  reviewAdminName?: string;
  reviewNote?: string;
  internalNote?: string;
  decision?: PartialRelief;
  reviewedAt?: string;
  lastMessageAt?: string;
  messageCount: number;
  createdAt: string;
  updatedAt: string;
};

export type GovernanceAppealMessage = {
  id: number;
  appealId: number;
  appid: number;
  side: "app" | "platform" | "system";
  kind: "message" | "request_info" | "status" | "decision";
  authorAdminId?: number;
  authorName?: string;
  content: string;
  attachments: GovernanceAttachment[];
  internal: boolean;
  createdAt: string;
};

export type AppealEligibility = {
  canSubmit: boolean;
  blockedReason?: "not_governed" | "open_appeal" | "limit_reached" | "cooldown";
  message?: string;
  used: number;
  maxPerEpisode: number;
  remaining: number;
  nextAllowedAt?: string;
  openAppealId?: number;
  minLength: number;
  maxLength: number;
  slaHours: number;
  canEscalate: boolean;
  escalateAppealId?: number;
  escalateDeadline?: string;
};

export type GovernanceCaseStatus = "open" | "rectifying" | "enforced" | "closed";
export type GovernanceCaseOutcome = "" | "violated" | "rectified" | "dismissed";
export type GovernanceSeverity = "low" | "medium" | "high" | "critical";

export type GovernanceCase = {
  id: number;
  appid: number;
  appName?: string;
  appKey?: string;
  title: string;
  category: string;
  severity: GovernanceSeverity;
  status: GovernanceCaseStatus;
  outcome?: GovernanceCaseOutcome;
  source: "manual" | "signal";
  signalKey?: string;
  summary?: string;
  publicSummary?: string;
  assigneeAdminId?: number;
  assigneeName?: string;
  createdByAdminId?: number;
  createdByName?: string;
  metricsSnapshot?: Record<string, number | string>;
  strikePoints: number;
  closeNote?: string;
  closedAt?: string;
  closedByName?: string;
  createdAt: string;
  updatedAt: string;
  evidenceCount: number;
  actionCount: number;
  openNotices: number;
};

export type GovernanceCaseEvent = {
  id: number;
  caseId: number;
  appid: number;
  kind: string;
  actorAdminId?: number;
  actorName?: string;
  content?: string;
  data?: Record<string, unknown>;
  createdAt: string;
};

export type GovernanceEvidenceKind = "text" | "link" | "file" | "metrics";

export type GovernanceEvidence = {
  id: number;
  caseId: number;
  appid: number;
  kind: GovernanceEvidenceKind;
  title?: string;
  content?: string;
  url?: string;
  attachment?: GovernanceAttachment;
  visibleToApp: boolean;
  createdByName?: string;
  createdAt: string;
};

export type GovernancePublicCase = {
  id: number;
  title: string;
  category: string;
  severity: GovernanceSeverity;
  status: GovernanceCaseStatus;
  outcome?: GovernanceCaseOutcome;
  publicSummary?: string;
  strikePoints: number;
  evidence: GovernanceEvidence[];
  closedAt?: string;
  createdAt: string;
};

export type NoticeStatus = "open" | "submitted" | "accepted" | "escalated" | "overdue" | "cancelled";
export type NoticeItemStatus = "pending" | "submitted" | "accepted" | "rejected";

export type NoticeEscalation = {
  action: GovernanceAction;
  durationSeconds?: number;
  restrictions?: GovernanceRestrictions;
  reason?: string;
  revokeSessions?: boolean;
};

export type GovernanceNoticeItem = {
  id: number;
  noticeId: number;
  seq: number;
  requirement: string;
  status: NoticeItemStatus;
  response?: string;
  attachments: GovernanceAttachment[];
  respondedByName?: string;
  respondedAt?: string;
  reviewNote?: string;
  reviewedByName?: string;
  reviewedAt?: string;
};

export type GovernanceNotice = {
  id: number;
  appid: number;
  appName?: string;
  appKey?: string;
  caseId?: number;
  title: string;
  content?: string;
  deadlineAt: string;
  status: NoticeStatus;
  escalation?: NoticeEscalation;
  escalatedActionId?: number;
  escalationError?: string;
  issuedByName?: string;
  resolvedAt?: string;
  items: GovernanceNoticeItem[];
  createdAt: string;
  updatedAt: string;
};

export type GovernanceStrike = {
  id: number;
  appid: number;
  appName?: string;
  appKey?: string;
  caseId?: number;
  points: number;
  category: string;
  severity: GovernanceSeverity;
  reason?: string;
  expiresAt: string;
  revokedAt?: string;
  revokedByName?: string;
  revokeReason?: string;
  createdByName?: string;
  createdAt: string;
  active: boolean;
};

export type CreditLevel = "good" | "watch" | "warning" | "danger";

export type GovernanceCredit = {
  score: number;
  activePoints: number;
  activeStrikes: number;
  level: CreditLevel;
  recommendation?: GovernanceState;
  nextExpiryAt?: string;
  restoreAt?: string;
};

export type ScheduleStatus = "pending" | "executed" | "cancelled" | "failed";

export type GovernanceActionInput = {
  action: GovernanceAction;
  reason?: string;
  restrictions?: GovernanceRestrictions;
  endAt?: string;
  durationSeconds?: number;
  revokeSessions?: boolean;
  notifyAdmins?: boolean;
  caseId?: number;
  note?: string;
};

export type GovernanceSchedule = {
  id: number;
  appid: number;
  appName?: string;
  appKey?: string;
  caseId?: number;
  input: GovernanceActionInput;
  executeAt: string;
  status: ScheduleStatus;
  error?: string;
  executedActionId?: number;
  executedAt?: string;
  actorCanDanger: boolean;
  createdByName?: string;
  cancelledByName?: string;
  cancelReason?: string;
  createdAt: string;
  updatedAt: string;
};

export type GovernanceProfile = {
  appid: number;
  watched: boolean;
  watchReason?: string;
  tags: string[];
  note?: string;
  updatedByName?: string;
  updatedAt?: string;
};

export type GovernanceSignalKind = "register_surge" | "login_failure" | "banned_ratio" | "refund_ratio";

export type GovernanceSignal = {
  kind: GovernanceSignalKind;
  level: "warning" | "critical";
  appid: number;
  appName: string;
  appKey: string;
  state: GovernanceState;
  value: number;
  threshold: number;
  count: number;
  baseline: number;
  message: string;
  caseId?: number;
};

export type PlatformAppOverviewItem = {
  appid: number;
  name: string;
  appKey?: string;
  status: boolean;
  loginStatus: boolean;
  registerStatus: boolean;
  state: GovernanceState;
  reason?: string;
  restrictions: GovernanceRestrictions;
  startAt?: string;
  endAt?: string;
  operatorName?: string;
  lastAction?: string;
  appealStatus: GovernanceAppealStatus;
  totalUsers: number;
  disabledUsers: number;
  bannedUsers: number;
  newUsersToday: number;
  loginSuccessToday: number;
  loginFailureToday: number;
  adminCount: number;
  creditScore: number;
  activePoints: number;
  watched: boolean;
  tags: string[];
  openCases: number;
  openNotices: number;
  pendingSchedules: number;
  createdAt: string;
  updatedAt: string;
};

export type PlatformOverviewSummary = {
  totalApps: number;
  activeApps: number;
  governedApps: number;
  stateCounts: Record<string, number>;
  totalUsers: number;
  newUsersToday: number;
  loginsToday: number;
  pendingAppeals: number;
  expiringSoon: number;
};

export type PlatformOverviewResult = {
  items: PlatformAppOverviewItem[];
  summary: PlatformOverviewSummary;
  page: number;
  limit: number;
  total: number;
  totalPages: number;
};

export type Paged<T> = { items: T[]; page: number; limit: number; total: number; totalPages: number };

export type GovernanceStateMeta = {
  key: GovernanceState;
  name: string;
  description: string;
  action: GovernanceAction;
  severity: number;
  permanent: boolean;
  requiresDanger: boolean;
  restrictions: GovernanceRestrictions;
  customizable: boolean;
};

export type GovernanceCapabilityMeta = {
  key: string;
  field: keyof GovernanceRestrictions;
  name: string;
  description: string;
  enforcement: string;
};

export type GovernanceOption = { key: string; name: string; description?: string };

export type GovernanceCatalog = {
  states: GovernanceStateMeta[];
  capabilities: GovernanceCapabilityMeta[];
  durations: { label: string; seconds: number }[];
  categories: GovernanceOption[];
  severities: GovernanceOption[];
  signals: GovernanceOption[];
};

export type GovernancePolicy = {
  appeal: {
    minLength: number;
    maxLength: number;
    maxPerEpisode: number;
    cooldownHours: number;
    slaHours: number;
    secondLevel: boolean;
    secondLevelWindowDays: number;
  };
  strike: {
    validityDays: number;
    points: Record<GovernanceSeverity, number>;
    thresholds: { restrict: number; freeze: number; suspend: number; ban: number };
  };
  notice: { defaultDays: number; maxItems: number; remindBeforeHours: number };
  signals: {
    registerSurgeRatio: number;
    registerSurgeMin: number;
    loginFailureRatio: number;
    loginFailureMin: number;
    bannedRatio: number;
    bannedMin: number;
    refundRatio: number;
    refundMin: number;
  };
  meta?: { updatedBy?: number; updatedAt: string };
};

export type GovernanceDashboard = {
  summary: PlatformOverviewSummary;
  cases: {
    open: number;
    rectifying: number;
    enforced: number;
    closedLast30d: number;
    bySeverity: Record<string, number>;
    byCategory: Record<string, number>;
    mineOpen: number;
    unassignedOpen: number;
  };
  appeals: {
    pending: number;
    reviewing: number;
    needInfo: number;
    overdue: number;
    mineOpen: number;
    decidedLast30d: Record<string, number>;
    avgHandleHours: number;
  };
  notices: { open: number; submitted: number; dueSoon: number; overdue: number; escalatedLast30d: number };
  schedules: GovernanceSchedule[];
  trend: { date: string; punitive: number; relief: number; appeals: number }[];
  expiring: Governance[];
  lowCredit: { appid: number; appName: string; appKey: string; state: GovernanceState; score: number; activePoints: number }[];
  recent: GovernanceActionRecord[];
  signals: GovernanceSignal[];
  watched: number;
};

export type GovernanceWorkspace = {
  governance: Governance;
  app?: PlatformAppOverviewItem;
  profile: GovernanceProfile;
  credit: GovernanceCredit;
  strikes: GovernanceStrike[];
  cases: GovernanceCase[];
  notices: GovernanceNotice[];
  appeals: GovernanceAppeal[];
  schedules: GovernanceSchedule[];
  actions: GovernanceActionRecord[];
  signals: GovernanceSignal[];
  eligibility: AppealEligibility;
  canGovern: boolean;
  canDanger: boolean;
  canReview: boolean;
};

export type GovernanceCaseDetail = {
  case: GovernanceCase;
  events: GovernanceCaseEvent[];
  evidence: GovernanceEvidence[];
  actions: GovernanceActionRecord[];
  notices: GovernanceNotice[];
  appeals: GovernanceAppeal[];
  strikes: GovernanceStrike[];
  schedules: GovernanceSchedule[];
  suggestedPoints: number;
};

export type GovernanceAppealDetail = {
  appeal: GovernanceAppeal;
  messages: GovernanceAppealMessage[];
  governance: Governance;
  parent?: GovernanceAppeal;
  history: GovernanceAppeal[];
  case?: GovernanceCase;
  credit: GovernanceCredit;
  canReview: boolean;
  reviewBlockedReason?: string;
};

export type AppGovernanceCenter = {
  governance: Governance;
  credit: GovernanceCredit;
  strikes: GovernanceStrike[];
  cases: GovernancePublicCase[];
  notices: GovernanceNotice[];
  appeals: GovernanceAppeal[];
  schedules: GovernanceSchedule[];
  history: GovernanceActionRecord[];
  eligibility: AppealEligibility;
  recentActions: GovernanceActionRecord[];
  pendingAppeal?: GovernanceAppeal;
  canGovern: boolean;
  canDanger: boolean;
  canAppeal: boolean;
  serverTime: string;
};

export type AppAppealDetail = {
  appeal: GovernanceAppeal;
  messages: GovernanceAppealMessage[];
  parent?: GovernanceAppeal;
};

export type BatchGovernanceResult = {
  requested: number;
  succeeded: number;
  failed: number;
  items: { appid: number; appName?: string; ok: boolean; state?: GovernanceState; error?: string }[];
};

// ── 查询参数 ──

export type PlatformOverviewParams = {
  keyword?: string;
  state?: string;
  governed?: boolean;
  focus?: string;
  tag?: string;
  sortBy?: string;
  sortOrder?: "asc" | "desc";
  page?: number;
  limit?: number;
};

export type GovernanceActionParams = {
  appid?: number;
  caseId?: number;
  action?: string;
  state?: string;
  kind?: "punitive" | "relief";
  keyword?: string;
  from?: string;
  to?: string;
  page?: number;
  limit?: number;
};

export type GovernanceAppealParams = {
  appid?: number;
  status?: string;
  keyword?: string;
  open?: boolean;
  closed?: boolean;
  level?: number;
  assigneeId?: number;
  overdue?: boolean;
  page?: number;
  limit?: number;
};

export type GovernanceCaseParams = {
  appid?: number;
  status?: string;
  open?: boolean;
  severity?: string;
  category?: string;
  assignee?: "me" | "none";
  keyword?: string;
  page?: number;
  limit?: number;
};

export type GovernanceNoticeParams = { appid?: number; status?: string; open?: boolean; overdue?: boolean; page?: number; limit?: number };
export type GovernanceStrikeParams = { appid?: number; active?: boolean; page?: number; limit?: number };
export type GovernanceScheduleParams = { appid?: number; status?: string; page?: number; limit?: number };

const P = "/api/admin/platform";
const app = (appKey: string | number) => `/api/admin/apps/${encodeURIComponent(String(appKey))}/governance`;
const papp = (appKey: string | number) => `${P}/apps/${encodeURIComponent(String(appKey))}`;
const post = (token: string, body?: unknown) => ({ method: "POST", token, body: JSON.stringify(body ?? {}) });

// ── 平台侧 ──

export const getGovernanceCatalog = (token: string) => apiRequest<GovernanceCatalog>(`${P}/catalog`, { token });

export const getGovernanceDashboard = (token: string, tz: string) =>
  apiRequest<GovernanceDashboard>(`${P}/governance/dashboard${buildQuery({ tz })}`, { token });

export const listGovernanceSignals = (token: string) => apiRequest<GovernanceSignal[]>(`${P}/governance/signals`, { token });

export const listGovernanceTags = (token: string) =>
  apiRequest<{ tag: string; count: number }[]>(`${P}/governance/tags`, { token });

export const getGovernancePolicy = (token: string) => apiRequest<GovernancePolicy>(`${P}/governance/settings`, { token });

export const saveGovernancePolicy = (token: string, policy: GovernancePolicy) =>
  apiRequest<GovernancePolicy>(`${P}/governance/settings`, { method: "PUT", token, body: JSON.stringify(policy) });

export const listPlatformApps = (token: string, params: PlatformOverviewParams = {}) =>
  apiRequest<PlatformOverviewResult>(`${P}/apps${buildQuery(params)}`, { token });

export const getPlatformAppGovernance = (token: string, appKey: string | number) =>
  apiRequest<GovernanceWorkspace>(`${papp(appKey)}/governance`, { token });

export const applyPlatformAppGovernance = (token: string, appKey: string | number, payload: GovernanceActionInput) =>
  apiRequest<{ governance: Governance; action: GovernanceActionRecord }>(`${papp(appKey)}/governance`, post(token, payload));

export const batchApplyGovernance = (token: string, payload: GovernanceActionInput & { appids: number[] }) =>
  apiRequest<BatchGovernanceResult>(`${P}/apps/batch-governance`, post(token, payload));

export const revokePlatformAppSessions = (token: string, appKey: string | number, reason: string) =>
  apiRequest<GovernanceActionRecord>(`${papp(appKey)}/revoke-sessions`, post(token, { reason }));

export const updateGovernanceProfile = (
  token: string,
  appKey: string | number,
  payload: { watched: boolean; watchReason?: string; tags: string[]; note?: string }
) => apiRequest<GovernanceProfile>(`${papp(appKey)}/profile`, { method: "PUT", token, body: JSON.stringify(payload) });

export type CaseInputPayload = {
  title?: string;
  category?: string;
  severity?: string;
  summary?: string;
  publicSummary?: string;
  signal?: string;
  assignToMe?: boolean;
};

export const createGovernanceCase = (token: string, appKey: string | number, payload: CaseInputPayload) =>
  apiRequest<GovernanceCase>(`${papp(appKey)}/cases`, post(token, payload));

export type NoticeInputPayload = {
  caseId?: number;
  title: string;
  content?: string;
  deadlineAt?: string;
  deadlineDays?: number;
  items: string[];
  escalation?: NoticeEscalation;
  notifyAdmins?: boolean;
};

export const createGovernanceNotice = (token: string, appKey: string | number, payload: NoticeInputPayload) =>
  apiRequest<GovernanceNotice>(`${papp(appKey)}/notices`, post(token, payload));

export const createGovernanceStrike = (
  token: string,
  appKey: string | number,
  payload: { caseId?: number; points: number; category?: string; severity?: string; reason: string; validityDays?: number }
) => apiRequest<GovernanceStrike>(`${papp(appKey)}/strikes`, post(token, payload));

export const createGovernanceSchedule = (
  token: string,
  appKey: string | number,
  payload: { executeAt: string; action: GovernanceActionInput }
) => apiRequest<GovernanceSchedule>(`${papp(appKey)}/schedules`, post(token, payload));

export const listGovernanceActions = (token: string, params: GovernanceActionParams = {}) =>
  apiRequest<Paged<GovernanceActionRecord>>(`${P}/governance/actions${buildQuery(params)}`, { token });

export const listGovernanceAppeals = (token: string, params: GovernanceAppealParams = {}) =>
  apiRequest<Paged<GovernanceAppeal>>(`${P}/governance/appeals${buildQuery(params)}`, { token });

export const getGovernanceAppeal = (token: string, appealId: number) =>
  apiRequest<GovernanceAppealDetail>(`${P}/governance/appeals/${appealId}`, { token });

export const claimGovernanceAppeal = (token: string, appealId: number) =>
  apiRequest<GovernanceAppeal>(`${P}/governance/appeals/${appealId}/claim`, post(token));

export const releaseGovernanceAppeal = (token: string, appealId: number) =>
  apiRequest<GovernanceAppeal>(`${P}/governance/appeals/${appealId}/release`, post(token));

export type AppealMessagePayload = {
  content: string;
  attachments?: GovernanceAttachment[];
  internal?: boolean;
  requestInfo?: boolean;
};

export const sendPlatformAppealMessage = (token: string, appealId: number, payload: AppealMessagePayload) =>
  apiRequest<{ message: GovernanceAppealMessage; appeal: GovernanceAppeal }>(`${P}/governance/appeals/${appealId}/messages`, post(token, payload));

export type AppealReviewPayload = {
  decision: "approved" | "partial" | "rejected";
  note?: string;
  internalNote?: string;
  restore?: boolean;
  partial?: PartialRelief;
};

export const reviewGovernanceAppeal = (token: string, appealId: number, payload: AppealReviewPayload) =>
  apiRequest<GovernanceAppeal>(`${P}/governance/appeals/${appealId}/review`, post(token, payload));

export const listGovernanceCases = (token: string, params: GovernanceCaseParams = {}) =>
  apiRequest<Paged<GovernanceCase>>(`${P}/governance/cases${buildQuery(params)}`, { token });

export const getGovernanceCase = (token: string, caseId: number) =>
  apiRequest<GovernanceCaseDetail>(`${P}/governance/cases/${caseId}`, { token });

export const updateGovernanceCase = (token: string, caseId: number, payload: CaseInputPayload) =>
  apiRequest<GovernanceCase>(`${P}/governance/cases/${caseId}`, { method: "PUT", token, body: JSON.stringify(payload) });

export const assignGovernanceCase = (token: string, caseId: number, self: boolean) =>
  apiRequest<GovernanceCase>(`${P}/governance/cases/${caseId}/assign`, post(token, { self }));

export const addGovernanceCaseNote = (token: string, caseId: number, content: string) =>
  apiRequest<GovernanceCaseEvent>(`${P}/governance/cases/${caseId}/notes`, post(token, { content }));

export type EvidencePayload = {
  kind: GovernanceEvidenceKind;
  title?: string;
  content?: string;
  url?: string;
  attachment?: GovernanceAttachment;
  visibleToApp?: boolean;
};

export const addGovernanceEvidence = (token: string, caseId: number, payload: EvidencePayload) =>
  apiRequest<GovernanceEvidence>(`${P}/governance/cases/${caseId}/evidence`, post(token, payload));

export const setGovernanceEvidenceVisibility = (token: string, caseId: number, evidenceId: number, visibleToApp: boolean) =>
  apiRequest<GovernanceEvidence>(`${P}/governance/cases/${caseId}/evidence/${evidenceId}`, {
    method: "PATCH",
    token,
    body: JSON.stringify({ visibleToApp })
  });

export const deleteGovernanceEvidence = (token: string, caseId: number, evidenceId: number) =>
  apiRequest<{ id: number }>(`${P}/governance/cases/${caseId}/evidence/${evidenceId}`, { method: "DELETE", token });

export const closeGovernanceCase = (
  token: string,
  caseId: number,
  payload: { outcome: Exclude<GovernanceCaseOutcome, "">; note: string; strikePoints?: number }
) => apiRequest<{ case: GovernanceCase; strike?: GovernanceStrike }>(`${P}/governance/cases/${caseId}/close`, post(token, payload));

export const reopenGovernanceCase = (token: string, caseId: number, reason: string) =>
  apiRequest<GovernanceCase>(`${P}/governance/cases/${caseId}/reopen`, post(token, { reason }));

export const listGovernanceNotices = (token: string, params: GovernanceNoticeParams = {}) =>
  apiRequest<Paged<GovernanceNotice>>(`${P}/governance/notices${buildQuery(params)}`, { token });

export const reviewGovernanceNotice = (
  token: string,
  noticeId: number,
  items: { id: number; decision: "accepted" | "rejected"; note?: string }[]
) => apiRequest<GovernanceNotice>(`${P}/governance/notices/${noticeId}/review`, post(token, { items }));

export const cancelGovernanceNotice = (token: string, noticeId: number, reason: string) =>
  apiRequest<GovernanceNotice>(`${P}/governance/notices/${noticeId}/cancel`, post(token, { reason }));

export const extendGovernanceNotice = (token: string, noticeId: number, payload: { deadlineAt?: string; days?: number }) =>
  apiRequest<GovernanceNotice>(`${P}/governance/notices/${noticeId}/extend`, post(token, payload));

export const listGovernanceStrikes = (token: string, params: GovernanceStrikeParams = {}) =>
  apiRequest<Paged<GovernanceStrike>>(`${P}/governance/strikes${buildQuery(params)}`, { token });

export const revokeGovernanceStrike = (token: string, strikeId: number, reason: string) =>
  apiRequest<GovernanceStrike>(`${P}/governance/strikes/${strikeId}/revoke`, post(token, { reason }));

export const listGovernanceSchedules = (token: string, params: GovernanceScheduleParams = {}) =>
  apiRequest<Paged<GovernanceSchedule>>(`${P}/governance/schedules${buildQuery(params)}`, { token });

export const cancelGovernanceSchedule = (token: string, scheduleId: number, reason: string) =>
  apiRequest<GovernanceSchedule>(`${P}/governance/schedules/${scheduleId}/cancel`, post(token, { reason }));

/** 上传治理附件。scope 为平台侧或某个应用（应用侧走应用作用域的接口）。 */
export function uploadGovernanceAttachment(token: string, file: File, scope: { kind: "platform" } | { kind: "app"; appKey: string }) {
  const fd = new FormData();
  fd.append("file", file);
  const url = scope.kind === "platform" ? `${P}/governance/attachments` : `${app(scope.appKey)}/attachments`;
  return apiRequest<GovernanceAttachment>(url, { method: "POST", token, body: fd });
}

/**
 * 按当前筛选导出 CSV。导出接口要 Bearer 头，裸 `<a href>` 发出的请求不带任何头会 401，
 * 所以走 fetch 拿 blob 再触发下载。
 */
export async function exportGovernanceCsv(
  token: string,
  kind: "actions" | "appeals",
  params: GovernanceActionParams | GovernanceAppealParams
) {
  const response = await fetch(joinApiUrl(`${P}/governance/export/${kind}${buildQuery({ ...params, page: undefined, limit: undefined })}`), {
    headers: { Authorization: `Bearer ${token}`, "X-Admin-Token": token },
    cache: "no-store"
  });
  if (!response.ok) {
    let message = `导出失败（HTTP ${response.status}）`;
    try {
      const payload = await response.json();
      if (payload?.message) message = payload.message;
    } catch {
      // 响应不是 JSON，保留默认提示
    }
    throw new ApiError(message, { status: response.status });
  }
  const blob = await response.blob();
  const disposition = response.headers.get("content-disposition") || "";
  const match = /filename\*?=(?:UTF-8'')?"?([^;"]+)"?/i.exec(disposition);
  const filename = match ? decodeURIComponent(match[1]) : `governance_${kind}.csv`;
  const objectUrl = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = objectUrl;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
}

// ── 应用侧 ──

export const getAppGovernance = (token: string, appKey: string | number) => apiRequest<AppGovernanceCenter>(app(appKey), { token });

export const listAppGovernanceHistory = (token: string, appKey: string | number, params: { page?: number; limit?: number } = {}) =>
  apiRequest<Paged<GovernanceActionRecord>>(`${app(appKey)}/history${buildQuery(params)}`, { token });

export const submitAppGovernanceAppeal = (
  token: string,
  appKey: string | number,
  payload: { content: string; attachments?: GovernanceAttachment[] }
) => apiRequest<GovernanceAppeal>(`${app(appKey)}/appeals`, post(token, payload));

export const getAppGovernanceAppeal = (token: string, appKey: string | number, appealId: number) =>
  apiRequest<AppAppealDetail>(`${app(appKey)}/appeals/${appealId}`, { token });

export const sendAppAppealMessage = (
  token: string,
  appKey: string | number,
  appealId: number,
  payload: { content: string; attachments?: GovernanceAttachment[] }
) => apiRequest<{ message: GovernanceAppealMessage; appeal: GovernanceAppeal }>(`${app(appKey)}/appeals/${appealId}/messages`, post(token, payload));

export const escalateAppGovernanceAppeal = (
  token: string,
  appKey: string | number,
  appealId: number,
  payload: { content: string; attachments?: GovernanceAttachment[] }
) => apiRequest<GovernanceAppeal>(`${app(appKey)}/appeals/${appealId}/escalate`, post(token, payload));

export const withdrawAppGovernanceAppeal = (token: string, appKey: string | number, appealId: number) =>
  apiRequest<GovernanceAppeal>(`${app(appKey)}/appeals/${appealId}/withdraw`, post(token));

export const respondAppGovernanceNotice = (
  token: string,
  appKey: string | number,
  noticeId: number,
  items: { id: number; response: string; attachments?: GovernanceAttachment[] }[]
) => apiRequest<GovernanceNotice>(`${app(appKey)}/notices/${noticeId}/respond`, post(token, { items }));
