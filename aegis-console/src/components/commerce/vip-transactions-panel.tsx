"use client";

import { useState } from "react";
import { formatVipExpireAfter, formatVipTerm, vipSourceLabel } from "@/components/apps/vip/vip-shared";
import { Badge } from "@/components/ui/badge";
import { useAdminVipTransactionsQuery } from "@/lib/admin-hooks";
import type { VipTransaction } from "@/lib/api/types";
import { useAppKeyPermissionChecker } from "@/lib/app-permission-hooks";
import { formatTime } from "./commerce-format";
import { browserTimeZone } from "./commerce-state";
import { ExportListButton } from "./finance/export-dialog";
import { Dash } from "./finance/finance-tables";
import { CodeText, LedgerFrame, TimeText, UserLink, type LedgerColumn } from "./ledger/ledger-frame";
import { UserPicker, type PickedUser } from "./user-picker";

const PAGE_SIZE = 20;

/**
 * 会员开通记录。余额直购、赠送、卡密开通都不产生支付订单，在订单页看不到。
 * 渠道名、时长与到期的口径取自会员区块的 `vip-shared`，同一条记录两处叫法一致。
 */
export function VipTransactionsPanel({ appId, appKey }: { appId?: number | null; appKey?: string | null }) {
  const [page, setPage] = useState(1);
  const [user, setUser] = useState<PickedUser | null>(null);
  const query = useAdminVipTransactionsQuery(appId, { userId: user?.id, page, limit: PAGE_SIZE });
  const can = useAppKeyPermissionChecker(appKey);

  function pick(next: PickedUser | null) {
    setUser(next);
    setPage(1);
  }

  const columns: LedgerColumn<VipTransaction>[] = [
    {
      key: "plan",
      label: "套餐",
      className: "max-w-52",
      cell: (item) => (
        <div className="min-w-0">
          <p className="truncate font-medium">{item.planName}</p>
          <CodeText value={item.transactionNo} label="流水号" />
        </div>
      )
    },
    {
      key: "user",
      label: "用户",
      hide: "md",
      cell: (item) => (
        <UserLink onClick={() => pick({ id: item.userId })}>
          <span className="font-mono text-xs">#{item.userId}</span>
        </UserLink>
      )
    },
    { key: "source", label: "来源", cell: (item) => <Badge variant="outline">{vipSourceLabel(item.payChannel)}</Badge> },
    { key: "term", label: "时长", right: true, cell: (item) => <span className="whitespace-nowrap tabular-nums">{formatVipTerm(item)}</span> },
    { key: "amount", label: "金额", right: true, cell: (item) => <span className="font-medium tabular-nums"><Dash value={item.payAmount} /></span> },
    { key: "order", label: "关联订单", hide: "xl", className: "max-w-44", cell: (item) => <CodeText value={item.relatedOrderNo} label="订单号" /> },
    {
      key: "expire",
      label: "到期",
      hide: "lg",
      cell: (item) =>
        item.revokedAt ? (
          <Badge variant="secondary">已作废</Badge>
        ) : (
          <span className="whitespace-nowrap text-muted-foreground tabular-nums">{formatVipExpireAfter(item, formatTime)}</span>
        )
    },
    { key: "time", label: "开通时间", hide: "md", cell: (item) => <TimeText value={item.createdAt} /> }
  ];

  return (
    <LedgerFrame
      noun="会员记录"
      unit="条"
      query={query}
      columns={columns}
      rowKey={(item) => item.id}
      page={page}
      onPage={setPage}
      pageSize={PAGE_SIZE}
      filtered={Boolean(user)}
      onClear={() => pick(null)}
      filters={
        <div className="w-56">
          <UserPicker appKey={appKey} value={user} onChange={pick} placeholder="全部用户" />
        </div>
      }
      actions={
        appKey && can("app:commerce:export") ? (
          <ExportListButton appKey={appKey} query={{ dataset: "vip", tz: browserTimeZone(), userId: user?.id }} />
        ) : null
      }
    />
  );
}
