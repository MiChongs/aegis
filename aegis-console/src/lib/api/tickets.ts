import { apiRequest, buildQuery } from "./client";
import type { FeedbackRewardGrantPayload, FeedbackRewardInfo } from "./feedback-rewards";
import type { TicketQueueStatus } from "./ticket-queue";

// 工单系统 API。所有端点位于 /api/admin/tickets/*
//
// 权限说明：后端在中间件层只做「能不能进模块」的粗粒度闸门，
// 「能不能看/改这一条」由 service 层的 Scope + ActionSet 判定，
// 详情响应里的 `permissions` 字段就是后端算好的动作集，前端据此控制按钮显隐。

// ─────────────── 枚举 ───────────────

/**
 * 工单与意见反馈共用的七个状态。
 * 进行中：open / processing / pending；已解决：resolved；终态（不可回复、不计时效）：rejected / closed / cancelled。
 * 「已有结论」= resolved + 终态，从已有结论改回进行中算重开。
 */
export type TicketStatus =
  | "open"
  | "processing"
  | "pending"
  | "resolved"
  | "rejected"
  | "closed"
  | "cancelled";

export type TicketPriority = "low" | "normal" | "high" | "urgent";

export type TicketSLAState = "ontime" | "warning" | "breached" | "paused" | "met";

export type TicketSource = "console" | "app" | "web" | "api" | "email" | "bot" | "import";

/** 工单类型：意见反馈复用工单系统，以 kind 区分，两者在控制台分开展示 */
export type TicketKind = "ticket" | "feedback";

/** 附件类型：image 由服务端按嗅探出的 MIME 判定 */
export type TicketAttachmentKind = "image" | "file";

/** 提交端信息，意见反馈写在 metadata.client */
export type TicketClientInfo = {
  platform?: string;
  version?: string;
  device?: string;
};

// ─────────────── 实体 ───────────────

export type TicketActionSet = {
  view: boolean;
  reply: boolean;
  internalNote: boolean;
  viewInternal: boolean;
  edit: boolean;
  assign: boolean;
  changeStatus: boolean;
  close: boolean;
  reopen: boolean;
  delete: boolean;
  watch: boolean;
  manageWatchers: boolean;
  uploadAttachment: boolean;
  /** 撤回自己发的回复与备注 */
  retractOwn?: boolean;
  /** 撤回任何处理人的回复与备注（ticket:manage） */
  retractAny?: boolean;
  /** 给这条反馈发放 / 撤回积分奖励（能处理这条反馈 + 该应用的积分调整权限），见 feedback-rewards.ts */
  reward?: boolean;
  revokeReward?: boolean;
};

export type TicketAttachment = {
  id: number;
  ticketId?: number;
  messageId?: number;
  kind?: TicketAttachmentKind;
  fileName: string;
  contentType: string;
  sizeBytes: number;
  downloadUrl?: string;
  uploadedByType: string;
  uploadedById?: number;
  createdAt: string;
};

export type TicketMessage = {
  id: number;
  ticketId: number;
  authorType: "requester" | "agent" | "system";
  authorUserId?: number;
  authorAdminId?: number;
  authorName: string;
  /** 发言人头像，详情接口回填 */
  authorAvatar?: string;
  internal: boolean;
  content: string;
  contentType: string;
  metadata?: Record<string, unknown>;
  editedAt?: string;
  createdAt: string;
  attachments?: TicketAttachment[];
  /** 已撤回：对方看不到；能看内部备注的人仍看得到原文，其余人 content 为空 */
  retracted?: boolean;
  deletedAt?: string;
  deletedByAdminId?: number;
  deletedByName?: string;
  deleteReason?: string;
  /** 当前管理员能否撤回这条（后端逐条判定，前端只读它） */
  canRetract?: boolean;
};

export type TicketEvent = {
  id: number;
  ticketId: number;
  event: string;
  actorType: "user" | "admin" | "system";
  actorId?: number;
  actorName: string;
  fromValue?: string;
  toValue?: string;
  summary: string;
  metadata?: Record<string, unknown>;
  createdAt: string;
};

export type TicketWatcher = {
  ticketId: number;
  adminId: number;
  account?: string;
  displayName?: string;
  avatar?: string;
  createdAt: string;
};

export type TicketItem = {
  id: number;
  ticketNo: string;
  /** 旧版后端不返回时按 ticket 处理 */
  kind?: TicketKind;
  appid: number;
  appName?: string;
  requesterType: "user" | "admin";
  requesterUserId?: number;
  requesterAdminId?: number;
  requesterName: string;
  requesterContact?: string;
  /** 提单人头像地址（恒可用：没传头像时是按账号生成的默认图） */
  requesterAvatar?: string;
  categoryId?: number;
  categoryName?: string;
  categoryKey?: string;
  title: string;
  status: TicketStatus;
  priority: TicketPriority;
  source: TicketSource;
  assigneeAdminId?: number;
  assigneeName?: string;
  assigneeAvatar?: string;
  groupId?: number;
  groupName?: string;
  slaPolicyId?: number;
  firstResponseDueAt?: string;
  resolveDueAt?: string;
  firstRespondedAt?: string;
  resolvedAt?: string;
  closedAt?: string;
  slaState: TicketSLAState;
  messageCount: number;
  /** 列表接口若返回附件计数则在行内展示，未返回时回落到 attachments 数组 */
  attachmentCount?: number;
  imageCount?: number;
  /** 提单人首条内容的开头，列表行用 */
  preview?: string;
  lastMessageAt?: string;
  lastMessageRole?: string;
  reopenedCount: number;
  rating?: number;
  ratingComment?: string;
  ratedAt?: string;
  tags: string[];
  metadata?: Record<string, unknown>;
  locked: boolean;
  createdByAdminId?: number;
  createdAt: string;
  updatedAt: string;
  messages?: TicketMessage[];
  events?: TicketEvent[];
  attachments?: TicketAttachment[];
  watchers?: TicketWatcher[];
  permissions?: TicketActionSet;
  /** 反馈奖励区块（kind=feedback 的详情才有） */
  reward?: FeedbackRewardInfo;
  /** 在排队中的第几位（列表接口填，只有在排的单有），见 ticket-queue.ts */
  queuePosition?: number;
  /** 排队详情（详情接口填，所在应用开启了排队且入过队才有） */
  queue?: TicketQueueStatus;
  /** 搜索关键词命中的第一条消息（只在带关键词的列表里有） */
  searchHit?: TicketSearchHit;
  /** 新功能提议的票数与阶段（提议列表与详情接口填，只有提议有），见下方「新功能提议」 */
  proposal?: ProposalStats;
};

// ─────────────── 新功能提议 ───────────────
// 后端 docs/feedback-proposals.md：分类开了「公开提议」时，用户提交的反馈公开给同应用的用户投票 7 天，
// 期满想要多于不想要进「待做」，否则不再公开；标为已解决即「已上线」。阶段由后端算，前端只展示。

export type ProposalPhase = "voting" | "planned" | "done" | "declined" | "closed";

export type ProposalStats = {
  wantCount: number;
  unwantCount: number;
  votingEndsAt: string;
  phase: ProposalPhase;
  /** 阶段中文名：投票中 / 待做 / 已上线 / 未通过 / 已结束 */
  phaseText: string;
  /** 用户端公开列表里看得到（投票中、待做、已上线） */
  public: boolean;
  /** 当前阶段是处理人在提议页直接定的（待做、未通过），不是投票结果 */
  decided?: boolean;
  /** 评论条数（含官方评论） */
  commentCount?: number;
};

/**
 * 处理人在提议页改阶段，返回改完的详情。note：已上线时是解决说明、未通过时是理由，都发给提议人。
 * 投票中会重开已有结论的工单并在投票期已过时重新开放 7 天；待做、未通过会结束投票；已结束会关闭工单。
 */
export function setProposalPhase(token: string, id: number, payload: { phase: ProposalPhase; note?: string }) {
  return apiRequest<TicketItem>(`/api/admin/tickets/${id}/proposal-phase`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export type ProposalSort = "latest" | "want" | "votes";

export type ProposalListParams = {
  appid?: number;
  phase?: ProposalPhase;
  sort?: ProposalSort;
  page?: number;
  limit?: number;
};

export type ProposalListResponse = {
  items: TicketItem[];
  page: number;
  limit: number;
  total: number;
  totalPages: number;
  /** 各阶段条数（不受 phase 筛选影响），页签计数用 */
  phases: Partial<Record<ProposalPhase, number>>;
  scope?: TicketScopeInfo;
};

export function listProposals(token: string, params: ProposalListParams = {}) {
  return apiRequest<ProposalListResponse>(`/api/admin/tickets/proposals${buildQuery(params)}`, { token });
}

// 提议的评论（后端 docs/feedback-proposals.md「评论」）：同应用的用户补充想法、点赞；处理人以官方身份发评论，
// 用户端以应用名署名、置顶。投票中与待做阶段能发，已上线与不再公开的只能看。

export type ProposalCommentRole = "" | "author" | "official";

export type ProposalComment = {
  quote?: { id: string; authorName: string; content: string; imageCount: number };
  id: number;
  content: string;
  images: TicketAttachment[];
  authorType: "user" | "admin";
  userId?: number;
  adminId?: number;
  /** 用户是此刻的昵称，官方评论是发评论的处理人 */
  authorName: string;
  authorAvatar: string;
  role: ProposalCommentRole;
  likeCount: number;
  reportCount: number;
  createdAt: string;
};

export type ProposalCommentSort = "hot" | "latest";

export type ProposalCommentParams = {
  sort?: ProposalCommentSort;
  /** 只看被举报过的 */
  reported?: boolean;
  page?: number;
  limit?: number;
};

export type ProposalCommentList = {
  items: ProposalComment[];
  page: number;
  limit: number;
  total: number;
  totalPages: number;
  /** 此刻能不能以官方身份发评论 */
  canComment: boolean;
};

export function proposalPolicy(token: string, appid: number, enabled?: boolean) {
  return apiRequest<{ appid: number; enabled: boolean }>(`/api/admin/tickets/proposal-policy${buildQuery({ appid })}`, {
    token,
    method: enabled === undefined ? "GET" : "PUT",
    body: enabled === undefined ? undefined : JSON.stringify({ enabled })
  });
}

export function listProposalComments(token: string, id: number, params: ProposalCommentParams = {}) {
  return apiRequest<ProposalCommentList>(
    `/api/admin/tickets/${id}/proposal-comments${buildQuery({ ...params, reported: params.reported ? "true" : undefined })}`,
    { token }
  );
}

/** 以官方身份发评论；配图先经 uploadTicketAttachment 上传，不带 ticketId */
export function createProposalComment(token: string, id: number, payload: { content: string; imageIds: number[]; quoteId?: string }) {
  return apiRequest<ProposalComment>(`/api/admin/tickets/${id}/proposal-comments`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteProposalComment(token: string, id: number, commentId: number) {
  return apiRequest<null>(`/api/admin/tickets/${id}/proposal-comments/${commentId}`, { method: "DELETE", token });
}

// ─────────────── 搜索 ───────────────

/** 关键词命中的消息：列表行显示命中的那句话，点开后会话里高亮 */
export type TicketSearchHit = {
  messageId: number;
  internal?: boolean;
  snippet: string;
};

/** 后端认出的一个限定条件。raw 是用户写下的原文，去掉条件时按它从搜索框里删 */
export type TicketSearchFilter = {
  key: string;
  negate?: boolean;
  values?: string[];
  me?: boolean;
  none?: boolean;
  raw: string;
  label: string;
};

export type TicketSearchFacets = {
  statuses: Partial<Record<TicketStatus, number>>;
  overdue: number;
  total: number;
};

/** 列表接口回传的搜索解读 */
export type TicketSearchInfo = {
  /** 要高亮的词（不含排除词） */
  terms: string[];
  filters: TicketSearchFilter[];
  fields?: string[];
  warnings?: string[];
  /** 状态由搜索条件决定（写了状态，或只是按编号找单），视图的状态限制没有生效 */
  statusFromQuery: boolean;
  exactLookup: boolean;
  facets?: TicketSearchFacets;
};

export type TicketSearchKeyType = "enum" | "person" | "entity" | "tag" | "text" | "date" | "number";

/** 搜索语法目录里的一个键（元数据接口的 search） */
export type TicketSearchKey = {
  key: string;
  label: string;
  aliases: string[];
  type: TicketSearchKeyType;
  hint: string;
  example: string;
  options?: { value: string; label: string; aliases?: string[] }[];
  /** 有取值建议接口 */
  suggest?: boolean;
  me?: boolean;
  none?: boolean;
};

/** 某个键的一个候选值：value 写进搜索框，label 给人看 */
export type TicketSearchSuggestion = {
  value: string;
  label: string;
  hint?: string;
  count: number;
};

export type TicketScopeInfo = {
  level: "all" | "app" | "personal";
  appIds?: number[];
  groupIds?: number[];
  label: string;
};

export type TicketListResponse = {
  items: TicketItem[];
  page: number;
  limit: number;
  total: number;
  totalPages: number;
  scope?: TicketScopeInfo;
  /** 带关键词时才有 */
  search?: TicketSearchInfo;
};

export type TicketStats = {
  total: number;
  open: number;
  processing: number;
  pending: number;
  resolved: number;
  /** 不采纳 */
  rejected: number;
  /** 已关闭 + 已撤销 */
  closed: number;
  unassigned: number;
  mineAssigned: number;
  overdueFirstResponse: number;
  overdueResolve: number;
  createdToday: number;
  resolvedToday: number;
  byPriority: Record<string, number>;
  byCategory: { categoryId?: number; categoryName: string; count: number }[];
  avgFirstResponseMs: number;
  avgResolveMs: number;
  avgRating: number;
  ratingCount: number;
};

export type TicketTrendPoint = {
  date: string;
  created: number;
  resolved: number;
  closed: number;
};

export type TicketAgentStat = {
  adminId: number;
  account: string;
  displayName: string;
  assigned: number;
  resolved: number;
  open: number;
  avgFirstResponseMs: number;
  avgResolveMs: number;
  avgRating: number;
  breached: number;
};

// ─────────────── 配置实体 ───────────────

export type TicketFormField = {
  key: string;
  label: string;
  type: string;
  required: boolean;
  placeholder?: string;
  options?: string[];
};

export type TicketCategory = {
  id: number;
  appid: number;
  kind?: TicketKind;
  parentId?: number;
  key: string;
  name: string;
  description: string;
  defaultPriority: TicketPriority;
  defaultGroupId?: number;
  slaPolicyId?: number;
  formSchema: TicketFormField[];
  userSubmittable: boolean;
  /** 公开提议（只对反馈分类有效）：提交的反馈进入新功能提议，同应用的用户都能看到并投票 */
  proposal?: boolean;
  sort: number;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
};

export type TicketGroupMember = {
  groupId: number;
  adminId: number;
  account?: string;
  displayName?: string;
  avatar?: string;
  role: "agent" | "leader";
  openCount: number;
  createdAt: string;
};

export type TicketGroup = {
  id: number;
  appid: number;
  key: string;
  name: string;
  description: string;
  assignStrategy: "manual" | "round_robin" | "least_open";
  enabled: boolean;
  members?: TicketGroupMember[];
  memberCount: number;
  openCount: number;
  createdAt: string;
  updatedAt: string;
};

export type TicketBusinessHours = {
  timezone: string;
  days: number[];
  start: string;
  end: string;
};

export type TicketSLAPolicy = {
  id: number;
  appid: number;
  name: string;
  description: string;
  firstResponseMinutes: Record<string, number>;
  resolveMinutes: Record<string, number>;
  businessHours?: TicketBusinessHours;
  warnRatio: number;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
};

export type TicketQuickReply = {
  id: number;
  appid: number;
  title: string;
  content: string;
  categoryId?: number;
  ownerAdminId?: number;
  usageCount: number;
  sort: number;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
};

export type TicketMetadata = {
  statuses: { value: TicketStatus; label: string }[];
  priorities: { value: TicketPriority; label: string; weight: number }[];
  sources: { value: TicketSource; label: string }[];
  slaStates: { value: TicketSLAState; label: string }[];
  /** 搜索语法目录：搜索框补全与语法说明都从这里取 */
  search?: TicketSearchKey[];
};

// ─────────────── 查询参数 ───────────────

export type TicketListParams = {
  appid?: number;
  /** 缺省返回全部类型 */
  kind?: TicketKind;
  status?: string;
  priority?: string;
  categoryId?: number;
  groupId?: number;
  assigneeId?: number;
  unassigned?: boolean;
  /** 提单人：应用用户 ID 或管理员 ID */
  requesterId?: number;
  keyword?: string;
  tags?: string;
  slaState?: string;
  overdueOnly?: boolean;
  createdFrom?: string;
  createdTo?: string;
  /** updated / created / priority / due / queue（排队顺序：在排的按处理顺序在前，方向固定） */
  sortBy?: string;
  sortDir?: string;
  includeClosed?: boolean;
  mine?: boolean;
  /** 只看我创建的应用 */
  owned?: boolean;
  /** 我创建的应用排在前面（不改变范围，只改顺序） */
  ownedFirst?: boolean;
  /** 解读 keyword 里「今天」「2026-11-01」所用的时区，控制台传浏览器时区 */
  tz?: string;
  /** 带关键词的第一页回传按状态分的命中数（search.facets） */
  facets?: boolean;
  /** exclude：不含新功能提议（意见反馈的反馈台用，提议在提议页处理） */
  proposals?: "exclude";
  page?: number;
  limit?: number;
};

export type TicketSearchSuggestParams = {
  key: string;
  q?: string;
  kind?: TicketKind;
  appid?: number;
  limit?: number;
};

/**
 * 某应用下的计数（受可见范围约束）。我创建或有权查看工单的应用计数为零时也会列出。
 * 后端已排好序：我创建的在前，其次未结多的、最近有动静的。appid 0 是平台内部工单。
 */
export type TicketAppSummary = {
  appid: number;
  appKey?: string;
  appName: string;
  owned: boolean;
  total: number;
  active: number;
  unaccepted: number;
  unassigned: number;
  overdue: number;
  mine: number;
  createdToday: number;
  lastAt?: string;
};

// ─────────────── 提单人资料 ───────────────

/** 应用用户的账号资料摘要；只在调用者有该应用的用户查看权限时下发 */
export type TicketRequesterAccount = {
  id: number;
  /** 对外用户 ID：用户在 App 里看到、报给客服的那个号 */
  publicId: number;
  account: string;
  nickname?: string;
  email?: string;
  phone?: string;
  enabled: boolean;
  disabledReason?: string;
  disabledEndTime?: string | null;
  integral: number;
  experience: number;
  vipExpireAt?: string | null;
  vipLifetimeAt?: string | null;
  registerTime?: string | null;
  registerIp?: string;
  registerProvince?: string;
  registerCity?: string;
  registerIsp?: string;
  createdAt: string;
};

export type TicketRequesterLogin = {
  at: string;
  ip?: string;
  location?: string;
  isp?: string;
  loginType?: string;
  provider?: string;
  deviceName?: string;
  platform?: string;
  osVersion?: string;
  appVersion?: string;
};

export type TicketRequesterProfile = {
  type: "user" | "admin";
  /** 账号已删除或注销，工单上只剩留名 */
  removed: boolean;
  appid: number;
  appKey?: string;
  appName?: string;
  name: string;
  contact?: string;
  avatar?: string;
  canViewUser: boolean;
  user?: TicketRequesterAccount;
  lastLogin?: TicketRequesterLogin;
  tickets: { total: number; open: number; feedback: number };
};

export function getTicketRequester(token: string, id: number | string) {
  return apiRequest<TicketRequesterProfile>(`/api/admin/tickets/${id}/requester`, { token });
}

// ─────────────── 工单读接口 ───────────────

export function listTickets(token: string, params: TicketListParams = {}) {
  return apiRequest<TicketListResponse>(`/api/admin/tickets${buildQuery(params as Record<string, never>)}`, { token });
}

export function getTicket(token: string, id: number | string) {
  return apiRequest<TicketItem>(`/api/admin/tickets/${id}`, { token });
}

/** proposals=exclude 不算新功能提议（意见反馈的反馈台用） */
export function getTicketStats(token: string, appid?: number, kind?: TicketKind, proposals?: "exclude") {
  return apiRequest<TicketStats>(`/api/admin/tickets/stats${buildQuery({ appid, kind, proposals })}`, { token });
}

/** 搜索框补全：可见范围内某个键的常用取值 */
export function suggestTicketSearchValues(token: string, params: TicketSearchSuggestParams) {
  return apiRequest<TicketSearchSuggestion[]>(
    `/api/admin/tickets/search/suggest${buildQuery({ key: params.key, q: params.q, kind: params.kind, appid: params.appid, limit: params.limit })}`,
    { token }
  );
}

/** proposals=exclude 不算新功能提议（反馈台的应用栏用） */
export function getTicketApps(token: string, kind?: TicketKind, proposals?: "exclude", scope?: "numbers") {
  return apiRequest<TicketAppSummary[]>(`/api/admin/tickets/apps${buildQuery({ kind, proposals, scope })}`, { token });
}

export function getTicketTrend(token: string, days = 30, appid?: number, kind?: TicketKind) {
  return apiRequest<TicketTrendPoint[]>(`/api/admin/tickets/trend${buildQuery({ days, appid, kind })}`, { token });
}

export function getTicketAgentStats(token: string, limit = 20, appid?: number, kind?: TicketKind) {
  return apiRequest<TicketAgentStat[]>(`/api/admin/tickets/agents${buildQuery({ limit, appid, kind })}`, { token });
}

export function getTicketWorkbench(token: string) {
  return apiRequest<{ pending: number }>("/api/admin/tickets/workbench", { token });
}

export function getTicketMetadata(token: string) {
  return apiRequest<TicketMetadata>("/api/admin/tickets/metadata", { token });
}

export function ticketExportUrl(params: TicketListParams = {}) {
  return `/api/admin/tickets/export${buildQuery(params as Record<string, never>)}`;
}

// ─────────────── 工单写接口 ───────────────

export type TicketCreatePayload = {
  appid: number;
  /** 缺省 ticket；选了分类时以分类的类型为准 */
  kind?: TicketKind;
  requesterType?: "user" | "admin";
  requesterUserId?: number;
  requesterAdminId?: number;
  requesterName?: string;
  requesterContact?: string;
  categoryId?: number;
  title: string;
  content: string;
  priority?: TicketPriority;
  source?: TicketSource;
  assigneeAdminId?: number;
  groupId?: number;
  tags?: string[];
  metadata?: Record<string, unknown>;
  attachmentIds?: number[];
};

export function createTicket(token: string, payload: TicketCreatePayload) {
  return apiRequest<TicketItem>("/api/admin/tickets", {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export type TicketReplyPayload = {
  content: string;
  contentType?: string;
  internal?: boolean;
  attachmentIds?: number[];
  nextStatus?: TicketStatus | "";
  quickReplyId?: number;
};

export function replyTicket(token: string, id: number, payload: TicketReplyPayload) {
  return apiRequest<TicketMessage>(`/api/admin/tickets/${id}/replies`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export type TicketUpdatePayload = {
  title?: string;
  categoryId?: number;
  priority?: TicketPriority;
  tags?: string[];
  locked?: boolean;
};

export function updateTicket(token: string, id: number, payload: TicketUpdatePayload) {
  return apiRequest<TicketItem>(`/api/admin/tickets/${id}`, {
    method: "PATCH",
    token,
    body: JSON.stringify(payload)
  });
}

export type TicketAssignPayload = {
  assigneeAdminId?: number | null;
  groupId?: number | null;
  autoPick?: boolean;
  reason?: string;
};

export function assignTicket(token: string, id: number, payload: TicketAssignPayload) {
  return apiRequest<TicketItem>(`/api/admin/tickets/${id}/assign`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function changeTicketStatus(
  token: string,
  id: number,
  /** reward：同时给这条反馈发放积分奖励（先发奖励，失败则状态不变） */
  payload: { status: TicketStatus; reason?: string; solution?: string; reward?: FeedbackRewardGrantPayload }
) {
  return apiRequest<TicketItem>(`/api/admin/tickets/${id}/status`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export type TicketRetractResult = {
  message: TicketMessage;
  /** 删掉的对方站内信条数 */
  notificationsRemoved: number;
  /** 删掉的管理员收件箱条数 */
  adminInboxRemoved: number;
};

/** 撤回一条回复或内部备注（软删除）。对方侧不再显示，它生成的站内信一并删除。 */
export function retractTicketMessage(token: string, ticketId: number, messageId: number, reason?: string) {
  return apiRequest<TicketRetractResult>(`/api/admin/tickets/${ticketId}/messages/${messageId}`, {
    method: "DELETE",
    token,
    body: JSON.stringify({ reason: reason ?? "" })
  });
}

export function deleteTicket(token: string, id: number) {
  return apiRequest<{ id: number }>(`/api/admin/tickets/${id}`, { method: "DELETE", token });
}

export type TicketBulkPayload = {
  ids: number[];
  action: "assign" | "status" | "close" | "priority" | "tag" | "delete";
  assigneeAdminId?: number;
  groupId?: number;
  status?: TicketStatus;
  priority?: TicketPriority;
  tags?: string[];
  reason?: string;
};

export type TicketBulkResult = {
  requested: number;
  succeeded: number;
  failed?: { id: number; reason: string }[];
  action: string;
};

export function bulkTickets(token: string, payload: TicketBulkPayload) {
  return apiRequest<TicketBulkResult>("/api/admin/tickets/bulk", {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function watchTicket(token: string, id: number, watch: boolean) {
  return apiRequest<{ watching: boolean }>(`/api/admin/tickets/${id}/watch?watch=${watch}`, {
    method: "POST",
    token
  });
}

export function setTicketWatchers(token: string, id: number, adminIds: number[]) {
  return apiRequest<TicketWatcher[]>(`/api/admin/tickets/${id}/watchers`, {
    method: "PUT",
    token,
    body: JSON.stringify({ adminIds })
  });
}

export function uploadTicketAttachment(token: string, file: File, appid: number, ticketId?: number) {
  const fd = new FormData();
  fd.append("file", file);
  fd.append("appid", String(appid));
  if (ticketId) fd.append("ticketId", String(ticketId));
  return apiRequest<TicketAttachment>("/api/admin/tickets/attachments", {
    method: "POST",
    token,
    body: fd
  });
}

// ─────────────── 配置接口 ───────────────

export function listTicketCategories(token: string, appid = 0) {
  return apiRequest<TicketCategory[]>(`/api/admin/tickets/categories${buildQuery({ appid })}`, { token });
}

export type TicketCategoryPayload = {
  appid: number;
  kind?: TicketKind;
  parentId?: number;
  key: string;
  name: string;
  description?: string;
  defaultPriority?: TicketPriority;
  defaultGroupId?: number;
  slaPolicyId?: number;
  formSchema?: TicketFormField[];
  userSubmittable?: boolean;
  /** 不传表示保持原值 */
  proposal?: boolean;
  sort?: number;
  enabled?: boolean;
};

export function saveTicketCategory(token: string, payload: TicketCategoryPayload, id?: number) {
  const path = id ? `/api/admin/tickets/categories/${id}` : "/api/admin/tickets/categories";
  return apiRequest<TicketCategory>(path, {
    method: id ? "PUT" : "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteTicketCategory(token: string, id: number) {
  return apiRequest<{ id: number }>(`/api/admin/tickets/categories/${id}`, { method: "DELETE", token });
}

export function listTicketGroups(token: string, appid = 0) {
  return apiRequest<TicketGroup[]>(`/api/admin/tickets/groups${buildQuery({ appid })}`, { token });
}

export type TicketGroupPayload = {
  appid: number;
  key: string;
  name: string;
  description?: string;
  assignStrategy?: "manual" | "round_robin" | "least_open";
  enabled?: boolean;
};

export function saveTicketGroup(token: string, payload: TicketGroupPayload, id?: number) {
  const path = id ? `/api/admin/tickets/groups/${id}` : "/api/admin/tickets/groups";
  return apiRequest<TicketGroup>(path, {
    method: id ? "PUT" : "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteTicketGroup(token: string, id: number) {
  return apiRequest<{ id: number }>(`/api/admin/tickets/groups/${id}`, { method: "DELETE", token });
}

export function setTicketGroupMembers(
  token: string,
  id: number,
  members: { adminId: number; role: "agent" | "leader" }[]
) {
  return apiRequest<TicketGroupMember[]>(`/api/admin/tickets/groups/${id}/members`, {
    method: "PUT",
    token,
    body: JSON.stringify({ members })
  });
}

export function listTicketSLAPolicies(token: string, appid = 0) {
  return apiRequest<TicketSLAPolicy[]>(`/api/admin/tickets/sla-policies${buildQuery({ appid })}`, { token });
}

export type TicketSLAPayload = {
  appid: number;
  name: string;
  description?: string;
  firstResponseMinutes: Record<string, number>;
  resolveMinutes: Record<string, number>;
  businessHours?: TicketBusinessHours | null;
  warnRatio?: number;
  enabled?: boolean;
};

export function saveTicketSLAPolicy(token: string, payload: TicketSLAPayload, id?: number) {
  const path = id ? `/api/admin/tickets/sla-policies/${id}` : "/api/admin/tickets/sla-policies";
  return apiRequest<TicketSLAPolicy>(path, {
    method: id ? "PUT" : "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteTicketSLAPolicy(token: string, id: number) {
  return apiRequest<{ id: number }>(`/api/admin/tickets/sla-policies/${id}`, { method: "DELETE", token });
}

export function listTicketQuickReplies(token: string, appid = 0) {
  return apiRequest<TicketQuickReply[]>(`/api/admin/tickets/quick-replies${buildQuery({ appid })}`, { token });
}

export type TicketQuickReplyPayload = {
  appid: number;
  title: string;
  content: string;
  categoryId?: number;
  private?: boolean;
  sort?: number;
  enabled?: boolean;
};

export function saveTicketQuickReply(token: string, payload: TicketQuickReplyPayload, id?: number) {
  const path = id ? `/api/admin/tickets/quick-replies/${id}` : "/api/admin/tickets/quick-replies";
  return apiRequest<TicketQuickReply>(path, {
    method: id ? "PUT" : "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteTicketQuickReply(token: string, id: number, appid = 0) {
  return apiRequest<{ id: number }>(`/api/admin/tickets/quick-replies/${id}${buildQuery({ appid })}`, {
    method: "DELETE",
    token
  });
}
