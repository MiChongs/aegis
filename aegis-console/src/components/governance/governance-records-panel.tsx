"use client";

import { useState } from "react";
import Link from "next/link";
import { toast } from "sonner";
import { CalendarClock, Gauge, Undo2, XCircle } from "lucide-react";
import { DetailPanel } from "@/components/apps/detail/app-detail-kit";
import { ListPagination, ListState } from "@/components/payment/payment-list-parts";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { GovernanceSchedule, GovernanceStrike } from "@/lib/api/platform-governance";
import { formatClock, formatDate, formatDateTimeMinute } from "@/lib/datetime";
import {
  useCancelScheduleMutation,
  useGovernanceSchedulesQuery,
  useGovernanceStrikesQuery,
  useRevokeStrikeMutation
} from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";
import { ReasonDialog } from "./governance-dialogs";
import { CATEGORY_LABEL, ScheduleBadge, SeverityBadge, StateBadge, actionLabel, errorText, formatSeconds } from "./governance-kit";

/** 记分与计划页签：全站的违规记分与计划治理，左右两栏。 */
export function GovernanceRecordsPanel({ canGovern }: { canGovern: boolean }) {
  return (
    <div className="grid min-w-0 gap-4 xl:grid-cols-2">
      <StrikesSection canGovern={canGovern} />
      <SchedulesSection canGovern={canGovern} />
    </div>
  );
}

export function StrikesSection({ canGovern, appid, className }: { canGovern: boolean; appid?: number; className?: string }) {
  const [view, setView] = useState<"active" | "all">("active");
  const [page, setPage] = useState(1);
  const query = useGovernanceStrikesQuery({ appid, active: view === "active" || undefined, page, limit: 15 });
  const items = query.data?.items ?? [];
  return (
    <DetailPanel
      icon={Gauge}
      tone="violet"
      title="违规记分"
      className={className}
      aside={
        <Segmented
          value={view}
          onChange={(value) => {
            setView(value);
            setPage(1);
          }}
          options={[
            { value: "active", label: "有效" },
            { value: "all", label: "全部" }
          ]}
        />
      }
      bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0"
    >
      {query.isLoading ? (
        <div className="space-y-2 px-4 pb-4">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : items.length === 0 ? (
        <ListState icon={<Gauge className="size-5" />} title="暂无记分" />
      ) : (
        <ul className="divide-y border-t">
          {items.map((item) => (
            <StrikeRow key={item.id} item={item} canGovern={canGovern} showApp={!appid} />
          ))}
        </ul>
      )}
      {query.data && query.data.totalPages > 1 ? (
        <ListPagination page={query.data.page} totalPages={query.data.totalPages} total={query.data.total} unit="条" onPage={setPage} />
      ) : null}
    </DetailPanel>
  );
}

export function StrikeRow({ item, canGovern, showApp = true }: { item: GovernanceStrike; canGovern: boolean; showApp?: boolean }) {
  const [revoking, setRevoking] = useState(false);
  const revoke = useRevokeStrikeMutation();
  return (
    <li className={cn("flex items-start gap-3 px-4 py-3", !item.active && "opacity-60")}>
      <span
        className={cn(
          "grid size-9 shrink-0 place-items-center rounded-lg text-sm font-semibold tabular-nums",
          item.active ? "bg-rose-500/12 text-rose-600 dark:text-rose-400" : "bg-muted text-muted-foreground line-through"
        )}
      >
        −{item.points}
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          {showApp ? (
            <Link href={`/platform/apps/${item.appKey}`} className="truncate text-sm font-medium hover:underline">
              {item.appName}
            </Link>
          ) : null}
          <span className="text-[11px] text-muted-foreground">{CATEGORY_LABEL[item.category] ?? item.category}</span>
          <SeverityBadge severity={item.severity} />
          {item.caseId ? (
            <Link href={`/platform/cases/${item.caseId}`} className="text-[11px] text-muted-foreground hover:underline">
              案件 #{item.caseId}
            </Link>
          ) : null}
        </div>
        <p className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{item.reason}</p>
        <p className="mt-0.5 text-[11px] text-muted-foreground">
          {item.revokedAt ? `${item.revokedByName} 撤销：${item.revokeReason}` : item.active ? `${formatDate(item.expiresAt)} 到期` : "已到期"}
        </p>
      </div>
      {canGovern && item.active ? (
        <Button size="sm" variant="ghost" className="h-7 shrink-0 gap-1 text-xs" onClick={() => setRevoking(true)}>
          <Undo2 className="size-3.5" />
          撤销
        </Button>
      ) : null}
      <ReasonDialog
        open={revoking}
        title={`撤销 ${item.points} 分记分`}
        confirmLabel="撤销"
        minLength={4}
        pending={revoke.isPending}
        onOpenChange={setRevoking}
        onConfirm={async (reason) => {
          try {
            await revoke.mutateAsync({ strikeId: item.id, reason });
            toast.success("已撤销");
            setRevoking(false);
          } catch (error) {
            toast.error(errorText(error, "撤销失败"));
          }
        }}
      />
    </li>
  );
}

export function SchedulesSection({ canGovern, appid, className }: { canGovern: boolean; appid?: number; className?: string }) {
  const [view, setView] = useState<"pending" | "all">("pending");
  const [page, setPage] = useState(1);
  const query = useGovernanceSchedulesQuery({ appid, status: view === "pending" ? "pending" : undefined, page, limit: 15 });
  const items = query.data?.items ?? [];
  return (
    <DetailPanel
      icon={CalendarClock}
      tone="sky"
      title="计划治理"
      className={className}
      aside={
        <Segmented
          value={view}
          onChange={(value) => {
            setView(value);
            setPage(1);
          }}
          options={[
            { value: "pending", label: "待执行" },
            { value: "all", label: "全部" }
          ]}
        />
      }
      bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0"
    >
      {query.isLoading ? (
        <div className="space-y-2 px-4 pb-4">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : items.length === 0 ? (
        <ListState icon={<CalendarClock className="size-5" />} title="暂无计划" />
      ) : (
        <ul className="divide-y border-t">
          {items.map((item) => (
            <ScheduleRow key={item.id} item={item} canGovern={canGovern} showApp={!appid} />
          ))}
        </ul>
      )}
      {query.data && query.data.totalPages > 1 ? (
        <ListPagination page={query.data.page} totalPages={query.data.totalPages} total={query.data.total} unit="条" onPage={setPage} />
      ) : null}
    </DetailPanel>
  );
}

export function ScheduleRow({ item, canGovern, showApp = true }: { item: GovernanceSchedule; canGovern: boolean; showApp?: boolean }) {
  const [cancelling, setCancelling] = useState(false);
  const cancel = useCancelScheduleMutation();
  const target = { restrict: "restricted", freeze: "frozen", suspend: "suspended", ban: "banned", archive: "archived", restore: "active" }[
    item.input.action as string
  ];
  return (
    <li className="flex items-start gap-3 px-4 py-3">
      <div className="flex w-20 shrink-0 flex-col items-center rounded-lg bg-muted/50 px-1 py-1.5 text-center">
        <span className="text-[11px] text-muted-foreground tabular-nums">{formatDate(item.executeAt)}</span>
        <span className="text-sm font-semibold tabular-nums" title={formatDateTimeMinute(item.executeAt)}>
          {formatClock(item.executeAt)}
        </span>
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          {showApp ? (
            <Link href={`/platform/apps/${item.appKey}`} className="truncate text-sm font-medium hover:underline">
              {item.appName}
            </Link>
          ) : null}
          {target ? <StateBadge state={target} size="sm" /> : <span className="text-xs">{actionLabel(item.input.action)}</span>}
          {item.input.durationSeconds ? <span className="text-[11px] text-muted-foreground">{formatSeconds(item.input.durationSeconds)}</span> : null}
          <ScheduleBadge status={item.status} />
        </div>
        <p className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{item.input.reason}</p>
        <p className="mt-0.5 text-[11px] text-muted-foreground">
          {item.createdByName}
          {item.error ? <span className="text-rose-500"> · {item.error}</span> : null}
          {item.cancelReason ? ` · 取消：${item.cancelReason}` : ""}
        </p>
      </div>
      {canGovern && item.status === "pending" ? (
        <Button size="sm" variant="ghost" className="h-7 shrink-0 gap-1 text-xs" onClick={() => setCancelling(true)}>
          <XCircle className="size-3.5" />
          取消
        </Button>
      ) : null}
      <ReasonDialog
        open={cancelling}
        title="取消计划治理"
        confirmLabel="取消计划"
        destructive
        pending={cancel.isPending}
        onOpenChange={setCancelling}
        onConfirm={async (reason) => {
          try {
            await cancel.mutateAsync({ scheduleId: item.id, reason });
            toast.success("计划已取消");
            setCancelling(false);
          } catch (error) {
            toast.error(errorText(error, "取消失败"));
          }
        }}
      />
    </li>
  );
}
