"use client";

import type { ReactNode } from "react";
import { ArrowDownRight, ArrowUpRight, Minus } from "lucide-react";
import { Bar, BarChart, LabelList, XAxis, YAxis } from "recharts";
import type { ThemedColor } from "@/components/commerce/commerce-charts";
import { formatMoney, formatPercent, toCents } from "@/components/commerce/commerce-format";
import { moneyTooltipRow } from "@/components/commerce/overview/overview-shared";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { FinanceGranularity } from "@/lib/api/finance";
import { cn } from "@/lib/utils";

/* ── 配色 ──
 * 进项蓝、出项橙；对比期恒为灰。两组分类色按固定顺序取用，
 * 相邻两色在常见色觉障碍下仍能区分，深色模式是单独选的一档。 */

export const FINANCE_COLORS = {
  income: { light: "#257de0", dark: "#338ced" },
  outcome: { light: "#f47230", dark: "#e76624" },
  previous: { light: "#a1a1aa", dark: "#71717a" }
} satisfies Record<string, ThemedColor>;

const CATEGORY_COLORS: ThemedColor[] = [
  { light: "#257de0", dark: "#338ced" },
  { light: "#f47230", dark: "#e76624" },
  { light: "#00b894", dark: "#00a888" },
  { light: "#f2a600", dark: "#d28e05" },
  { light: "#ee7fac", dark: "#e24d8b" },
  { light: "#008a17", dark: "#0aac23" },
  { light: "#6a4ce2", dark: "#9887ef" },
  { light: "#ec4647", dark: "#eb6263" }
];
const OTHER_COLOR: ThemedColor = { light: "#a1a1aa", dark: "#71717a" };

/** 第 9 类起归到灰色，不循环取色 */
export const categoryColor = (index: number) => CATEGORY_COLORS[index] ?? OTHER_COLOR;

/* ── 数值 ── */

/** 只给坐标用；界面上显示的金额一律用原始字符串 */
export const moneyNumber = (value?: string | null) => Number(toCents(value)) / 100;

export const formatCount = (value?: number | null) => (value ?? 0).toLocaleString("zh-CN");

export function bucketLabel(bucket: string, granularity: FinanceGranularity, full = false) {
  if (granularity === "month") return full ? bucket.slice(0, 7) : `${Number(bucket.slice(5, 7))} 月`;
  const text = full ? bucket : bucket.slice(5);
  return granularity === "week" ? `${text} 周` : text;
}

/* ── 外壳 ── */

export function Panel({
  title,
  action,
  children,
  className,
  bodyClassName,
  flush
}: {
  title?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClassName?: string;
  /** 内容贴边（表格） */
  flush?: boolean;
}) {
  return (
    <section className={cn("flex min-w-0 flex-col overflow-hidden rounded-2xl border bg-card", className)}>
      {title || action ? (
        <header className={cn("flex min-h-12 flex-wrap items-center justify-between gap-x-3 gap-y-2 px-5 pt-3.5", flush && "pb-3")}>
          <h3 className="text-sm font-medium">{title}</h3>
          {action}
        </header>
      ) : null}
      <div className={cn("min-w-0 flex-1", !flush && "px-5 pt-3 pb-5", bodyClassName)}>{children}</div>
    </section>
  );
}

export function Blank({ children = "暂无数据", className }: { children?: ReactNode; className?: string }) {
  return <p className={cn("flex h-40 items-center justify-center text-sm text-muted-foreground", className)}>{children}</p>;
}

/** 大号金额：小数部分弱化，一眼先读到整数 */
export function BigMoney({ value, className }: { value?: string | null; className?: string }) {
  const [integer, decimals] = formatMoney(value).split(".");
  return (
    <span className={cn("font-semibold tracking-tight tabular-nums", className)}>
      {integer}
      <span className="text-[0.6em] font-medium text-muted-foreground">.{decimals}</span>
    </span>
  );
}

/** 涨跌：颜色表达好坏，箭头表达方向；inverse 用于「变大是坏事」的项 */
export function Delta({
  change,
  inverse,
  neutral,
  previous,
  className
}: {
  change?: number | null;
  inverse?: boolean;
  neutral?: boolean;
  previous?: string;
  className?: string;
}) {
  if (change === undefined || change === null) return null;
  const flat = Math.abs(change) < 0.0005;
  const good = flat || neutral ? null : change > 0 !== Boolean(inverse);
  const Icon = flat ? Minus : change > 0 ? ArrowUpRight : ArrowDownRight;
  const ratio = Math.abs(change);
  const body = (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-0.5 text-xs font-medium tabular-nums",
        good === null && "text-muted-foreground",
        good === true && "text-emerald-700 dark:text-emerald-400",
        good === false && "text-rose-700 dark:text-rose-400",
        className
      )}
    >
      <Icon className="size-3.5" />
      {flat ? "持平" : ratio > 9.995 ? `${ratio.toFixed(0)} 倍` : `${(ratio * 100).toFixed(1)}%`}
    </span>
  );
  if (!previous) return body;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{body}</TooltipTrigger>
      <TooltipContent>对比期 {previous}</TooltipContent>
    </Tooltip>
  );
}

/* ── 指标格 ── */

export type Stat = {
  key: string;
  label: string;
  value: ReactNode;
  change?: number | null;
  previous?: string;
  inverse?: boolean;
  neutral?: boolean;
  extra?: ReactNode;
  onClick?: () => void;
};

/** 一条连续的指标带：格与格之间只用细线隔开，不各自套卡片 */
export function StatStrip({ items, className }: { items: Stat[]; className?: string }) {
  const second = items.some((item) => item.extra || item.change != null);
  return (
    <div className={cn("grid grid-cols-2 gap-px overflow-hidden rounded-2xl border bg-border sm:grid-cols-4", className)}>
      {items.map((item) => {
        const inner = (
          <>
            <span className="text-xs text-muted-foreground">{item.label}</span>
            <span className="truncate text-xl font-semibold tracking-tight tabular-nums">{item.value}</span>
            {second ? (
              <span className="flex min-h-4 items-center gap-2 text-xs text-muted-foreground tabular-nums">
                <Delta change={item.change} previous={item.previous} inverse={item.inverse} neutral={item.neutral} />
                {item.extra}
              </span>
            ) : null}
          </>
        );
        const className = "flex min-w-0 flex-col gap-1 bg-card px-5 py-4 text-left";
        return item.onClick ? (
          <button
            key={item.key}
            type="button"
            onClick={item.onClick}
            className={cn(className, "outline-none transition-colors hover:bg-muted/50 focus-visible:bg-muted")}
          >
            {inner}
          </button>
        ) : (
          <div key={item.key} className={className}>
            {inner}
          </div>
        );
      })}
    </div>
  );
}

/* ── 排行条形图 ── */

export type RankItem = {
  key: string;
  label: string;
  value: string;
  share?: number | null;
  color?: ThemedColor;
};

const RANK_ROW = 38;
const RANK_ROW_MAX = 56;

/**
 * 横向排行：名称在左、柱尾写金额与占比。
 * 颜色跟着条目走，默认全部同色 —— 长短已经说明了大小，不必再用颜色说一遍。
 */
export function RankChart({ items, name = "收款", minHeight = 0 }: { items: RankItem[]; name?: string; minHeight?: number }) {
  if (!items.length) return <Blank />;
  const config: ChartConfig = {
    value: { label: name, theme: FINANCE_COLORS.income },
    ...Object.fromEntries(items.map((item, i) => [`c${i}`, { label: item.label, theme: item.color ?? FINANCE_COLORS.income }]))
  };
  const widest = Math.max(...items.map((item) => [...item.label].reduce((total, char) => total + charWidth(char), 0)));
  const labelWidth = Math.min(Math.max(widest, 56), RANK_LABEL_MAX);
  const rows = items.map((item, i) => ({
    name: item.label,
    value: Math.max(moneyNumber(item.value), 0),
    valueRaw: item.value,
    fill: `var(--color-c${i})`,
    tail: item.share == null ? formatMoney(item.value) : `${formatMoney(item.value)}  ${formatPercent(item.share)}`
  }));
  return (
    <ChartContainer config={config} className="aspect-auto w-full" style={{ height: rows.length * Math.min(RANK_ROW_MAX, Math.max(RANK_ROW, minHeight / rows.length)) + 8 }}>
      <BarChart data={rows} layout="vertical" margin={{ left: 0, right: 128, top: 4, bottom: 4 }} barSize={12}>
        <XAxis type="number" hide domain={[0, "dataMax"]} />
        <YAxis type="category" dataKey="name" width={labelWidth + 8} tickLine={false} axisLine={false} fontSize={12} interval={0} tick={<RankTick width={labelWidth} />} />
        <ChartTooltip cursor={{ fill: "var(--muted)", opacity: 0.5 }} content={<ChartTooltipContent labelKey="name" labelFormatter={(_, payload) => payload?.[0]?.payload?.name} formatter={moneyTooltipRow(config)} />} />
        <Bar dataKey="value" radius={[0, 4, 4, 0]} minPointSize={2} isAnimationActive={false}>
          <LabelList dataKey="tail" position="right" offset={8} fill="var(--foreground)" fontSize={12} />
        </Bar>
      </BarChart>
    </ChartContainer>
  );
}

/** 12px 字号下的近似字宽：中日韩全角，其余约六成 */
const charWidth = (char: string) => (/[\u2e80-\uffef]/.test(char) ? 12 : 7);
const RANK_LABEL_MAX = 140;

/** 名称过长时截断，全名在提示框里 */
function RankTick({ x = 0, y = 0, payload, width }: { x?: number; y?: number; payload?: { value: string }; width: number }) {
  const text = payload?.value ?? "";
  let used = 0;
  const kept = [...text].filter((char) => (used += charWidth(char)) <= width);
  const short = kept.length < [...text].length ? `${kept.slice(0, -1).join("")}…` : text;
  return (
    <text x={x - width} y={y} dy={4} textAnchor="start" fontSize={12} className="fill-foreground">
      {short}
    </text>
  );
}
