"use client";

import { useRef, useState, type DragEvent } from "react";
import { AlertTriangle, CheckCircle2, ChevronDown, CircleX, Download, FileSpreadsheet, Loader2, Upload } from "lucide-react";
import { toast } from "sonner";
import { formatMoney } from "@/components/commerce/commerce-format";
import { CommerceRangePicker, commerceRangePreset, type CommerceRange } from "@/components/commerce/commerce-range-picker";
import { browserTimeZone, type OpenLedger } from "@/components/commerce/commerce-state";
import { CodeText, TimeText } from "@/components/commerce/ledger/ledger-frame";
import { MethodSelect, RefreshButton } from "@/components/payment/payment-list-parts";
import { formatOrderTime } from "@/components/payment/payment-order-meta";
import { Segmented, errorText } from "@/components/releases/release-shared";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { FinanceCheck, FinanceMatch, FinanceStatementRow, FinanceStatementUpload } from "@/lib/api/finance";
import {
  useDownloadStatementMutation,
  useFinanceReconciliationQuery,
  useFinanceSettingsQuery,
  useMatchStatementMutation
} from "@/lib/finance-hooks";
import { cn } from "@/lib/utils";
import { Panel, StatStrip, formatCount } from "./finance-kit";
import { DataTable } from "./finance-tables";

export function ReconcilePanel({ appKey, canExport, openLedger }: { appKey: string; canExport: boolean; openLedger: OpenLedger }) {
  return (
    <div className="flex flex-col gap-4">
      <SelfCheck appKey={appKey} openLedger={openLedger} />
      {canExport ? <StatementCheck appKey={appKey} openLedger={openLedger} /> : null}
    </div>
  );
}

/* ── 平台自查 ── */

/** 能在列表里直接筛出来的检查项 */
const CHECK_LINKS: Record<string, { tab: "orders" | "refunds"; status: string }> = {
  unfulfilled: { tab: "orders", status: "unfulfilled" },
  review: { tab: "orders", status: "review" },
  refund_failed: { tab: "refunds", status: "failed" },
  refund_stuck: { tab: "refunds", status: "processing" }
};

function SelfCheck({ appKey, openLedger }: { appKey: string; openLedger: OpenLedger }) {
  const [days, setDays] = useState(90);
  const query = useFinanceReconciliationQuery(appKey, days);
  const checks = query.data?.checks ?? [];
  // 有问题的排前面，错误先于提醒；服务端给的顺序作为同级内的次序
  const weight = (check: FinanceCheck) => (check.count === 0 ? 2 : check.severity === "error" ? 0 : 1);
  const sorted = [...checks].sort((a, b) => weight(a) - weight(b));
  return (
    <Panel
      flush
      title="账务自查"
      action={
        <div className="flex items-center gap-2">
          {query.data ? <span className="hidden text-xs text-muted-foreground tabular-nums sm:inline">{formatOrderTime(query.data.checkedAt)}</span> : null}
          <Segmented
            label="范围"
            value={days}
            onChange={setDays}
            options={[
              { value: 30, label: "30 天" },
              { value: 90, label: "90 天" },
              { value: 366, label: "一年" }
            ]}
          />
          <RefreshButton fetching={query.isFetching} onClick={() => void query.refetch()} />
        </div>
      }
    >
      <div className="border-t">
        {query.isPending ? (
          <div className="space-y-3 p-5">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-6 w-full" />
            ))}
          </div>
        ) : query.isError ? (
          <div className="flex h-40 flex-col items-center justify-center gap-3">
            <p className="text-sm text-muted-foreground">对账失败</p>
            <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
              重试
            </Button>
          </div>
        ) : (
          <ul className="divide-y">
            {sorted.map((check) => (
              <CheckRow key={check.key} check={check} openLedger={openLedger} />
            ))}
          </ul>
        )}
      </div>
    </Panel>
  );
}

function CheckRow({ check, openLedger }: { check: FinanceCheck; openLedger: OpenLedger }) {
  const [open, setOpen] = useState(false);
  const bad = check.count > 0;
  const link = CHECK_LINKS[check.key];
  const Icon = !bad ? CheckCircle2 : check.severity === "error" ? CircleX : AlertTriangle;
  const hasExpected = check.samples.some((sample) => sample.expected !== undefined);
  return (
    <li>
      <button
        type="button"
        disabled={!bad}
        aria-expanded={bad ? open : undefined}
        onClick={() => setOpen((value) => !value)}
        className={cn("flex w-full items-center gap-3 px-5 py-3 text-left text-sm outline-none", bad && "transition-colors hover:bg-muted/50 focus-visible:bg-muted")}
      >
        <Icon
          className={cn(
            "size-4 shrink-0",
            !bad && "text-emerald-600 dark:text-emerald-400",
            bad && (check.severity === "error" ? "text-rose-600 dark:text-rose-400" : "text-amber-600 dark:text-amber-400")
          )}
        />
        <span className={cn("min-w-0 flex-1 truncate", bad ? "font-medium" : "text-muted-foreground")}>{check.label}</span>
        {bad ? (
          <>
            <span className="text-muted-foreground tabular-nums">{formatMoney(check.amount)}</span>
            <span className="w-16 text-right font-medium tabular-nums">{formatCount(check.count)} 笔</span>
            <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", open && "rotate-180")} />
          </>
        ) : (
          <span className="text-xs text-muted-foreground">正常</span>
        )}
      </button>
      {open && bad ? (
        <div className="bg-muted/30">
          <DataTable
            rows={check.samples}
            rowKey={(sample) => `${sample.orderNo ?? ""}:${sample.refundNo ?? ""}:${sample.userId ?? ""}:${sample.at}`}
            maxHeight={320}
            onRowClick={(sample) =>
              sample.refundNo
                ? openLedger("refunds", { q: sample.refundNo })
                : sample.orderNo
                  ? openLedger("orders", { q: sample.orderNo })
                  : openLedger("wallet", { q: sample.account })
            }
            columns={[
              { key: "no", label: "单号", text: true, cell: (sample) => <CodeText value={sample.refundNo ?? sample.orderNo} /> },
              { key: "user", label: "用户", text: true, cell: (sample) => sample.account || (sample.userId ? `#${sample.userId}` : "–") },
              { key: "amount", label: "金额", cell: (sample) => <span className="font-medium">{formatMoney(sample.amount)}</span> },
              ...(hasExpected
                ? [{ key: "expected", label: "应为", cell: (sample: FinanceCheck["samples"][number]) => (sample.expected === undefined ? "–" : formatMoney(sample.expected)) }]
                : []),
              { key: "at", label: "时间", cell: (sample) => <TimeText value={sample.at} /> }
            ]}
          />
          {check.count > check.samples.length || link ? (
            <div className="flex items-center justify-between border-t px-5 py-2 text-xs text-muted-foreground">
              <span>
                {check.count > check.samples.length ? `显示 ${check.samples.length} / ${formatCount(check.count)} 笔` : null}
              </span>
              {link ? (
                <button type="button" className="font-medium text-foreground underline-offset-4 hover:underline" onClick={() => openLedger(link.tab, { status: link.status })}>
                  在列表中查看
                </button>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}
    </li>
  );
}

/* ── 渠道账单 ── */

const MATCHES: Array<{ value: FinanceMatch; label: string }> = [
  { value: "missing_platform", label: "平台没有" },
  { value: "missing_channel", label: "账单没有" },
  { value: "amount_mismatch", label: "金额不符" },
  { value: "status_mismatch", label: "平台未收款" },
  { value: "matched", label: "一致" }
];
const ACCEPT = ".csv,.txt,.xlsx";
const MAX_SIZE = 32 << 20;

function StatementCheck({ appKey, openLedger }: { appKey: string; openLedger: OpenLedger }) {
  const settings = useFinanceSettingsQuery(appKey);
  const match = useMatchStatementMutation(appKey);
  const download = useDownloadStatementMutation(appKey);
  const [method, setMethod] = useState("");
  const [range, setRange] = useState<CommerceRange>(() => commerceRangePreset(29));
  const [upload, setUpload] = useState<FinanceStatementUpload | null>(null);
  const [filter, setFilter] = useState<FinanceMatch | "all">("all");
  const [dragging, setDragging] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const result = match.data;

  async function run(file?: File | null) {
    if (!file) return;
    if (file.size > MAX_SIZE) {
      toast.error("文件不能超过 32 MB");
      return;
    }
    const next = { file, method, tz: browserTimeZone(), start: range.start, end: range.end };
    try {
      await match.mutateAsync(next);
      setUpload(next);
      setFilter("all");
    } catch (error) {
      toast.error(errorText(error, "账单解析失败"));
    }
  }

  async function save() {
    if (!upload) return;
    try {
      toast.success("已导出", { description: await download.mutateAsync(upload) });
    } catch (error) {
      toast.error(errorText(error, "导出失败"));
    }
  }

  function drop(event: DragEvent) {
    event.preventDefault();
    setDragging(false);
    if (method && !match.isPending) void run(event.dataTransfer.files[0]);
  }

  // 「全部」不含一致的：打开结果的人是来找差异的
  const rows = (result?.rows ?? []).filter((row) => (filter === "all" ? row.result !== "matched" : row.result === filter));

  return (
    <Panel
      title="渠道账单比对"
      action={
        <div className="flex flex-wrap items-center gap-2">
          <MethodSelect methods={settings.data?.methods ?? []} value={method} onChange={setMethod} allLabel="选择支付方式" />
          <CommerceRangePicker value={range} onChange={setRange} className="h-9" />
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        <button
          type="button"
          disabled={!method || match.isPending}
          onClick={() => input.current?.click()}
          onDragOver={(event) => {
            event.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={drop}
          className={cn(
            "flex w-full flex-col items-center justify-center gap-2 rounded-xl border border-dashed px-4 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
            result ? "py-5" : "py-10",
            method ? "hover:bg-muted/50" : "text-muted-foreground",
            dragging && method && "border-foreground bg-muted/60"
          )}
        >
          {match.isPending ? <Loader2 className="size-5 animate-spin" /> : <Upload className="size-5" strokeWidth={1.5} />}
          <span className="font-medium">{!method ? "先选择支付方式" : match.isPending ? "正在比对" : result ? "换一份账单" : "选择或拖入账单"}</span>
          <span className="text-xs text-muted-foreground">CSV、Excel，最大 32 MB</span>
        </button>
        <input
          ref={input}
          type="file"
          accept={ACCEPT}
          className="hidden"
          aria-label="渠道账单"
          onChange={(event) => {
            void run(event.target.files?.[0]);
            event.target.value = "";
          }}
        />

        {result ? (
          <>
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <FileSpreadsheet className="size-4 text-muted-foreground" />
              <span className="min-w-0 truncate font-medium">{result.fileName}</span>
              {result.skippedLines ? <span className="text-xs text-muted-foreground">跳过 {result.skippedLines} 行</span> : null}
              <Button size="sm" variant="outline" className="ml-auto" disabled={download.isPending} onClick={() => void save()}>
                {download.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
                导出结果
              </Button>
            </div>
            <StatStrip
              items={[
                { key: "platform", label: "平台收款", value: formatMoney(result.platformTotal) },
                { key: "channel", label: "账单收款", value: formatMoney(result.channelTotal) },
                { key: "difference", label: "差额", value: formatMoney(result.difference) },
                { key: "fee", label: "账单手续费", value: formatMoney(result.feeTotal) }
              ]}
            />
            <div className="-mx-1 overflow-x-auto px-1">
              <Segmented
                label="比对结果"
                value={filter}
                onChange={setFilter}
                options={[
                  { value: "all" as const, label: "全部差异" },
                  ...MATCHES.map((item) => ({ value: item.value, label: `${item.label} ${formatCount(result.counts[item.value])}` }))
                ]}
              />
            </div>
            <div className="-mx-5 -mb-5">
              <DataTable
                rows={rows}
                rowKey={(row) => `${row.line ?? "p"}:${row.orderNo}:${row.providerOrderNo}`}
                maxHeight={520}
                empty={filter === "all" ? "没有差异" : "暂无记录"}
                onRowClick={(row) => (row.orderNo && row.result !== "missing_platform" ? openLedger("orders", { q: row.orderNo }) : undefined)}
                columns={[
                  { key: "result", label: "结果", text: true, cell: (row) => <MatchLabel row={row} /> },
                  { key: "order", label: "订单号", text: true, cell: (row) => <CodeText value={row.orderNo || row.providerOrderNo} label="订单号" /> },
                  { key: "subject", label: "商品", text: true, cell: (row) => <span className="block max-w-44 truncate">{row.subject || "–"}</span> },
                  { key: "platform", label: "平台", cell: (row) => (row.platformAmount === undefined ? "–" : formatMoney(row.platformAmount)) },
                  { key: "channel", label: "账单", cell: (row) => (row.channelAmount === undefined ? "–" : formatMoney(row.channelAmount)) },
                  { key: "difference", label: "差额", cell: (row) => <span className="font-medium">{formatMoney(row.difference)}</span> },
                  { key: "fee", label: "手续费", cell: (row) => formatMoney(row.fee) },
                  { key: "time", label: "付款时间", cell: (row) => <TimeText value={row.paidAt} /> }
                ]}
              />
              {result.truncated ? <p className="border-t px-5 py-2.5 text-xs text-muted-foreground">差异较多，完整结果请导出查看</p> : null}
            </div>
          </>
        ) : null}
      </div>
    </Panel>
  );
}

function MatchLabel({ row }: { row: FinanceStatementRow }) {
  const label = MATCHES.find((item) => item.value === row.result)?.label ?? row.result;
  const ok = row.result === "matched";
  return (
    <span className="inline-flex items-center gap-1.5">
      <span className={cn("size-1.5 rounded-full", ok ? "bg-emerald-500" : row.result === "status_mismatch" ? "bg-amber-500" : "bg-rose-500")} />
      {label}
    </span>
  );
}
