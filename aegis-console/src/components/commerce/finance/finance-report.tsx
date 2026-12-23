"use client";

import { formatMoney, formatPercent, sumMoney, compactMoney } from "@/components/commerce/commerce-format";
import { FINANCE_VIEWS, type CommerceState, type OpenLedger, type SetCommerceState } from "@/components/commerce/commerce-state";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { FinanceBreakdown, FinanceReport, FinanceStatement } from "@/lib/api/finance";
import { cn } from "@/lib/utils";
import { ForecastChart, HistogramChart, LineArea, PayHeatmap, TrendPanel } from "./finance-charts";
import { Blank, Delta, Panel, RankChart, StatStrip, bucketLabel, categoryColor, formatCount } from "./finance-kit";
import { DataTable, Dash, TopPayers } from "./finance-tables";

export function FinanceReportViews({
  report,
  state,
  setState,
  openLedger
}: {
  report: FinanceReport;
  state: CommerceState;
  setState: SetCommerceState;
  openLedger: OpenLedger;
}) {
  return (
    <div className="grid gap-4 lg:grid-cols-[9.5rem_minmax(0,1fr)]">
      <nav aria-label="报表" className="-mx-1 flex gap-1 overflow-x-auto px-1 lg:sticky lg:top-4 lg:mx-0 lg:flex-col lg:self-start lg:px-0">
        {FINANCE_VIEWS.map((view) => {
          const on = view.value === state.view;
          return (
            <button
              key={view.value}
              type="button"
              aria-current={on ? "page" : undefined}
              onClick={() => void setState({ view: view.value })}
              className={cn(
                "rounded-lg px-3 py-2 text-left text-sm whitespace-nowrap outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
                on ? "bg-foreground/[0.08] font-medium" : "text-muted-foreground hover:bg-foreground/[0.04] hover:text-foreground"
              )}
            >
              {view.label}
            </button>
          );
        })}
      </nav>
      <div className="flex min-w-0 flex-col gap-4">
        {state.view === "statements" ? <Statements report={report} /> : null}
        {state.view === "periods" ? <Periods report={report} /> : null}
        {state.view === "channels" ? <Channels report={report} /> : null}
        {state.view === "products" ? <Products report={report} /> : null}
        {state.view === "customers" ? <Customers report={report} openLedger={openLedger} /> : null}
        {state.view === "rhythm" ? <Rhythm report={report} /> : null}
        {state.view === "wallet" ? <Wallet report={report} /> : null}
        {state.view === "forecast" ? <Forecast report={report} onSet={() => void setState({ tab: "wallet-config" })} /> : null}
      </div>
    </div>
  );
}

/* ── 收支表 ── */

function Statements({ report }: { report: FinanceReport }) {
  return (
    <>
      {report.statements.map((statement) => (
        <StatementTable key={statement.key} statement={statement} yoy={report.compare === "year"} />
      ))}
    </>
  );
}

function StatementTable({ statement, yoy }: { statement: FinanceStatement; yoy: boolean }) {
  return (
    <Panel title={statement.title} flush>
      <div className="border-t">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              {["项目", "本期", "对比期", yoy ? "同比" : "环比", "占比"].map((label, i) => (
                <TableHead key={label} className={cn("h-10 text-xs font-medium text-muted-foreground first:pl-5 last:pr-5", i > 0 && "text-right")}>
                  {label}
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {statement.lines.map((line) => {
              const item = line.kind === "item";
              const negative = line.current.startsWith("-") || line.previous.startsWith("-");
              return (
                <TableRow
                  key={line.key}
                  className={cn(
                    line.kind === "subtotal" && "border-t border-t-foreground/25 font-medium",
                    line.kind === "total" && "border-t-2 border-t-foreground/70 bg-muted/60 text-base font-semibold hover:bg-muted/60"
                  )}
                >
                  <TableCell className={cn("py-2.5 pl-5 whitespace-nowrap", item && "pl-9 text-foreground/85")}>{line.label}</TableCell>
                  <TableCell className="py-2.5 text-right tabular-nums">
                    <Dash value={line.current} />
                  </TableCell>
                  <TableCell className="py-2.5 text-right text-muted-foreground tabular-nums">
                    <Dash value={line.previous} />
                  </TableCell>
                  <TableCell className="py-2.5 text-right">
                    <Delta change={line.change} inverse={item && negative} className={line.kind === "total" ? "text-sm" : undefined} />
                  </TableCell>
                  <TableCell className="py-2.5 pr-5 text-right text-muted-foreground tabular-nums">{formatPercent(line.share ?? null)}</TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>
    </Panel>
  );
}

/* ── 趋势明细 ── */

function Periods({ report }: { report: FinanceReport }) {
  const by = report.window.granularity;
  const rows = report.periods;
  const total = (key: "collected" | "refunds" | "fees" | "tax" | "net" | "discount" | "previousNet") => formatMoney(sumMoney(rows.map((row) => row[key])));
  return (
    <>
      <Panel title="趋势">
        <TrendPanel periods={rows} granularity={by} />
      </Panel>
      <Panel title="累计净收入">
        <LineArea
          label="累计净收入"
          rows={rows.map((row) => ({ label: bucketLabel(row.bucket, by), full: bucketLabel(row.bucket, by, true), raw: row.cumulative }))}
          height={200}
        />
      </Panel>
      <Panel title="明细" flush>
        <DataTable
          rows={[...rows].reverse()}
          rowKey={(row) => row.bucket}
          maxHeight={560}
          columns={[
            { key: "bucket", label: "日期", text: true, cell: (row) => <span className="tabular-nums">{bucketLabel(row.bucket, by, true)}</span>, foot: "合计" },
            { key: "orders", label: "订单", cell: (row) => formatCount(row.orders), foot: formatCount(rows.reduce((sum, row) => sum + row.orders, 0)) },
            { key: "payers", label: "付费用户", cell: (row) => formatCount(row.payers), foot: "" },
            { key: "collected", label: "收款", cell: (row) => <Dash value={row.collected} />, foot: total("collected") },
            { key: "refunds", label: "退款", cell: (row) => <Dash value={row.refunds} />, foot: total("refunds") },
            { key: "fees", label: "手续费", cell: (row) => <Dash value={row.fees} />, foot: total("fees") },
            { key: "tax", label: "税费", cell: (row) => <Dash value={row.tax} />, foot: total("tax") },
            { key: "net", label: "净收入", cell: (row) => <span className="font-medium"><Dash value={row.net} /></span>, foot: total("net") },
            { key: "discount", label: "优惠", cell: (row) => <Dash value={row.discount} />, foot: total("discount") },
            { key: "previous", label: "对比期净收入", cell: (row) => <span className="text-muted-foreground"><Dash value={row.previousNet} /></span>, foot: total("previousNet") }
          ]}
        />
      </Panel>
    </>
  );
}

/* ── 渠道 ── */

function seconds(value: number) {
  if (value <= 0) return "–";
  if (value < 60) return `${value} 秒`;
  return `${Math.floor(value / 60)} 分 ${value % 60} 秒`;
}

function Channels({ report }: { report: FinanceReport }) {
  const rows = report.channels;
  return (
    <>
      <Panel title="渠道收款">
        <RankChart items={rows.map((row, i) => ({ key: row.method, label: row.name, value: row.collected, share: row.share, color: categoryColor(i) }))} />
      </Panel>
      <Panel title="渠道明细" flush>
        <DataTable
          rows={rows}
          rowKey={(row) => row.method}
          columns={[
            { key: "name", label: "渠道", text: true, cell: (row) => <span className="font-medium">{row.name}</span>, foot: "合计" },
            { key: "orders", label: "订单", cell: (row) => formatCount(row.orders), foot: formatCount(rows.reduce((sum, row) => sum + row.orders, 0)) },
            { key: "payers", label: "付费用户", cell: (row) => formatCount(row.payers), foot: "" },
            { key: "collected", label: "收款", cell: (row) => formatMoney(row.collected), foot: formatMoney(sumMoney(rows.map((row) => row.collected))) },
            { key: "change", label: "变化", cell: (row) => <Delta change={row.change} previous={formatMoney(row.previous)} />, foot: "" },
            { key: "refunds", label: "退款", cell: (row) => <Dash value={row.refunds} />, foot: formatMoney(sumMoney(rows.map((row) => row.refunds))) },
            { key: "refundRate", label: "退款率", cell: (row) => formatPercent(row.refundRate ?? null), foot: "" },
            { key: "fees", label: "手续费", cell: (row) => <Dash value={row.fees} />, foot: formatMoney(sumMoney(rows.map((row) => row.fees))) },
            { key: "net", label: "净额", cell: (row) => <span className="font-medium">{formatMoney(row.net)}</span>, foot: formatMoney(sumMoney(rows.map((row) => row.net))) },
            { key: "success", label: "支付成功率", cell: (row) => formatPercent(row.successRate ?? null), foot: "" },
            { key: "pay", label: "付款耗时", cell: (row) => seconds(row.paySeconds), foot: "" }
          ]}
        />
      </Panel>
    </>
  );
}

/* ── 商品与优惠 ── */

function breakdownColumns(rows: FinanceBreakdown[], label: string) {
  return [
    { key: "label", label, text: true, cell: (row: FinanceBreakdown) => <span className="font-medium">{row.label}</span>, foot: "合计" },
    { key: "orders", label: "订单", cell: (row: FinanceBreakdown) => formatCount(row.orders), foot: formatCount(rows.reduce((sum, row) => sum + row.orders, 0)) },
    { key: "payers", label: "付费用户", cell: (row: FinanceBreakdown) => formatCount(row.payers), foot: "" },
    { key: "amount", label: "收款", cell: (row: FinanceBreakdown) => formatMoney(row.amount), foot: formatMoney(sumMoney(rows.map((row) => row.amount))) },
    { key: "refunds", label: "退款", cell: (row: FinanceBreakdown) => <Dash value={row.refunds} />, foot: formatMoney(sumMoney(rows.map((row) => row.refunds))) },
    { key: "net", label: "净额", cell: (row: FinanceBreakdown) => <span className="font-medium">{formatMoney(row.net)}</span>, foot: formatMoney(sumMoney(rows.map((row) => row.net))) },
    { key: "share", label: "占比", cell: (row: FinanceBreakdown) => formatPercent(row.share ?? null), foot: "" },
    { key: "refundRate", label: "退款率", cell: (row: FinanceBreakdown) => formatPercent(row.refundRate ?? null), foot: "" }
  ];
}

function Products({ report }: { report: FinanceReport }) {
  return (
    <>
      <Panel title="按用途" flush>
        <DataTable rows={report.purposes} rowKey={(row) => row.key} columns={breakdownColumns(report.purposes, "用途")} />
      </Panel>
      <Panel title="商品收款排行">
        <RankChart items={report.products.slice(0, 10).map((row) => ({ key: row.key, label: row.label, value: row.amount, share: row.share }))} />
      </Panel>
      <Panel title="商品明细" flush>
        <DataTable rows={report.products} rowKey={(row) => row.key} maxHeight={480} columns={breakdownColumns(report.products, "商品")} />
      </Panel>
      <Panel title="优惠效果" flush>
        <DataTable
          rows={report.promotions}
          rowKey={(row) => `${row.kind}:${row.name}`}
          empty="暂无优惠"
          columns={[
            { key: "name", label: "名称", text: true, cell: (row) => <span className="font-medium">{row.name}</span> },
            { key: "kind", label: "类型", text: true, cell: (row) => (row.kind === "coupon" ? "优惠券" : "活动") },
            { key: "orders", label: "订单", cell: (row) => formatCount(row.orders) },
            { key: "discount", label: "让利", cell: (row) => formatMoney(row.discount) },
            { key: "amount", label: "带来收款", cell: (row) => formatMoney(row.amount) },
            { key: "leverage", label: "每让利 1 元收款", cell: (row) => row.leverage?.toFixed(2) ?? "–" }
          ]}
        />
      </Panel>
    </>
  );
}

/* ── 付费用户 ── */

function Customers({ report, openLedger }: { report: FinanceReport; openLedger: OpenLedger }) {
  const { customers, money, numbers } = report;
  return (
    <>
      <StatStrip
        items={[
          { key: "payers", label: "付费用户", value: formatCount(numbers.payers.value), change: numbers.payers.change, previous: formatCount(numbers.payers.previous) },
          { key: "new", label: "首次付费", value: formatCount(customers.newPayers), extra: formatMoney(customers.newAmount) },
          { key: "back", label: "再次付费", value: formatCount(customers.returningPayers), extra: formatMoney(customers.returningAmount) },
          { key: "arppu", label: "人均付费", value: formatMoney(money.arppu.value), change: money.arppu.change, previous: formatMoney(money.arppu.previous) }
        ]}
      />
      <div className="grid gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <Panel title="用户分层" flush>
          <DataTable
            rows={customers.segments}
            rowKey={(row) => row.key}
            columns={[
              { key: "label", label: "分层", text: true, cell: (row) => <span className="font-medium">{row.label}</span> },
              { key: "users", label: "用户", cell: (row) => formatCount(row.users) },
              { key: "orders", label: "订单", cell: (row) => formatCount(row.orders) },
              { key: "amount", label: "收款", cell: (row) => formatMoney(row.amount) },
              { key: "share", label: "占比", cell: (row) => formatPercent(row.share ?? null) }
            ]}
          />
        </Panel>
        <Panel title="收款集中度" flush>
          <DataTable
            rows={customers.concentration}
            rowKey={(row) => row.topShare}
            columns={[
              { key: "top", label: "付费最多的", text: true, cell: (row) => `前 ${formatPercent(row.topShare, 0)}` },
              { key: "users", label: "用户", cell: (row) => formatCount(row.users) },
              { key: "share", label: "贡献收款", cell: (row) => <span className="font-medium">{formatPercent(row.share)}</span> }
            ]}
          />
        </Panel>
      </div>
      <Panel title="付费排行" flush>
        <TopPayers rows={customers.top} maxHeight={560} onPick={(row) => openLedger("orders", { q: row.account })} />
      </Panel>
    </>
  );
}

/* ── 时段与金额 ── */

function Rhythm({ report }: { report: FinanceReport }) {
  const stat = (key: string) => formatMoney((report.amounts[key] ?? 0).toFixed(2));
  return (
    <>
      <Panel title="付款时段">
        <PayHeatmap heatmap={report.heatmap} />
      </Panel>
      <StatStrip
        items={[
          { key: "mean", label: "平均每笔", value: stat("mean") },
          { key: "p50", label: "中位数", value: stat("p50") },
          { key: "p90", label: "九成不超过", value: stat("p90") },
          { key: "max", label: "最大一笔", value: stat("max") }
        ]}
      />
      <Panel title="单笔金额分布">
        <HistogramChart bins={report.histogram} />
      </Panel>
    </>
  );
}

/* ── 余额 ── */

function Wallet({ report }: { report: FinanceReport }) {
  const { wallet, window } = report;
  if (!report.walletIncluded) {
    return (
      <Panel title="用户余额变动">
        <Blank>用户余额为 {wallet.currency}，请切换币种查看</Blank>
      </Panel>
    );
  }
  const rows = [
    { ...wallet.opening, type: "opening", label: "期初余额" },
    ...wallet.rows,
    { ...wallet.closing, type: "closing", label: "期末余额" }
  ];
  return (
    <>
      <Panel title={`用户余额（${wallet.currency}）`} action={<span className="text-xs text-muted-foreground tabular-nums">{formatCount(wallet.users)} 人有变动</span>}>
        <LineArea
          label="用户余额"
          rows={wallet.trend.map((raw, i) => {
            const bucket = window.buckets[i] ?? "";
            return { label: bucketLabel(bucket, window.granularity), full: bucketLabel(bucket, window.granularity, true), raw };
          })}
        />
      </Panel>
      <Panel title="变动明细" flush>
        <DataTable
          rows={rows}
          rowKey={(row) => row.type}
          columns={[
            {
              key: "label",
              label: "项目",
              text: true,
              cell: (row) => <span className={cn((row.type === "opening" || row.type === "closing") && "font-semibold")}>{row.label}</span>
            },
            { key: "count", label: "笔数", cell: (row) => (row.count ? formatCount(row.count) : "") },
            { key: "cash", label: "本金", cell: (row) => <Dash value={row.cash} /> },
            { key: "bonus", label: "赠送", cell: (row) => <Dash value={row.bonus} /> },
            { key: "total", label: "合计", cell: (row) => <span className="font-medium"><Dash value={row.total} /></span> }
          ]}
        />
      </Panel>
    </>
  );
}

/* ── 预测与目标 ── */

function Forecast({ report, onSet }: { report: FinanceReport; onSet: () => void }) {
  const { forecast, target } = report;
  return (
    <>
      {target ? (
        <StatStrip
          items={[
            { key: "target", label: `${Number(target.month.slice(5))} 月目标`, value: formatMoney(target.target), extra: `已完成 ${formatPercent(target.progress)}` },
            { key: "achieved", label: "已完成", value: formatMoney(target.achieved) },
            { key: "projected", label: "预计月末", value: formatMoney(target.projected) },
            { key: "daily", label: "每日还需", value: formatMoney(target.dailyNeeded), extra: `剩 ${target.daysLeft} 天` }
          ]}
        />
      ) : (
        <Panel title="月度目标">
          <button type="button" onClick={onSet} className="text-sm font-medium underline-offset-4 hover:underline">
            设置目标
          </button>
        </Panel>
      )}
      <Panel
        title="净收入预测"
        action={
          forecast ? (
            <span className="text-xs text-muted-foreground tabular-nums">
              {forecast.horizon} 天合计 {formatMoney(forecast.total)}（{compactMoney(Number(forecast.low))} – {compactMoney(Number(forecast.high))}）
              {forecast.error !== undefined ? `，近 7 天误差 ${formatPercent(forecast.error)}` : null}
            </span>
          ) : null
        }
      >
        {forecast ? <ForecastChart report={report} forecast={forecast} height={300} /> : <Blank>数据不足，暂无预测</Blank>}
      </Panel>
      {forecast ? (
        <Panel title="逐日预测" flush>
          <DataTable
            rows={forecast.points}
            rowKey={(row) => row.date}
            maxHeight={420}
            columns={[
              { key: "date", label: "日期", text: true, cell: (row) => <span className="tabular-nums">{row.date}</span>, foot: "合计" },
              { key: "value", label: "预测净收入", cell: (row) => <span className="font-medium">{formatMoney(row.value)}</span>, foot: formatMoney(forecast.total) },
              { key: "low", label: "下限", cell: (row) => formatMoney(row.low), foot: formatMoney(forecast.low) },
              { key: "high", label: "上限", cell: (row) => formatMoney(row.high), foot: formatMoney(forecast.high) }
            ]}
          />
        </Panel>
      ) : null}
    </>
  );
}
