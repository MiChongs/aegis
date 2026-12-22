"use client";

import { useMemo, useState } from "react";
import NumberFlow from "@number-flow/react";
import { parseAsInteger, parseAsStringLiteral, useQueryStates } from "nuqs";
import { Area, AreaChart, Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { BarChart3, Camera, Loader2, TriangleAlert } from "lucide-react";
import { buildChartConfig } from "@/components/commerce/commerce-charts";
import { Bar as RatioBar, Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import { formatDate } from "@/lib/datetime";
import {
  useCollectStorageUsageMutation,
  useStorageCatalog,
  useStorageUsageHistoryQuery,
  useStorageUsageQuery
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { InlineEmpty, SERIES_COLORS, SWATCH, SourceSelect, StorageCard, StorageEmpty, attempt, colorShares, errorText, swatchStyle } from "./storage-kit";
import { formatSize, sizeParts } from "./storage-shared";

const METRICS = ["size", "count"] as const;
type Metric = (typeof METRICS)[number];
const METRIC_OPTIONS = [
  { value: "size", label: "大小" },
  { value: "count", label: "数量" }
] as const;
const DAYS = ["7", "30", "90"] as const;
const FILTERS = {
  source: parseAsInteger,
  metric: parseAsStringLiteral(METRICS).withDefault("size"),
  days: parseAsStringLiteral(DAYS).withDefault("30")
};

/** 单系列图：同一根轴只画一个指标，大小与数量靠切换 */
const CHART = buildChartConfig([
  { key: "size", label: "大小", color: SERIES_COLORS[0] },
  { key: "count", label: "数量", color: SERIES_COLORS[0] }
]);

const formatMetric = (metric: Metric, value: number) => (metric === "size" ? formatSize(value) : value.toLocaleString());

export function StorageUsagePanel() {
  const { isPlatform, can } = useStorageScope();
  const { sources, nameOf } = useStorageCatalog();
  const [filters, setFilters] = useQueryStates(FILTERS, { history: "replace", clearOnDefault: true });
  const { metric } = filters;
  const usage = useStorageUsageQuery(filters.source ?? undefined);
  const collect = useCollectStorageUsageMutation();
  const stats = usage.data;

  const daily = useMemo(() => (stats?.daily ?? []).map((item) => ({ ...item, label: item.date.slice(5) })), [stats]);
  const configs = useMemo(
    () => colorShares((stats?.configs ?? []).map((item) => ({ ...item, name: item.name || nameOf(item.id) }))),
    [stats, nameOf]
  );

  if (usage.isLoading) return <UsageSkeleton />;
  if (!stats) return <StorageEmpty icon={TriangleAlert} title={errorText(usage.error, "加载失败")} />;

  const total = sizeParts(stats.totalSize);
  const added = daily.reduce((sum, item) => sum + item[metric], 0);
  const configTotal = configs.reduce((sum, item) => sum + item[metric], 0);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <SourceSelect all="全部存储" includeShared value={filters.source} onChange={(source) => setFilters({ source })} />
        <Segmented ariaLabel="指标" value={metric} onChange={(next) => setFilters({ metric: next })} options={METRIC_OPTIONS} />
        {isPlatform && can("config.probe") ? (
          <Button
            size="sm"
            variant="outline"
            className="ml-auto"
            disabled={collect.isPending}
            onClick={() => attempt(() => collect.mutateAsync(), { success: "已采集", failure: "采集失败" })}
          >
            {collect.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Camera className="size-3.5" />}
            立即采集
          </Button>
        ) : null}
      </div>

      <dl className="grid grid-cols-2 divide-x divide-y overflow-hidden rounded-2xl border bg-card lg:grid-cols-4 lg:divide-y-0">
        <Figure label="总大小" value={total.value} unit={total.unit} digits={1} />
        <Figure label="文件" value={stats.totalFiles} />
        <Figure label="活跃" value={stats.activeFiles} />
        <Figure label="回收站" value={stats.deletedFiles} />
      </dl>

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <StorageCard
          title="每日新增"
          aside={
            <span className="text-xs text-muted-foreground tabular-nums">
              30 天 {formatMetric(metric, added)}
              {metric === "count" ? " 个" : ""}
            </span>
          }
        >
          {daily.length === 0 ? (
            <InlineEmpty className="h-60">暂无新增</InlineEmpty>
          ) : (
            <ChartContainer config={CHART} className="h-60 w-full">
              <BarChart data={daily} margin={{ left: 0, right: 4, top: 8 }}>
                <CartesianGrid vertical={false} />
                <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={24} />
                <YAxis tickLine={false} axisLine={false} fontSize={11} width={58} allowDecimals={false} tickFormatter={(value) => formatMetric(metric, Number(value))} />
                <ChartTooltip cursor={{ fillOpacity: 0.4 }} content={<ChartTooltipContent formatter={(value) => formatMetric(metric, Number(value))} />} />
                <Bar dataKey={metric} fill={`var(--color-${metric})`} radius={[4, 4, 0, 0]} maxBarSize={22} />
              </BarChart>
            </ChartContainer>
          )}
        </StorageCard>

        <StorageCard title="存储源分布">
          {configs.length === 0 ? (
            <InlineEmpty className="h-60">暂无文件</InlineEmpty>
          ) : (
            <ul className="space-y-3.5 pt-1">
              {configs.map((item) => (
                <ShareRow
                  key={item.id}
                  name={item.name}
                  value={formatMetric(metric, item[metric])}
                  ratio={configTotal > 0 ? item[metric] / configTotal : 0}
                  color={item.color}
                />
              ))}
            </ul>
          )}
        </StorageCard>
      </div>

      <HistoryCard
        metric={metric}
        days={filters.days}
        onDays={(days) => setFilters({ days })}
        sourceId={filters.source ?? sources[0]?.id ?? null}
      />

      <div className={cn("grid gap-4", stats.apps && "xl:grid-cols-2")}>
        {stats.apps ? (
          <RankCard
            title="应用排行"
            metric={metric}
            items={stats.apps.map((item) => ({ ...item, name: item.id === 0 ? "不属于应用" : item.name || `#${item.id}` }))}
          />
        ) : null}
        <RankCard
          title="文件类型"
          metric={metric}
          items={stats.topTypes.map((item) => ({ id: item.contentType, name: item.contentType || "未知", size: item.size, count: item.count }))}
        />
      </div>
    </div>
  );
}

function Figure({ label, value, unit, digits = 0 }: { label: string; value: number; unit?: string; digits?: number }) {
  return (
    <div className="p-4">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-1 flex items-baseline gap-1">
        <NumberFlow value={value} format={{ maximumFractionDigits: digits }} className="text-2xl leading-none font-semibold tracking-tight" />
        {unit ? <span className="text-sm text-muted-foreground">{unit}</span> : null}
      </dd>
    </div>
  );
}

function ShareRow({ name, value, ratio, color }: { name: string; value: string; ratio: number; color: { light: string; dark: string } }) {
  return (
    <li>
      <div className="mb-1.5 flex items-center gap-2 text-xs">
        <span className={cn("size-2.5 shrink-0 rounded-[3px]", SWATCH)} style={swatchStyle(color)} />
        <span className="min-w-0 flex-1 truncate">{name}</span>
        <span className="font-medium tabular-nums">{value}</span>
        <span className="w-11 text-right text-muted-foreground tabular-nums">{(ratio * 100).toFixed(1)}%</span>
      </div>
      <div style={swatchStyle(color)}>
        <RatioBar ratio={ratio} className={SWATCH} />
      </div>
    </li>
  );
}

/** 单色排行：条长即占比，名称与数值都写在行内 */
function RankCard({
  title,
  metric,
  items
}: {
  title: string;
  metric: Metric;
  items: Array<{ id: string | number; name: string; size: number; count: number }>;
}) {
  const ranked = [...items].sort((a, b) => b[metric] - a[metric]).slice(0, 10);
  const max = ranked[0]?.[metric] ?? 0;
  return (
    <StorageCard title={title}>
      {ranked.length === 0 ? (
        <InlineEmpty>暂无文件</InlineEmpty>
      ) : (
        <ol className="space-y-3 pt-1">
          {ranked.map((item) => (
            <li key={item.id}>
              <div className="mb-1.5 flex items-center gap-3 text-xs">
                <span className="min-w-0 flex-1 truncate">{item.name}</span>
                <span className="text-muted-foreground tabular-nums">
                  {metric === "size" ? `${item.count.toLocaleString()} 个` : formatSize(item.size)}
                </span>
                <span className="w-20 text-right font-medium tabular-nums">{formatMetric(metric, item[metric])}</span>
              </div>
              <div style={swatchStyle(SERIES_COLORS[0])}>
                <RatioBar ratio={max > 0 ? item[metric] / max : 0} className={SWATCH} />
              </div>
            </li>
          ))}
        </ol>
      )}
    </StorageCard>
  );
}

/** 每日采集的快照。只有单个存储源有历史，未选择时看第一个。 */
function HistoryCard({
  metric,
  days,
  sourceId,
  onDays
}: {
  metric: Metric;
  days: (typeof DAYS)[number];
  sourceId: number | null;
  onDays: (days: (typeof DAYS)[number]) => void;
}) {
  const { isPlatform } = useStorageScope();
  const { sources, nameOf } = useStorageCatalog();
  const [picked, setPicked] = useState<number | null>(null);
  // 应用写在平台存储源里的部分没有单独的历史
  const known = (id: number | null) => (id !== null && (isPlatform || sources.some((item) => item.id === id)) ? id : null);
  const id = known(picked) ?? known(sourceId) ?? sources[0]?.id ?? null;
  const history = useStorageUsageHistoryQuery(id, Number(days));
  const points = useMemo(
    () =>
      [...(history.data ?? [])]
        .sort((a, b) => a.snapshotAt.localeCompare(b.snapshotAt))
        .map((item) => ({ label: formatDate(item.snapshotAt).slice(5), size: item.totalSize, count: item.totalFiles })),
    [history.data]
  );
  if (id === null) return null;

  return (
    <StorageCard
      title="历史趋势"
      aside={
        <>
          <SourceSelect value={id} onChange={setPicked} />
          <Segmented
            ariaLabel="时间范围"
            value={days}
            onChange={onDays}
            options={DAYS.map((value) => ({ value, label: `${value} 天` }))}
          />
        </>
      }
    >
      {history.isLoading ? (
        <Skeleton className="h-60 rounded-xl" />
      ) : history.error ? (
        <InlineEmpty className="h-60">{errorText(history.error, "加载失败")}</InlineEmpty>
      ) : points.length === 0 ? (
        <InlineEmpty className="h-60">
          <span className="flex flex-col items-center gap-2">
            <BarChart3 className="size-5" />
            暂无 {nameOf(id)} 的历史数据
          </span>
        </InlineEmpty>
      ) : (
        <ChartContainer config={CHART} className="h-60 w-full">
          <AreaChart data={points} margin={{ left: 0, right: 8, top: 8 }}>
            <CartesianGrid vertical={false} />
            <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={24} />
            <YAxis tickLine={false} axisLine={false} fontSize={11} width={58} allowDecimals={false} tickFormatter={(value) => formatMetric(metric, Number(value))} />
            <ChartTooltip content={<ChartTooltipContent formatter={(value) => formatMetric(metric, Number(value))} />} />
            <Area
              dataKey={metric}
              type="monotone"
              stroke={`var(--color-${metric})`}
              strokeWidth={2}
              fill={`var(--color-${metric})`}
              fillOpacity={0.12}
              // 只有一个点时画不出线，显示圆点
              dot={points.length === 1}
            />
          </AreaChart>
        </ChartContainer>
      )}
    </StorageCard>
  );
}

function UsageSkeleton() {
  return (
    <div className="space-y-4">
      <Skeleton className="h-24 rounded-2xl" />
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <Skeleton className="h-72 rounded-2xl" />
        <Skeleton className="h-72 rounded-2xl" />
      </div>
    </div>
  );
}
