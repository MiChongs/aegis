"use client";

import { useMemo, useState } from "react";
import { Download, Mail, MoreHorizontal, SlidersHorizontal } from "lucide-react";
import { toast } from "sonner";
import { ApiError } from "@/lib/api-client";
import type { AdminWalletTransaction } from "@/lib/api/types";
import { useAppKeyPermissionChecker } from "@/lib/app-permission-hooks";
import {
  useAdminWalletStatsQuery,
  useAdminWalletTransactionsQuery,
  useDownloadWalletReceiptMutation,
  useEmailWalletReceiptMutation,
  useReceiptRecipients
} from "@/lib/commerce-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { SearchBox, StatusSegments } from "@/components/payment/payment-list-parts";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { WalletTypeBadge, formatMoney, transactionActor, transactionSplitText, walletTypeLabels } from "./commerce-format";
import { CommerceRangePicker, type CommerceRange } from "./commerce-range-picker";
import { browserTimeZone } from "./commerce-state";
import { ExportListButton } from "./finance/export-dialog";
import { StatStrip, formatCount } from "./finance/finance-kit";
import { CodeText, LedgerFrame, TimeText, UserLink, type LedgerColumn } from "./ledger/ledger-frame";
import { ReceiptEmailDialog } from "./receipt-email-dialog";
import { UserPicker, type PickedUser } from "./user-picker";
import { WalletAdjustDialog } from "./wallet-adjust-dialog";

const ALL = "__all__";
const PAGE_SIZE = 20;
const DIRECTIONS = [
  { value: "", label: "全部" },
  { value: "in", label: "入账" },
  { value: "out", label: "出账" }
];

type EmailTarget = { transactionNo: string; subject: string; userId: number };

/**
 * 余额流水。
 *
 * 余额直购会员、业务消费、管理员调账都不产生支付订单，只在这里看得到。
 * 凭证由后端决定是流水自己出还是委派给关联订单，前端不做这个判断。
 */
export function WalletTransactionsPanel({
  appKey,
  receiptLocale,
  receiptLocaleLabel,
  walletCurrency,
  initialKeyword
}: {
  appKey?: string | null;
  receiptLocale?: string;
  receiptLocaleLabel?: string;
  walletCurrency?: string;
  initialKeyword?: string | null;
}) {
  const [type, setType] = useState("");
  const [direction, setDirection] = useState("");
  const [keywordInput, setKeywordInput] = useState(initialKeyword ?? "");
  const keyword = useDebouncedValue(keywordInput.trim(), 300);
  const [user, setUser] = useState<PickedUser | null>(null);
  const [range, setRange] = useState<CommerceRange>({});
  const [page, setPage] = useState(1);
  const [adjustOpen, setAdjustOpen] = useState(false);
  // 每次打开换一个 key，让调账表单以空白重挂
  const [adjustSession, setAdjustSession] = useState(0);
  const [emailTarget, setEmailTarget] = useState<EmailTarget | null>(null);
  const can = useAppKeyPermissionChecker(appKey);

  const filters = useMemo(
    () => ({
      type: type || undefined,
      direction: direction || undefined,
      keyword: keyword || undefined,
      userId: user?.id,
      start: range.start,
      end: range.end,
      page,
      limit: PAGE_SIZE
    }),
    [type, direction, keyword, user, range, page]
  );
  const query = useAdminWalletTransactionsQuery(appKey, filters);
  const stats = useAdminWalletStatsQuery(appKey, range).data;
  const downloadMutation = useDownloadWalletReceiptMutation(appKey);
  const emailMutation = useEmailWalletReceiptMutation(appKey);
  const recipients = useReceiptRecipients(appKey, emailTarget?.userId ?? null);

  function refine<T>(setter: (value: T) => void) {
    return (value: T) => {
      setter(value);
      setPage(1);
    };
  }

  function clear() {
    setType("");
    setDirection("");
    setKeywordInput("");
    setUser(null);
    setRange({});
    setPage(1);
  }

  async function download(transactionNo: string) {
    try {
      await downloadMutation.mutateAsync({ transactionNo, locale: receiptLocale });
      toast.success("凭证已生成");
    } catch (error) {
      toast.error(error instanceof ApiError ? error.message : "凭证生成失败");
    }
  }

  const columns: LedgerColumn<AdminWalletTransaction>[] = [
    {
      key: "title",
      label: "流水",
      className: "max-w-52 lg:max-w-72",
      cell: (item) => (
        <div className="min-w-0">
          <p className="truncate font-medium" title={item.remark || item.title}>
            {item.title}
            {item.remark ? <span className="font-normal text-muted-foreground">，{item.remark}</span> : null}
          </p>
          <CodeText value={item.transactionNo} label="流水号" />
        </div>
      )
    },
    {
      key: "user",
      label: "用户",
      hide: "md",
      cell: (item) => (
        <UserLink onClick={() => refine(setUser)({ id: item.userId, account: item.account, nickname: item.nickname })}>{transactionActor(item)}</UserLink>
      )
    },
    { key: "type", label: "类型", hide: "md", cell: (item) => <WalletTypeBadge type={item.type} /> },
    {
      key: "amount",
      label: "金额",
      right: true,
      cell: (item) => {
        const credit = !item.amount.trim().startsWith("-");
        const split = transactionSplitText(item);
        return (
          <div className="tabular-nums">
            <p className={credit ? "font-semibold text-emerald-700 dark:text-emerald-400" : "font-semibold"}>
              {credit ? "+" : ""}
              {formatMoney(item.amount)}
            </p>
            {split ? <p className="text-xs text-muted-foreground">{split}</p> : null}
          </div>
        );
      }
    },
    {
      key: "after",
      label: "变动后余额",
      right: true,
      hide: "lg",
      cell: (item) => <span className="text-muted-foreground tabular-nums">{formatMoney(item.balanceAfter)}</span>
    },
    { key: "order", label: "关联订单", hide: "xl", className: "max-w-44", cell: (item) => <CodeText value={item.relatedOrderNo} label="订单号" /> },
    { key: "time", label: "时间", cell: (item) => <TimeText value={item.createdAt} /> },
    {
      key: "menu",
      label: "",
      right: true,
      className: "w-12",
      cell: (item) => (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button size="icon-sm" variant="ghost" aria-label="流水操作">
              <MoreHorizontal className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-36">
            <DropdownMenuItem disabled={downloadMutation.isPending} onSelect={() => void download(item.transactionNo)}>
              <Download />
              下载凭证
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => setEmailTarget({ transactionNo: item.transactionNo, subject: item.title, userId: item.userId })}>
              <Mail />
              寄送凭证
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )
    }
  ];

  return (
    <div className="flex flex-col gap-4">
      <StatStrip
        items={[
          { key: "balance", label: `用户余额（${walletCurrency ?? "CNY"}）`, value: stats ? formatMoney(stats.balance) : "–" },
          { key: "in", label: "入账", value: stats ? formatMoney(stats.totalIn) : "–" },
          { key: "out", label: "出账", value: stats ? formatMoney(stats.totalOut) : "–" },
          {
            key: "count",
            label: "流水",
            value: stats ? formatCount(stats.count) : "–",
            extra: stats ? `${formatCount(stats.userCount)} 人` : null
          }
        ]}
      />
      <LedgerFrame
        noun="流水"
        query={query}
        columns={columns}
        rowKey={(item) => item.id}
        page={page}
        onPage={setPage}
        pageSize={PAGE_SIZE}
        filtered={Boolean(type || direction || keyword || user || range.start)}
        onClear={clear}
        filters={
          <>
            <StatusSegments label="收支方向" options={DIRECTIONS} value={direction} onChange={refine(setDirection)} />
            <SearchBox className="w-full sm:w-60" placeholder="流水号、订单号、账号、说明" value={keywordInput} onChange={refine(setKeywordInput)} />
            <CommerceRangePicker value={range} onChange={refine(setRange)} className="h-9" />
            <Select value={type || ALL} onValueChange={(value) => refine(setType)(value === ALL ? "" : value)}>
              <SelectTrigger className="h-9 w-32" aria-label="类型">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>全部类型</SelectItem>
                {Object.entries(walletTypeLabels).map(([value, label]) => (
                  <SelectItem key={value} value={value}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <div className="w-40">
              <UserPicker appKey={appKey} value={user} onChange={refine(setUser)} placeholder="全部用户" />
            </div>
          </>
        }
        actions={
          <>
            {can("app:wallet:adjust") ? (
              <Button
                variant="outline"
                size="sm"
                className="h-9"
                disabled={!appKey}
                onClick={() => {
                  setAdjustSession((value) => value + 1);
                  setAdjustOpen(true);
                }}
              >
                <SlidersHorizontal className="size-3.5" />
                调整余额
              </Button>
            ) : null}
            {appKey && can("app:commerce:export") ? (
              <ExportListButton
                appKey={appKey}
                query={{
                  dataset: "wallet",
                  tz: browserTimeZone(),
                  type: filters.type,
                  direction: filters.direction,
                  keyword: filters.keyword,
                  userId: filters.userId,
                  start: filters.start,
                  end: filters.end
                }}
              />
            ) : null}
          </>
        }
      />
      <WalletAdjustDialog key={adjustSession} appKey={appKey} open={adjustOpen} onOpenChange={setAdjustOpen} walletCurrency={walletCurrency} />
      <ReceiptEmailDialog
        open={Boolean(emailTarget)}
        onOpenChange={(open) => !open && setEmailTarget(null)}
        title="寄送流水凭证"
        subject={emailTarget?.subject ?? ""}
        reference={emailTarget?.transactionNo ?? ""}
        suggestions={recipients}
        localeLabel={receiptLocaleLabel}
        pending={emailMutation.isPending}
        onSubmit={async (to) => {
          if (!emailTarget) return;
          await emailMutation.mutateAsync({ transactionNo: emailTarget.transactionNo, to, locale: receiptLocale });
          setEmailTarget(null);
        }}
      />
    </div>
  );
}
