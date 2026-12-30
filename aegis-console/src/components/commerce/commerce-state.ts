import { parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import type { FinanceQuery } from "@/lib/api/finance";

/** 交易中心的页面状态全在地址栏：刷新不丢，链接发给同事看到的是同一处。 */
export const COMMERCE_TABS = [
  { value: "overview", label: "概览" },
  { value: "finance", label: "财务报表" },
  { value: "orders", label: "订单" },
  { value: "refunds", label: "退款" },
  { value: "wallet", label: "余额流水" },
  { value: "vip", label: "会员记录" },
  { value: "reconcile", label: "对账" },
  // 取值沿用旧地址，工作台与收藏里的 ?tab=wallet-config 照常可用
  { value: "wallet-config", label: "设置" }
] as const;

export const FINANCE_VIEWS = [
  { value: "statements", label: "收支表" },
  { value: "periods", label: "趋势明细" },
  { value: "channels", label: "支付渠道" },
  { value: "products", label: "商品与优惠" },
  { value: "customers", label: "付费用户" },
  { value: "rhythm", label: "时段与金额" },
  { value: "wallet", label: "余额变动" },
  { value: "forecast", label: "预测与目标" }
] as const;

type Values<T extends ReadonlyArray<{ value: string }>> = T[number]["value"];
const values = <T extends ReadonlyArray<{ value: string }>>(items: T) => items.map((item) => item.value) as Values<T>[];

const parsers = {
  app: parseAsString,
  tab: parseAsStringLiteral(values(COMMERCE_TABS)).withDefault("overview"),
  view: parseAsStringLiteral(values(FINANCE_VIEWS)).withDefault("statements"),
  /** 预设键，或 2026-01-01_2026-01-31 */
  range: parseAsString.withDefault("30d"),
  compare: parseAsStringLiteral(["previous", "year"] as const).withDefault("previous"),
  by: parseAsStringLiteral(["auto", "day", "week", "month"] as const).withDefault("auto"),
  currency: parseAsString,
  /** 列表页第一次打开时的筛选，工作台「待处理」与概览的下钻都用这两项 */
  status: parseAsString,
  q: parseAsString
};

export function useCommerceState() {
  return useQueryStates(parsers, { history: "replace", clearOnDefault: true });
}

export type CommerceState = ReturnType<typeof useCommerceState>[0];
export type SetCommerceState = ReturnType<typeof useCommerceState>[1];

/** 从概览或对账跳进某张列表，带上初始筛选 */
export type OpenLedger = (tab: "orders" | "refunds" | "wallet", filter?: { status?: string; q?: string }) => void;

// ── 时间范围 ──

const pad = (value: number) => String(value).padStart(2, "0");
export const dayText = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;

export const browserTimeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "Asia/Shanghai";

function daysAgo(days: number) {
  const date = new Date();
  date.setDate(date.getDate() - days);
  return date;
}

export const RANGE_PRESETS: Array<{ key: string; label: string; range: () => [Date, Date] }> = [
  { key: "7d", label: "近 7 天", range: () => [daysAgo(6), new Date()] },
  { key: "30d", label: "近 30 天", range: () => [daysAgo(29), new Date()] },
  { key: "90d", label: "近 90 天", range: () => [daysAgo(89), new Date()] },
  {
    key: "month",
    label: "本月",
    range: () => {
      const now = new Date();
      return [new Date(now.getFullYear(), now.getMonth(), 1), now];
    }
  },
  {
    key: "lastMonth",
    label: "上月",
    range: () => {
      const now = new Date();
      return [new Date(now.getFullYear(), now.getMonth() - 1, 1), new Date(now.getFullYear(), now.getMonth(), 0)];
    }
  },
  {
    key: "quarter",
    label: "本季度",
    range: () => {
      const now = new Date();
      return [new Date(now.getFullYear(), Math.floor(now.getMonth() / 3) * 3, 1), now];
    }
  },
  { key: "ytd", label: "今年", range: () => [new Date(new Date().getFullYear(), 0, 1), new Date()] },
  { key: "365d", label: "近一年", range: () => [daysAgo(364), new Date()] }
];

const CUSTOM_RANGE = /^(\d{4}-\d{2}-\d{2})_(\d{4}-\d{2}-\d{2})$/;

/** 报表最多覆盖 366 天；地址栏里写坏的值退回近 30 天 */
export function resolveRange(value: string): { start: string; end: string; label: string; preset?: string } {
  const custom = CUSTOM_RANGE.exec(value);
  if (custom && custom[1]! <= custom[2]!) {
    return { start: custom[1]!, end: custom[2]!, label: `${custom[1]} 至 ${custom[2]}` };
  }
  const preset = RANGE_PRESETS.find((item) => item.key === value) ?? RANGE_PRESETS[1]!;
  const [from, to] = preset.range();
  return { start: dayText(from), end: dayText(to), label: preset.label, preset: preset.key };
}

export function financeQueryOf(state: CommerceState): FinanceQuery {
  const { start, end } = resolveRange(state.range);
  return {
    start,
    end,
    tz: browserTimeZone(),
    compare: state.compare,
    granularity: state.by === "auto" ? undefined : state.by,
    currency: state.currency ?? undefined
  };
}
