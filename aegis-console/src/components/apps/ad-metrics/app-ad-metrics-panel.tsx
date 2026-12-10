"use client";

import { useMemo, useState } from "react";
import { BarChart3, Layers, List, Rows3 } from "lucide-react";
import { AdMetricsBreakdown } from "@/components/apps/ad-metrics/ad-metrics-breakdown";
import { AdMetricsEvents } from "@/components/apps/ad-metrics/ad-metrics-events";
import { AdMetricsOverview } from "@/components/apps/ad-metrics/ad-metrics-overview";
import { FilterChips, type DimensionFilterKey } from "@/components/apps/ad-metrics/ad-metrics-shared";
import { NoAppSelected } from "@/components/apps/app-config-primitives";
import { CommerceRangePicker, type CommerceRange } from "@/components/commerce/commerce-range-picker";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { AdFormat, AdMetricsFilter } from "@/lib/api/ad-metrics";
import { useAdMetricsQuery } from "@/lib/ad-metrics-hooks";
import { browserTimeZone } from "@/lib/datetime";
import { cn } from "@/lib/utils";

/**
 * 广告数据区块（docs/ad-metrics.md）。
 *
 * | 视图 | 回答什么 |
 * |---|---|
 * | 概览 | 填充、展示、正常播放、跳过、点击、奖励到账、收益与失败，比上一段好了还是差了，卡在漏斗哪一步 |
 * | 分组 | 哪个网络 / 版本 / 场景 / 广告位拖了后腿；点一行按它筛选 |
 * | 明细 | 某一次广告到底发生了什么：各步、错误码、交易号与到账、账号是怎么认出来的 |
 *
 * 时间、形式与维度筛选三个视图共用；分日按浏览器时区（lib/datetime）。视图状态不进 URL：`?tab=` 已被应用区块占用。
 */
const VIEWS = [
  { key: "overview", label: "概览", icon: BarChart3 },
  { key: "breakdown", label: "分组", icon: Rows3 },
  { key: "events", label: "明细", icon: List }
] as const;

type ViewKey = (typeof VIEWS)[number]["key"];

const RANGES = [1, 7, 14, 30, 90] as const;

export function AppAdMetricsPanel({ appKey }: { appKey?: string | null }) {
  const [view, setView] = useState<ViewKey>("overview");
  const [days, setDays] = useState<number>(7);
  const [range, setRange] = useState<CommerceRange>({});
  const [dimensions, setDimensions] = useState<AdMetricsFilter>({});
  const tz = useMemo(() => browserTimeZone(), []);

  const custom = Boolean(range.start && range.end);
  const filter = useMemo<AdMetricsFilter>(
    () => ({
      ...(custom ? { start: range.start, end: range.end } : { days }),
      tz,
      ...dimensions
    }),
    [custom, range, days, tz, dimensions]
  );
  const metrics = useAdMetricsQuery(appKey, filter);

  if (!appKey) {
    return <NoAppSelected icon={<Layers className="size-5" />} />;
  }

  const removeDimension = (key: DimensionFilterKey) =>
    setDimensions((current) => {
      const next = { ...current };
      delete next[key];
      return next;
    });

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-1.5 rounded-xl border border-border bg-muted/40 p-1">
          {VIEWS.map((item) => (
            <button
              key={item.key}
              type="button"
              onClick={() => setView(item.key)}
              className={cn(
                "flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition-colors",
                view === item.key ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"
              )}
            >
              <item.icon className="size-3.5" />
              {item.label}
            </button>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <ToggleGroup
            type="single"
            size="sm"
            value={dimensions.format ?? "all"}
            onValueChange={(value) =>
              value &&
              setDimensions((current) => ({ ...current, format: value === "all" ? undefined : (value as AdFormat) }))
            }
          >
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
          <Select
            value={typeof dimensions.signedIn === "boolean" ? String(dimensions.signedIn) : "all"}
            onValueChange={(value) =>
              setDimensions((current) => ({ ...current, signedIn: value === "all" ? undefined : value === "true" }))
            }
          >
            <SelectTrigger className="h-7 w-28 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部用户</SelectItem>
              <SelectItem value="true">登录用户</SelectItem>
              <SelectItem value="false">未登录</SelectItem>
            </SelectContent>
          </Select>
          <ToggleGroup
            type="single"
            size="sm"
            value={custom ? "" : String(days)}
            onValueChange={(value) => {
              if (!value) return;
              setRange({});
              setDays(Number(value));
            }}
          >
            {RANGES.map((item) => (
              <ToggleGroupItem key={item} value={String(item)} className="h-7 px-2.5 text-xs">
                {item === 1 ? "今天" : `${item} 天`}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
          <CommerceRangePicker value={range} onChange={setRange} />
        </div>
      </div>

      <FilterChips filter={{ ...dimensions, format: undefined, signedIn: undefined }} onRemove={removeDimension} />

      {view === "overview" ? (
        <AdMetricsOverview report={metrics.data} loading={metrics.isLoading || metrics.isFetching} format={dimensions.format} />
      ) : null}
      {view === "breakdown" ? (
        <AdMetricsBreakdown
          appKey={appKey}
          filter={filter}
          onPick={(patch) => {
            setDimensions((current) => ({ ...current, ...patch }));
            setView("overview");
          }}
        />
      ) : null}
      {view === "events" ? <AdMetricsEvents appKey={appKey} filter={filter} /> : null}
    </div>
  );
}
