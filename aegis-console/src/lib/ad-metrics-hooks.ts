"use client";

import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  getAdBreakdown,
  getAdMetrics,
  getUserAdMetrics,
  listAdEvents,
  type AdDimension,
  type AdEventParams,
  type AdMetricsFilter
} from "@/lib/api/ad-metrics";
import { useAdminToken } from "@/lib/admin-hooks";

/**
 * 广告数据域 hooks。只读：数据全部由客户端上报的广告事件聚合，没有需要失效的写操作。
 * 筛选对象整体进 queryKey（字段顺序固定，由调用方构造），切换筛选时保留上一份数据，看板不闪空。
 */

const KEY = {
  overview: "admin-ad-metrics-overview",
  breakdown: "admin-ad-metrics-breakdown",
  events: "admin-ad-metrics-events",
  user: "admin-ad-metrics-user"
} as const;

export function useAdMetricsQuery(appKey: string | null | undefined, filter: AdMetricsFilter) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.overview, token, appKey, filter],
    queryFn: () => getAdMetrics(token as string, appKey as string, filter),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

export function useAdBreakdownQuery(
  appKey: string | null | undefined,
  dimension: AdDimension,
  filter: AdMetricsFilter,
  enabled = true
) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.breakdown, token, appKey, dimension, filter],
    queryFn: () => getAdBreakdown(token as string, appKey as string, dimension, filter),
    enabled: Boolean(token && appKey && enabled),
    placeholderData: keepPreviousData
  });
}

export function useAdEventsQuery(appKey: string | null | undefined, params: AdEventParams) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.events, token, appKey, params],
    queryFn: () => listAdEvents(token as string, appKey as string, params),
    enabled: Boolean(token && appKey),
    placeholderData: keepPreviousData
  });
}

export function useUserAdMetricsQuery(appKey?: string | null, userId?: number | null) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [KEY.user, token, appKey, userId],
    queryFn: () => getUserAdMetrics(token as string, appKey as string, userId as number),
    enabled: Boolean(token && appKey && userId)
  });
}
