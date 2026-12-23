"use client";

import { AlertTriangle, CheckCircle2, ChevronRight, TrendingDown, TrendingUp } from "lucide-react";
import { PolarAngleAxis, RadialBar, RadialBarChart } from "recharts";
import { buildChartConfig } from "@/components/commerce/commerce-charts";
import { formatMoney, formatPercent } from "@/components/commerce/commerce-format";
import type { OpenLedger, SetCommerceState } from "@/components/commerce/commerce-state";
import { ChartContainer } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import type { FinanceInsight, FinanceReport, FinanceTarget } from "@/lib/api/finance";
import { useFinanceReconciliationQuery } from "@/lib/finance-hooks";
import { cn } from "@/lib/utils";
import { ForecastChart, PayHeatmap, TrendPanel, WaterfallChart } from "./finance-charts";
import { BigMoney, Blank, Delta, FINANCE_COLORS, Panel, RankChart, StatStrip, bucketLabel, categoryColor, formatCount, type Stat } from "./finance-kit";
import { TopPayers } from "./finance-tables";

const RECONCILE_DAYS = 90;

export function FinanceOverview({
  appKey,
  report,
  setState,
  openLedger
}: {
  appKey: string;
  report: FinanceReport;
  setState: SetCommerceState;
  openLedger: OpenLedger;
}) {
  const { money, numbers, window } = report;
  const openView = (view: "channels" | "products" | "customers" | "rhythm" | "forecast" | "statements") =>
    void setState({ tab: "finance", view });

  const stats: Stat[] = [
    {
      key: "collected",
      label: "收款",
      value: formatMoney(money.collected.value),
      change: money.collected.change,
      previous: formatMoney(money.collected.previous),
      extra: `${formatCount(numbers.orders.value)} 笔`,
      onClick: () => openLedger("orders", { status: "paid" })
    },
    {
      key: "refunds",
      label: "退款",
      value: formatMoney(money.refunds.value),
      change: money.refunds.change,
      previous: formatMoney(money.refunds.previous),
      inverse: true,
      extra: `退款率 ${formatPercent(numbers.refundRate.value)}`,
      onClick: () => openLedger("refunds")
    },
    {
      key: "avg",
      label: "客单价",
      value: formatMoney(money.avgOrder.value),
      change: money.avgOrder.change,
      previous: formatMoney(money.avgOrder.previous)
    },
    {
      key: "wallet",
      label: "用户余额",
      value: report.walletIncluded ? formatMoney(money.walletBalance.value) : "—",
      change: report.walletIncluded ? money.walletBalance.change : undefined,
      previous: formatMoney(money.walletBalance.previous),
      neutral: true,
      onClick: () => openLedger("wallet")
    },
    {
      key: "payers",
      label: "付费用户",
      value: formatCount(numbers.payers.value),
      change: numbers.payers.change,
      previous: formatCount(numbers.payers.previous),
      extra: `新 ${formatCount(numbers.newPayers.value)}`,
      onClick: () => openView("customers")
    },
    {
      key: "repeat",
      label: "复购率",
      value: formatPercent(numbers.repeatRate.value),
      change: numbers.repeatRate.change,
      previous: formatPercent(numbers.repeatRate.previous ?? null)
    },
    {
      key: "success",
      label: "支付成功率",
      value: formatPercent(numbers.successRate.value),
      change: numbers.successRate.change,
      previous: formatPercent(numbers.successRate.previous ?? null),
      onClick: () => openView("channels")
    },
    {
      key: "discount",
      label: "优惠让利",
      value: formatMoney(money.discount.value),
      change: money.discount.change,
      previous: formatMoney(money.discount.previous),
      neutral: true,
      onClick: () => openView("products")
    }
  ];

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Panel bodyClassName="pt-5">
          <div className="mb-5 flex flex-wrap items-end justify-between gap-x-8 gap-y-3">
            <div>
              <p className="text-sm text-muted-foreground">净收入（{report.currency}）</p>
              <p className="mt-1 flex items-baseline gap-3">
                <BigMoney value={money.net.value} className="text-4xl sm:text-5xl" />
                <Delta change={money.net.change} previous={formatMoney(money.net.previous)} className="text-sm" />
              </p>
            </div>
            <dl className="flex gap-6 text-sm">
              <Fact label="净利率" value={formatPercent(numbers.netMargin.value)} />
              <Fact label="确认收入" value={formatMoney(money.recognized.value)} />
              <Fact label="人均付费" value={formatMoney(money.arppu.value)} />
            </dl>
          </div>
          <TrendPanel periods={report.periods} granularity={window.granularity} height={248} />
        </Panel>
        <div className="grid content-start gap-4 sm:grid-cols-2 xl:grid-cols-1 xl:content-stretch xl:grid-rows-[auto_1fr]">
          <TargetPanel target={report.target} onSet={() => void setState({ tab: "wallet-config" })} />
          <ReconcilePanel appKey={appKey} onOpen={() => void setState({ tab: "reconcile" })} />
        </div>
      </div>

      <StatStrip items={stats} />

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel title="收款到净收入" action={<More onClick={() => openView("statements")} />}>
          <WaterfallChart report={report} />
        </Panel>
        <Panel title="支付渠道" action={<More onClick={() => openView("channels")} />}>
          <RankChart
            minHeight={220}
            items={report.channels.slice(0, 6).map((item) => ({ key: item.method, label: item.name, value: item.collected, share: item.share }))}
          />
        </Panel>
        <Panel title="收款构成" action={<More onClick={() => openView("products")} />}>
          <RankChart
            items={report.purposes.map((item, i) => ({ key: item.key, label: item.label, value: item.amount, share: item.share, color: categoryColor(i) }))}
          />
        </Panel>
        <Panel title="值得注意">
          <Insights report={report} />
        </Panel>
        <Panel title="付款时段" action={<More onClick={() => openView("rhythm")} />}>
          <PayHeatmap heatmap={report.heatmap} />
        </Panel>
        <Panel
          title="未来净收入"
          action={
            report.forecast ? (
              <span className="text-xs text-muted-foreground tabular-nums">
                {report.forecast.horizon} 天合计 {formatMoney(report.forecast.total)}
              </span>
            ) : null
          }
        >
          {report.forecast ? <ForecastChart report={report} forecast={report.forecast} height={220} /> : <Blank>数据不足，暂无预测</Blank>}
        </Panel>
      </div>

      <Panel title="付费最多的用户" flush action={<More onClick={() => openView("customers")} />}>
        <TopPayers rows={report.customers.top.slice(0, 8)} onPick={(row) => openLedger("orders", { q: row.account })} />
      </Panel>
    </div>
  );
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 font-medium tabular-nums">{value}</dd>
    </div>
  );
}

function More({ onClick }: { onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="-mr-1.5 inline-flex items-center rounded-md px-1.5 py-1 text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
    >
      详情
      <ChevronRight className="size-3.5" />
    </button>
  );
}

function TargetPanel({ target, onSet }: { target?: FinanceTarget; onSet: () => void }) {
  if (!target) {
    return (
      <Panel title="本月目标">
        <div className="flex flex-col items-start gap-3 py-2">
          <p className="text-sm text-muted-foreground">未设置</p>
          <button type="button" onClick={onSet} className="text-sm font-medium underline-offset-4 hover:underline">
            设置目标
          </button>
        </div>
      </Panel>
    );
  }
  const config = buildChartConfig([{ key: "progress", label: "完成", color: FINANCE_COLORS.income }]);
  return (
    <Panel title={`${Number(target.month.slice(5))} 月目标`}>
      <div className="flex items-center gap-4">
        <div className="relative size-24 shrink-0">
          <ChartContainer config={config} className="aspect-square size-24">
            <RadialBarChart data={[{ progress: Math.min(target.progress, 1) * 100 }]} startAngle={90} endAngle={-270} innerRadius={38} outerRadius={48}>
              <PolarAngleAxis type="number" domain={[0, 100]} tick={false} axisLine={false} />
              <RadialBar dataKey="progress" fill="var(--color-progress)" background={{ fill: "var(--muted)" }} cornerRadius={5} isAnimationActive={false} />
            </RadialBarChart>
          </ChartContainer>
          <span className="absolute inset-0 flex items-center justify-center text-base font-semibold tabular-nums">
            {formatPercent(target.progress, 0)}
          </span>
        </div>
        <dl className="min-w-0 flex-1 space-y-1.5 text-xs">
          <Row label="目标" value={formatMoney(target.target)} />
          <Row label="已完成" value={formatMoney(target.achieved)} />
          <Row label="预计月末" value={formatMoney(target.projected)} />
          {target.progress < 1 && target.daysLeft > 0 ? <Row label="每日还需" value={formatMoney(target.dailyNeeded)} /> : null}
        </dl>
      </div>
    </Panel>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between gap-2">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="truncate font-medium tabular-nums">{value}</dd>
    </div>
  );
}

function ReconcilePanel({ appKey, onOpen }: { appKey: string; onOpen: () => void }) {
  const query = useFinanceReconciliationQuery(appKey, RECONCILE_DAYS);
  const issues = (query.data?.checks ?? []).filter((check) => check.count > 0);
  return (
    <Panel title="对账" action={<More onClick={onOpen} />}>
      {query.isPending ? (
        <div className="space-y-3">
          <Skeleton className="h-5 w-full" />
          <Skeleton className="h-5 w-full" />
          <Skeleton className="h-5 w-3/4" />
        </div>
      ) : query.isError ? (
        <p className="py-4 text-sm text-muted-foreground">对账结果加载失败</p>
      ) : issues.length === 0 ? (
        <p className="flex items-center gap-2 py-4 text-sm">
          <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
          全部正常
        </p>
      ) : (
        <ul className="space-y-2.5 text-sm">
          {issues.slice(0, 5).map((check) => (
            <li key={check.key} className="flex items-center gap-2">
              <AlertTriangle
                className={cn("size-3.5 shrink-0", check.severity === "error" ? "text-rose-600 dark:text-rose-400" : "text-amber-600 dark:text-amber-400")}
              />
              <span className="min-w-0 flex-1 truncate">{check.label}</span>
              <span className="font-medium tabular-nums">{formatCount(check.count)}</span>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

const METRIC_LABELS: Record<string, string> = { net: "净收入", collected: "收款", refunds: "退款", orders: "订单" };
const INSIGHT_LABELS: Record<FinanceInsight["kind"], string> = { spike: "突增", drop: "骤降", growth: "持续上升", decline: "持续下降" };

function Insights({ report }: { report: FinanceReport }) {
  if (!report.insights.length) return <Blank>暂无异常</Blank>;
  return (
    <ul className="divide-y">
      {report.insights.slice(0, 6).map((item, index) => {
        const up = item.kind === "spike" || item.kind === "growth";
        const Icon = up ? TrendingUp : TrendingDown;
        const isMoney = item.metric !== "orders";
        const show = (value: number) => (isMoney ? formatMoney(value.toFixed(2)) : formatCount(value));
        const trend = item.kind === "growth" || item.kind === "decline";
        return (
          <li key={index} className="flex items-center gap-3 py-2.5 text-sm first:pt-0 last:pb-0">
            <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted">
              <Icon className="size-4" strokeWidth={1.75} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">
                {METRIC_LABELS[item.metric] ?? item.metric}
                {INSIGHT_LABELS[item.kind]}
              </span>
              {item.bucket ? (
                <span className="text-xs text-muted-foreground tabular-nums">{bucketLabel(item.bucket, report.window.granularity, true)}</span>
              ) : null}
            </span>
            <span className="text-right tabular-nums">
              <span className="block font-medium">{trend ? formatPercent(item.value) : show(item.value)}</span>
              {!trend && item.expected !== undefined ? <span className="text-xs text-muted-foreground">通常 {show(item.expected)}</span> : null}
            </span>
          </li>
        );
      })}
    </ul>
  );
}
