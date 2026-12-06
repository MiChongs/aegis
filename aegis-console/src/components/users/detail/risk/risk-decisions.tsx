"use client";

/**
 * 「决策」子页：按天的评估结果（柱）与当天最高风险分（折线），下面是决策记录，点开看详情。
 */
import { useMemo, useState } from "react";
import Link from "next/link";
import { Bar, CartesianGrid, ComposedChart, Line, ReferenceLine, XAxis, YAxis } from "recharts";
import { ChevronRight } from "lucide-react";

import { ACTION_RESULT, decisionReason } from "@/components/risk/kit/humanize";
import { ACTION_COLOR, ACTION_LABEL, ACTION_ORDER } from "@/components/risk/kit/labels";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import type { DecisionRow, RiskAction, UserRiskProfile } from "@/lib/api/risk";
import { formatWith, localDateKey } from "@/lib/datetime";
import { cn } from "@/lib/utils";

import { Panel } from "../user-detail-shared";
import { ACTION_TONE, Empty, Meta, MoreButton, RowsSkeleton, ScoreChip, TONE_DOT, TONE_TEXT, When, placeText, useExpand, type Lookup } from "./risk-kit";

const chartConfig: ChartConfig = {
  ...Object.fromEntries(ACTION_ORDER.map((a) => [a, { label: ACTION_LABEL[a], color: ACTION_COLOR[a] }])),
  maxScore: { label: "最高风险分", color: "var(--foreground)" },
} as ChartConfig;

type DayRow = { key: string; label: string; full: string; total: number; maxScore?: number } & Partial<Record<RiskAction, number>>;

export function RiskDecisions({ timeline, decisions, days, appId, userId, sceneName, look, loading, errors, onOpen }: {
  timeline: NonNullable<UserRiskProfile["timeline"]>; decisions: DecisionRow[]; days: number; appId: number; userId: number;
  sceneName: (k: string) => string; look: Lookup; loading: boolean; errors: Record<string, string>; onOpen: (id: string) => void;
}) {
  return (
    <div className="flex flex-col gap-4">
      <Timeline timeline={timeline} days={days} loading={loading} error={errors.timeline} />
      <Decisions rows={decisions} appId={appId} userId={userId} sceneName={sceneName} look={look} loading={loading} error={errors.decisions} onOpen={onOpen} />
    </div>
  );
}

function Timeline({ timeline, days, loading, error }: {
  timeline: NonNullable<UserRiskProfile["timeline"]>; days: number; loading: boolean; error?: string;
}) {
  const { rows, totals } = useMemo(() => {
    const byDay = new Map<string, DayRow>();
    const make = (key: string, at: Date): DayRow => ({
      key, label: `${at.getMonth() + 1}/${at.getDate()}`, full: formatWith(at, { month: "long", day: "numeric", weekday: "short" }), total: 0,
    });
    const today = new Date();
    for (let i = days - 1; i >= 0; i--) {
      const at = new Date(today.getFullYear(), today.getMonth(), today.getDate() - i);
      byDay.set(localDateKey(at), make(localDateKey(at), at));
    }
    const totals: Record<RiskAction, number> = { pass: 0, review: 0, captcha: 0, block: 0, ban: 0 };
    for (const t of timeline) {
      const key = localDateKey(t.day);
      const row = byDay.get(key) ?? make(key, new Date(t.day));
      row[t.action] = (row[t.action] ?? 0) + t.count;
      row.total += t.count;
      row.maxScore = Math.max(row.maxScore ?? 0, t.maxScore);
      byDay.set(key, row);
      totals[t.action] += t.count;
    }
    return { rows: [...byDay.values()].sort((a, b) => a.key.localeCompare(b.key)), totals };
  }, [timeline, days]);
  const sum = ACTION_ORDER.reduce((n, a) => n + totals[a], 0);

  return (
    <Panel
      title="时间线"
      action={
        sum ? (
          <div className="flex flex-wrap items-center gap-3 text-xs">
            {ACTION_ORDER.filter((a) => totals[a]).map((a) => (
              <span key={a} className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full" style={{ background: ACTION_COLOR[a] }} />
                {ACTION_LABEL[a]}
                <span className="font-medium tabular-nums">{totals[a].toLocaleString("zh-CN")}</span>
              </span>
            ))}
          </div>
        ) : undefined
      }
    >
      {loading ? (
        <Skeleton className="h-[240px] rounded-xl" />
      ) : error ? (
        <Empty text="时间线暂不可用" />
      ) : !sum ? (
        <Empty text="暂无评估" />
      ) : (
        <ChartContainer config={chartConfig} className="aspect-auto h-[240px] w-full">
          <ComposedChart data={rows} margin={{ left: -12, right: 0, top: 8, bottom: 0 }}>
            <CartesianGrid vertical={false} strokeDasharray="3 3" />
            <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={20} />
            <YAxis yAxisId="n" tickLine={false} axisLine={false} fontSize={11} allowDecimals={false} width={40} />
            <YAxis yAxisId="s" orientation="right" tickLine={false} axisLine={false} fontSize={11} domain={[0, 100]} ticks={[0, 30, 60, 80, 100]} width={32} />
            <ReferenceLine yAxisId="s" y={60} stroke="var(--muted-foreground)" strokeOpacity={0.5} strokeDasharray="4 4" />
            <ChartTooltip
              cursor={{ fill: "var(--muted)", opacity: 0.5 }}
              content={<ChartTooltipContent labelFormatter={(_, payload) => (payload?.[0]?.payload as DayRow | undefined)?.full ?? ""} />}
            />
            {ACTION_ORDER.map((a, i) => (
              <Bar key={a} yAxisId="n" dataKey={a} stackId="a" fill={`var(--color-${a})`} radius={i === ACTION_ORDER.length - 1 ? [3, 3, 0, 0] : 0} maxBarSize={22} />
            ))}
            <Line yAxisId="s" dataKey="maxScore" type="monotone" stroke="var(--color-maxScore)" strokeWidth={1.5} dot={{ r: 2 }} activeDot={{ r: 3.5 }} connectNulls />
          </ComposedChart>
        </ChartContainer>
      )}
    </Panel>
  );
}

function Decisions({ rows, appId, userId, sceneName, look, loading, error, onOpen }: {
  rows: DecisionRow[]; appId: number; userId: number; sceneName: (k: string) => string; look: Lookup; loading: boolean; error?: string;
  onOpen: (id: string) => void;
}) {
  const [filter, setFilter] = useState<"all" | "risky">("all");
  const more = useExpand(10);
  const shown = filter === "risky" ? rows.filter((r) => r.action !== "pass") : rows;
  return (
    <Panel
      title="决策记录"
      action={
        <>
          <Segmented value={filter} onChange={setFilter} options={[{ value: "all", label: "全部" }, { value: "risky", label: "未放行" }]} ariaLabel="筛选决策" />
          <Button asChild size="sm" variant="ghost" className="h-8 text-xs">
            <Link href={`/risk-control?tab=decisions&app=${appId}&user=${userId}`}>
              全部
              <ChevronRight className="size-3.5" />
            </Link>
          </Button>
        </>
      }
      bodyClassName="px-2 sm:px-3"
    >
      {loading ? (
        <div className="px-2"><RowsSkeleton rows={6} /></div>
      ) : error ? (
        <Empty text="决策记录暂不可用" />
      ) : !shown.length ? (
        <Empty text="暂无决策" />
      ) : (
        <>
          <ul className="space-y-0.5">
            {more.take(shown).map((d) => {
              const tone = ACTION_TONE[d.action] ?? "muted";
              return (
                <li key={d.id}>
                  <button
                    type="button"
                    onClick={() => onOpen(d.id)}
                    className="group grid w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3 rounded-lg px-2 py-2 text-left transition-colors hover:bg-muted/60 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
                  >
                    <span className={cn("size-2 rounded-full", TONE_DOT[tone])} />
                    <span className="min-w-0">
                      <span className="flex min-w-0 items-baseline gap-2 text-sm">
                        <span className="shrink-0 font-medium">{sceneName(d.scene)}</span>
                        <span className={cn("shrink-0", TONE_TEXT[tone])}>{ACTION_RESULT[d.action] ?? ACTION_LABEL[d.action]}</span>
                        <span className="min-w-0 truncate text-xs text-muted-foreground">{decisionReason(d)}</span>
                      </span>
                      <Meta parts={[<When key="t" iso={d.ts} />, placeText(d.country, null, d.city), d.ip, d.deviceId ? look.deviceLabel(d.deviceId) : null]} />
                    </span>
                    <span className="flex items-center gap-1">
                      <ScoreChip score={d.score} />
                      <ChevronRight className="size-3.5 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
          <MoreButton total={shown.length} shown={more.limit} open={more.open} onToggle={more.toggle} />
        </>
      )}
    </Panel>
  );
}
