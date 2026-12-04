"use client";

import Link from "next/link";
import { parseAsInteger, parseAsStringLiteral, useQueryState } from "nuqs";
import { ChevronLeft, ChevronRight, Clock, ImageIcon, Lightbulb, RefreshCw, ThumbsDown, ThumbsUp, TriangleAlert } from "lucide-react";
import { Meter, TonalIcon } from "@/components/apps/detail/app-detail-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { AppScopePicker, useAppScope } from "@/components/tickets/ticket-analytics";
import { PersonAvatar, StatusBadge, formatDateTime, formatDuration, formatRelativeTime } from "@/components/tickets/ticket-shared";
import type { ProposalPhase, ProposalSort, ProposalStats, TicketItem } from "@/lib/api/tickets";
import { useProposalsQuery, useTicketAppsQuery } from "@/lib/ticket-hooks";
import { cn } from "@/lib/utils";
import { AppMark } from "./desk-app-rail";
import { deskLink, useDesk } from "./desk-context";

// 新功能提议（后端 docs/feedback-proposals.md）。
//
// 公开分类下提交的反馈对同应用的用户公开投票 7 天：期满想要多于不想要进「待做」，否则不再公开；
// 处理人标为已解决即「已上线」。这里看全部阶段（含不再公开的），阶段与票数都由后端给，前端不另算。
// 地址栏：?tab=proposals&phase=planned&psort=want&ppage=2，应用范围 ?app= 与统计分析页签共用。
// 处理一条提议（回复、改状态）点进反馈台，和普通反馈走同一套。

const PHASES = ["voting", "planned", "done", "declined", "closed"] as const satisfies readonly ProposalPhase[];
const SORTS = ["latest", "want", "votes"] as const satisfies readonly ProposalSort[];
const PAGE_SIZE = 20;

const PHASE_LABEL: Record<ProposalPhase, string> = {
  voting: "投票中",
  planned: "待做",
  done: "已上线",
  declined: "未通过",
  closed: "已结束"
};

const PHASE_BADGE: Record<ProposalPhase, "info" | "warning" | "success" | "secondary" | "outline"> = {
  voting: "info",
  planned: "warning",
  done: "success",
  declined: "secondary",
  closed: "outline"
};

const SORT_LABEL: Record<ProposalSort, string> = { latest: "最新提交", want: "想要最多", votes: "参与最多" };

const URL_OPTIONS = { history: "replace", clearOnDefault: true } as const;

export function DeskProposals() {
  const [appId, setAppId] = useAppScope();
  const [phase, setPhase] = useQueryState("phase", parseAsStringLiteral(PHASES).withOptions(URL_OPTIONS));
  const [sort, setSort] = useQueryState("psort", parseAsStringLiteral(SORTS).withDefault("latest").withOptions(URL_OPTIONS));
  const [page, setPage] = useQueryState("ppage", parseAsInteger.withDefault(1).withOptions(URL_OPTIONS));
  const appsQuery = useTicketAppsQuery("feedback");
  const query = useProposalsQuery({ appid: appId, phase: phase ?? undefined, sort, page, limit: PAGE_SIZE });

  const counts = query.data?.phases ?? {};
  const all = PHASES.reduce((sum, key) => sum + (counts[key] ?? 0), 0);
  const totalPages = query.data?.totalPages ?? 0;

  // 换筛选回到第一页
  const pickPhase = (next: ProposalPhase | null) => void Promise.all([setPhase(next), setPage(null)]);
  const pickApp = (next: number | undefined) => {
    setAppId(next);
    void setPage(null);
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <AppScopePicker apps={appsQuery.data ?? []} loading={appsQuery.isLoading} value={appId} onChange={pickApp} label="提议范围" />
        <nav aria-label="提议阶段" className="flex flex-wrap items-center gap-0.5 rounded-xl bg-muted/70 p-1">
          <PhaseTab active={phase === null} label="全部" count={all} onClick={() => pickPhase(null)} />
          {PHASES.map((key) => (
            <PhaseTab key={key} active={phase === key} label={PHASE_LABEL[key]} count={counts[key] ?? 0} onClick={() => pickPhase(key)} />
          ))}
        </nav>
        <Select value={sort} onValueChange={(next) => void Promise.all([setSort(next as ProposalSort), setPage(null)])}>
          <SelectTrigger className="ml-auto h-9 w-36" aria-label="排序">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SORTS.map((key) => (
              <SelectItem key={key} value={key}>
                {SORT_LABEL[key]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <p className="text-xs leading-5 text-muted-foreground">
        开了「公开提议」的反馈分类，提交后同应用的用户都能看到并投票 7 天。期满想要多于不想要进入待做，否则不再对用户公开；
        标为已解决即对用户显示已上线，不采纳则不再公开。用户在投票中只看到参与人数，结束后才看到想要与不想要各多少。
      </p>

      {query.isError ? (
        <ErrorBlock onRetry={() => void query.refetch()} />
      ) : query.isLoading ? (
        <div className="flex flex-col gap-2">
          {Array.from({ length: 5 }, (_, index) => (
            <Skeleton key={index} className="h-24 rounded-xl" />
          ))}
        </div>
      ) : (query.data?.items.length ?? 0) === 0 ? (
        <Empty className="rounded-xl border border-dashed py-14">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Lightbulb />
            </EmptyMedia>
            <EmptyTitle>{phase ? `没有${PHASE_LABEL[phase]}的提议` : "还没有新功能提议"}</EmptyTitle>
            <EmptyDescription>用户在公开提议分类下提交的反馈会出现在这里。分类的公开开关在「分类与快捷回复」里。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <ul className={cn("flex flex-col gap-2 transition-opacity", query.isPlaceholderData && "opacity-60")}>
          {query.data?.items.map((item) => (
            <ProposalRow key={item.id} item={item} />
          ))}
        </ul>
      )}

      {totalPages > 1 ? (
        <div className="flex items-center justify-end gap-2 text-sm text-muted-foreground">
          <span className="tabular-nums">
            第 {page} / {totalPages} 页 · 共 {query.data?.total ?? 0} 条
          </span>
          <Button size="icon-sm" variant="outline" aria-label="上一页" disabled={page <= 1} onClick={() => void setPage(page - 1)}>
            <ChevronLeft />
          </Button>
          <Button size="icon-sm" variant="outline" aria-label="下一页" disabled={page >= totalPages} onClick={() => void setPage(page + 1)}>
            <ChevronRight />
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function PhaseTab({ active, label, count, onClick }: { active: boolean; label: string; count: number; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? "page" : undefined}
      className={cn(
        "flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/40",
        active ? "bg-background font-medium text-foreground shadow-sm ring-1 ring-border/60" : "text-muted-foreground hover:text-foreground"
      )}
    >
      {label}
      <span className="text-[11px] tabular-nums text-muted-foreground">{count}</span>
    </button>
  );
}

function ProposalRow({ item }: { item: TicketItem }) {
  const desk = useDesk();
  const stats = item.proposal;
  return (
    <li>
      <Link
        href={deskLink(desk, item.id)}
        className="flex flex-col gap-4 rounded-xl border bg-card p-4 outline-none transition-colors hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring/40 md:flex-row md:items-center"
      >
        <div className="flex min-w-0 flex-1 gap-3">
          <PersonAvatar name={item.requesterName} src={item.requesterAvatar} />
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <div className="flex min-w-0 items-center gap-2">
              <span className="truncate font-medium text-foreground">{item.title}</span>
              {(item.imageCount ?? 0) > 0 ? (
                <span className="flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground">
                  <ImageIcon className="size-3.5" />
                  {item.imageCount}
                </span>
              ) : null}
            </div>
            {item.preview ? <p className="line-clamp-2 text-sm text-muted-foreground">{item.preview}</p> : null}
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
              <span className="flex min-w-0 items-center gap-1.5">
                <AppMark appid={item.appid} name={item.appName ?? ""} className="size-4 text-[9px]" />
                <span className="truncate">{item.appName || `应用 #${item.appid}`}</span>
              </span>
              <span aria-hidden>·</span>
              <span className="truncate">{item.requesterName}</span>
              <span aria-hidden>·</span>
              <span title={formatDateTime(item.createdAt)}>{formatRelativeTime(item.createdAt)}提交</span>
              <StatusBadge status={item.status} />
            </div>
          </div>
        </div>
        {stats ? <VotePanel stats={stats} /> : null}
      </Link>
    </li>
  );
}

/** 阶段、截止时刻与票数；提议列表每行右侧与反馈详情的「新功能提议」区块共用 */
export function VotePanel({ stats, className }: { stats: ProposalStats; className?: string }) {
  const total = stats.wantCount + stats.unwantCount;
  return (
    <div className={cn("flex w-full shrink-0 flex-col gap-2 md:w-64", className)}>
      <div className="flex items-center justify-between gap-2">
        <Badge variant={PHASE_BADGE[stats.phase]}>{stats.phaseText || PHASE_LABEL[stats.phase]}</Badge>
        <span className="flex items-center gap-1 text-xs text-muted-foreground" title={formatDateTime(stats.votingEndsAt)}>
          <Clock className="size-3.5" />
          {votingText(stats)}
        </span>
      </div>
      <Meter
        segments={[
          { value: stats.wantCount, className: "bg-emerald-500", label: `想要 ${stats.wantCount}` },
          { value: stats.unwantCount, className: "bg-rose-400", label: `不想要 ${stats.unwantCount}` }
        ]}
      />
      <div className="flex items-center gap-3 text-xs tabular-nums">
        <span className="flex items-center gap-1 text-emerald-700 dark:text-emerald-400">
          <ThumbsUp className="size-3.5" />
          想要 {stats.wantCount}
        </span>
        <span className="flex items-center gap-1 text-rose-600 dark:text-rose-400">
          <ThumbsDown className="size-3.5" />
          不想要 {stats.unwantCount}
        </span>
        <span className="ml-auto text-muted-foreground">{total} 人参与</span>
      </div>
    </div>
  );
}

function votingText(stats: ProposalStats) {
  const left = new Date(stats.votingEndsAt).getTime() - Date.now();
  if (stats.phase === "voting" && left > 0) return `还剩 ${formatDuration(left)}`;
  return `${formatDateTime(stats.votingEndsAt)} 截止`;
}

function ErrorBlock({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed py-12 text-center">
      <TonalIcon icon={TriangleAlert} tone="rose" />
      <p className="text-sm text-muted-foreground">提议加载失败</p>
      <Button size="sm" variant="outline" onClick={onRetry}>
        <RefreshCw />
        重试
      </Button>
    </div>
  );
}
