"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  adjustNumberRight,
  approveNumberApplication,
  assignNumber,
  batchNumberApplications,
  bulkReserveNumbers,
  listNumberApplications,
  rejectNumberApplication,
  type NumberApplicationListParams,
  exemptNumberRetention,
  getNumberCatalog,
  getNumberInventory,
  getNumberOverview,
  getNumberRuleStats,
  getNumberSettings,
  getNumberUser,
  inspectNumber,
  listNumberDraws,
  listNumberHistory,
  listNumberHolds,
  listNumberLedger,
  listNumberSettingsLog,
  NUMBER_PATTERN,
  previewNumberOdds,
  previewNumberRules,
  reclaimNumber,
  releaseNumberHold,
  reserveNumbers,
  resetNumberCooldown,
  rollbackNumber,
  saveNumberSettings,
  sweepNumberRetention,
  type NumberBulkReserveRequest,
  type NumberListParams,
  type NumberPreviewRequest,
  type NumberRightKind,
  type NumberSettings
} from "@/lib/api/user-number";
import { useAdminToken } from "@/lib/admin-hooks";

/**
 * 用户号码 hooks（docs/user-number.md）。
 *
 * 任何写操作之后号码相关的查询一起失效：换号会同时改变总览的分布、记录列表、占用（旧号冻结）
 * 与那个用户的详情，逐个挑着失效迟早漏一个。用户列表与详情里的号码字段一并刷新。
 */

const KEY = {
  catalog: "admin-number-catalog",
  overview: "admin-number-overview",
  settings: "admin-number-settings",
  odds: "admin-number-odds",
  inspect: "admin-number-inspect",
  user: "admin-number-user",
  history: "admin-number-history",
  ledger: "admin-number-ledger",
  draws: "admin-number-draws",
  holds: "admin-number-holds",
  preview: "admin-number-preview",
  log: "admin-number-settings-log",
  ruleStats: "admin-number-rule-stats",
  inventory: "admin-number-inventory",
  applications: "admin-number-applications"
} as const;

const ALL_KEYS = Object.values(KEY);

export function useNumberCatalogQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.catalog, token, appKey],
    queryFn: () => getNumberCatalog(token as string, appKey as string),
    enabled: Boolean(token && appKey),
    staleTime: 60_000
  });
}

export function useNumberOverviewQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.overview, token, appKey],
    queryFn: () => getNumberOverview(token as string, appKey as string),
    enabled: Boolean(token && appKey)
  });
}

export function useNumberSettingsQuery(appKey?: string | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.settings, token, appKey],
    queryFn: () => getNumberSettings(token as string, appKey as string),
    enabled: Boolean(token && appKey)
  });
}

/** 试算：设置本身进查询键，调用方先防抖再传进来 */
export function useNumberOddsQuery(appKey: string | null | undefined, settings: NumberSettings | null, luck: number) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.odds, token, appKey, luck, JSON.stringify(settings)],
    queryFn: () => previewNumberOdds(token as string, appKey as string, settings as NumberSettings, luck),
    enabled: Boolean(token && appKey && settings),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: false
  });
}

export function useNumberInspectQuery(appKey: string | null | undefined, number: string) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.inspect, token, appKey, number],
    queryFn: () => inspectNumber(token as string, appKey as string, number),
    enabled: Boolean(token && appKey && NUMBER_PATTERN.test(number)),
    retry: false
  });
}

export function useNumberUserQuery(appKey: string | null | undefined, userId: number | null | undefined) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.user, token, appKey, userId],
    queryFn: () => getNumberUser(token as string, appKey as string, userId as number),
    enabled: Boolean(token && appKey && userId),
    retry: false
  });
}

export function useNumberHistoryQuery(appKey: string | null | undefined, params: NumberListParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.history, token, appKey, params.userId ?? 0, params.page ?? 1, params.limit ?? 20],
    queryFn: () => listNumberHistory(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

export function useNumberLedgerQuery(appKey: string | null | undefined, params: NumberListParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.ledger, token, appKey, params.userId ?? 0, params.kind ?? "", params.page ?? 1, params.limit ?? 20],
    queryFn: () => listNumberLedger(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

export function useNumberDrawsQuery(appKey: string | null | undefined, params: NumberListParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.draws, token, appKey, params.userId ?? 0, params.page ?? 1, params.limit ?? 20],
    queryFn: () => listNumberDraws(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

export function useNumberHoldsQuery(appKey: string | null | undefined, params: NumberListParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.holds, token, appKey, params.kind ?? "", params.page ?? 1, params.limit ?? 20],
    queryFn: () => listNumberHolds(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

/**
 * 规则预览与体检：请求体（草稿设置 + 号码 + 用户）整个进查询键，调用方先防抖再传进来。
 * 换键期间保留上一次的结果，体检结论不会闪成空。
 */
export function useNumberRulePreviewQuery(appKey: string | null | undefined, request: NumberPreviewRequest | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.preview, token, appKey, JSON.stringify(request)],
    queryFn: () => previewNumberRules(token as string, appKey as string, request as NumberPreviewRequest),
    enabled: Boolean(token && appKey && request),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: false
  });
}

export function useNumberSettingsLogQuery(appKey: string | null | undefined, params: { page: number; limit: number }) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.log, token, appKey, params.page, params.limit],
    queryFn: () => listNumberSettingsLog(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

export function useNumberRuleStatsQuery(appKey: string | null | undefined) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.ruleStats, token, appKey],
    queryFn: () => getNumberRuleStats(token as string, appKey as string),
    enabled: Boolean(token && appKey)
  });
}

export function useNumberInventoryQuery(appKey: string | null | undefined) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.inventory, token, appKey],
    queryFn: () => getNumberInventory(token as string, appKey as string),
    enabled: Boolean(token && appKey)
  });
}

/** 短号申请的审核列表（意见反馈的「短号申请」页签）；应用用数字 ID 或 appKey 都行 */
export function useNumberApplicationsQuery(appKey: string | null | undefined, params: NumberApplicationListParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.applications, token, appKey, params.status ?? "", params.q ?? "", params.page ?? 1, params.limit ?? 20],
    queryFn: () => listNumberApplications(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: (data, previous) =>
      previous?.queryKey[1] === token && previous?.queryKey[2] === appKey ? data : undefined
  });
}

export function useApproveNumberApplicationMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { id: number; note?: string }) => approveNumberApplication(token as string, appKey, payload.id, payload.note ?? ""),
    onSuccess: invalidate
  });
}

export function useRejectNumberApplicationMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { id: number; note: string }) => rejectNumberApplication(token as string, appKey, payload.id, payload.note),
    onSuccess: invalidate
  });
}

export function useBatchNumberApplicationsMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { ids: number[]; action: "approve" | "reject"; note?: string }) => batchNumberApplications(token as string, appKey, payload),
    onSuccess: invalidate
  });
}

function useInvalidateNumbers() {
  const queryClient = useQueryClient();
  return async () => {
    await Promise.all(
      [...ALL_KEYS.filter((key) => key !== KEY.catalog), "admin-app-users", "admin-app-user"].map((key) =>
        queryClient.invalidateQueries({ queryKey: [key] })
      )
    );
  };
}

export function useSaveNumberSettingsMutation(appKey: string) {
  const token = useAdminToken();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (settings: NumberSettings) => saveNumberSettings(token as string, appKey, settings),
    onSuccess: async () => {
      // 规律等级改了，目录里的 tier 与查号结果都跟着变；规则改了，预览、统计、库存（短号开放与配额）、改动日志都跟着变
      await Promise.all(
        [KEY.settings, KEY.catalog, KEY.inspect, KEY.user, KEY.preview, KEY.log, KEY.ruleStats, KEY.inventory, KEY.overview].map((key) =>
          queryClient.invalidateQueries({ queryKey: [key] })
        )
      );
    }
  });
}

export function useAssignNumberMutation(appKey: string, userId: number) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { number: string; force: boolean; note?: string }) => assignNumber(token as string, appKey, userId, payload),
    onSuccess: invalidate
  });
}

export function useRollbackNumberMutation(appKey: string, userId: number) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (historyId: number) => rollbackNumber(token as string, appKey, userId, historyId),
    onSuccess: invalidate
  });
}

export function useAdjustNumberRightMutation(appKey: string, userId: number) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { kind: NumberRightKind; level: number; delta: number; note?: string }) =>
      adjustNumberRight(token as string, appKey, userId, payload),
    onSuccess: invalidate
  });
}

export function useReserveNumbersMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { numbers: string[]; note?: string; expiresAt?: string | null }) => reserveNumbers(token as string, appKey, payload),
    onSuccess: invalidate
  });
}

export function useReleaseNumberHoldMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (number: string) => releaseNumberHold(token as string, appKey, number),
    onSuccess: invalidate
  });
}

export function useBulkReserveNumbersMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: NumberBulkReserveRequest) => bulkReserveNumbers(token as string, appKey, payload),
    onSuccess: invalidate
  });
}

export function useSweepNumberRetentionMutation(appKey: string) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: () => sweepNumberRetention(token as string, appKey),
    onSuccess: invalidate
  });
}

export function useReclaimNumberMutation(appKey: string, userId: number) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: (payload: { note?: string }) => reclaimNumber(token as string, appKey, userId, payload),
    onSuccess: invalidate
  });
}

export function useResetNumberCooldownMutation(appKey: string, userId: number) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: () => resetNumberCooldown(token as string, appKey, userId),
    onSuccess: invalidate
  });
}

export function useExemptNumberRetentionMutation(appKey: string, userId: number) {
  const token = useAdminToken();
  const invalidate = useInvalidateNumbers();
  return useMutation({
    mutationFn: () => exemptNumberRetention(token as string, appKey, userId),
    onSuccess: invalidate
  });
}
