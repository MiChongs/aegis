"use client";

import { ArrowDownRight, ArrowUpRight, X } from "lucide-react";
import type { ThemedColor } from "@/components/commerce/commerce-charts";
import { Badge } from "@/components/ui/badge";
import type { AdDimension, AdFormat, AdMetricsFilter, AdOutcome } from "@/lib/api/ad-metrics";
import { cn } from "@/lib/utils";

/**
 * 广告数据的展示原语：结局与形式的标签配色、比率与金额的格式化、环比、筛选条。
 * 结局与后端 adevent.Outcome* 一一对应；比率是后端算好的 0–1，这里只负责显示。
 */

type BadgeVariant = "success" | "info" | "warning" | "danger" | "secondary";

export const OUTCOME_META: Record<AdOutcome, { label: string; variant: BadgeVariant; color: ThemedColor }> = {
  completed: { label: "正常播完", variant: "success", color: { light: "#10b981", dark: "#34d399" } },
  skipped: { label: "跳过", variant: "warning", color: { light: "#f59e0b", dark: "#fbbf24" } },
  clicked: { label: "点击离开", variant: "info", color: { light: "#0ea5e9", dark: "#38bdf8" } },
  show_failed: { label: "展示失败", variant: "danger", color: { light: "#e11d48", dark: "#fb7185" } },
  load_failed: { label: "加载失败", variant: "danger", color: { light: "#f43f5e", dark: "#fda4af" } },
  timeout: { label: "加载超时", variant: "warning", color: { light: "#f97316", dark: "#fb923c" } },
  cancelled: { label: "展示前离开", variant: "secondary", color: { light: "#a1a1aa", dark: "#71717a" } },
  unavailable: { label: "无法发起", variant: "secondary", color: { light: "#78716c", dark: "#a8a29e" } }
};

export const OUTCOME_OPTIONS = (Object.keys(OUTCOME_META) as AdOutcome[]).map((value) => ({
  value,
  label: OUTCOME_META[value].label
}));

export function OutcomeBadge({ outcome }: { outcome: AdOutcome | string }) {
  const meta = OUTCOME_META[outcome as AdOutcome] ?? { label: outcome || "—", variant: "secondary" as const };
  return (
    <Badge variant={meta.variant} size="sm">
      {meta.label}
    </Badge>
  );
}

export const FORMAT_LABELS: Record<AdFormat, string> = { splash: "开屏", rewarded: "激励视频" };

export const DIMENSION_OPTIONS: Array<{ value: AdDimension; label: string }> = [
  { value: "format", label: "广告形式" },
  { value: "scene", label: "场景" },
  { value: "placement", label: "广告位" },
  { value: "network", label: "广告网络" },
  { value: "app_version", label: "客户端版本" },
  { value: "platform", label: "平台" },
  { value: "brand", label: "设备品牌" },
  { value: "signed_in", label: "是否登录" },
  { value: "outcome", label: "结局" },
  { value: "hour", label: "一天中的小时" }
];

export const STAGE_LABELS: Record<string, string> = { init: "初始化", load: "加载", show: "展示" };

/** 0–1 的比率 → 百分数。 */
export function formatRate(value?: number | null, digits = 1) {
  if (value === null || typeof value === "undefined" || Number.isNaN(value)) return "—";
  return `${(value * 100).toFixed(digits)}%`;
}

export function formatCount(value?: number | null) {
  if (value === null || typeof value === "undefined") return "—";
  return value.toLocaleString("zh-CN");
}

export function formatYuan(value?: number | null) {
  if (value === null || typeof value === "undefined") return "—";
  return `¥${value.toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

/** 毫秒 → 「x.x 秒」或「x 毫秒」。 */
export function formatDuration(value?: number | null) {
  if (!value) return "—";
  if (value < 1000) return `${Math.round(value)} 毫秒`;
  return `${(value / 1000).toFixed(1)} 秒`;
}

/**
 * 环比。`kind` 决定涨跌的好坏：rate 比的是百分点差，count 比的是相对变化；
 * `inverse` 为真时跌是好事（跳过率、失败率、加载耗时）。
 */
export function Delta({
  current,
  previous,
  kind = "count",
  inverse = false
}: {
  current: number;
  previous: number;
  kind?: "count" | "rate";
  inverse?: boolean;
}) {
  if (kind === "count" && previous <= 0) {
    return <span className="text-muted-foreground">上一段无数据</span>;
  }
  const diff = kind === "rate" ? (current - previous) * 100 : ((current - previous) / previous) * 100;
  if (Math.abs(diff) < 0.05) {
    return <span className="text-muted-foreground">与上一段持平</span>;
  }
  const up = diff > 0;
  const good = inverse ? !up : up;
  const Icon = up ? ArrowUpRight : ArrowDownRight;
  return (
    <span
      className={cn(
        "inline-flex items-center gap-0.5",
        good ? "text-emerald-600 dark:text-emerald-400" : "text-rose-600 dark:text-rose-400"
      )}
    >
      <Icon className="size-3" />
      {Math.abs(diff).toFixed(1)}
      {kind === "rate" ? " 个百分点" : "%"}
    </span>
  );
}

/** 当前生效的维度筛选（来自分组表的点选），显示成可逐个移除的标签。 */
export type DimensionFilterKey = "format" | "scene" | "placementId" | "network" | "appVersion" | "platform" | "signedIn";

const FILTER_LABELS: Record<DimensionFilterKey, string> = {
  format: "形式",
  scene: "场景",
  placementId: "广告位",
  network: "网络",
  appVersion: "版本",
  platform: "平台",
  signedIn: "登录"
};

export function filterValueLabel(key: DimensionFilterKey, filter: AdMetricsFilter) {
  const value = filter[key];
  if (key === "format") return FORMAT_LABELS[value as AdFormat] ?? String(value);
  if (key === "signedIn") return value ? "登录用户" : "未登录";
  return String(value || "（空）");
}

export function FilterChips({
  filter,
  onRemove
}: {
  filter: AdMetricsFilter;
  onRemove: (key: DimensionFilterKey) => void;
}) {
  const active = (Object.keys(FILTER_LABELS) as DimensionFilterKey[]).filter(
    (key) => typeof filter[key] !== "undefined"
  );
  if (active.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {active.map((key) => (
        <button
          key={key}
          type="button"
          onClick={() => onRemove(key)}
          className="inline-flex items-center gap-1 rounded-md border bg-muted/50 px-2 py-0.5 text-[11px] hover:bg-muted"
        >
          <span className="text-muted-foreground">{FILTER_LABELS[key]}</span>
          <span className="font-medium">{filterValueLabel(key, filter)}</span>
          <X className="size-3 text-muted-foreground" />
        </button>
      ))}
    </div>
  );
}

/**
 * 分组表的一行 → 对应的筛选。返回 null 表示这个维度不能拿来筛（结局、小时在看板里另有展示）。
 */
export function filterForGroup(dimension: AdDimension, key: string): Partial<AdMetricsFilter> | null {
  // 空值（没报网络、没带版本）在查询串里会被丢掉，筛不出来
  if (key === "" && dimension !== "signed_in") return null;
  switch (dimension) {
    case "format":
      return { format: key as AdFormat };
    case "scene":
      return { scene: key };
    case "placement":
      return { placementId: key };
    case "network":
      return { network: key };
    case "app_version":
      return { appVersion: key };
    case "platform":
      return { platform: key };
    case "signed_in":
      return { signedIn: key === "member" };
    default:
      return null;
  }
}
