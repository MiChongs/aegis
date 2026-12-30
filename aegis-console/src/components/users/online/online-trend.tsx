"use client";

import { useMemo, useState } from "react";
import { Area, AreaChart, CartesianGrid, Tooltip, XAxis, YAxis } from "recharts";
import { TrendingUp } from "lucide-react";
import { ChartContainer, type ChartConfig } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import { formatWith } from "@/lib/datetime";
import { useLiveSeries } from "@/lib/online-live/hooks";
import type { LiveRange } from "@/lib/online-live/types";
import { cn } from "@/lib/utils";
import { Panel, PanelEmpty, SOURCE_COLORS, Segmented, SourceDot, formatCount } from "./live-shared";

const RANGES: Array<{ value: LiveRange; label: string }> = [
  { value: "1h", label: "1 小时" },
  { value: "6h", label: "6 小时" },
  { value: "24h", label: "24 小时" },
  { value: "7d", label: "7 天" }
];

const chartConfig = {
  realtime: { label: "实时连接", theme: SOURCE_COLORS.realtime },
  activity: { label: "接口活跃", theme: SOURCE_COLORS.activity }
} satisfies ChartConfig;

const TICK = { fontSize: 10, fill: "var(--muted-foreground)" };

function tickLabel(seconds: number, range: LiveRange) {
  const options: Intl.DateTimeFormatOptions =
    range === "7d" ? { month: "2-digit", day: "2-digit" } : { hour: "2-digit", minute: "2-digit", hour12: false };
  return formatWith(seconds * 1000, options, "");
}

function fullLabel(seconds: number) {
  return formatWith(seconds * 1000, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false }, "");
}

/**
 * 在线趋势：按来源堆叠，总高即在线用户数。
 * 历史来自服务端每分钟的采样，当前这一段随快照延伸；按步长分桶时取峰值。
 */
export function OnlineTrend({ app, className }: { app: number; className?: string }) {
  const [range, setRange] = useState<LiveRange>("24h");
  const { series, loading, error } = useLiveSeries(app, range);

  const data = useMemo(
    () =>
      (series?.points ?? []).map(([t, users, connections, , realtime]) => ({
        t,
        users,
        connections,
        realtime: Math.min(realtime, users),
        activity: Math.max(0, users - realtime)
      })),
    [series]
  );
  const summary = useMemo(() => {
    if (data.length === 0) return null;
    let peak = data[0];
    let sum = 0;
    for (const point of data) {
      if (point.users > peak.users) peak = point;
      sum += point.users;
    }
    return { peak, average: Math.round(sum / data.length) };
  }, [data]);

  return (
    <Panel
      title="在线趋势"
      icon={<TrendingUp />}
      className={className}
      extra={<Segmented label="时间范围" value={range} options={RANGES} onChange={setRange} />}
    >
      <div className="flex flex-wrap items-center gap-x-5 gap-y-1 px-4 text-xs text-muted-foreground tabular-nums">
        <span>
          峰值 <b className="font-semibold text-foreground">{summary ? formatCount(summary.peak.users) : ""}</b>
          {summary ? <span className="ml-1.5">{fullLabel(summary.peak.t)}</span> : null}
        </span>
        <span>
          平均 <b className="font-semibold text-foreground">{summary ? formatCount(summary.average) : ""}</b>
        </span>
        <span className="ml-auto flex items-center gap-3">
          <span className="flex items-center gap-1.5"><SourceDot source="ws" />实时连接</span>
          <span className="flex items-center gap-1.5"><SourceDot source="http" />接口活跃</span>
        </span>
      </div>
      <div className="min-h-0 flex-1 px-2 pt-3 pb-3">
        {loading ? (
          <Skeleton className="mx-2 h-64 rounded-lg" />
        ) : error || data.length < 2 ? (
          <PanelEmpty className="h-64">{error ?? "暂无趋势数据"}</PanelEmpty>
        ) : (
          <ChartContainer config={chartConfig} className="h-64 w-full">
            <AreaChart data={data} margin={{ top: 8, right: 12, bottom: 0, left: -8 }}>
              <CartesianGrid vertical={false} strokeDasharray="3 3" className="stroke-border/50" />
              <XAxis
                dataKey="t"
                type="number"
                scale="time"
                domain={["dataMin", "dataMax"]}
                tickFormatter={(v: number) => tickLabel(v, range)}
                tick={TICK}
                axisLine={false}
                tickLine={false}
                minTickGap={40}
              />
              <YAxis tick={TICK} axisLine={false} tickLine={false} allowDecimals={false} width={44} />
              <Tooltip
                cursor={{ stroke: "var(--muted-foreground)", strokeWidth: 1, strokeOpacity: 0.4 }}
                content={({ active, payload }) => {
                  if (!active || !payload?.length) return null;
                  const point = payload[0].payload as (typeof data)[number];
                  return (
                    <div className="min-w-36 space-y-1 rounded-lg border bg-popover px-3 py-2 text-xs shadow-md">
                      <div className="text-muted-foreground">{fullLabel(point.t)}</div>
                      <TipRow label="在线用户" value={point.users} strong />
                      <TipRow label="实时连接" value={point.realtime} source="ws" />
                      <TipRow label="接口活跃" value={point.activity} source="http" />
                      <TipRow label="在线设备" value={point.connections} />
                    </div>
                  );
                }}
              />
              {(["realtime", "activity"] as const).map((key) => (
                <Area
                  key={key}
                  type="monotone"
                  dataKey={key}
                  stackId="users"
                  stroke={`var(--color-${key})`}
                  fill={`var(--color-${key})`}
                  fillOpacity={0.18}
                  strokeWidth={2}
                  dot={false}
                  activeDot={{ r: 4, fill: `var(--color-${key})`, stroke: "var(--card)", strokeWidth: 2 }}
                  isAnimationActive={false}
                />
              ))}
            </AreaChart>
          </ChartContainer>
        )}
      </div>
    </Panel>
  );
}

function TipRow({ label, value, source, strong }: { label: string; value: number; source?: string; strong?: boolean }) {
  return (
    <div className="flex items-center gap-2">
      {source ? <SourceDot source={source} /> : <span className="size-2" />}
      <span className="text-muted-foreground">{label}</span>
      <span className={cn("ml-auto pl-4 tabular-nums", strong && "font-semibold")}>{formatCount(value)}</span>
    </div>
  );
}
