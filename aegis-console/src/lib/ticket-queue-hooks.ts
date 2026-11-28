"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useAuthStore } from "@/lib/auth-store";
import type { TicketKind } from "@/lib/api/tickets";
import {
  claimQueuedTicket,
  dispatchTicketQueue,
  getTicketQueue,
  getTicketQueuePolicy,
  pinQueuedTicket,
  saveTicketQueuePolicy,
  type TicketQueuePolicyPayload
} from "@/lib/api/ticket-queue";

// 工单排队的 React Query 封装。
// 领取、派单、置顶都会改变队列、列表（queuePosition）、详情（queue 块与时间线）与计数，统一失效。

function useToken() {
  return useAuthStore((state) => state.accessToken);
}

function invalidateQueue(qc: ReturnType<typeof useQueryClient>) {
  qc.invalidateQueries({ queryKey: ["ticket-queue"] });
  qc.invalidateQueries({ queryKey: ["tickets"] });
  qc.invalidateQueries({ queryKey: ["ticket-detail"] });
  qc.invalidateQueries({ queryKey: ["ticket-stats"] });
  qc.invalidateQueries({ queryKey: ["ticket-apps"] });
  qc.invalidateQueries({ queryKey: ["ticket-workbench"] });
}

export function useTicketQueuePolicyQuery(appid: number) {
  const token = useToken();
  return useQuery({
    queryKey: ["ticket-queue-policy", token, appid],
    queryFn: () => getTicketQueuePolicy(token as string, appid),
    enabled: Boolean(token) && appid > 0
  });
}

export function useSaveTicketQueuePolicyMutation() {
  const token = useToken();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (payload: TicketQueuePolicyPayload) => saveTicketQueuePolicy(token as string, payload),
    onSuccess: (policy) => {
      // 用返回值直接刷新缓存：表单按 updatedAt 重新播种，最后修改人与时间立即可见
      qc.setQueryData(["ticket-queue-policy", token, policy.appid], policy);
      // 开启时后端会补队并重排，队列与列表位置都可能变
      invalidateQueue(qc);
    }
  });
}

/** 队列视图：在排单按处理顺序 + 概览 + 处理人负载。30 秒自动刷新一次 */
export function useTicketQueueQuery(appid: number | null, kind: TicketKind, limit = 50) {
  const token = useToken();
  return useQuery({
    queryKey: ["ticket-queue", token, appid, kind, limit],
    queryFn: () => getTicketQueue(token as string, appid as number, kind, limit),
    enabled: Boolean(token) && Boolean(appid && appid > 0),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000
  });
}

export function useClaimQueuedTicketMutation() {
  const token = useToken();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (args: { appid: number; kind: TicketKind }) => claimQueuedTicket(token as string, args.appid, args.kind),
    onSuccess: () => invalidateQueue(qc),
    // 40469（队列里没有可领的）也说明队列和眼前看到的不一致了，刷一遍
    onError: () => qc.invalidateQueries({ queryKey: ["ticket-queue"] })
  });
}

export function useDispatchTicketQueueMutation() {
  const token = useToken();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (appid: number) => dispatchTicketQueue(token as string, appid),
    onSuccess: () => invalidateQueue(qc)
  });
}

export function usePinQueuedTicketMutation() {
  const token = useToken();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (args: { ticketId: number; pinned: boolean }) => pinQueuedTicket(token as string, args.ticketId, args.pinned),
    onSuccess: () => invalidateQueue(qc),
    onError: () => qc.invalidateQueries({ queryKey: ["ticket-queue"] })
  });
}
