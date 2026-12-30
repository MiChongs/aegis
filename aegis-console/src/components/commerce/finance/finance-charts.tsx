"use client";

import { useMemo, useState } from "react";
import { Area, Bar, BarChart, CartesianGrid, ComposedChart, LabelList, Line, ReferenceLine, XAxis, YAxis } from "recharts";
import { buildChartConfig } from "@/components/commerce/commerce-charts";
import { compactMoney, formatMoney } from "@/components/commerce/commerce-format";
import { ChartColorScope, Swatch, moneyTooltipRow } from "@/components/commerce/overview/overview-shared";
import { Segmented } from "@/components/releases/release-shared";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import type { FinanceForecast, FinanceGranularity, FinancePeriod, FinanceReport } from "@/lib/api/finance";
import { cn } from "@/lib/utils";
import { Blank, FINANCE_COLORS, bucketLabel, formatCount, moneyNumber } from "./finance-kit";

type TrendKey = "net" | "collected" | "refunds" | "orders" | "payers";

const TRENDS: Array<{ value: TrendKey; label: string }> = [
  { value: "net", label: "净收入" },
  { value: "collected", label: "收款" },
  { value: "refunds", label: "退款" },
  { value: "orders", label: "订单" },
  { value: "payers", label: "付费用户" }
];

/** 一次只看一项：五项量级不同，放在一张图上谁都读不出来 */
export function TrendPanel({ periods, granularity, height = 260 }: { periods: FinancePeriod[]; granularity: FinanceGranularity; height?: number }) {
  const [metric, setMetric] = useState<TrendKey>("net");
  const money = metric !== "orders" && metric !== "payers";
  const label = TRENDS.find((item) => item.value === metric)!.label;
  const config = useMemo(
    () =>
      buildChartConfig([
        { key: "value", label, color: metric === "refunds" ? FINANCE_COLORS.outcome : FINANCE_COLORS.income },
        { key: "previous", label: "对比期", color: FINANCE_COLORS.previous }
      ]),
    [label, metric]
  );
  const rows = periods.map((period) => {
    const raw = period[metric];
    return {
      full: bucketLabel(period.bucket, granularity, true),
      label: bucketLabel(period.bucket, granularity),
      value: typeof raw === "string" ? moneyNumber(raw) : raw,
      valueRaw: raw,
      previous: moneyNumber(period.previousNet),
      previousRaw: period.previousNet
    };
  });

  return (
    <ChartColorScope config={config} className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="-mx-1 max-w-full overflow-x-auto px-1">
          <Segmented label="趋势指标" value={metric} onChange={setMetric} options={TRENDS} />
        </div>
        {metric === "net" ? (
          <div className="flex items-center gap-4 text-xs text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <Swatch colorKey="value" />
              本期
            </span>
            <span className="flex items-center gap-1.5">
              <Swatch colorKey="previous" shape="dash" />
              对比期
            </span>
          </div>
        ) : null}
      </div>
      <ChartContainer config={config} className="aspect-auto w-full" style={{ height }}>
        <ComposedChart data={rows} margin={{ left: 0, right: 4, top: 8, bottom: 0 }}>
          <CartesianGrid vertical={false} />
          <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={28} tickMargin={8} />
          <YAxis
            tickLine={false}
            axisLine={false}
            width={44}
            fontSize={11}
            tickCount={5}
            allowDecimals={money}
            tickFormatter={(value: number) => (money ? compactMoney(value) : formatCount(value))}
          />
          <ChartTooltip
            cursor={{ fill: "var(--muted)", opacity: 0.6 }}
            content={
              <ChartTooltipContent
                labelFormatter={(_, payload) => payload?.[0]?.payload?.full}
                formatter={
                  money
                    ? moneyTooltipRow(config)
                    : (value) => (
                        <div className="flex w-full items-center gap-4">
                          <span className="flex-1 text-muted-foreground">{label}</span>
                          <span className="font-medium tabular-nums">{formatCount(Number(value))}</span>
                        </div>
                      )
                }
              />
            }
          />
          <Bar dataKey="value" fill="var(--color-value)" radius={[4, 4, 0, 0]} maxBarSize={28} isAnimationActive={false} />
          {metric === "net" ? (
            <Line
              dataKey="previous"
              type="monotone"
              stroke="var(--color-previous)"
              strokeWidth={2}
              strokeDasharray="4 4"
              dot={false}
              activeDot={{ r: 4 }}
              isAnimationActive={false}
            />
          ) : null}
        </ComposedChart>
      </ChartContainer>
    </ChartColorScope>
  );
}

/** 收款一路减到净收入。柱子悬在上一步的末端，差多少一眼看得出来。 */
export function WaterfallChart({ report, height = 230 }: { report: FinanceReport; height?: number }) {
  const { collected, refunds, fees, tax, net } = report.money;
  const config = buildChartConfig([
    { key: "income", label: "进项", color: FINANCE_COLORS.income },
    { key: "outcome", label: "扣减", color: FINANCE_COLORS.outcome }
  ]);
  const steps = [
    { key: "refunds", label: "退款", raw: refunds.value },
    { key: "fees", label: "手续费", raw: fees.value },
    { key: "tax", label: "税费", raw: tax.value }
  ];
  let level = moneyNumber(collected.value);
  if (level === 0 && steps.every((step) => moneyNumber(step.raw) === 0)) return <Blank />;
  const rows = [
    { label: "收款", span: [0, level], spanRaw: collected.value, fill: "var(--color-income)" },
    ...steps.map((step) => {
      const next = level - moneyNumber(step.raw);
      const row = { label: step.label, span: [next, level], spanRaw: `-${step.raw}`, fill: "var(--color-outcome)" };
      level = next;
      return row;
    }),
    { label: "净收入", span: [0, moneyNumber(net.value)], spanRaw: net.value, fill: "var(--color-income)" }
  ];
  return (
    <ChartContainer config={config} className="aspect-auto w-full" style={{ height }}>
      <BarChart data={rows} margin={{ left: 0, right: 0, top: 22, bottom: 0 }}>
        <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={12} tickMargin={8} interval={0} />
        <YAxis hide domain={[(min: number) => Math.min(0, min), "dataMax"]} />
        <ReferenceLine y={0} stroke="var(--border)" />
        <ChartTooltip
          cursor={{ fill: "var(--muted)", opacity: 0.6 }}
          content={
            <ChartTooltipContent
              hideLabel
              formatter={(_value, _name, item) => (
                <div className="flex w-full items-center gap-4">
                  <span className="flex-1 text-muted-foreground">{item.payload.label}</span>
                  <span className="font-medium tabular-nums">{formatMoney(item.payload.spanRaw)}</span>
                </div>
              )}
            />
          }
        />
        <Bar dataKey="span" radius={4} maxBarSize={56} minPointSize={2} isAnimationActive={false}>
          <LabelList
            dataKey="spanRaw"
            position="top"
            offset={8}
            fontSize={12}
            fill="var(--foreground)"
            formatter={(value) => compactMoney(moneyNumber(String(value)))}
          />
        </Bar>
      </BarChart>
    </ChartContainer>
  );
}

/** 累计净收入 / 用户余额这类只增减一条线的走势 */
export function LineArea({
  rows,
  label,
  height = 240
}: {
  rows: Array<{ label: string; full: string; raw: string }>;
  label: string;
  height?: number;
}) {
  const config = buildChartConfig([{ key: "value", label, color: FINANCE_COLORS.income }]);
  if (!rows.length) return <Blank />;
  return (
    <ChartContainer config={config} className="aspect-auto w-full" style={{ height }}>
      <ComposedChart data={rows.map((row) => ({ ...row, value: moneyNumber(row.raw), valueRaw: row.raw }))} margin={{ left: 0, right: 8, top: 8, bottom: 0 }}>
        <CartesianGrid vertical={false} />
        <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={28} tickMargin={8} />
        <YAxis tickLine={false} axisLine={false} width={44} fontSize={11} tickCount={5} tickFormatter={compactMoney} />
        <ChartTooltip
          content={<ChartTooltipContent labelFormatter={(_, payload) => payload?.[0]?.payload?.full} formatter={moneyTooltipRow(config)} />}
        />
        <Area
          dataKey="value"
          type="monotone"
          stroke="var(--color-value)"
          strokeWidth={2}
          fill="var(--color-value)"
          fillOpacity={0.12}
          activeDot={{ r: 4 }}
          isAnimationActive={false}
        />
      </ComposedChart>
    </ChartContainer>
  );
}

/** 近两周实际 + 未来预测；浅色带是八成把握的区间 */
export function ForecastChart({ report, forecast, height = 240 }: { report: FinanceReport; forecast: FinanceForecast; height?: number }) {
  const config = buildChartConfig([
    { key: "actual", label: "实际净收入", color: FINANCE_COLORS.previous },
    { key: "value", label: "预测", color: FINANCE_COLORS.income },
    { key: "band", label: "80% 区间", color: FINANCE_COLORS.income }
  ]);
  const first = forecast.points[0]?.date ?? "";
  // 预测按天给，只有按天的报表才能接在前面；今天还没过完，从预测的第一天起不画实际
  const history =
    report.window.granularity === "day" ? report.periods.filter((period) => period.bucket < first).slice(-14) : [];
  const last = history.at(-1);
  const rows: Array<Record<string, unknown>> = [
    ...history.map((period) => ({
      full: period.bucket,
      label: period.bucket.slice(5),
      actual: moneyNumber(period.net),
      actualRaw: period.net,
      ...(period === last ? { value: moneyNumber(period.net), valueRaw: period.net } : {})
    })),
    ...forecast.points.map((point) => ({
      full: point.date,
      label: point.date.slice(5),
      value: moneyNumber(point.value),
      valueRaw: point.value,
      band: [moneyNumber(point.low), moneyNumber(point.high)],
      low: point.low,
      high: point.high
    }))
  ];
  return (
    <ChartColorScope config={config} className="space-y-3">
      <div className="flex flex-wrap items-center gap-4 text-xs text-muted-foreground">
        {history.length ? (
          <span className="flex items-center gap-1.5">
            <Swatch colorKey="actual" />
            实际
          </span>
        ) : null}
        <span className="flex items-center gap-1.5">
          <Swatch colorKey="value" />
          预测
        </span>
        <span className="flex items-center gap-1.5">
          <Swatch colorKey="band" className="opacity-25" />
          80% 区间
        </span>
      </div>
      <ChartContainer config={config} className="aspect-auto w-full" style={{ height }}>
        <ComposedChart data={rows} margin={{ left: 0, right: 8, top: 8, bottom: 0 }}>
          <CartesianGrid vertical={false} />
          <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={28} tickMargin={8} />
          <YAxis tickLine={false} axisLine={false} width={44} fontSize={11} tickCount={5} tickFormatter={compactMoney} />
          <ChartTooltip
            content={({ active, payload }) => {
              const row = payload?.[0]?.payload as Record<string, string | undefined> | undefined;
              if (!active || !row) return null;
              const raw = row.actualRaw ?? row.valueRaw;
              return (
                <div className="grid gap-1.5 rounded-lg border bg-popover px-2.5 py-1.5 text-xs shadow-md">
                  <span className="font-medium">{row.full}</span>
                  <span className="flex justify-between gap-4">
                    <span className="text-muted-foreground">{row.actualRaw ? "实际" : "预测"}</span>
                    <span className="font-medium tabular-nums">{formatMoney(raw)}</span>
                  </span>
                  {row.low ? (
                    <span className="flex justify-between gap-4">
                      <span className="text-muted-foreground">区间</span>
                      <span className="tabular-nums">
                        {formatMoney(row.low)} – {formatMoney(row.high)}
                      </span>
                    </span>
                  ) : null}
                </div>
              );
            }}
          />
          <Area dataKey="band" type="monotone" stroke="none" fill="var(--color-band)" fillOpacity={0.14} activeDot={false} isAnimationActive={false} />
          <Line dataKey="actual" type="monotone" stroke="var(--color-actual)" strokeWidth={2} dot={false} activeDot={{ r: 4 }} isAnimationActive={false} />
          <Line dataKey="value" type="monotone" stroke="var(--color-value)" strokeWidth={2} dot={false} activeDot={{ r: 4 }} isAnimationActive={false} />
        </ComposedChart>
      </ChartContainer>
    </ChartColorScope>
  );
}

export function HistogramChart({ bins, height = 240 }: { bins: FinanceReport["histogram"]; height?: number }) {
  const config = buildChartConfig([{ key: "count", label: "订单", color: FINANCE_COLORS.income }]);
  if (!bins.some((bin) => bin.count)) return <Blank />;
  return (
    <ChartContainer config={config} className="aspect-auto w-full" style={{ height }}>
      <BarChart data={bins} margin={{ left: 0, right: 0, top: 22, bottom: 0 }}>
        <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} tickMargin={8} />
        <YAxis hide />
        <ChartTooltip cursor={{ fill: "var(--muted)", opacity: 0.6 }} content={<ChartTooltipContent />} />
        <Bar dataKey="count" fill="var(--color-count)" radius={[4, 4, 0, 0]} maxBarSize={48} isAnimationActive={false}>
          <LabelList dataKey="count" position="top" offset={8} fontSize={12} fill="var(--foreground)" formatter={(v) => (Number(v) ? formatCount(Number(v)) : "")} />
        </Bar>
      </BarChart>
    </ChartContainer>
  );
}

const WEEKDAYS = ["周一", "周二", "周三", "周四", "周五", "周六", "周日"];

/** 一周七天 × 24 小时的付款笔数。单一色相由浅到深，读的是「什么时候最忙」。 */
export function PayHeatmap({ heatmap }: { heatmap: FinanceReport["heatmap"] }) {
  const [active, setActive] = useState<{ day: number; hour: number } | null>(null);
  const config = buildChartConfig([{ key: "cell", label: "付款", color: FINANCE_COLORS.income }]);
  if (!heatmap.total) return <Blank />;
  const shown = active ? heatmap.cells[active.day]?.[active.hour] ?? 0 : null;
  return (
    <ChartColorScope config={config} className="space-y-3">
      <div className="overflow-x-auto">
        <table className="w-full min-w-[560px] table-fixed border-separate border-spacing-0.5 text-[11px] text-muted-foreground tabular-nums" onMouseLeave={() => setActive(null)}>
          <caption className="sr-only">各时段付款笔数</caption>
          <thead>
            <tr>
              <td className="w-10" />
              {Array.from({ length: 24 }, (_, hour) => (
                <th key={hour} scope="col" className="relative h-5 font-normal">
                  <span className={cn(hour % 3 !== 0 && "sr-only")}>{hour}</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {heatmap.cells.map((row, day) => (
              <tr key={day}>
                <th scope="row" className="pr-1 text-left font-normal whitespace-nowrap">
                  {WEEKDAYS[day]}
                </th>
                {row.map((count, hour) => (
                  <td
                    key={hour}
                    onMouseEnter={() => setActive({ day, hour })}
                    className={cn("h-7 rounded-[4px]", active?.day === day && active.hour === hour && "outline-2 outline-foreground")}
                    style={{
                      background: count
                        ? `color-mix(in oklab, var(--color-cell) ${Math.round(14 + (count / heatmap.max) * 86)}%, var(--card))`
                        : "var(--muted)"
                    }}
                  >
                    <span className="sr-only">{count}</span>
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground tabular-nums">
        <span>
          {active ? `${WEEKDAYS[active.day]} ${active.hour}:00–${active.hour + 1}:00，${formatCount(shown)} 笔` : `共 ${formatCount(heatmap.total)} 笔`}
        </span>
        <span className="flex items-center gap-1">
          少
          {[14, 40, 70, 100].map((level) => (
            <span key={level} className="size-3 rounded-[3px]" style={{ background: `color-mix(in oklab, var(--color-cell) ${level}%, var(--card))` }} />
          ))}
          多
        </span>
      </div>
    </ChartColorScope>
  );
}
