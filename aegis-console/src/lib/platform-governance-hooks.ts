"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useAdminToken } from "@/lib/admin-hooks";
import { browserTimeZone } from "@/lib/datetime";
import * as api from "@/lib/api/platform-governance";
import type {
  AppealMessagePayload,
  AppealReviewPayload,
  CaseInputPayload,
  EvidencePayload,
  GovernanceActionInput,
  GovernanceActionParams,
  GovernanceAppealParams,
  GovernanceAttachment,
  GovernanceCaseParams,
  GovernanceNoticeParams,
  GovernancePolicy,
  GovernanceScheduleParams,
  GovernanceStrikeParams,
  NoticeInputPayload,
  PlatformOverviewParams
} from "@/lib/api/platform-governance";

/**
 * 治理的任何一次写操作都可能同时改变：总览、应用列表、工作台、案件、申诉、整改、记分、计划、流水，
 * 以及应用页顶部的治理横幅与应用侧治理中心。任何一处漏失效都会让操作者看到「点了没反应」，
 * 因此统一一次性失效整棵 platform-governance 子树。
 */
function invalidateGovernance(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ["platform-governance"] });
  // 应用列表里的 status/loginStatus 与治理状态并列展示，一并刷新
  void qc.invalidateQueries({ queryKey: ["apps"] });
}

function useGovernanceMutation<TArgs, TResult>(fn: (token: string, args: TArgs) => Promise<TResult>) {
  const token = useAdminToken();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (args: TArgs) => fn(token as string, args),
    onSuccess: () => invalidateGovernance(qc)
  });
}

// ── 目录、总览、设置 ──

export function useGovernanceCatalogQuery() {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "catalog", token],
    queryFn: () => api.getGovernanceCatalog(token as string),
    enabled: Boolean(token),
    // 编译进后端二进制的静态表，不会在运行期变化
    staleTime: 30 * 60_000,
    gcTime: 60 * 60_000
  });
}

export function useGovernanceDashboardQuery() {
  const token = useAdminToken();
  const tz = browserTimeZone();
  return useQuery({
    queryKey: ["platform-governance", "dashboard", token, tz],
    queryFn: () => api.getGovernanceDashboard(token as string, tz),
    enabled: Boolean(token),
    refetchInterval: 60_000
  });
}

export function useGovernanceSignalsQuery() {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "signals", token],
    queryFn: () => api.listGovernanceSignals(token as string),
    enabled: Boolean(token)
  });
}

export function useGovernanceTagsQuery() {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "tags", token],
    queryFn: () => api.listGovernanceTags(token as string),
    enabled: Boolean(token)
  });
}

export function useGovernancePolicyQuery() {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "policy", token],
    queryFn: () => api.getGovernancePolicy(token as string),
    enabled: Boolean(token)
  });
}

export const useSaveGovernancePolicyMutation = () =>
  useGovernanceMutation((token, policy: GovernancePolicy) => api.saveGovernancePolicy(token, policy));

/**
 * `options.enabled` 供**非治理页面**按权限自行关闭。
 * `/apps` 列表把这份总览当作用户数与今日新增的来源，但那是锦上添花的增强层：
 * 没有 `platform:app:read` 的管理员必须整条不发请求，否则每次进列表都撞一次 403。
 */
export function usePlatformAppsQuery(params: PlatformOverviewParams = {}, options?: { enabled?: boolean }) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "apps", token, params],
    queryFn: () => api.listPlatformApps(token as string, params),
    enabled: Boolean(token) && options?.enabled !== false,
    placeholderData: keepPreviousData
  });
}

export function usePlatformAppGovernanceQuery(appKey?: string | number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "workspace", token, appKey],
    queryFn: () => api.getPlatformAppGovernance(token as string, appKey as string | number),
    enabled: Boolean(token) && appKey !== null && typeof appKey !== "undefined" && appKey !== ""
  });
}

// ── 治理动作 ──

export const useApplyGovernanceMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; payload: GovernanceActionInput }) =>
    api.applyPlatformAppGovernance(token, args.appKey, args.payload)
  );

export const useBatchGovernanceMutation = () =>
  useGovernanceMutation((token, payload: GovernanceActionInput & { appids: number[] }) => api.batchApplyGovernance(token, payload));

export const useRevokeAppSessionsMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; reason: string }) =>
    api.revokePlatformAppSessions(token, args.appKey, args.reason)
  );

export const useUpdateGovernanceProfileMutation = () =>
  useGovernanceMutation(
    (token, args: { appKey: string | number; payload: { watched: boolean; watchReason?: string; tags: string[]; note?: string } }) =>
      api.updateGovernanceProfile(token, args.appKey, args.payload)
  );

export const useCreateScheduleMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; executeAt: string; action: GovernanceActionInput }) =>
    api.createGovernanceSchedule(token, args.appKey, { executeAt: args.executeAt, action: args.action })
  );

export const useCancelScheduleMutation = () =>
  useGovernanceMutation((token, args: { scheduleId: number; reason: string }) => api.cancelGovernanceSchedule(token, args.scheduleId, args.reason));

export function useGovernanceSchedulesQuery(params: GovernanceScheduleParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "schedules", token, params],
    queryFn: () => api.listGovernanceSchedules(token as string, params),
    enabled: Boolean(token),
    placeholderData: keepPreviousData
  });
}

// ── 流水 ──

export function useGovernanceActionsQuery(params: GovernanceActionParams = {}) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "actions", token, params],
    queryFn: () => api.listGovernanceActions(token as string, params),
    enabled: Boolean(token),
    placeholderData: keepPreviousData
  });
}

// ── 案件 ──

export function useGovernanceCasesQuery(params: GovernanceCaseParams = {}) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "cases", token, params],
    queryFn: () => api.listGovernanceCases(token as string, params),
    enabled: Boolean(token),
    placeholderData: keepPreviousData
  });
}

export function useGovernanceCaseQuery(caseId?: number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "case", token, caseId],
    queryFn: () => api.getGovernanceCase(token as string, caseId as number),
    enabled: Boolean(token) && Boolean(caseId)
  });
}

export const useCreateCaseMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; payload: CaseInputPayload }) =>
    api.createGovernanceCase(token, args.appKey, args.payload)
  );

export const useUpdateCaseMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; payload: CaseInputPayload }) => api.updateGovernanceCase(token, args.caseId, args.payload));

export const useAssignCaseMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; self: boolean }) => api.assignGovernanceCase(token, args.caseId, args.self));

export const useCaseNoteMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; content: string }) => api.addGovernanceCaseNote(token, args.caseId, args.content));

export const useAddEvidenceMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; payload: EvidencePayload }) => api.addGovernanceEvidence(token, args.caseId, args.payload));

export const useEvidenceVisibilityMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; evidenceId: number; visible: boolean }) =>
    api.setGovernanceEvidenceVisibility(token, args.caseId, args.evidenceId, args.visible)
  );

export const useDeleteEvidenceMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; evidenceId: number }) => api.deleteGovernanceEvidence(token, args.caseId, args.evidenceId));

export const useCloseCaseMutation = () =>
  useGovernanceMutation(
    (token, args: { caseId: number; outcome: "violated" | "rectified" | "dismissed"; note: string; strikePoints?: number }) =>
      api.closeGovernanceCase(token, args.caseId, { outcome: args.outcome, note: args.note, strikePoints: args.strikePoints })
  );

export const useReopenCaseMutation = () =>
  useGovernanceMutation((token, args: { caseId: number; reason: string }) => api.reopenGovernanceCase(token, args.caseId, args.reason));

// ── 整改通知 ──

export function useGovernanceNoticesQuery(params: GovernanceNoticeParams = {}) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "notices", token, params],
    queryFn: () => api.listGovernanceNotices(token as string, params),
    enabled: Boolean(token),
    placeholderData: keepPreviousData
  });
}

export const useCreateNoticeMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; payload: NoticeInputPayload }) =>
    api.createGovernanceNotice(token, args.appKey, args.payload)
  );

export const useReviewNoticeMutation = () =>
  useGovernanceMutation((token, args: { noticeId: number; items: { id: number; decision: "accepted" | "rejected"; note?: string }[] }) =>
    api.reviewGovernanceNotice(token, args.noticeId, args.items)
  );

export const useCancelNoticeMutation = () =>
  useGovernanceMutation((token, args: { noticeId: number; reason: string }) => api.cancelGovernanceNotice(token, args.noticeId, args.reason));

export const useExtendNoticeMutation = () =>
  useGovernanceMutation((token, args: { noticeId: number; deadlineAt?: string; days?: number }) =>
    api.extendGovernanceNotice(token, args.noticeId, { deadlineAt: args.deadlineAt, days: args.days })
  );

// ── 记分 ──

export function useGovernanceStrikesQuery(params: GovernanceStrikeParams = {}) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "strikes", token, params],
    queryFn: () => api.listGovernanceStrikes(token as string, params),
    enabled: Boolean(token),
    placeholderData: keepPreviousData
  });
}

export const useCreateStrikeMutation = () =>
  useGovernanceMutation(
    (
      token,
      args: {
        appKey: string | number;
        payload: { caseId?: number; points: number; category?: string; severity?: string; reason: string; validityDays?: number };
      }
    ) => api.createGovernanceStrike(token, args.appKey, args.payload)
  );

export const useRevokeStrikeMutation = () =>
  useGovernanceMutation((token, args: { strikeId: number; reason: string }) => api.revokeGovernanceStrike(token, args.strikeId, args.reason));

// ── 申诉（平台侧）──

export function useGovernanceAppealsQuery(params: GovernanceAppealParams = {}) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "appeals", token, params],
    queryFn: () => api.listGovernanceAppeals(token as string, params),
    enabled: Boolean(token),
    placeholderData: keepPreviousData
  });
}

export function useGovernanceAppealQuery(appealId?: number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "appeal", token, appealId],
    queryFn: () => api.getGovernanceAppeal(token as string, appealId as number),
    enabled: Boolean(token) && Boolean(appealId)
  });
}

export const useClaimAppealMutation = () => useGovernanceMutation((token, appealId: number) => api.claimGovernanceAppeal(token, appealId));

export const useReleaseAppealMutation = () => useGovernanceMutation((token, appealId: number) => api.releaseGovernanceAppeal(token, appealId));

export const usePlatformAppealMessageMutation = () =>
  useGovernanceMutation((token, args: { appealId: number; payload: AppealMessagePayload }) =>
    api.sendPlatformAppealMessage(token, args.appealId, args.payload)
  );

export const useReviewGovernanceAppealMutation = () =>
  useGovernanceMutation((token, args: { appealId: number; payload: AppealReviewPayload }) =>
    api.reviewGovernanceAppeal(token, args.appealId, args.payload)
  );

// ── 附件 ──

export function useGovernanceUploadMutation(scope: { kind: "platform" } | { kind: "app"; appKey: string }) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (file: File): Promise<GovernanceAttachment> => api.uploadGovernanceAttachment(token as string, file, scope)
  });
}

// ── 应用侧 ──

export function useAppGovernanceQuery(appKey?: string | number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "app-center", token, appKey],
    queryFn: () => api.getAppGovernance(token as string, appKey as string | number),
    enabled: Boolean(token) && appKey !== null && typeof appKey !== "undefined" && appKey !== ""
  });
}

export function useAppGovernanceAppealQuery(appKey?: string | null, appealId?: number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: ["platform-governance", "app-appeal", token, appKey, appealId],
    queryFn: () => api.getAppGovernanceAppeal(token as string, appKey as string, appealId as number),
    enabled: Boolean(token) && Boolean(appKey) && Boolean(appealId)
  });
}

export const useSubmitGovernanceAppealMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; content: string; attachments?: GovernanceAttachment[] }) =>
    api.submitAppGovernanceAppeal(token, args.appKey, { content: args.content, attachments: args.attachments })
  );

export const useEscalateGovernanceAppealMutation = () =>
  useGovernanceMutation(
    (token, args: { appKey: string | number; appealId: number; content: string; attachments?: GovernanceAttachment[] }) =>
      api.escalateAppGovernanceAppeal(token, args.appKey, args.appealId, { content: args.content, attachments: args.attachments })
  );

export const useAppAppealMessageMutation = () =>
  useGovernanceMutation(
    (token, args: { appKey: string | number; appealId: number; content: string; attachments?: GovernanceAttachment[] }) =>
      api.sendAppAppealMessage(token, args.appKey, args.appealId, { content: args.content, attachments: args.attachments })
  );

export const useWithdrawGovernanceAppealMutation = () =>
  useGovernanceMutation((token, args: { appKey: string | number; appealId: number }) =>
    api.withdrawAppGovernanceAppeal(token, args.appKey, args.appealId)
  );

export const useRespondNoticeMutation = () =>
  useGovernanceMutation(
    (token, args: { appKey: string | number; noticeId: number; items: { id: number; response: string; attachments?: GovernanceAttachment[] }[] }) =>
      api.respondAppGovernanceNotice(token, args.appKey, args.noticeId, args.items)
  );
