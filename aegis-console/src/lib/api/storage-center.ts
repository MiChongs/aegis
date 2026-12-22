import { apiRequest, buildQuery } from "@/lib/api/client";
import { asList, withLists } from "@/lib/api/lists";
import type { StorageObjectSummary } from "@/lib/api/types";

/**
 * 存储中心 API：存储源、提供商目录、总览、存储池、运行事件、深度检测、CORS、读取转向、迁移、
 * Cloudflare 接入。
 *
 * 平台级与应用级是两组接口，形状相同、前缀不同，因此每个函数都收一个 `StorageTarget`。
 * 存储池只有平台级。密钥字段出网已被抹除：编辑表单只拿到 `secrets_set`，提交时留空即不修改。
 */

export type StorageTarget = { kind: "platform" } | { kind: "app"; appId: number; appKey: string };

export const PLATFORM_STORAGE: StorageTarget = { kind: "platform" };

const PLATFORM = "/api/admin/platform/storage";

function appBase(target: Extract<StorageTarget, { kind: "app" }>) {
  return `/api/admin/apps/${encodeURIComponent(target.appKey)}/storage`;
}

/** 存储源、运行状态、迁移所在的前缀 */
export function storageCenterBase(target: StorageTarget) {
  return target.kind === "platform" ? PLATFORM : appBase(target);
}

/** 文件、规则、CDN、用量所在的前缀 */
export function storageResourceBase(target: StorageTarget) {
  return target.kind === "platform" ? "/api/admin/system/storage" : appBase(target);
}

/** 查询键里标识作用域的一段 */
export function storageTargetKey(target: StorageTarget) {
  return target.kind === "platform" ? "platform" : `app:${target.appId}`;
}

// ── 提供商目录 ──

export type StorageFieldType = "text" | "secret" | "url" | "switch" | "select";

export type StorageConfigField = {
  key: string;
  label: string;
  type: StorageFieldType;
  required?: boolean;
  secret?: boolean;
  placeholder?: string;
  help?: string;
  default?: unknown;
  options?: Array<{ value: string; label: string }>;
  advanced?: boolean;
};

export type StorageCapabilities = {
  directUpload: boolean;
  delete: boolean;
  cors: boolean;
  bucketUsage: boolean;
  /** 能给出真实下载链接，下载方式可选「直链跳转」 */
  directLink: boolean;
};

/** 下载方式：经服务器转发 / 跳转到存储的真实链接 / 直接使用公开地址 */
export type StorageDownloadMode = "proxy" | "redirect" | "public";

export type StorageProviderMeta = {
  provider: string;
  name: string;
  description?: string;
  category: string;
  categoryName: string;
  icon?: string;
  brandColor?: string;
  docUrl?: string;
  featured?: boolean;
  globalOnly?: boolean;
  capabilities: StorageCapabilities;
  /** 新建时的下载方式，未给时为 proxy */
  defaultDownloadMode?: StorageDownloadMode;
  /** 没有永久公开的文件地址 */
  noPublicUrl?: boolean;
  publicBaseUrlRequired?: boolean;
  baseUrlLabel?: string;
  baseUrlPlaceholder?: string;
  fields: StorageConfigField[];
  notes?: string[];
};

export async function getStorageProviders(token: string) {
  return withLists(
    await apiRequest<{ providers: StorageProviderMeta[] }>("/api/admin/app/storage-config/providers", { token }),
    ["providers"]
  );
}

// ── 存储源 ──

export type StorageScope = "global" | "app";

export type StorageSource = {
  id: number;
  scope: StorageScope;
  appid?: number | null;
  provider: string;
  config_name: string;
  access_mode: "public" | "private";
  enabled: boolean;
  is_default: boolean;
  download_mode: StorageDownloadMode;
  base_url?: string;
  root_path?: string;
  description?: string;
  config_data: Record<string, unknown>;
  redirect_config_id?: number | null;
  secrets_set?: string[];
  created_at: string;
  updated_at: string;
};

export type StorageSourcePayload = {
  provider: string;
  config_name: string;
  access_mode: "public" | "private";
  enabled: boolean;
  is_default: boolean;
  download_mode: StorageDownloadMode;
  base_url: string;
  root_path: string;
  description: string;
  config_data: Record<string, unknown>;
};

const PLATFORM_CONFIG = "/api/admin/platform/storage-config";

export function saveStorageSource(token: string, target: StorageTarget, payload: StorageSourcePayload, configId?: number) {
  if (target.kind === "platform") {
    return apiRequest<StorageSource>(`${PLATFORM_CONFIG}/${configId ? "update" : "create"}`, {
      method: "POST",
      token,
      body: JSON.stringify({ ...payload, config_id: configId })
    });
  }
  const base = `${appBase(target)}/configs`;
  return apiRequest<StorageSource>(configId ? `${base}/${configId}` : base, {
    method: configId ? "PUT" : "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function deleteStorageSource(token: string, target: StorageTarget, configId: number) {
  if (target.kind === "platform") {
    return apiRequest<null>(`${PLATFORM_CONFIG}/delete`, {
      method: "POST",
      token,
      body: JSON.stringify({ config_id: configId })
    });
  }
  return apiRequest<null>(`${appBase(target)}/configs/${configId}`, { method: "DELETE", token });
}

// ── 总览 ──

export type StorageMemberState =
  | "healthy"
  | "degraded"
  | "backoff"
  | "near_full"
  | "full"
  | "readonly"
  | "disabled";

export type StorageUsage = {
  usedBytes: number;
  objects: number;
  source: "index" | "cloudflare-analytics" | string;
  updatedAt: string;
};

export type StorageHealth = {
  consecutiveFailures: number;
  backoffUntil?: string;
  lastError?: string;
  lastLatencyMs: number;
  lastSuccessAt?: string;
  lastFailureAt?: string;
  lastProbeAt?: string;
  uploads: number;
  failures: number;
};

export type StorageConfigOverview = {
  config: StorageSource;
  usage?: StorageUsage;
  health?: StorageHealth;
  state: StorageMemberState;
  capabilities: StorageCapabilities;
  poolIds: number[];
  /** 所在池给它设的容量上限（多个池取最小），0 为不限 */
  capacityBytes: number;
};

export type StorageWriteTarget = {
  kind: "config" | "pool";
  configId?: number;
  poolId?: number;
  name: string;
  provider: string;
  scope: string;
};

/** 应用还能写入的平台存储源或存储池（只有名称与能力） */
export type StorageSharedOption = {
  configId: number;
  configName: string;
  provider: string;
  scope: string;
  accessMode: string;
  downloadMode?: StorageDownloadMode;
  enabled: boolean;
  isDefault: boolean;
  directUpload?: boolean;
  /** 选项是存储池时为池 ID（此时 configId 为 0） */
  poolId?: number;
};

export type StorageOverview = {
  configs: StorageConfigOverview[];
  /** 仅平台级 */
  pools?: StoragePool[];
  /** 仅应用级 */
  shared?: StorageSharedOption[];
  /** 仅应用级：该应用的全部文件，含写在平台存储源里的 */
  files?: StorageObjectSummary;
  migrations: StorageMigration[];
  writeTarget?: StorageWriteTarget;
  totals: {
    configs: number;
    healthy: number;
    unhealthy: number;
    usedBytes: number;
    objects: number;
    capacityBytes: number;
  };
  generatedAt: string;
};

export async function getStorageOverview(token: string, target: StorageTarget): Promise<StorageOverview> {
  const data = await apiRequest<StorageOverview>(`${storageCenterBase(target)}/overview`, { token });
  return {
    ...withLists(data, ["configs", "migrations"]),
    configs: asList(data.configs).map((item) => withLists(item, ["poolIds"])),
    pools: data.pools ? data.pools.map((pool) => withLists(pool, ["members"])) : undefined,
    shared: data.shared ?? undefined
  };
}

// ── 存储池 ──

export type StoragePoolStrategy = "priority" | "round_robin" | "weighted" | "least_used";
export type StorageMemberMode = "active" | "standby" | "readonly";

export type StoragePoolMember = {
  configId: number;
  priority: number;
  weight: number;
  capacityBytes: number;
  mode: StorageMemberMode;
  config?: { name: string; provider: string; enabled: boolean; accessMode: string };
  usage?: StorageUsage;
  health?: StorageHealth;
  state?: StorageMemberState;
};

export type StoragePool = {
  id: number;
  name: string;
  description: string;
  strategy: StoragePoolStrategy;
  enabled: boolean;
  isDefault: boolean;
  readFallback: boolean;
  maxAttempts: number;
  warnPercent: number;
  members: StoragePoolMember[];
  createdAt: string;
  updatedAt: string;
};

export type StoragePoolInput = {
  name: string;
  description: string;
  strategy: StoragePoolStrategy;
  enabled: boolean;
  isDefault: boolean;
  readFallback: boolean;
  maxAttempts: number;
  warnPercent: number;
  members: Array<Pick<StoragePoolMember, "configId" | "priority" | "weight" | "capacityBytes" | "mode">>;
};

export type StoragePoolPlan = {
  poolId: number;
  size: number;
  strategy: StoragePoolStrategy;
  target: number;
  steps: Array<{ configId: number; name: string; provider: string; eligible: boolean; reason?: string }>;
};

export function saveStoragePool(token: string, input: StoragePoolInput, poolId?: number) {
  return apiRequest<StoragePool>(poolId ? `${PLATFORM}/pools/${poolId}` : `${PLATFORM}/pools`, {
    method: poolId ? "PUT" : "POST",
    token,
    body: JSON.stringify(input)
  });
}

export function deleteStoragePool(token: string, poolId: number) {
  return apiRequest<null>(`${PLATFORM}/pools/${poolId}`, { method: "DELETE", token });
}

export async function simulateStoragePool(token: string, poolId: number, size: number) {
  const plan = await apiRequest<StoragePoolPlan>(`${PLATFORM}/pools/${poolId}/simulate`, {
    method: "POST",
    token,
    body: JSON.stringify({ size })
  });
  return withLists(plan, ["steps"]);
}

// ── 事件 ──

export type StorageEventLevel = "info" | "warn" | "error";

export type StorageEvent = {
  id: number;
  poolId?: number;
  configId?: number;
  level: StorageEventLevel;
  kind: string;
  message: string;
  detail?: Record<string, unknown>;
  createdAt: string;
  poolName?: string;
  configName?: string;
};

export type StorageEventQuery = {
  poolId?: number;
  configId?: number;
  level?: StorageEventLevel;
  limit?: number;
};

export async function listStorageEvents(token: string, target: StorageTarget, query: StorageEventQuery) {
  return asList(await apiRequest<StorageEvent[] | null>(`${storageCenterBase(target)}/events${buildQuery(query)}`, { token }));
}

// ── 检测、CORS、转向 ──

export type StorageProbeResult = {
  configId: number;
  provider: string;
  ok: boolean;
  steps: Array<{ name: string; ok: boolean; latencyMs: number; message?: string; skipped?: boolean }>;
  metadata?: Record<string, unknown>;
  usage?: { bytes: number; objects: number; source: string; sampledAt?: string };
};

export async function probeStorageSource(token: string, target: StorageTarget, configId: number) {
  return withLists(
    await apiRequest<StorageProbeResult>(`${storageCenterBase(target)}/configs/${configId}/probe`, { method: "POST", token }),
    ["steps"]
  );
}

export function resetStorageHealth(token: string, target: StorageTarget, configId: number) {
  return apiRequest<null>(`${storageCenterBase(target)}/configs/${configId}/reset-health`, { method: "POST", token });
}

export type StorageCORSRule = {
  allowedOrigins: string[];
  allowedMethods: string[];
  allowedHeaders: string[];
  exposeHeaders: string[];
  maxAgeSeconds: number;
};

export async function getStorageCORS(token: string, target: StorageTarget, configId: number) {
  const rules = asList(await apiRequest<StorageCORSRule[] | null>(`${storageCenterBase(target)}/configs/${configId}/cors`, { token }));
  return rules.map((rule) => withLists(rule, ["allowedOrigins", "allowedMethods", "allowedHeaders", "exposeHeaders"]));
}

export function setStorageCORS(token: string, target: StorageTarget, configId: number, origins: string[]) {
  return apiRequest<StorageCORSRule[]>(`${storageCenterBase(target)}/configs/${configId}/cors`, {
    method: "PUT",
    token,
    body: JSON.stringify({ origins })
  });
}

export function clearStorageRedirect(token: string, target: StorageTarget, configId: number) {
  return apiRequest<null>(`${storageCenterBase(target)}/configs/${configId}/redirect`, { method: "DELETE", token });
}

export function collectStorageUsage(token: string) {
  return apiRequest<null>(`${PLATFORM}/usage/collect`, { method: "POST", token });
}

// ── 迁移 ──

export type StorageMigrationStatus = "pending" | "running" | "paused" | "completed" | "failed" | "cancelled";

export type StorageMigration = {
  id: number;
  sourceConfigId: number;
  targetConfigId: number;
  status: StorageMigrationStatus;
  deleteSource: boolean;
  setRedirect: boolean;
  totalObjects: number;
  totalBytes: number;
  copiedObjects: number;
  copiedBytes: number;
  /** 源对象已丢失、从数据库副本写回目标的个数（已计入 copiedObjects）。 */
  recoveredObjects: number;
  /** 源对象已丢失且没有副本。 */
  skippedObjects: number;
  failedObjects: number;
  lastObjectId: number;
  lastError?: string;
  createdBy?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  updatedAt: string;
  sourceName?: string;
  targetName?: string;
};

export type StorageMigrationInput = {
  sourceConfigId: number;
  targetConfigId: number;
  deleteSource: boolean;
  setRedirect: boolean;
};

export async function listStorageMigrations(token: string, target: StorageTarget) {
  return asList(await apiRequest<StorageMigration[] | null>(`${storageCenterBase(target)}/migrations`, { token }));
}

export function createStorageMigration(token: string, target: StorageTarget, input: StorageMigrationInput) {
  return apiRequest<StorageMigration>(`${storageCenterBase(target)}/migrations`, {
    method: "POST",
    token,
    body: JSON.stringify(input)
  });
}

export function controlStorageMigration(token: string, target: StorageTarget, id: number, action: "pause" | "resume" | "cancel") {
  return apiRequest<StorageMigration>(`${storageCenterBase(target)}/migrations/${id}/${action}`, { method: "POST", token });
}

// ── Cloudflare 快速接入 ──
//
// 令牌放在请求体里，只在这几次请求里用；后端不落库。

export type CloudflareConnection = {
  tokenId: string;
  tokenKind: "user" | "account";
  status: string;
  expiresOn?: string;
  accounts: Array<{ id: string; name: string }>;
  accountsError?: string;
};

export type CloudflareBucket = {
  name: string;
  jurisdiction: "default" | "eu" | "fedramp";
  location?: string;
  storageClass?: string;
  createdAt?: string;
  configId?: number;
  configName?: string;
};

export type CloudflareZone = { id: string; name: string; status: string };

export type CloudflareResources = {
  buckets: CloudflareBucket[];
  zones: CloudflareZone[];
  zonesError?: string;
};

export type CloudflareBucketDetail = {
  managedDomain?: string;
  managedDomainEnabled: boolean;
  customDomains: Array<{ domain: string; enabled: boolean; zoneName?: string; ownership?: string; ssl?: string }>;
  corsOrigins: string[];
};

export type CloudflareSetupInput = {
  token: string;
  accountId: string;
  bucket: string;
  jurisdiction: string;
  credentialMode: "create" | "reuse";
  publicAccess: "private" | "r2dev" | "custom";
  customDomain?: string;
  zoneId?: string;
  corsOrigins: string[];
  configId?: number;
  configName: string;
  description?: string;
  setDefault: boolean;
  poolId?: number;
  poolMode?: StorageMemberMode;
};

export type CloudflareSetupResult = {
  steps: Array<{ name: string; status: "ok" | "failed" | "skipped"; message?: string }>;
  config?: StorageSource;
  probe?: StorageProbeResult;
};

const cloudflareBase = (target: StorageTarget) => `${storageCenterBase(target)}/cloudflare`;

export async function connectCloudflare(token: string, target: StorageTarget, cfToken: string) {
  return withLists(
    await apiRequest<CloudflareConnection>(`${cloudflareBase(target)}/connect`, {
      method: "POST",
      token,
      body: JSON.stringify({ token: cfToken })
    }),
    ["accounts"]
  );
}

export async function getCloudflareResources(token: string, target: StorageTarget, cfToken: string, accountId: string) {
  const data = await apiRequest<CloudflareResources>(`${cloudflareBase(target)}/resources`, {
    method: "POST",
    token,
    body: JSON.stringify({ token: cfToken, accountId })
  });
  return withLists(data, ["buckets", "zones"]);
}

export function createCloudflareBucket(
  token: string,
  target: StorageTarget,
  input: { token: string; accountId: string; bucket: string; jurisdiction: string; locationHint?: string }
) {
  return apiRequest<CloudflareBucket>(`${cloudflareBase(target)}/buckets`, { method: "POST", token, body: JSON.stringify(input) });
}

export async function getCloudflareBucketDetail(
  token: string,
  target: StorageTarget,
  input: { token: string; accountId: string; bucket: string; jurisdiction: string }
) {
  const data = await apiRequest<CloudflareBucketDetail>(`${cloudflareBase(target)}/bucket`, { method: "POST", token, body: JSON.stringify(input) });
  return withLists(data, ["customDomains", "corsOrigins"]);
}

export async function setupCloudflareR2(token: string, target: StorageTarget, input: CloudflareSetupInput) {
  const data = await apiRequest<CloudflareSetupResult>(`${cloudflareBase(target)}/setup`, { method: "POST", token, body: JSON.stringify(input) });
  return withLists(data, ["steps"]);
}
