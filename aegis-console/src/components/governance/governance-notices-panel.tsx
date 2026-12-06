"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { toast } from "sonner";
import { CalendarPlus, ClipboardCheck, ClipboardList, Gavel, XCircle } from "lucide-react";
import { Meter } from "@/components/apps/detail/app-detail-kit";
import { ListPagination, ListState, RefreshButton } from "@/components/payment/payment-list-parts";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { GovernanceNotice, GovernanceNoticeParams } from "@/lib/api/platform-governance";
import { useCancelNoticeMutation, useGovernanceNoticesQuery } from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";
import { NoticeExtendDialog, NoticeReviewDialog, ReasonDialog } from "./governance-dialogs";
import { DeadlineTag, NOTICE_ITEM_META, NoticeBadge, actionLabel, errorText, formatSeconds } from "./governance-kit";

type View = "open" | "submitted" | "overdue" | "accepted" | "escalated" | "all";

export function GovernanceNoticesPanel({ canGovern, appid }: { canGovern: boolean; appid?: number }) {
  const [view, setView] = useState<View>("open");
  const [page, setPage] = useState(1);
  const params: GovernanceNoticeParams = useMemo(() => {
    const base: GovernanceNoticeParams = { appid, page, limit: 20 };
    switch (view) {
      case "open":
        return { ...base, open: true };
      case "overdue":
        return { ...base, overdue: true };
      case "all":
        return base;
      default:
        return { ...base, status: view };
    }
  }, [view, page, appid]);
  const query = useGovernanceNoticesQuery(params);
  const items = query.data?.items ?? [];

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          value={view}
          onChange={(value) => {
            setView(value);
            setPage(1);
          }}
          options={[
            { value: "open", label: "进行中" },
            { value: "submitted", label: "待验收" },
            { value: "overdue", label: "逾期" },
            { value: "accepted", label: "已通过" },
            { value: "escalated", label: "已升级" },
            { value: "all", label: "全部" }
          ]}
        />
        <RefreshButton fetching={query.isFetching} onClick={() => void query.refetch()} />
      </div>
      {query.isLoading ? (
        <div className="grid gap-3 lg:grid-cols-2">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className="h-44 w-full rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="rounded-xl border bg-card">
          <ListState icon={<ClipboardList className="size-5" />} title="暂无整改通知" />
        </div>
      ) : (
        <div className="grid gap-3 lg:grid-cols-2">
          {items.map((notice) => (
            <NoticeCard key={notice.id} notice={notice} canGovern={canGovern} showApp={!appid} />
          ))}
        </div>
      )}
      {query.data && query.data.totalPages > 1 ? (
        <div className="overflow-hidden rounded-xl border bg-card">
          <ListPagination page={query.data.page} totalPages={query.data.totalPages} total={query.data.total} unit="份" onPage={setPage} />
        </div>
      ) : null}
    </div>
  );
}

/** 一份整改通知：进度条按条目状态分段，逾期升级的动作写在卡片底部。 */
export function NoticeCard({ notice, canGovern, showApp = true, className }: { notice: GovernanceNotice; canGovern: boolean; showApp?: boolean; className?: string }) {
  const [reviewing, setReviewing] = useState<GovernanceNotice | null>(null);
  const [extending, setExtending] = useState<GovernanceNotice | null>(null);
  const [cancelling, setCancelling] = useState(false);
  const cancel = useCancelNoticeMutation();
  const count = (status: string) => notice.items.filter((item) => item.status === status).length;
  const live = notice.status === "open" || notice.status === "submitted" || notice.status === "overdue";
  const done = !live;

  return (
    <article className={cn("flex min-w-0 flex-col gap-3 rounded-xl border bg-card p-4", className)}>
      <header className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-2">
            <h4 className="truncate text-sm font-semibold">{notice.title}</h4>
            <NoticeBadge status={notice.status} />
          </div>
          <p className="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-2 text-[11px] text-muted-foreground">
            {showApp ? (
              <Link href={`/platform/apps/${notice.appKey}`} className="hover:underline">
                {notice.appName}
              </Link>
            ) : null}
            {notice.caseId ? (
              <Link href={`/platform/cases/${notice.caseId}`} className="hover:underline">
                案件 #{notice.caseId}
              </Link>
            ) : null}
            <span>{notice.issuedByName}</span>
          </p>
        </div>
        <DeadlineTag value={notice.deadlineAt} done={done} />
      </header>

      <Meter
        segments={[
          { value: count("accepted"), label: "已通过", className: "bg-emerald-500" },
          { value: count("submitted"), label: "待验收", className: "bg-sky-500" },
          { value: count("rejected"), label: "已退回", className: "bg-rose-500" },
          { value: count("pending"), label: "待答复", className: "bg-zinc-300 dark:bg-zinc-600" }
        ]}
      />

      <ol className="flex flex-col gap-1.5">
        {notice.items.map((item) => (
          <li key={item.id} className="flex min-w-0 items-start gap-2 text-xs">
            <span className="w-4 shrink-0 text-right text-muted-foreground tabular-nums">{item.seq}</span>
            <span className="min-w-0 flex-1">
              <span className="line-clamp-2">{item.requirement}</span>
              {item.response ? <span className="mt-0.5 line-clamp-1 block text-[11px] text-muted-foreground">答复：{item.response}</span> : null}
            </span>
            <span className={cn("shrink-0 text-[11px]", item.status === "accepted" ? "text-emerald-600" : item.status === "rejected" ? "text-rose-500" : "text-muted-foreground")}>
              {NOTICE_ITEM_META[item.status].label}
            </span>
          </li>
        ))}
      </ol>

      {notice.escalation ? (
        <p className="flex items-center gap-1.5 rounded-lg bg-muted/40 px-2.5 py-1.5 text-[11px] text-muted-foreground">
          <Gavel className="size-3.5" />
          逾期：{actionLabel(notice.escalation.action)}
          {notice.escalation.durationSeconds ? ` ${formatSeconds(notice.escalation.durationSeconds)}` : ""}
          {notice.escalationError ? <span className="text-rose-500">（{notice.escalationError}）</span> : null}
        </p>
      ) : null}

      {canGovern && live ? (
        <footer className="flex flex-wrap items-center justify-end gap-1.5 border-t pt-3">
          <Button size="sm" variant="ghost" className="h-7 gap-1 text-xs" onClick={() => setCancelling(true)}>
            <XCircle className="size-3.5" />
            撤销
          </Button>
          <Button size="sm" variant="ghost" className="h-7 gap-1 text-xs" onClick={() => setExtending(notice)}>
            <CalendarPlus className="size-3.5" />
            延期
          </Button>
          <Button size="sm" className="h-7 gap-1 text-xs" disabled={count("submitted") === 0} onClick={() => setReviewing(notice)}>
            <ClipboardCheck className="size-3.5" />
            验收{count("submitted") > 0 ? ` ${count("submitted")}` : ""}
          </Button>
        </footer>
      ) : null}

      <NoticeReviewDialog notice={reviewing} onOpenChange={(open) => !open && setReviewing(null)} />
      <NoticeExtendDialog notice={extending} onOpenChange={(open) => !open && setExtending(null)} />
      <ReasonDialog
        open={cancelling}
        title="撤销整改通知"
        confirmLabel="撤销"
        destructive
        pending={cancel.isPending}
        onOpenChange={setCancelling}
        onConfirm={async (reason) => {
          try {
            await cancel.mutateAsync({ noticeId: notice.id, reason });
            toast.success("已撤销");
            setCancelling(false);
          } catch (error) {
            toast.error(errorText(error, "撤销失败"));
          }
        }}
      />
    </article>
  );
}
