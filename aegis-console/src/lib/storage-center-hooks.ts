"use client";

import { useMemo } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  clearStorageRedirect,
  collectStorageUsage,
  connectCloudflare,
  controlStorageMigration,
  createCloudflareBucket,
  createStorageMigration,
  deleteStoragePool,
  deleteStorageSource,
  getCloudflareBucketDetail,
  getCloudflareResources,
  getStorageCORS,
  getStorageOverview,
  getStorageProviders,
  listStorageEvents,
  listStorageMigrations,
  probeStorageSource,
  resetStorageHealth,
  saveStoragePool,
  saveStorageSource,
  setStorageCORS,
  setupCloudflareR2,
  simulateStoragePool,
  storageTargetKey,
  type CloudflareSetupInput,
  type StorageEventQuery,
  type StorageMigrationInput,
  type StoragePoolInput,
  type StorageSourcePayload
} from "@/lib/api/storage-center";
import {
  batchMutateStorageObjects,
  cleanupTrash,
  createStorageObjectLink,
  createStorageRule,
  deleteCDNConfig,
  deleteStorageRule,
  getCDNConfig,
  getStorageUsage,
  getStorageUsageHistory,
  listStorageObjects,
  listStorageRules,
  updateStorageRule,
  upsertCDNConfig,
  type StorageCDNInput,
  type StorageRuleInput
} from "@/lib/api/storage-resource";
import type { StorageBatchAction, StorageObjectQuery } from "@/lib/api/types";
import { useAdminToken } from "@/lib/admin-hooks";
import { useStorageScope } from "@/lib/storage-scope";

/**
 * 存储中心 hooks。作用域取自 `StorageScopeProvider`，查询键统一是
 * `["storage", 作用域, 种类, …]`：平台与各应用的缓存互不相混。
 *
 * 失效关系集中在这里：改存储源、改池、清退避、迁移、删文件都会同时改动总览的状态、
 * 池成员的可写性、用量与事件流，所以写操作让所在作用域整组失效，不逐个判断影响哪几块。
 * 没有挂载的查询只是标记过期，不会发请求。
 */

function useScoped() {
  const token = useAdminToken() as string;
  const { target, can } = useStorageScope();
  const scopeKey = storageTargetKey(target);
  return { token, target, can, key: (kind: string, ...rest: unknown[]) => ["storage", scopeKey, kind, token, ...rest] };
}

function useScopedMutation<TArgs, TResult>(
  mutationFn: (scoped: ReturnType<typeof useScoped>, args: TArgs) => Promise<TResult>,
  options?: { invalidate?: boolean }
) {
  const scoped = useScoped();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (args: TArgs) => mutationFn(scoped, args),
    onSuccess: () => {
      if (options?.invalidate === false) return;
      // 平台存储源也出现在应用总览里，两边一起标记过期
      return queryClient.invalidateQueries({ queryKey: ["storage"] });
    }
  });
}

// ── 目录与总览 ──

export function useStorageProvidersQuery() {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["storage-providers", token],
    queryFn: () => getStorageProviders(token as string),
    enabled: Boolean(token),
    staleTime: 10 * 60_000,
    select: (data) => data.providers
  });
}

export function useStorageOverviewQuery(options?: { live?: boolean }) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("overview"),
    queryFn: () => getStorageOverview(token, target),
    enabled: Boolean(token) && can("config.read"),
    // 有迁移在跑、或成员在退避时，状态是分钟级在变的：页面开着就该跟上。
    refetchInterval: options?.live ? 5_000 : 30_000
  });
}

/** 总览里的存储源、存储池与名称对照。各面板共用同一份缓存，不另发请求。 */
export function useStorageCatalog() {
  const query = useStorageOverviewQuery();
  const providers = useStorageProvidersQuery().data;
  const data = query.data;
  return useMemo(() => {
    const overviews = data?.configs ?? [];
    const sources = overviews.map((item) => item.config);
    const shared = data?.shared ?? [];
    const names = new Map<number, { name: string; provider: string }>();
    for (const item of shared) if (item.configId) names.set(item.configId, { name: item.configName, provider: item.provider });
    for (const item of sources) names.set(item.id, { name: item.config_name, provider: item.provider });
    return {
      overview: data,
      loading: query.isLoading,
      error: query.error,
      providers,
      overviews,
      sources,
      pools: data?.pools ?? [],
      shared,
      names,
      nameOf: (id?: number | null) => (id ? (names.get(id)?.name ?? `#${id}`) : "—")
    };
  }, [data, query.isLoading, query.error, providers]);
}

// ── 存储源 ──

export function useSaveStorageSourceMutation() {
  return useScopedMutation(({ token, target }, args: { payload: StorageSourcePayload; configId?: number }) =>
    saveStorageSource(token, target, args.payload, args.configId)
  );
}

export function useDeleteStorageSourceMutation() {
  return useScopedMutation(({ token, target }, configId: number) => deleteStorageSource(token, target, configId));
}

export function useProbeStorageMutation() {
  return useScopedMutation(({ token, target }, configId: number) => probeStorageSource(token, target, configId));
}

export function useResetStorageHealthMutation() {
  return useScopedMutation(({ token, target }, configId: number) => resetStorageHealth(token, target, configId));
}

export function useClearStorageRedirectMutation() {
  return useScopedMutation(({ token, target }, configId: number) => clearStorageRedirect(token, target, configId));
}

export function useStorageCORSQuery(configId: number | null) {
  const { token, target, key } = useScoped();
  return useQuery({
    queryKey: key("cors", configId),
    queryFn: () => getStorageCORS(token, target, configId as number),
    enabled: Boolean(token && configId),
    retry: false
  });
}

export function useSetStorageCORSMutation() {
  return useScopedMutation(({ token, target }, args: { configId: number; origins: string[] }) =>
    setStorageCORS(token, target, args.configId, args.origins)
  );
}

// ── 存储池（仅平台级） ──

export function useSaveStoragePoolMutation() {
  return useScopedMutation(({ token }, args: { input: StoragePoolInput; poolId?: number }) =>
    saveStoragePool(token, args.input, args.poolId)
  );
}

export function useDeleteStoragePoolMutation() {
  return useScopedMutation(({ token }, poolId: number) => deleteStoragePool(token, poolId));
}

export function useSimulateStoragePoolMutation() {
  return useScopedMutation(
    ({ token }, args: { poolId: number; size: number }) => simulateStoragePool(token, args.poolId, args.size),
    { invalidate: false }
  );
}

// ── 事件与迁移 ──

export function useStorageEventsQuery(query: StorageEventQuery) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("events", query),
    queryFn: () => listStorageEvents(token, target, query),
    enabled: Boolean(token) && can("config.read"),
    refetchInterval: 15_000
  });
}

export function useStorageMigrationsQuery() {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("migrations"),
    queryFn: () => listStorageMigrations(token, target),
    enabled: Boolean(token) && can("migration.read"),
    // 有任务在跑时每 2 秒刷新进度，跑完就停。
    refetchInterval: (query) =>
      (query.state.data ?? []).some((item) => item.status === "running" || item.status === "pending") ? 2_000 : false
  });
}

export function useCreateStorageMigrationMutation() {
  return useScopedMutation(({ token, target }, input: StorageMigrationInput) => createStorageMigration(token, target, input));
}

export function useControlStorageMigrationMutation() {
  return useScopedMutation(({ token, target }, args: { id: number; action: "pause" | "resume" | "cancel" }) =>
    controlStorageMigration(token, target, args.id, args.action)
  );
}

// ── 文件 ──

/** `keepPrevious: false` 给目录树用：每个节点的子目录是各自的，不能先顶着别的节点的结果。 */
export function useStorageObjectsQuery(params: StorageObjectQuery, options?: { enabled?: boolean; keepPrevious?: boolean }) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("objects", params),
    queryFn: () => listStorageObjects(token, target, params),
    enabled: Boolean(token) && can("file.read") && options?.enabled !== false,
    // 翻页 / 切目录时保留上一页数据，避免列表整体闪成骨架屏。换了作用域则不保留。
    placeholderData: (previous, previousQuery) =>
      options?.keepPrevious !== false && previousQuery?.queryKey[1] === storageTargetKey(target) ? previous : undefined
  });
}

/** 预览用的限时地址。打开详情才签发，关掉即从缓存移除。 */
export function useStorageObjectPreviewQuery(objectId: number, enabled: boolean) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("preview", objectId),
    queryFn: () => createStorageObjectLink(token, target, objectId, { expiresIn: 900 }),
    enabled: Boolean(token) && enabled && can("file.download"),
    staleTime: 10 * 60_000,
    gcTime: 0,
    retry: false
  });
}

export function useBatchStorageObjectsMutation() {
  return useScopedMutation(({ token, target }, args: { action: StorageBatchAction; ids: number[] }) =>
    batchMutateStorageObjects(token, target, args.action, args.ids)
  );
}

export function useStorageObjectLinkMutation() {
  return useScopedMutation(
    ({ token, target }, args: { objectId: number; download?: boolean; expiresIn?: number }) =>
      createStorageObjectLink(token, target, args.objectId, args),
    { invalidate: false }
  );
}

export function useCleanupTrashMutation() {
  return useScopedMutation(({ token, target }, olderThanDays: number) => cleanupTrash(token, target, olderThanDays));
}

// ── 上传规则 ──

export function useStorageRulesQuery() {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("rules"),
    queryFn: () => listStorageRules(token, target),
    enabled: Boolean(token) && can("rule.read")
  });
}

export function useCreateStorageRuleMutation() {
  return useScopedMutation(({ token, target }, input: StorageRuleInput) => createStorageRule(token, target, input));
}

export function useUpdateStorageRuleMutation() {
  return useScopedMutation(
    ({ token, target }, args: { id: number; name: string; ruleData: Record<string, unknown>; isActive: boolean }) =>
      updateStorageRule(token, target, args.id, { name: args.name, ruleData: args.ruleData, isActive: args.isActive })
  );
}

export function useDeleteStorageRuleMutation() {
  return useScopedMutation(({ token, target }, id: number) => deleteStorageRule(token, target, id));
}

// ── CDN 与防盗链 ──

export function useCDNConfigQuery(configId: number | null) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("cdn", configId),
    queryFn: () => getCDNConfig(token, target, configId as number),
    enabled: Boolean(token && configId) && can("cdn.read")
  });
}

export function useUpsertCDNConfigMutation() {
  return useScopedMutation(({ token, target }, args: { configId: number; data: StorageCDNInput }) =>
    upsertCDNConfig(token, target, args.configId, args.data)
  );
}

export function useDeleteCDNConfigMutation() {
  return useScopedMutation(({ token, target }, configId: number) => deleteCDNConfig(token, target, configId));
}

// ── 用量 ──

export function useStorageUsageQuery(configId?: number) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("usage", configId ?? null),
    queryFn: () => getStorageUsage(token, target, configId),
    enabled: Boolean(token) && can("usage.read"),
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[1] === storageTargetKey(target) ? previous : undefined
  });
}

export function useStorageUsageHistoryQuery(configId: number | null, days: number) {
  const { token, target, can, key } = useScoped();
  return useQuery({
    queryKey: key("usage-history", configId, days),
    queryFn: () => getStorageUsageHistory(token, target, configId as number, days),
    enabled: Boolean(token && configId) && can("usage.read")
  });
}

export function useCollectStorageUsageMutation() {
  return useScopedMutation(({ token }, _args: void) => collectStorageUsage(token));
}

// ── Cloudflare 接入 ──
//
// 令牌只在组件状态里：缓存键会被开发工具与日志看到，所以查询键只按账户区分，
// 连接变了组件会整体重置。

export function useConnectCloudflareMutation() {
  return useScopedMutation(({ token, target }, cfToken: string) => connectCloudflare(token, target, cfToken), { invalidate: false });
}

export function useCloudflareResourcesQuery(cfToken: string | null, accountId: string | null) {
  const { token, target, key } = useScoped();
  return useQuery({
    queryKey: key("cloudflare-resources", accountId),
    queryFn: () => getCloudflareResources(token, target, cfToken as string, accountId as string),
    enabled: Boolean(token && cfToken && accountId),
    retry: false,
    staleTime: 30_000,
    gcTime: 0
  });
}

type CloudflareBucketInput = Parameters<typeof getCloudflareBucketDetail>[2];

export function useCreateCloudflareBucketMutation() {
  return useScopedMutation(({ token, target }, input: Parameters<typeof createCloudflareBucket>[2]) =>
    createCloudflareBucket(token, target, input)
  );
}

export function useCloudflareBucketDetailQuery(input: CloudflareBucketInput) {
  const { token, target, key } = useScoped();
  return useQuery({
    queryKey: key("cloudflare-bucket", input.accountId, input.bucket, input.jurisdiction),
    queryFn: () => getCloudflareBucketDetail(token, target, input),
    enabled: Boolean(token),
    retry: false,
    gcTime: 0
  });
}

export function useSetupCloudflareMutation() {
  return useScopedMutation(({ token, target }, input: CloudflareSetupInput) => setupCloudflareR2(token, target, input));
}
