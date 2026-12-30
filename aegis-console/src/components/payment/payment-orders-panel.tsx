"use client";

import { useMemo, useState } from "react";
import { Download, Mail, MoreHorizontal, ReceiptText, Undo2 } from "lucide-react";
import type { AdminPaymentOrder } from "@/lib/api-client";
import { useAdminPaymentOrdersQuery } from "@/lib/admin-hooks";
import { useDeepLinkParam, useDeepLinkText } from "@/lib/attention-hooks";
import { useAppKeyPermissionChecker } from "@/lib/app-permission-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { formatMoney } from "@/components/commerce/commerce-format";
import { CommerceRangePicker, type CommerceRange } from "@/components/commerce/commerce-range-picker";
import { browserTimeZone } from "@/components/commerce/commerce-state";
import { ExportListButton } from "@/components/commerce/finance/export-dialog";
import { CodeText, LedgerFrame, TimeText, UserLink, type LedgerColumn } from "@/components/commerce/ledger/ledger-frame";
import { UserPicker, type PickedUser } from "@/components/commerce/user-picker";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { PaymentBrandBadge } from "./payment-brand-icon";
import { MethodSelect, SearchBox, StatusSegments } from "./payment-list-parts";
import { usePaymentMethodMeta, usePaymentOrderActions } from "./payment-order-actions";
import {
  ORDER_STATUS_FILTERS,
  OrderFulfillmentBadge,
  OrderReviewBadge,
  OrderStatusBadge,
  needsFulfillment,
  orderPaidDifference,
  orderPaidDifferenceLabel,
  orderPurposeLabel,
  orderRefundLabel
} from "./payment-order-meta";

const ORDER_STATUS_VALUES = ORDER_STATUS_FILTERS.map((option) => option.value).filter(Boolean);
const PAGE_SIZE = 20;

export type LedgerInitial = { status?: string | null; q?: string | null };

export function PaymentOrdersPanel({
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
  /** 第一次打开的筛选；不给时从地址栏读（工作台「待处理」跳过来） */
  initial?: LedgerInitial;
}) {
  const linkedStatus = useDeepLinkParam("status", ORDER_STATUS_VALUES);
  const linkedKeyword = useDeepLinkText("q");
  const firstStatus = initial ? ORDER_STATUS_VALUES.find((value) => value === initial.status) : linkedStatus;
  const [status, setStatus] = useState<string>(firstStatus ?? "");
  const [method, setMethod] = useState("");
  const [user, setUser] = useState<PickedUser | null>(null);
  const [range, setRange] = useState<CommerceRange>({});
  const [keywordInput, setKeywordInput] = useState((initial ? initial.q : linkedKeyword) ?? "");
  const keyword = useDebouncedValue(keywordInput.trim(), 300);
  const [page, setPage] = useState(1);
  const can = useAppKeyPermissionChecker(appKey);

  const actions = usePaymentOrderActions({ appId, appKey, receiptLocale, receiptLocaleLabel });
  const { methods } = usePaymentMethodMeta();

  const filters = useMemo(
    () => ({
      status: status || undefined,
      payment_method: method || undefined,
      keyword: keyword || undefined,
      user_id: user?.id,
      start: range.start,
      end: range.end,
      page,
      limit: PAGE_SIZE
    }),
    [status, method, keyword, user, range, page]
  );
  const query = useAdminPaymentOrdersQuery(appId, filters);

  /** 任何筛选变化都回到第 1 页，否则会停在新条件下不存在的页码上 */
  function refine<T>(setter: (value: T) => void) {
    return (value: T) => {
      setter(value);
      setPage(1);
    };
  }

  function clear() {
    setStatus("");
    setMethod("");
    setUser(null);
    setRange({});
    setKeywordInput("");
    setPage(1);
  }

  const columns: LedgerColumn<AdminPaymentOrder>[] = [
    {
      key: "order",
      label: "订单",
      className: "max-w-56 lg:max-w-80",
      cell: (order) => (
        <div className="min-w-0">
          <p className="flex min-w-0 items-center gap-2">
            <span className="truncate font-medium">{order.subject || "未命名商品"}</span>
            {orderPurposeLabel(order.purpose) ? (
              <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">{orderPurposeLabel(order.purpose)}</span>
            ) : null}
          </p>
          <CodeText value={order.order_no} label="订单号" />
        </div>
      )
    },
    {
      key: "user",
      label: "用户",
      hide: "lg",
      cell: (order) =>
        order.user_id ? (
          <UserLink onClick={() => refine(setUser)({ id: order.user_id! })}>
            <span className="font-mono text-xs">#{order.user_id}</span>
          </UserLink>
        ) : (
          <span className="text-muted-foreground/60">–</span>
        )
    },
    {
      key: "method",
      label: "支付方式",
      hide: "md",
      cell: (order) => {
        const meta = actions.method(order.payment_method);
        return (
          <span className="flex items-center gap-2">
            <PaymentBrandBadge slug={meta.icon} brandColor={meta.brandColor} name={meta.name} size="sm" />
            <span className="max-w-28 truncate text-sm">{meta.name}</span>
          </span>
        );
      }
    },
    {
      key: "amount",
      label: "金额",
      right: true,
      cell: (order) => {
        const diff = orderPaidDifference(order);
        return (
          <div className="tabular-nums">
            <p className="font-semibold">{formatMoney(order.amount)}</p>
            {order.discount ? (
              <p className="text-xs text-muted-foreground line-through" title={[order.discount.promotionName, order.discount.couponName].filter(Boolean).join("、")}>
                {formatMoney(order.discount.originalAmount)}
              </p>
            ) : null}
            {diff ? (
              <p className={cn("text-xs", diff.diff < 0 ? "text-amber-700 dark:text-amber-400" : "text-emerald-700 dark:text-emerald-400")}>
                {orderPaidDifferenceLabel(diff.diff)}
              </p>
            ) : null}
            {orderRefundLabel(order.refund_status) ? <p className="text-xs text-muted-foreground">已退 {formatMoney(order.refunded_amount)}</p> : null}
          </div>
        );
      }
    },
    {
      key: "status",
      label: "状态",
      cell: (order) => (
        <div className="flex flex-col items-start gap-1">
          <OrderStatusBadge status={order.status} />
          {order.review_reason ? <OrderReviewBadge /> : null}
          {needsFulfillment(order.fulfillment_state) ? <OrderFulfillmentBadge /> : null}
        </div>
      )
    },
    { key: "time", label: "时间", hide: "md", cell: (order) => <TimeText value={order.createdAt} extra={[["支付", order.paid_at]]} /> },
    {
      key: "menu",
      label: "",
      right: true,
      className: "w-12",
      cell: (order) => (
        <div onClick={(event) => event.stopPropagation()}>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="icon-sm" variant="ghost" aria-label="订单操作">
                <MoreHorizontal className="size-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-36">
              <DropdownMenuItem onSelect={() => actions.openDetail(order.order_no)}>
                <ReceiptText />
                详情
              </DropdownMenuItem>
              <DropdownMenuItem disabled={actions.downloading} onSelect={() => actions.downloadReceipt(order.order_no)}>
                <Download />
                下载凭证
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => actions.emailReceipt({ orderNo: order.order_no, subject: order.subject, userId: order.user_id })}>
                <Mail />
                寄送凭证
              </DropdownMenuItem>
              {order.status === "paid" && order.refund_status !== "full" ? (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={() => actions.openRefund(order.order_no)}>
                    <Undo2 />
                    退款
                  </DropdownMenuItem>
                </>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      )
    }
  ];

  return (
    <div className="flex flex-col gap-3">
      <StatusSegments label="订单状态" options={ORDER_STATUS_FILTERS} value={status} onChange={refine(setStatus)} />
      <LedgerFrame
        noun="订单"
        query={query}
        columns={columns}
        rowKey={(order) => order.id}
        onOpen={(order) => actions.openDetail(order.order_no)}
        page={page}
        onPage={setPage}
        pageSize={PAGE_SIZE}
        filtered={Boolean(status || method || keyword || user || range.start)}
        onClear={clear}
        filters={
          <>
            <SearchBox className="w-full sm:w-64" placeholder="订单号、上游单号、商品" value={keywordInput} onChange={refine(setKeywordInput)} />
            <CommerceRangePicker value={range} onChange={refine(setRange)} className="h-9" />
            <MethodSelect methods={methods} value={method} onChange={refine(setMethod)} />
            <div className="w-40">
              <UserPicker appKey={appKey} value={user} onChange={refine(setUser)} placeholder="全部用户" />
            </div>
          </>
        }
        actions={
          appKey && can("app:commerce:export") ? (
            <ExportListButton
              appKey={appKey}
              query={{
                dataset: "orders",
                tz: browserTimeZone(),
                status: filters.status,
                method: filters.payment_method,
                keyword: filters.keyword,
                userId: filters.user_id,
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
