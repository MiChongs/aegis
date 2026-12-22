import { apiRequest, buildQuery } from "./client";
import type {
  Release,
  ReleaseAudience,
  ReleaseBulkResult,
  ReleaseChecklist,
  ReleaseClientStats,
  ReleaseHistoryPage,
  ReleaseReachEstimate,
  ReleaseReachInput,
  ReleaseRolloutPlan,
  ReleaseRule,
  ReleaseRuleCatalog,
  ReleaseAssetUploadResult,
  ReleaseStorageTargets,
  ReleaseListResult,
  ReleaseNotesFormat,
  ReleaseNotesPreview,
  ReleaseOverview,
  ReleaseSavePayload,
  ReleaseSimulateInput,
  ReleaseSimulation,
  ReleaseStats,
  ReleaseToolChange,
  ToolCatalog,
  ToolCatalogEntry,
  VersionChannel
} from "./types";

/**
 * 发布中心：/api/admin/apps/{appKey}/releases/*。
 * 渠道沿用 /channels；旧的 /versions 接口不再由控制台调用。
 */

export type ReleaseListParams = {
  page?: number;
  limit?: number;
  status?: string;
  platform?: string;
  channelId?: number;
  keyword?: string;
  sort?: string;
};

const base = (appKey: string) => `/api/admin/apps/${encodeURIComponent(appKey)}/releases`;

export function getAdminReleases(token: string, appKey: string, params: ReleaseListParams = {}) {
  return apiRequest<ReleaseListResult>(`${base(appKey)}${buildQuery({ ...params })}`, { token });
}

export function getAdminReleaseOverview(token: string, appKey: string) {
  return apiRequest<ReleaseOverview>(`${base(appKey)}/overview`, { token });
}

export function getAdminRelease(token: string, appKey: string, releaseId: number) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}`, { token });
}

export function createAdminRelease(token: string, appKey: string, payload: ReleaseSavePayload) {
  return apiRequest<Release>(base(appKey), { method: "POST", token, body: JSON.stringify(payload) });
}

export function updateAdminRelease(token: string, appKey: string, releaseId: number, payload: ReleaseSavePayload) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}`, { method: "PUT", token, body: JSON.stringify(payload) });
}

export function deleteAdminRelease(token: string, appKey: string, releaseId: number) {
  return apiRequest<{ id: number }>(`${base(appKey)}/${releaseId}`, { method: "DELETE", token });
}

/** publishAt 为空表示立即发布。 */
export function publishAdminRelease(token: string, appKey: string, releaseId: number, publishAt?: string | null) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}/publish`, {
    method: "POST",
    token,
    body: JSON.stringify(publishAt ? { publishAt } : {})
  });
}

export type ReleaseTransition = "pause" | "resume" | "revoke";

export function transitionAdminRelease(token: string, appKey: string, releaseId: number, action: ReleaseTransition, reason?: string) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}/${action}`, { method: "POST", token, body: JSON.stringify(reason ? { reason } : {}) });
}

export function setAdminReleaseRollout(token: string, appKey: string, releaseId: number, rolloutBps: number) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}/rollout`, {
    method: "PUT",
    token,
    body: JSON.stringify({ rolloutBps })
  });
}

export function getAdminReleaseStats(token: string, appKey: string, releaseId: number, days = 14) {
  return apiRequest<ReleaseStats>(`${base(appKey)}/${releaseId}/stats${buildQuery({ days })}`, { token });
}

export function setAdminReleaseRolloutPlan(token: string, appKey: string, releaseId: number, plan: ReleaseRolloutPlan) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}/rollout-plan`, { method: "PUT", token, body: JSON.stringify(plan) });
}

/** 立即进入放量计划的下一阶段。 */
export function advanceAdminRelease(token: string, appKey: string, releaseId: number) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}/advance`, { method: "POST", token, body: "{}" });
}

export function duplicateAdminRelease(
  token: string,
  appKey: string,
  releaseId: number,
  payload: { version: string; versionCode: number; platform?: string }
) {
  return apiRequest<Release>(`${base(appKey)}/${releaseId}/duplicate`, { method: "POST", token, body: JSON.stringify(payload) });
}

export function getAdminReleaseChecklist(token: string, appKey: string, releaseId: number) {
  return apiRequest<ReleaseChecklist>(`${base(appKey)}/${releaseId}/checklist`, { token });
}

/** 不传 releaseId 时是整个应用的发布记录。 */
export function getAdminReleaseHistory(token: string, appKey: string, params: { releaseId?: number | null; cursor?: number; limit?: number }) {
  const path = params.releaseId ? `${base(appKey)}/${params.releaseId}/history` : `${base(appKey)}/history`;
  return apiRequest<ReleaseHistoryPage>(`${path}${buildQuery({ cursor: params.cursor || undefined, limit: params.limit })}`, { token });
}

export type ReleaseBulkAction = "publish" | "pause" | "resume" | "revoke";

export function bulkAdminReleases(token: string, appKey: string, payload: { ids: number[]; action: ReleaseBulkAction; reason?: string }) {
  return apiRequest<ReleaseBulkResult[]>(`${base(appKey)}/bulk`, { method: "POST", token, body: JSON.stringify(payload) });
}

// ── 定向 ──

export function getAdminReleaseRuleCatalog(token: string, appKey: string) {
  return apiRequest<ReleaseRuleCatalog>(`${base(appKey)}/catalog`, { token });
}

export function getAdminReleaseAudiences(token: string, appKey: string) {
  return apiRequest<ReleaseAudience[] | null>(`${base(appKey)}/audiences`, { token });
}

export function saveAdminReleaseAudience(
  token: string,
  appKey: string,
  audienceId: number | null,
  payload: { name: string; description: string; rule: ReleaseRule }
) {
  return apiRequest<ReleaseAudience>(`${base(appKey)}/audiences${audienceId ? `/${audienceId}` : ""}`, {
    method: audienceId ? "PUT" : "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteAdminReleaseAudience(token: string, appKey: string, audienceId: number) {
  return apiRequest<unknown>(`${base(appKey)}/audiences/${audienceId}`, { method: "DELETE", token });
}

/** 按近期活跃客户端估算这套定向与比例能触达多少人。 */
export function estimateAdminReleaseReach(token: string, appKey: string, input: ReleaseReachInput, signal?: AbortSignal) {
  return apiRequest<ReleaseReachEstimate>(`${base(appKey)}/audience-estimate`, { method: "POST", token, body: JSON.stringify(input), signal });
}

export function getAdminReleaseClientStats(token: string, appKey: string, params: { platform?: string; days?: number }) {
  return apiRequest<ReleaseClientStats>(`${base(appKey)}/clients/stats${buildQuery(params)}`, { token });
}

export function simulateAdminRelease(token: string, appKey: string, input: ReleaseSimulateInput) {
  return apiRequest<ReleaseSimulation>(`${base(appKey)}/simulate`, {
    method: "POST",
    token,
    body: JSON.stringify(input)
  });
}

/** 更新说明预览：与保存同一条渲染与净化，返回保存后客户端拿到的 HTML。 */
export function previewAdminReleaseNotes(
  token: string,
  appKey: string,
  payload: { format: ReleaseNotesFormat; markdown?: string; notes?: string; toolChanges?: ReleaseToolChange[] },
  signal?: AbortSignal
) {
  return apiRequest<ReleaseNotesPreview>(`${base(appKey)}/notes/preview`, {
    method: "POST",
    token,
    body: JSON.stringify(payload),
    signal
  });
}

/** 工具目录：选择工具与校验 toolId 用。 */
export function getAdminToolCatalog(token: string, appKey: string) {
  return apiRequest<ToolCatalog>(`${base(appKey)}/tool-catalog`, { token });
}

/** 整份替换工具目录。通常由应用仓库的 CI 推送，控制台只在需要时手动导入。 */
export function saveAdminToolCatalog(token: string, appKey: string, payload: { tools: ToolCatalogEntry[]; source?: string }) {
  return apiRequest<ToolCatalog>(`${base(appKey)}/tool-catalog`, {
    method: "PUT",
    token,
    body: JSON.stringify(payload)
  });
}

export function getAdminReleaseStorageTargets(token: string, appKey: string) {
  return apiRequest<ReleaseStorageTargets>(`${base(appKey)}/storage-targets`, { token });
}

/** 直传准备结果：mode=direct 时浏览器直接 PUT 到 uploadUrl；mode=server 表示存储不支持直传，改走分片上传。 */
export type ReleaseDirectUploadTicket = {
  mode: "direct" | "server";
  method?: string;
  uploadUrl?: string;
  headers?: Record<string, string>;
  token?: string;
  expiresAt?: string;
  provider?: string;
  reason?: string;
};

export function presignAdminReleaseAsset(
  token: string,
  appKey: string,
  payload: { fileName: string; fileSize: number; contentType?: string; configName?: string }
) {
  return apiRequest<ReleaseDirectUploadTicket>(`${base(appKey)}/assets/presign`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function completeAdminReleaseAsset(token: string, appKey: string, payload: { token: string; sha256?: string }) {
  return apiRequest<ReleaseAssetUploadResult>(`${base(appKey)}/assets/complete`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

/** 分片上传会话。received 是已收到的区间，按位置升序且互不相交。 */
export type ReleaseUploadSession = {
  id: string;
  status: "uploading" | "storing" | "done" | "failed";
  fileSize: number;
  partMax: number;
  received: Array<{ offset: number; size: number }>;
  error?: string;
  errorCode?: number;
  result?: ReleaseAssetUploadResult;
};

const uploadsBase = (appKey: string) => `${base(appKey)}/assets/uploads`;

export function releaseUploadPartPath(appKey: string, id: string, offset: number, size: number) {
  return `${uploadsBase(appKey)}/${id}?offset=${offset}&size=${size}`;
}

export function openReleaseUpload(
  token: string,
  appKey: string,
  payload: { fileName: string; fileSize: number; sha256: string; contentType?: string; configName?: string }
) {
  return apiRequest<ReleaseUploadSession>(uploadsBase(appKey), { method: "POST", token, body: JSON.stringify(payload) });
}

export function getReleaseUpload(token: string, appKey: string, id: string) {
  return apiRequest<ReleaseUploadSession>(`${uploadsBase(appKey)}/${id}`, { token });
}

export function completeReleaseUpload(token: string, appKey: string, id: string) {
  return apiRequest<ReleaseUploadSession>(`${uploadsBase(appKey)}/${id}/complete`, { method: "POST", token });
}

export function cancelReleaseUpload(token: string, appKey: string, id: string) {
  return apiRequest<null>(`${uploadsBase(appKey)}/${id}`, { method: "DELETE", token });
}

// ── 渠道 ──

const channelBase = (appKey: string) => `/api/admin/apps/${encodeURIComponent(appKey)}/channels`;

export function getAdminVersionChannels(token: string, appKey: string) {
  return apiRequest<VersionChannel[]>(channelBase(appKey), { token });
}

export function createAdminVersionChannel(token: string, appKey: string, payload: Record<string, unknown>) {
  return apiRequest<VersionChannel>(channelBase(appKey), { method: "POST", token, body: JSON.stringify(payload) });
}

export function updateAdminVersionChannel(token: string, appKey: string, channelId: number, payload: Record<string, unknown>) {
  return apiRequest<VersionChannel>(`${channelBase(appKey)}/${channelId}`, {
    method: "PUT",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteAdminVersionChannel(token: string, appKey: string, channelId: number) {
  return apiRequest<null>(`${channelBase(appKey)}/${channelId}`, { method: "DELETE", token });
}

export type ChannelUser = { id: number; userId: number; account?: string; nickname?: string; avatar?: string };

export function getAdminVersionChannelUsers(
  token: string,
  appKey: string,
  channelId: number,
  params?: { page?: number; limit?: number }
) {
  const q = buildQuery({ page: params?.page, limit: params?.limit });
  return apiRequest<{ items: ChannelUser[]; total: number }>(`${channelBase(appKey)}/${channelId}/users${q}`, { token });
}

export function addUsersToVersionChannel(token: string, appKey: string, channelId: number, userIds: number[]) {
  return apiRequest<{ added: number; skipped: number }>(`${channelBase(appKey)}/${channelId}/users`, {
    method: "POST",
    token,
    body: JSON.stringify({ user_ids: userIds })
  });
}

export function removeUsersFromVersionChannel(token: string, appKey: string, channelId: number, userIds: number[]) {
  return apiRequest<{ removed: number }>(`${channelBase(appKey)}/${channelId}/users`, {
    method: "DELETE",
    token,
    body: JSON.stringify({ user_ids: userIds })
  });
}
