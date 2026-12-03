"use client";

import { useMemo } from "react";
import { Area, AreaChart, XAxis, YAxis } from "recharts";
import { Ban, Crown, UserPlus, UsersRound, type LucideIcon } from "lucide-react";
import { TonalIcon, type KitTone } from "@/components/apps/detail/app-detail-kit";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import { useAdminAppStatsQuery, useAdminAppTrendQuery } from "@/lib/admin-hooks";
import type { AdminUserSummary } from "@/lib/api/apps";
import { cn } from "@/lib/utils";
import { formatCount } from "./shared";

const CHART_CONFIG = {
  count: { label: "新增用户", theme: { light: "#059669", dark: "#34d399" } }
} satisfies ChartConfig;

function percent(part?: number, total?: number) {
  if (!total || part === undefined) return "—";
  return `${((part / total) * 100).toFixed(1)}%`;
}

/**
 * 页首概况：四个数 + 近 30 天注册走势。
 *
 * 人数与分段计数取自 `/users/summary` 同一条语句，与筛选栏上的数字一致；
 * 新增人数与走势取自应用统计。
 */
export function OverviewStrip({
  appKey,
  summary,
  summaryLoading
}: {
  appKey: string | null;
  summary?: AdminUserSummary;
  summaryLoading: boolean;
}) {
  const statsQuery = useAdminAppStatsQuery(appKey);
  const trendQuery = useAdminAppTrendQuery(appKey, 30);
  const stats = statsQuery.data;

  const series = useMemo(
    () =>
      (trendQuery.data?.series ?? []).map((point) => ({
        date: point.date,
        label: point.date.slice(5).replace("-", "/"),
        count: point.count
      })),
    [trendQuery.data]
  );

  const tiles: Array<{ key: string; label: string; icon: LucideIcon; tone: KitTone; value?: number; sub: string; loading: boolean }> = [
    {
      key: "total",
      label: "用户总数",
      icon: UsersRound,
      tone: "sky",
      value: summary?.total,
      sub: `正常 ${percent(summary?.enabled, summary?.total)}`,
      loading: summaryLoading
    },
    {
      key: "today",
      label: "今日新增",
      icon: UserPlus,
      tone: "emerald",
      value: stats?.newUsersToday,
      sub: `近 7 日 ${formatCount(stats?.newUsersLast7Days)}`,
      loading: statsQuery.isLoading
    },
    {
      key: "member",
      label: "在期会员",
      icon: Crown,
      tone: "amber",
      value: summary?.member,
      sub: `永久 ${formatCount(summary?.lifetime)}`,
      loading: summaryLoading
    },
    {
      key: "disabled",
      label: "受限账号",
      icon: Ban,
      tone: "rose",
      value: summary?.disabled,
      sub: `占比 ${percent(summary?.disabled, summary?.total)}`,
      loading: summaryLoading
    }
  ];

  return (
    <div className="grid overflow-hidden rounded-2xl border bg-card text-card-foreground @4xl/users:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)]">
      <div className="grid grid-cols-2 @xl/users:grid-cols-4">
        {tiles.map((tile, index) => (
          <div
            key={tile.key}
            className={cn(
              "flex min-w-0 flex-col gap-3 p-4",
              index % 2 === 1 && "border-l",
              index >= 2 && "border-t @xl/users:border-t-0",
              index === 2 && "@xl/users:border-l"
            )}
          >
            <div className="flex items-center gap-2">
              <TonalIcon icon={tile.icon} tone={tile.tone} size="sm" />
              <span className="truncate text-xs text-muted-foreground">{tile.label}</span>
            </div>
            {tile.loading ? (
              <div className="space-y-1.5">
                <Skeleton className="h-7 w-20" />
                <Skeleton className="h-3 w-16" />
              </div>
            ) : (
              <div>
                <div className="text-2xl leading-8 font-semibold tracking-tight tabular-nums">{formatCount(tile.value)}</div>
                <div className="truncate text-[11px] text-muted-foreground tabular-nums">{tile.sub}</div>
              </div>
            )}
          </div>
        ))}
      </div>

      <div className="flex min-w-0 flex-col border-t p-4 @4xl/users:border-t-0 @4xl/users:border-l">
        <div className="flex items-baseline justify-between gap-2">
          <span className="text-xs text-muted-foreground">近 30 天注册</span>
          <span className="text-xs text-muted-foreground tabular-nums">
            合计 <span className="font-semibold text-foreground">{formatCount(trendQuery.data?.totalNew)}</span>
          </span>
        </div>
        <div className="mt-2 h-[84px] min-h-[84px] @4xl/users:h-auto @4xl/users:flex-1">
          {trendQuery.isLoading ? (
            <Skeleton className="size-full rounded-lg" />
          ) : series.length ? (
            <ChartContainer config={CHART_CONFIG} className="aspect-auto size-full">
              <AreaChart data={series} margin={{ top: 4, right: 2, bottom: 0, left: 2 }}>
                <XAxis dataKey="label" hide />
                <YAxis hide domain={[0, "dataMax"]} allowDecimals={false} />
                <ChartTooltip
                  cursor={{ strokeDasharray: "3 3" }}
                  content={<ChartTooltipContent indicator="line" labelFormatter={(_, payload) => (payload?.[0]?.payload as { date?: string } | undefined)?.date ?? ""} />}
                />
                <Area
                  dataKey="count"
                  type="monotone"
                  stroke="var(--color-count)"
                  strokeWidth={1.75}
                  fill="var(--color-count)"
                  fillOpacity={0.12}
                  isAnimationActive={false}
                />
              </AreaChart>
            </ChartContainer>
          ) : (
            <div className="grid size-full place-items-center text-xs text-muted-foreground">暂无注册数据</div>
          )}
        </div>
      </div>
    </div>
  );
}
