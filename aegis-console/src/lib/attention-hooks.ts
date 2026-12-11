"use client";

import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useSearchParams } from "next/navigation";
import { ATTENTION_QUERY_KEY, getDashboardAttention, type AttentionFilter } from "@/lib/api/attention";
import { useAdminToken } from "@/lib/admin-hooks";

/**
 * 工作台「待处理」。
 *
 * staleTime 为 0：从目标页处理完回到概览时立刻重新取数，数字跟着变；
 * 60 秒轮询只是实时事件断线时的兜底。换应用范围时沿用上一份数据，卡片右上角转圈。
 */
export function useDashboardAttentionQuery(filter: AttentionFilter) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [ATTENTION_QUERY_KEY, token, filter.app ?? "", Boolean(filter.owned)],
    queryFn: () => getDashboardAttention(token as string, filter),
    enabled: Boolean(token),
    staleTime: 0,
    refetchInterval: 60000,
    placeholderData: keepPreviousData
  });
}

/**
 * 从地址栏读一个深链参数，只认 allowed 里的取值。
 *
 * 应用详情的各区块把子视图与筛选放在组件 state 里（`?tab=` 已被区块占用），
 * 待处理卡片跳过去时用 `&view=…&status=…` 指定第一次打开的位置；之后的切换仍走 state，不回写地址栏。
 */
export function useDeepLinkParam<T extends string>(name: string, allowed: readonly T[]): T | undefined {
  const searchParams = useSearchParams();
  const raw = searchParams.get(name);
  return raw !== null && (allowed as readonly string[]).includes(raw) ? (raw as T) : undefined;
}

/** 不限取值的深链参数（订单号、退款单号这类关键词），空串视为没有 */
export function useDeepLinkText(name: string): string | undefined {
  const searchParams = useSearchParams();
  const raw = searchParams.get(name)?.trim();
  return raw ? raw : undefined;
}
