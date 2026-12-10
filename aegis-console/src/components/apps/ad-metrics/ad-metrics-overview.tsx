"use client";

import { useMemo, useState } from "react";
import { Bar, BarChart, CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import {
  BadgePercent,
  CircleDollarSign,
  Eye,
  FastForward,
  Gauge,
  Gift,
  MousePointerClick,
  PackageCheck,
  PlayCircle,
  Send,
  TriangleAlert,
  Users
} from "lucide-react";
import {
  Delta,
  FORMAT_LABELS,
  OUTCOME_META,
  STAGE_LABELS,
  formatCount,
  formatDuration,
  formatRate,
  formatYuan
} from "@/components/apps/ad-metrics/ad-metrics-shared";
import { buildChartConfig, ChartCard, type ThemedColor } from "@/components/commerce/commerce-charts";
import { StatTile } from "@/components/content/content-shared";
import { Card, CardContent } from "@/components/ui/card";
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent
} from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { AdMetrics, AdMetricsReport, AdOutcome } from "@/lib/api/ad-metrics";
import { formatShortDateTime } from "@/lib/datetime";

type TrendMode = "count" | "rate" | "revenue";

const COUNT_SERIES: Array<{ key: keyof AdMetrics; label: string; color: ThemedColor }> = [
  { key: "requests", label: "请求", color: { light: "#a1a1aa", dark: "#71717a" } },
  { key: "impressions", label: "展示", color: { light: "#6366f1", dark: "#818cf8" } },
  { key: "completed", label: "正常播完", color: OUTCOME_META.completed.color },
  { key: "skipped", label: "跳过", color: OUTCOME_META.skipped.color }
];

const RATE_SERIES: Array<{ key: keyof AdMetrics; label: string; color: ThemedColor }> = [
  { key: "fillRate", label: "填充率", color: { light: "#6366f1", dark: "#818cf8" } },
  { key: "completionRate", label: "正常播放率", color: OUTCOME_META.completed.color },
  { key: "skipRate", label: "跳过率", color: OUTCOME_META.skipped.color },
  { key: "ctr", label: "点击率", color: OUTCOME_META.clicked.color },
  { key: "failureRate", label: "失败率", color: OUTCOME_META.load_failed.color }
];

const REVENUE_SERIES: Array<{ key: keyof AdMetrics; label: string; color: ThemedColor }> = [
  { key: "estimatedRevenue", label: "预估收益（元）", color: { light: "#10b981", dark: "#34d399" } }
];

/**
 * 广告数据看板：核心指标与环比、漏斗、趋势、各结局、时长分布、失败原因。
 * `format` 为开屏时不展示激励视频独有的奖励类指标。
 */
export function AdMetricsOverview({
  report,
  loading,
  format
}: {
  report?: AdMetricsReport;
  loading: boolean;
  format?: "splash" | "rewarded";
}) {
  const [mode, setMode] = useState<TrendMode>("count");
  const series = mode === "count" ? COUNT_SERIES : mode === "rate" ? RATE_SERIES : REVENUE_SERIES;
  const chartConfig = useMemo(
    () => buildChartConfig(series.map((item) => ({ key: item.key as string, label: item.label, color: item.color }))),
    [series]
  );
  const hourly = report?.interval === "hour";
  const rows = useMemo(
    () =>
      (report?.trend ?? []).map((bucket) => ({
        ...bucket,
        label: hourly ? bucket.key.slice(11, 13) + "时" : bucket.key.slice(5)
      })),
    [report, hourly]
  );

  if (loading && !report) {
    return (
      <div className="space-y-3">
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {Array.from({ length: 8 }).map((_, index) => (
            <Skeleton key={index} className="h-[84px] rounded-xl" />
          ))}
        </div>
        <Skeleton className="h-64 w-full rounded-2xl" />
      </div>
    );
  }
  if (!report) return null;

  const s = report.summary;
  const p = report.previous;
  const showRewards = format !== "splash";
  const empty = s.attempts === 0;

  return (
    <div className="space-y-4">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <StatTile
          label="请求"
          icon={Send}
          value={formatCount(s.requests)}
          hint={<Delta current={s.requests} previous={p.requests} />}
        />
        <StatTile
          label="填充率"
          icon={PackageCheck}
          value={formatRate(s.fillRate)}
          hint={<Delta current={s.fillRate} previous={p.fillRate} kind="rate" />}
        />
        <StatTile
          label="展示"
          icon={Eye}
          value={formatCount(s.impressions)}
          hint={
            <span>
              展示率 {formatRate(s.showRate)} · <Delta current={s.impressions} previous={p.impressions} />
            </span>
          }
        />
        <StatTile
          label="正常播放率"
          icon={PlayCircle}
          tone="positive"
          value={formatRate(s.completionRate)}
          hint={<Delta current={s.completionRate} previous={p.completionRate} kind="rate" />}
        />
        <StatTile
          label="跳过率"
          icon={FastForward}
          value={formatRate(s.skipRate)}
          hint={<Delta current={s.skipRate} previous={p.skipRate} kind="rate" inverse />}
        />
        <StatTile
          label="点击率"
          icon={MousePointerClick}
          value={formatRate(s.ctr, 2)}
          hint={<Delta current={s.ctr} previous={p.ctr} kind="rate" />}
        />
        {showRewards ? (
          <StatTile
            label="奖励达成 / 到账"
            icon={Gift}
            value={`${formatRate(s.rewardRate)} / ${formatRate(s.grantRate)}`}
            hint={`得到奖励 ${formatCount(s.rewarded)} · 已到账 ${formatCount(s.granted)}`}
          />
        ) : (
          <StatTile
            label="点击离开"
            icon={MousePointerClick}
            value={formatCount(s.clickedOut)}
            hint={`开屏按展示满 ${(report.splashCompleteMs / 1000).toFixed(1)} 秒算播完`}
          />
        )}
        <StatTile
          label="预估收益"
          icon={CircleDollarSign}
          value={formatYuan(s.estimatedRevenue)}
          hint={
            <span>
              平均 eCPM {formatYuan(s.avgEcpm)} · <Delta current={s.estimatedRevenue} previous={p.estimatedRevenue} />
            </span>
          }
        />
        <StatTile
          label="失败率"
          icon={TriangleAlert}
          value={formatRate(s.failureRate)}
          hint={<Delta current={s.failureRate} previous={p.failureRate} kind="rate" inverse />}
        />
        <StatTile
          label="加载耗时 P50 / P90"
          icon={Gauge}
          value={`${formatDuration(s.p50LoadMs)} / ${formatDuration(s.p90LoadMs)}`}
          hint={`预加载命中 ${formatRate(s.cacheHitRate)} · 超时率 ${formatRate(s.timeoutRate)}`}
        />
        <StatTile
          label="独立受众"
          icon={Users}
          value={formatCount(s.users)}
          hint={`登录账号 ${formatCount(s.accounts)} · 人均展示 ${s.impressionsPerUser.toFixed(2)}`}
        />
        <StatTile
          label="平均展示时长"
          icon={BadgePercent}
          value={formatDuration(s.avgShowMs)}
          hint={showRewards ? `没拿奖励就关 ${formatCount(s.skippedBeforeReward)} 次` : `无法发起 ${formatCount(s.unavailable)} 次`}
        />
      </div>

      <Funnel metrics={s} />

      <ChartCard
        title="趋势"
        description={`按${hourly ? "小时" : "天"}，时区 ${report.timezone}`}
        loading={loading && !report}
        empty={empty}
        height={260}
        action={
          <ToggleGroup
            type="single"
            size="sm"
            value={mode}
            onValueChange={(value) => value && setMode(value as TrendMode)}
            className="shrink-0"
          >
            <ToggleGroupItem value="count" className="h-7 px-2.5 text-xs">
              次数
            </ToggleGroupItem>
            <ToggleGroupItem value="rate" className="h-7 px-2.5 text-xs">
              比率
            </ToggleGroupItem>
            <ToggleGroupItem value="revenue" className="h-7 px-2.5 text-xs">
              收益
            </ToggleGroupItem>
          </ToggleGroup>
        }
      >
        <ChartContainer config={chartConfig} className="h-[260px] w-full">
          {mode === "rate" ? (
            <LineChart data={rows} margin={{ left: 0, right: 8, top: 8 }}>
              <CartesianGrid vertical={false} strokeDasharray="3 3" />
              <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} />
              <YAxis
                tickLine={false}
                axisLine={false}
                fontSize={11}
                width={40}
                tickFormatter={(value: number) => `${Math.round(value * 100)}%`}
              />
              <ChartTooltip
                content={<ChartTooltipContent formatter={(value, name) => `${chartConfig[name as string]?.label ?? name} ${formatRate(Number(value))}`} />}
              />
              {series.map((item) => (
                <Line
                  key={item.key as string}
                  dataKey={item.key as string}
                  stroke={`var(--color-${item.key as string})`}
                  strokeWidth={2}
                  dot={false}
                  type="monotone"
                />
              ))}
              <ChartLegend content={<ChartLegendContent />} />
            </LineChart>
          ) : (
            <BarChart data={rows} margin={{ left: 0, right: 8, top: 8 }} barGap={2}>
              <CartesianGrid vertical={false} strokeDasharray="3 3" />
              <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} />
              <YAxis allowDecimals={mode === "revenue"} tickLine={false} axisLine={false} fontSize={11} width={40} />
              <ChartTooltip content={<ChartTooltipContent />} />
              {series.map((item) => (
                <Bar
                  key={item.key as string}
                  dataKey={item.key as string}
                  fill={`var(--color-${item.key as string})`}
                  radius={[3, 3, 0, 0]}
                />
              ))}
              <ChartLegend content={<ChartLegendContent />} />
            </BarChart>
          )}
        </ChartContainer>
      </ChartCard>

      <div className="grid gap-4 lg:grid-cols-3">
        <OutcomeCard report={report} />
        <DistributionCard title="展示时长" description="展示过的广告从出现到关闭" data={report.showDurations} color="#6366f1" />
        <DistributionCard title="加载耗时" description="不含预加载命中" data={report.loadDurations} color="#0ea5e9" />
      </div>

      <ErrorsCard report={report} />
    </div>
  );
}

/** 漏斗：每一步相对请求的比例，一眼看出卡在哪一步。 */
function Funnel({ metrics }: { metrics: AdMetrics }) {
  const steps = [
    { label: "发起", value: metrics.attempts, note: metrics.unavailable ? `无法发起 ${formatCount(metrics.unavailable)}` : "" },
    { label: "请求", value: metrics.requests, note: "" },
    { label: "填充", value: metrics.filled, note: `填充率 ${formatRate(metrics.fillRate)}` },
    { label: "展示", value: metrics.impressions, note: `展示率 ${formatRate(metrics.showRate)}` },
    { label: "正常播完", value: metrics.completed, note: `正常播放率 ${formatRate(metrics.completionRate)}` }
  ];
  const base = Math.max(metrics.attempts, 1);
  return (
    <Card>
      <CardContent className="space-y-2.5 p-4">
        <h3 className="text-sm font-medium">漏斗</h3>
        {steps.map((step) => (
          <div key={step.label} className="grid grid-cols-[4.5rem_1fr_auto] items-center gap-3 text-xs">
            <span className="text-muted-foreground">{step.label}</span>
            <div className="h-2.5 overflow-hidden rounded-full bg-muted">
              <div className="h-full rounded-full bg-primary/70" style={{ width: `${(step.value / base) * 100}%` }} />
            </div>
            <span className="min-w-36 text-right tabular-nums">
              {formatCount(step.value)}
              {step.note ? <span className="ml-2 text-muted-foreground">{step.note}</span> : null}
            </span>
          </div>
        ))}
      </CardContent>
    </Card>
  );
}

function OutcomeCard({ report }: { report: AdMetricsReport }) {
  const total = report.outcomes.reduce((sum, group) => sum + group.attempts, 0);
  return (
    <Card>
      <CardContent className="space-y-3 p-4">
        <h3 className="text-sm font-medium">结局</h3>
        {total === 0 ? (
          <p className="py-6 text-center text-xs text-muted-foreground">暂无记录</p>
        ) : (
          <>
            <div className="flex h-2.5 overflow-hidden rounded-full bg-muted">
              {report.outcomes.map((group) => (
                <div
                  key={group.key}
                  className="h-full"
                  title={`${group.label ?? group.key} ${group.attempts}`}
                  style={{
                    width: `${(group.attempts / total) * 100}%`,
                    background: OUTCOME_META[group.key as AdOutcome]?.color.light ?? "#a1a1aa"
                  }}
                />
              ))}
            </div>
            <ul className="space-y-1.5 text-xs">
              {report.outcomes.map((group) => (
                <li key={group.key} className="flex items-center justify-between gap-2">
                  <span className="flex items-center gap-1.5">
                    <span
                      className="size-2 rounded-full"
                      style={{ background: OUTCOME_META[group.key as AdOutcome]?.color.light ?? "#a1a1aa" }}
                    />
                    {group.label ?? group.key}
                  </span>
                  <span className="tabular-nums text-muted-foreground">
                    {formatCount(group.attempts)} · {formatRate(group.attempts / total)}
                  </span>
                </li>
              ))}
            </ul>
          </>
        )}
      </CardContent>
    </Card>
  );
}

function DistributionCard({
  title,
  description,
  data,
  color
}: {
  title: string;
  description: string;
  data: Array<{ bucket: string; count: number }>;
  color: string;
}) {
  const config = useMemo(() => buildChartConfig([{ key: "count", label: "次数", color: { light: color, dark: color } }]), [color]);
  const empty = data.every((item) => item.count === 0);
  return (
    <ChartCard title={title} description={description} empty={empty} height={180}>
      <ChartContainer config={config} className="h-[180px] w-full">
        <BarChart data={data} margin={{ left: 0, right: 4, top: 8 }}>
          <CartesianGrid vertical={false} strokeDasharray="3 3" />
          <XAxis dataKey="bucket" tickLine={false} axisLine={false} fontSize={10} interval={0} />
          <YAxis allowDecimals={false} tickLine={false} axisLine={false} fontSize={10} width={32} />
          <ChartTooltip content={<ChartTooltipContent />} />
          <Bar dataKey="count" fill="var(--color-count)" radius={[3, 3, 0, 0]} />
        </BarChart>
      </ChartContainer>
    </ChartCard>
  );
}

function ErrorsCard({ report }: { report: AdMetricsReport }) {
  return (
    <Card>
      <CardContent className="space-y-3 p-4">
        <div className="space-y-0.5">
          <h3 className="text-sm font-medium">失败原因</h3>
          <p className="text-[11px] text-muted-foreground">加载失败、超时与展示失败，按次数排序；错误码与说明来自广告平台</p>
        </div>
        {report.errors.length === 0 ? (
          <p className="py-6 text-center text-xs text-muted-foreground">窗口内没有失败</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>形式</TableHead>
                <TableHead>阶段</TableHead>
                <TableHead>错误</TableHead>
                <TableHead className="text-right">次数</TableHead>
                <TableHead className="text-right">影响人数</TableHead>
                <TableHead className="text-right">最近</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {report.errors.map((row) => (
                <TableRow key={`${row.format}-${row.stage}-${row.code}`}>
                  <TableCell className="text-xs">{FORMAT_LABELS[row.format] ?? row.format}</TableCell>
                  <TableCell className="text-xs text-muted-foreground">{STAGE_LABELS[row.stage] ?? row.stage ?? "—"}</TableCell>
                  <TableCell className="text-xs">
                    <span className="font-mono">{row.code || "（无错误码）"}</span>
                    {row.message ? (
                      <p className="mt-0.5 max-w-md truncate text-[11px] text-muted-foreground" title={row.message}>
                        {row.message}
                      </p>
                    ) : null}
                  </TableCell>
                  <TableCell className="text-right text-xs tabular-nums">{formatCount(row.count)}</TableCell>
                  <TableCell className="text-right text-xs tabular-nums">{formatCount(row.users)}</TableCell>
                  <TableCell className="text-right text-xs text-muted-foreground">{formatShortDateTime(row.lastSeen)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}
