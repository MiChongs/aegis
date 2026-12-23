"use client";

import { useMemo, useState } from "react";
import { Loader2, RotateCw } from "lucide-react";
import { toast } from "sonner";
import { ApiError } from "@/lib/api-client";
import type { PaymentRefund } from "@/lib/api/types";
import { useAdminPaymentRefundsQuery, useSyncAdminPaymentRefundMutation } from "@/lib/admin-hooks";
import { useAppKeyPermissionChecker } from "@/lib/app-permission-hooks";
import { useDeepLinkParam, useDeepLinkText } from "@/lib/attention-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { formatMoney } from "@/components/commerce/commerce-format";
import { CommerceRangePicker, type CommerceRange } from "@/components/commerce/commerce-range-picker";
import { browserTimeZone } from "@/components/commerce/commerce-state";
import { ExportListButton } from "@/components/commerce/finance/export-dialog";
import { CodeText, LedgerFrame, TimeText, type LedgerColumn } from "@/components/commerce/ledger/ledger-frame";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { PaymentBrandBadge } from "./payment-brand-icon";
import { MethodSelect, SearchBox, StatusSegments } from "./payment-list-parts";
import { usePaymentMethodMeta, usePaymentOrderActions } from "./payment-order-actions";
import { REFUND_STATUS_FILTERS, refundStatusBadge, reversalBadge } from "./payment-order-meta";
import type { LedgerInitial } from "./payment-orders-panel";

const REFUND_STATUS_VALUES = REFUND_STATUS_FILTERS.map((option) => option.value).filter(Boolean);
const PAGE_SIZE = 20;

/**
 * 退款单列表。点一行打开所属订单的详情 —— 退款记录、回调与权益回收都在那里，
 * 不在这张表上再铺一遍。
 */
export function PaymentRefundsPanel({
  appId,
  appKey,
  receiptLocale,
  receiptLocaleLabel,
  initial
}: {
  appId?: number | null;
  appKey?: string | null;
  receiptLocale?: string;
  receiptLocaleLabel?: string;
  initial?: LedgerInitial;
}) {
  const linkedStatus = useDeepLinkParam("status", REFUND_STATUS_VALUES);
  const linkedKeyword = useDeepLinkText("q");
  const firstStatus = initial ? REFUND_STATUS_VALUES.find((value) => value === initial.status) : linkedStatus;
  const [status, setStatus] = useState<string>(firstStatus ?? "");
  const [method, setMethod] = useState("");
  const [range, setRange] = useState<CommerceRange>({});
  const [keywordInput, setKeywordInput] = useState((initial ? initial.q : linkedKeyword) ?? "");
  const keyword = useDebouncedValue(keywordInput.trim(), 300);
  const [page, setPage] = useState(1);
  const can = useAppKeyPermissionChecker(appKey);

  const actions = usePaymentOrderActions({ appId, appKey, receiptLocale, receiptLocaleLabel });
  const { methods } = usePaymentMethodMeta();
  const syncMutation = useSyncAdminPaymentRefundMutation();
  const syncing = syncMutation.isPending ? syncMutation.variables?.refund_no : null;

  const filters = useMemo(
    () => ({
      status: status || undefined,
      payment_method: method || undefined,
      keyword: keyword || undefined,
      start: range.start,
      end: range.end,
      page,
      limit: PAGE_SIZE
    }),
    [status, method, keyword, range, page]
  );
  const query = useAdminPaymentRefundsQuery(appId, filters);

  function refine<T>(setter: (value: T) => void) {
    return (value: T) => {
      setter(value);
      setPage(1);
    };
  }

  function clear() {
    setStatus("");
    setMethod("");
    setRange({});
    setKeywordInput("");
    setPage(1);
  }

  async function sync(refundNo: string) {
    if (!appId) return;
    try {
      const refund = await syncMutation.mutateAsync({ appid: appId, refund_no: refundNo });
      toast.success(`当前状态：${REFUND_STATUS_FILTERS.find((o) => o.value === refund.status)?.label ?? refund.status}`);
    } catch (error) {
      toast.error(error instanceof ApiError ? error.message : "同步失败");
    }
  }

  const columns: LedgerColumn<PaymentRefund>[] = [
    {
      key: "refund",
      label: "退款单",
      className: "max-w-52 lg:max-w-72",
      cell: (refund) => {
        const note = refund.error_message || refund.reversal_message || refund.reason;
        return (
          <div className="min-w-0">
            <CodeText value={refund.refund_no} label="退款单号" className="text-foreground" />
            {note ? (
              <p className={cn("truncate text-xs", refund.error_message ? "text-destructive" : "text-muted-foreground")} title={note}>
                {note}
              </p>
            ) : null}
          </div>
        );
      }
    },
    { key: "order", label: "订单", hide: "lg", className: "max-w-48", cell: (refund) => <CodeText value={refund.order_no} label="订单号" /> },
    {
      key: "method",
      label: "支付方式",
      hide: "md",
      cell: (refund) => {
        const meta = actions.method(refund.payment_method);
        return (
          <span className="flex items-center gap-2">
            <PaymentBrandBadge slug={meta.icon} brandColor={meta.brandColor} name={meta.name} size="sm" />
            <span className="max-w-28 truncate text-sm">{meta.name}</span>
          </span>
        );
      }
    },
    { key: "amount", label: "金额", right: true, cell: (refund) => <span className="font-semibold tabular-nums">-{formatMoney(refund.amount)}</span> },
    {
      key: "status",
      label: "状态",
      cell: (refund) => (
        <div className="flex flex-wrap gap-1">
          {refundStatusBadge(refund.status)}
          {reversalBadge(refund)}
        </div>
      )
    },
    { key: "operator", label: "操作人", hide: "xl", cell: (refund) => <span className="text-muted-foreground">{refund.operator || "系统"}</span> },
    { key: "time", label: "时间", hide: "md", cell: (refund) => <TimeText value={refund.createdAt} extra={[["更新", refund.updatedAt]]} /> },
    {
      key: "sync",
      label: "",
      right: true,
      className: "w-24",
      // 只有未达终态的退款单需要向渠道再查一次
      cell: (refund) =>
        refund.status === "processing" || refund.status === "pending" ? (
          <Button
            size="sm"
            variant="outline"
            disabled={syncing === refund.refund_no}
            onClick={(event) => {
              event.stopPropagation();
              void sync(refund.refund_no);
            }}
          >
            {syncing === refund.refund_no ? <Loader2 className="size-3.5 animate-spin" /> : <RotateCw className="size-3.5" />}
            同步
          </Button>
        ) : null
    }
  ];

  return (
    <div className="flex flex-col gap-3">
      <StatusSegments label="退款状态" options={REFUND_STATUS_FILTERS} value={status} onChange={refine(setStatus)} />
      <LedgerFrame
        noun="退款单"
        query={query}
        columns={columns}
        rowKey={(refund) => refund.id}
        onOpen={(refund) => actions.openDetail(refund.order_no)}
        page={page}
        onPage={setPage}
        pageSize={PAGE_SIZE}
        filtered={Boolean(status || method || keyword || range.start)}
        onClear={clear}
        filters={
          <>
            <SearchBox className="w-full sm:w-64" placeholder="退款单号、订单号、上游单号" value={keywordInput} onChange={refine(setKeywordInput)} />
            <CommerceRangePicker value={range} onChange={refine(setRange)} className="h-9" />
            <MethodSelect methods={methods} value={method} onChange={refine(setMethod)} />
          </>
        }
        actions={
          appKey && can("app:commerce:export") ? (
            <ExportListButton
              appKey={appKey}
              query={{
                dataset: "refunds",
                tz: browserTimeZone(),
                status: filters.status,
                method: filters.payment_method,
                keyword: filters.keyword,
                start: filters.start,
                end: filters.end
              }}
            />
          ) : null
        }
      />
      {actions.dialogs}
    </div>
  );
}
