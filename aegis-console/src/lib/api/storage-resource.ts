import { apiRequest, buildQuery, joinApiUrl } from "./client";
import { asList, withLists } from "./lists";
import { storageResourceBase, type StorageTarget } from "./storage-center";
import type {
  StorageBatchAction, StorageBatchResult, StorageCDNConfig, StorageObject, StorageObjectAccessLink,
  StorageObjectListResult, StorageObjectQuery, StorageRule, StorageUsageSnapshot, StorageUsageStats,
} from "./types";

/** 文件、上传规则、CDN 与用量。平台级看全部应用，应用级只看该应用。 */

// ── 文件 ──

/**
 * 列表 / 子目录 / 汇总一次返回。三者由同一组筛选条件推导，
 * 拆成三个请求会出现「文件已翻到第 3 页、目录树还停在上一次筛选」。
 */
export async function listStorageObjects(token: string, target: StorageTarget, params: StorageObjectQuery) {
  const data = await apiRequest<StorageObjectListResult>(`${storageResourceBase(target)}/objects${buildQuery(params)}`, { token });
  return withLists(data, ["items", "folders"]);
}

export function getStorageObject(token: string, target: StorageTarget, objectId: number) {
  return apiRequest<StorageObject>(`${storageResourceBase(target)}/objects/${objectId}`, { token });
}

/** 三种批量动作各有各的接口与权限点，一次一个请求、一个事务 */
export function batchMutateStorageObjects(token: string, target: StorageTarget, action: StorageBatchAction, ids: number[]) {
  return apiRequest<StorageBatchResult>(`${storageResourceBase(target)}/objects/batch/${action}`, {
    method: "POST", token, body: JSON.stringify({ ids }),
  });
}

/**
 * 为对象签发访问链接。私有桶拿到的是限时代理票据地址（免登录、到期即失效），
 * 因此可以直接塞进 <img src> 或 <a href>。
 */
export function createStorageObjectLink(
  token: string, target: StorageTarget, objectId: number, options?: { download?: boolean; expiresIn?: number },
) {
  return apiRequest<StorageObjectAccessLink>(`${storageResourceBase(target)}/objects/${objectId}/link`, {
    method: "POST", token,
    body: JSON.stringify({ download: options?.download ?? false, expiresIn: options?.expiresIn ?? 600 }),
  });
}

/** 缩略图地址。需要 Authorization 头，因此不能直接当 <img src>，见 FileThumbnail */
export function storageThumbnailUrl(target: StorageTarget, objectId: number, width = 192) {
  return joinApiUrl(`${storageResourceBase(target)}/objects/${objectId}/thumbnail?w=${width}`);
}

export function cleanupTrash(token: string, target: StorageTarget, olderThanDays: number) {
  return apiRequest<{ deleted: number }>(`${storageResourceBase(target)}/trash/cleanup`, {
    method: "POST", token, body: JSON.stringify({ olderThanDays }),
  });
}

// ── 上传规则 ──

export type StorageRuleInput = {
  configId?: number;
  /** 仅平台规则可限定应用；应用规则的应用取自路径 */
  appId?: number;
  name: string;
  ruleType: string;
  ruleData: Record<string, unknown>;
};

export async function listStorageRules(token: string, target: StorageTarget) {
  return asList(await apiRequest<StorageRule[] | null>(`${storageResourceBase(target)}/rules`, { token }));
}

export function createStorageRule(token: string, target: StorageTarget, input: StorageRuleInput) {
  return apiRequest<StorageRule>(`${storageResourceBase(target)}/rules`, { method: "POST", token, body: JSON.stringify(input) });
}

export function updateStorageRule(
  token: string, target: StorageTarget, ruleId: number,
  data: { name: string; ruleData: Record<string, unknown>; isActive: boolean },
) {
  return apiRequest<void>(`${storageResourceBase(target)}/rules/${ruleId}`, { method: "PUT", token, body: JSON.stringify(data) });
}

export function deleteStorageRule(token: string, target: StorageTarget, ruleId: number) {
  return apiRequest<void>(`${storageResourceBase(target)}/rules/${ruleId}`, { method: "DELETE", token });
}

// ── CDN 与防盗链 ──

export type StorageCDNInput = {
  cdnDomain: string;
  cdnProtocol: "https" | "http";
  cacheMaxAge: number;
  signUrlEnabled: boolean;
  /** 留空即不修改 */
  signUrlSecret: string;
  signUrlTtl: number;
  refererWhitelist: string[];
  refererBlacklist: string[];
  ipWhitelist: string[];
};

export async function getCDNConfig(token: string, target: StorageTarget, configId: number) {
  const data = await apiRequest<StorageCDNConfig | null>(`${storageResourceBase(target)}/cdn/${configId}`, { token });
  // 查询结果不能是 undefined，没有配置统一给 null
  return data ? withLists(data, ["refererWhitelist", "refererBlacklist", "ipWhitelist"]) : null;
}

export function upsertCDNConfig(token: string, target: StorageTarget, configId: number, data: StorageCDNInput) {
  return apiRequest<StorageCDNConfig>(`${storageResourceBase(target)}/cdn/${configId}`, {
    method: "PUT", token, body: JSON.stringify(data),
  });
}

export function deleteCDNConfig(token: string, target: StorageTarget, configId: number) {
  return apiRequest<void>(`${storageResourceBase(target)}/cdn/${configId}`, { method: "DELETE", token });
}

// ── 用量 ──

export async function getStorageUsage(token: string, target: StorageTarget, configId?: number) {
  const data = await apiRequest<StorageUsageStats>(`${storageResourceBase(target)}/usage${buildQuery({ configId })}`, { token });
  return withLists(data, ["topTypes", "daily", "configs"]);
}

export async function getStorageUsageHistory(token: string, target: StorageTarget, configId: number, days: number) {
  return asList(await apiRequest<StorageUsageSnapshot[] | null>(
    `${storageResourceBase(target)}/usage/history${buildQuery({ configId, days })}`, { token },
  ));
}
