"use client";

import { Bar, BarChart, CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { ChartContainer, ChartLegend, ChartLegendContent, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import type { ReleaseFunnel } from "@/lib/api/types";
import { DATA_FONT, FUNNEL_COLORS, formatNumber, percent } from "./release-shared";
import { cn } from "@/lib/utils";

const TREND: ChartConfig = {
  downloaded: { label: "下载", theme: FUNNEL_COLORS.downloaded },
  installed: { label: "安装成功", theme: FUNNEL_COLORS.installed },
  failed: { label: "安装失败", theme: FUNNEL_COLORS.failed }
};

/** 逐日下载、安装与失败。失败另用虚线，色觉障碍下也分得开。 */
export function FunnelTrend({ daily, height = 220 }: { daily: Array<ReleaseFunnel & { day: string }>; height?: number }) {
  return (
    <ChartContainer config={TREND} className="aspect-auto w-full" style={{ height }}>
      <LineChart data={daily} margin={{ left: 0, right: 8, top: 8 }}>
        <CartesianGrid vertical={false} />
        <XAxis dataKey="day" tickLine={false} axisLine={false} tickMargin={8} minTickGap={28} tickFormatter={(day: string) => day.slice(5).replace("-", "/")} />
        <YAxis width={40} tickLine={false} axisLine={false} allowDecimals={false} />
        <ChartTooltip content={<ChartTooltipContent indicator="line" />} />
        <ChartLegend itemSorter={null} content={<ChartLegendContent />} />
        <Line dataKey="downloaded" type="monotone" stroke="var(--color-downloaded)" strokeWidth={2} dot={false} />
        <Line dataKey="installed" type="monotone" stroke="var(--color-installed)" strokeWidth={2} dot={false} />
        <Line dataKey="failed" type="monotone" stroke="var(--color-failed)" strokeWidth={2} strokeDasharray="4 3" dot={false} />
      </LineChart>
    </ChartContainer>
  );
}

const DIMENSION: ChartConfig = {
  installed: { label: "安装成功", theme: FUNNEL_COLORS.installed },
  failed: { label: "安装失败", theme: FUNNEL_COLORS.failed }
};

export function DimensionBars({ rows }: { rows: Array<ReleaseFunnel & { label: string }> }) {
  return (
    <ChartContainer config={DIMENSION} className="aspect-auto w-full" style={{ height: rows.length * 34 + 56 }}>
      <BarChart data={rows} layout="vertical" margin={{ left: 0, right: 12 }} barSize={14}>
        <CartesianGrid horizontal={false} />
        <XAxis type="number" tickLine={false} axisLine={false} allowDecimals={false} />
        <YAxis type="category" dataKey="label" width={112} tickLine={false} axisLine={false} />
        <ChartTooltip content={<ChartTooltipContent />} />
        <ChartLegend itemSorter={null} content={<ChartLegendContent />} />
        <Bar dataKey="installed" stackId="a" fill="var(--color-installed)" stroke="var(--card)" strokeWidth={1} />
        <Bar dataKey="failed" stackId="a" fill="var(--color-failed)" stroke="var(--card)" strokeWidth={1} radius={[0, 4, 4, 0]} />
      </BarChart>
    </ChartContainer>
  );
}

/** 提供 → 下载 → 安装，每步带上一步的转化率 */
export function FunnelSteps({ funnel }: { funnel: ReleaseFunnel }) {
  const steps = [
    { label: "检测到更新", value: funnel.offered, rate: null },
    { label: "下载", value: funnel.downloaded, rate: percent(funnel.downloaded, funnel.offered) },
    { label: "安装成功", value: funnel.installed, rate: percent(funnel.installed, funnel.downloaded) },
    { label: "安装失败", value: funnel.failed, rate: percent(funnel.failed, funnel.installed + funnel.failed) },
    { label: "忽略", value: funnel.dismissed, rate: percent(funnel.dismissed, funnel.offered) }
  ];
  return (
    <dl className="grid grid-cols-2 gap-px overflow-hidden rounded-xl border bg-border sm:grid-cols-5">
      {steps.map((step) => (
        <div key={step.label} className="bg-card px-4 py-3 last:max-sm:col-span-2">
          <dt className="text-xs text-muted-foreground">{step.label}</dt>
          <dd className="mt-1 flex items-baseline justify-between gap-2">
            <span className={cn("text-xl font-semibold", DATA_FONT)}>{formatNumber(step.value)}</span>
            {step.rate ? <span className={cn("text-xs text-muted-foreground", DATA_FONT)}>{step.rate}</span> : null}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** 单一系列的占比列表：客户端分布等 */
export function ShareList({ rows, total }: { rows: Array<{ key: string; label: string; count: number }>; total: number }) {
  const top = rows[0]?.count ?? 0;
  return (
    <ul className="space-y-2.5">
      {rows.map((row) => (
        <li key={row.key} className="space-y-1">
          <div className="flex items-baseline justify-between gap-3 text-sm">
            <span className="min-w-0 truncate" title={row.label}>
              {row.label}
            </span>
            <span className={cn("shrink-0 text-xs text-muted-foreground", DATA_FONT)}>
              <span className="text-foreground">{formatNumber(row.count)}</span> {percent(row.count, total)}
            </span>
          </div>
          <div className="h-1.5 overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-[#2a78d6] dark:bg-[#5b9df0]" style={{ width: `${top ? (row.count / top) * 100 : 0}%` }} />
          </div>
        </li>
      ))}
    </ul>
  );
}
