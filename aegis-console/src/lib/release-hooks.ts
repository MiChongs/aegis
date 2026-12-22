"use client";

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useAdminToken } from "@/lib/admin-hooks";
import {
  addUsersToVersionChannel,
  advanceAdminRelease,
  bulkAdminReleases,
  deleteAdminReleaseAudience,
  duplicateAdminRelease,
  estimateAdminReleaseReach,
  getAdminReleaseAudiences,
  getAdminReleaseChecklist,
  getAdminReleaseClientStats,
  getAdminReleaseHistory,
  getAdminReleaseRuleCatalog,
  saveAdminReleaseAudience,
  setAdminReleaseRolloutPlan,
  createAdminRelease,
  createAdminVersionChannel,
  deleteAdminRelease,
  deleteAdminVersionChannel,
  getAdminRelease,
  getAdminReleaseOverview,
  getAdminReleaseStats,
  getAdminReleaseStorageTargets,
  getAdminReleases,
  getAdminToolCatalog,
  getAdminVersionChannelUsers,
  getAdminVersionChannels,
  publishAdminRelease,
  removeUsersFromVersionChannel,
  setAdminReleaseRollout,
  simulateAdminRelease,
  transitionAdminRelease,
  updateAdminRelease,
  updateAdminVersionChannel,
  uploadAdminReleaseAsset,
  type ReleaseBulkAction,
  type ReleaseListParams,
  type ReleaseTransition
} from "@/lib/api/releases";
import type { ReleaseReachInput, ReleaseRolloutPlan, ReleaseRule, ReleaseSavePayload, ReleaseSimulateInput } from "@/lib/api/types";

/**
 * 发布中心的 React Query hooks。
 *
 * 一次版本写操作会同时影响「版本列表」「总览」「该版本详情」三处，失效关系集中在这里，
 * 散在组件里必然漏掉总览那张 —— 表现为发布之后统计卡还停在旧数字。
 */

const RELEASES_KEY = "releases";
const OVERVIEW_KEY = "release-overview";
const DETAIL_KEY = "release-detail";
const STATS_KEY = "release-stats";
const CHANNELS_KEY = "release-channels";
const CHANNEL_USERS_KEY = "release-channel-users";
const TOOL_CATALOG_KEY = "release-tool-catalog";
const STORAGE_TARGETS_KEY = "release-storage-targets";
const HISTORY_KEY = "release-history";
const CHECKLIST_KEY = "release-checklist";
const AUDIENCES_KEY = "release-audiences";
const CATALOG_KEY = "release-rule-catalog";
const REACH_KEY = "release-reach";
const CLIENTS_KEY = "release-clients";

function useReleaseInvalidator() {
  const queryClient = useQueryClient();
  return async () => {
    await Promise.all(
      [RELEASES_KEY, OVERVIEW_KEY, DETAIL_KEY, STATS_KEY, HISTORY_KEY, CHECKLIST_KEY, AUDIENCES_KEY].map((key) => queryClient.invalidateQueries({ queryKey: [key] }))
    );
  };
}

export function useReleasesQuery(appKey?: string | null, params: ReleaseListParams = {}) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [RELEASES_KEY, token, appKey, params],
    queryFn: () => getAdminReleases(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: (previous) => previous
  });
}

export function useReleaseOverviewQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [OVERVIEW_KEY, token, appKey],
    queryFn: () => getAdminReleaseOverview(token as string, appKey as string),
    enabled: Boolean(token && appKey)
  });
}

/** 工具目录：由应用仓库的 CI 推送，控制台只读。 */
export function useToolCatalogQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [TOOL_CATALOG_KEY, token, appKey],
    queryFn: () => getAdminToolCatalog(token as string, appKey as string),
    enabled: Boolean(token && appKey),
    staleTime: 60_000
  });
}

/** 上传安装包时可选的存储。读取失败时编辑器照常用默认存储上传。 */
export function useReleaseStorageTargetsQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [STORAGE_TARGETS_KEY, token, appKey],
    queryFn: () => getAdminReleaseStorageTargets(token as string, appKey as string),
    enabled: Boolean(token && appKey),
    staleTime: 60_000
  });
}

export function useReleaseDetailQuery(appKey?: string | null, releaseId?: number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [DETAIL_KEY, token, appKey, releaseId],
    queryFn: () => getAdminRelease(token as string, appKey as string, releaseId as number),
    enabled: Boolean(token && appKey && releaseId)
  });
}

export function useReleaseStatsQuery(appKey?: string | null, releaseId?: number | null, days = 14) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [STATS_KEY, token, appKey, releaseId, days],
    queryFn: () => getAdminReleaseStats(token as string, appKey as string, releaseId as number, days),
    enabled: Boolean(token && appKey && releaseId),
    // 换天数时沿用上一份；换版本不沿用
    placeholderData: (previous, query) => (query?.queryKey[3] === releaseId ? previous : undefined)
  });
}

export function useReleaseChecklistQuery(appKey?: string | null, releaseId?: number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [CHECKLIST_KEY, token, appKey, releaseId],
    queryFn: () => getAdminReleaseChecklist(token as string, appKey as string, releaseId as number),
    enabled: Boolean(token && appKey && releaseId)
  });
}

/** releaseId 为空时是整个应用的发布记录。 */
export function useReleaseHistoryQuery(appKey?: string | null, releaseId?: number | null) {
  const token = useAdminToken();
  return useInfiniteQuery({
    queryKey: [HISTORY_KEY, token, appKey, releaseId ?? 0],
    queryFn: ({ pageParam }) => getAdminReleaseHistory(token as string, appKey as string, { releaseId, cursor: pageParam, limit: 30 }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.nextCursor || undefined,
    enabled: Boolean(token && appKey)
  });
}

export function useReleaseRuleCatalogQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [CATALOG_KEY, token, appKey],
    queryFn: () => getAdminReleaseRuleCatalog(token as string, appKey as string),
    enabled: Boolean(token && appKey),
    staleTime: Infinity
  });
}

export function useReleaseAudiencesQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [AUDIENCES_KEY, token, appKey],
    queryFn: async () => (await getAdminReleaseAudiences(token as string, appKey as string)) ?? [],
    enabled: Boolean(token && appKey)
  });
}

export function useSaveReleaseAudienceMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { id: number | null; name: string; description: string; rule: ReleaseRule }) =>
      saveAdminReleaseAudience(token as string, appKey as string, input.id, {
        name: input.name,
        description: input.description,
        rule: input.rule
      }),
    onSuccess: invalidate
  });
}

export function useDeleteReleaseAudienceMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (id: number) => deleteAdminReleaseAudience(token as string, appKey as string, id),
    onSuccess: invalidate
  });
}

export function useReleaseReachQuery(appKey: string | null | undefined, input: ReleaseReachInput | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [REACH_KEY, token, appKey, input],
    queryFn: ({ signal }) => estimateAdminReleaseReach(token as string, appKey as string, input as ReleaseReachInput, signal),
    enabled: Boolean(token && appKey && input),
    placeholderData: (previous) => previous,
    retry: false,
    staleTime: 30_000
  });
}

export function useReleaseClientStatsQuery(appKey: string | null | undefined, params: { platform?: string; days?: number }) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [CLIENTS_KEY, token, appKey, params],
    queryFn: () => getAdminReleaseClientStats(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: (previous, query) => (query?.queryKey[2] === appKey ? previous : undefined)
  });
}

export function useReleaseRolloutPlanMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { releaseId: number; plan: ReleaseRolloutPlan }) =>
      setAdminReleaseRolloutPlan(token as string, appKey as string, input.releaseId, input.plan),
    onSuccess: invalidate
  });
}

export function useAdvanceReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (releaseId: number) => advanceAdminRelease(token as string, appKey as string, releaseId),
    onSuccess: invalidate
  });
}

export function useDuplicateReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { releaseId: number; version: string; versionCode: number; platform?: string }) => {
      const { releaseId, ...payload } = input;
      return duplicateAdminRelease(token as string, appKey as string, releaseId, payload);
    },
    onSuccess: invalidate
  });
}

export function useBulkReleasesMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { ids: number[]; action: ReleaseBulkAction; reason?: string }) =>
      bulkAdminReleases(token as string, appKey as string, input),
    onSuccess: invalidate
  });
}

export function useSaveReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { releaseId?: number | null; payload: ReleaseSavePayload }) =>
      input.releaseId
        ? updateAdminRelease(token as string, appKey as string, input.releaseId, input.payload)
        : createAdminRelease(token as string, appKey as string, input.payload),
    onSuccess: invalidate
  });
}

export function usePublishReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { releaseId: number; publishAt?: string | null }) =>
      publishAdminRelease(token as string, appKey as string, input.releaseId, input.publishAt),
    onSuccess: invalidate
  });
}

export function useTransitionReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { releaseId: number; action: ReleaseTransition; reason?: string }) =>
      transitionAdminRelease(token as string, appKey as string, input.releaseId, input.action, input.reason),
    onSuccess: invalidate
  });
}

export function useReleaseRolloutMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (input: { releaseId: number; rolloutBps: number }) =>
      setAdminReleaseRollout(token as string, appKey as string, input.releaseId, input.rolloutBps),
    onSuccess: invalidate
  });
}

export function useDeleteReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  const invalidate = useReleaseInvalidator();
  return useMutation({
    mutationFn: (releaseId: number) => deleteAdminRelease(token as string, appKey as string, releaseId),
    onSuccess: invalidate
  });
}

export function useUploadReleaseAssetMutation(appKey?: string | null) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (file: File) => uploadAdminReleaseAsset(token as string, appKey as string, file)
  });
}

export function useSimulateReleaseMutation(appKey?: string | null) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (input: ReleaseSimulateInput) => simulateAdminRelease(token as string, appKey as string, input)
  });
}

/* ───────────────────────── 渠道 ───────────────────────── */

export function useReleaseChannelsQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [CHANNELS_KEY, token, appKey],
    queryFn: () => getAdminVersionChannels(token as string, appKey as string),
    enabled: Boolean(token && appKey)
  });
}

export function useSaveReleaseChannelMutation(appKey?: string | null) {
  const token = useAdminToken();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { channelId?: number | null; payload: Record<string, unknown> }) =>
      input.channelId
        ? updateAdminVersionChannel(token as string, appKey as string, input.channelId, input.payload)
        : createAdminVersionChannel(token as string, appKey as string, input.payload),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: [CHANNELS_KEY] }),
        queryClient.invalidateQueries({ queryKey: [RELEASES_KEY] })
      ]);
    }
  });
}

export function useDeleteReleaseChannelMutation(appKey?: string | null) {
  const token = useAdminToken();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (channelId: number) => deleteAdminVersionChannel(token as string, appKey as string, channelId),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: [CHANNELS_KEY] }),
        queryClient.invalidateQueries({ queryKey: [RELEASES_KEY] }),
        queryClient.invalidateQueries({ queryKey: [OVERVIEW_KEY] })
      ]);
    }
  });
}

export function useReleaseChannelUsersQuery(appKey?: string | null, channelId?: number | null, page = 1) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [CHANNEL_USERS_KEY, token, appKey, channelId, page],
    queryFn: () => getAdminVersionChannelUsers(token as string, appKey as string, channelId as number, { page, limit: 20 }),
    enabled: Boolean(token && appKey && channelId)
  });
}

export function useReleaseChannelMembersMutation(appKey?: string | null) {
  const token = useAdminToken();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { channelId: number; userIds: number[]; remove?: boolean }): Promise<unknown> =>
      input.remove
        ? removeUsersFromVersionChannel(token as string, appKey as string, input.channelId, input.userIds)
        : addUsersToVersionChannel(token as string, appKey as string, input.channelId, input.userIds),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: [CHANNEL_USERS_KEY] }),
        queryClient.invalidateQueries({ queryKey: [CHANNELS_KEY] })
      ]);
    }
  });
}
