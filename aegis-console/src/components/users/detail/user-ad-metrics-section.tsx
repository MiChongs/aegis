"use client";

import { useState } from "react";
import {
  AlertTriangle,
  BarChart3,
  CircleDollarSign,
  Eye,
  FastForward,
  Gift,
  MousePointerClick,
  PlayCircle
} from "lucide-react";
import { AdEventTable } from "@/components/apps/ad-metrics/ad-metrics-events";
import { formatDuration, formatRate, formatYuan } from "@/components/apps/ad-metrics/ad-metrics-shared";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { AdMetrics } from "@/lib/api/ad-metrics";
import { useUserAdMetricsQuery } from "@/lib/ad-metrics-hooks";
import { formatRelative } from "@/lib/datetime";
import { MetricCard, Section, StateBlock, errorMessage, formatInt } from "./kit";

type Scope = "all" | "splash" | "rewarded";

/**
 * 一个用户的广告数据：开屏与激励视频的展示、正常播放、跳过、点击、奖励到账与预估收益，
 * 最近 20 次广告的明细与用过的设备。记录按广告发生时登录的账号归属（docs/ad-metrics.md「账号绑定」），
 * 所以这里就是这个人自己看过的广告，不含同一台设备上别人或未登录时看的。
 */
export function UserAdMetricsSection({ appKey, userId }: { appKey: string; userId: number }) {
  const [scope, setScope] = useState<Scope>("all");
  const query = useUserAdMetricsQuery(appKey, userId);
  const data = query.data;
  const metrics: AdMetrics | undefined = data ? data[scope] : undefined;
  const recent = (data?.recent ?? []).filter((item) => scope === "all" || item.format === scope);

  return (
    <Section
      title="广告数据"
      description="按广告发生时登录的账号归属"
      icon={BarChart3}
      tone="primary"
      actions={
        <ToggleGroup type="single" size="sm" value={scope} onValueChange={(value) => value && setScope(value as Scope)}>
          <ToggleGroupItem value="all" className="h-7 px-2.5 text-xs">
            全部
          </ToggleGroupItem>
          <ToggleGroupItem value="splash" className="h-7 px-2.5 text-xs">
            开屏
          </ToggleGroupItem>
          <ToggleGroupItem value="rewarded" className="h-7 px-2.5 text-xs">
            激励视频
          </ToggleGroupItem>
        </ToggleGroup>
      }
    >
      {query.isError ? (
        <StateBlock
          kind="error"
          description={errorMessage(query.error, "未能读取广告数据")}
          onRetry={() => void query.refetch()}
        />
      ) : (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
            <MetricCard
              label="展示"
              value={formatInt(metrics?.impressions ?? 0)}
              icon={Eye}
              tone="success"
              loading={query.isLoading}
              sub={data?.lastShownAt ? `上次 ${formatRelative(data.lastShownAt)}` : "从未展示"}
            />
            <MetricCard
              label="正常播放率"
              value={formatRate(metrics?.completionRate)}
              icon={PlayCircle}
              tone="primary"
              loading={query.isLoading}
              sub={`正常播完 ${formatInt(metrics?.completed ?? 0)} 次 · 平均展示 ${formatDuration(metrics?.avgShowMs)}`}
            />
            <MetricCard
              label="跳过率"
              value={formatRate(metrics?.skipRate)}
              icon={FastForward}
              tone={metrics?.skipped ? "warning" : "neutral"}
              loading={query.isLoading}
              sub={`跳过 ${formatInt(metrics?.skipped ?? 0)} 次`}
            />
            <MetricCard
              label="点击率"
              value={formatRate(metrics?.ctr, 2)}
              icon={MousePointerClick}
              tone={metrics?.clicks ? "info" : "neutral"}
              loading={query.isLoading}
              sub={`点击 ${formatInt(metrics?.clicks ?? 0)} 次`}
            />
            <MetricCard
              label="奖励 / 到账"
              value={`${formatInt(metrics?.rewarded ?? 0)} / ${formatInt(metrics?.granted ?? 0)}`}
              icon={Gift}
              tone={metrics?.rewarded ? "violet" : "neutral"}
              loading={query.isLoading}
              sub={`到账率 ${formatRate(metrics?.grantRate)}`}
            />
            <MetricCard
              label="失败"
              value={formatInt((metrics?.loadFailed ?? 0) + (metrics?.timeouts ?? 0) + (metrics?.showFailed ?? 0))}
              icon={AlertTriangle}
              tone={metrics?.loadFailed || metrics?.timeouts || metrics?.showFailed ? "warning" : "neutral"}
              loading={query.isLoading}
              sub={`超时 ${formatInt(metrics?.timeouts ?? 0)} · 无法发起 ${formatInt(metrics?.unavailable ?? 0)}`}
            />
            <MetricCard
              label="预估收益"
              value={formatYuan(metrics?.estimatedRevenue)}
              icon={CircleDollarSign}
              loading={query.isLoading}
              sub={`平均 eCPM ${formatYuan(metrics?.avgEcpm)}`}
            />
            <MetricCard
              label="尝试次数"
              value={formatInt(metrics?.attempts ?? 0)}
              icon={BarChart3}
              loading={query.isLoading}
              sub={`填充率 ${formatRate(metrics?.fillRate)}`}
            />
          </div>
          {data?.devices.length ? (
            <p className="text-[11px] text-muted-foreground">
              出自设备：<span className="font-mono">{data.devices.join("、")}</span>
            </p>
          ) : null}
          {query.isLoading ? null : <AdEventTable appKey={appKey} items={recent} showAccount={false} />}
        </div>
      )}
    </Section>
  );
}
