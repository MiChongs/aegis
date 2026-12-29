"use client";

import { useCallback, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { parseAsInteger, parseAsStringLiteral, useQueryState } from "nuqs";
import { ChevronLeft, ChevronRight, ImageIcon, Lightbulb, RefreshCw, TriangleAlert, X } from "lucide-react";
import { TonalIcon } from "@/components/apps/detail/app-detail-kit";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { AppScopePicker, useAppScope } from "@/components/tickets/ticket-analytics";
import { PersonAvatar, formatDateTime, formatRelativeTime } from "@/components/tickets/ticket-shared";
import type { ProposalPhase, ProposalSort, TicketItem } from "@/lib/api/tickets";
import { useProposalsQuery, useTicketAppsQuery } from "@/lib/ticket-hooks";
import { cn } from "@/lib/utils";
import { AppMark } from "./desk-app-rail";
import type { DeskComposerHandle } from "./desk-composer";
import { DeskContextPanel, type ContextTab } from "./desk-context-panel";
import { deskLink, useDesk } from "./desk-context";
import { PROPOSAL_PHASES, PROPOSAL_PHASE_LABEL, VotePanel } from "./desk-proposal-phase";
import { DeskThread } from "./desk-thread";

// 新功能提议（后端 docs/feedback-proposals.md），意见反馈页的一个页签。
//
// 公开分类下提交的反馈对同应用的用户公开投票 7 天：期满想要多于不想要进「待做」，否则不再公开。
// 提议不在反馈台里出现（反馈台的列表、统计与应用栏都排除了提议），只在这里按五个阶段处理：
// 投票中、待做、已上线、未通过、已结束。点开一条在本页右侧打开详情，回复、备注与反馈台同一套会话，
// 改阶段用页头的阶段胶囊，工单状态由后端跟着改（desk-proposal-phase.tsx）。
// 地址栏：?tab=proposals&phase=planned&psort=want&ppage=2&pid=123，应用范围 ?app= 与统计分析页签共用。

const SORTS = ["latest", "want", "votes"] as const satisfies readonly ProposalSort[];
const PAGE_SIZE = 20;

const SORT_LABEL: Record<ProposalSort, string> = { latest: "最新提交", want: "想要最多", votes: "参与最多" };

const URL_OPTIONS = { history: "replace", clearOnDefault: true } as const;

export function DeskProposals() {
  const [appId, setAppId] = useAppScope();
  const [phase, setPhase] = useQueryState("phase", parseAsStringLiteral(PROPOSAL_PHASES).withOptions(URL_OPTIONS));
  const [sort, setSort] = useQueryState("psort", parseAsStringLiteral(SORTS).withDefault("latest").withOptions(URL_OPTIONS));
  const [page, setPage] = useQueryState("ppage", parseAsInteger.withDefault(1).withOptions(URL_OPTIONS));
  const [openId, setOpenId] = useQueryState("pid", parseAsInteger.withOptions(URL_OPTIONS));
  const appsQuery = useTicketAppsQuery("feedback");
  const query = useProposalsQuery({ appid: appId, phase: phase ?? undefined, sort, page, limit: PAGE_SIZE });

  const counts = query.data?.phases ?? {};
  const all = PROPOSAL_PHASES.reduce((sum, key) => sum + (counts[key] ?? 0), 0);
  const totalPages = query.data?.totalPages ?? 0;
  const items = query.data?.items ?? [];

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
          {PROPOSAL_PHASES.map((key) => (
            <PhaseTab key={key} active={phase === key} label={PROPOSAL_PHASE_LABEL[key]} count={counts[key] ?? 0} onClick={() => pickPhase(key)} />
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
        开了「公开提议」的反馈分类，提交后同应用的用户都能看到并投票 7 天，期满想要多于不想要进入待做，否则为未通过、不再对用户公开。
        处理人可以在详情页头直接改阶段：定为待做会结束投票；标为已上线、定为未通过、结束提议时可以写一段说明发给提议人。
        用户在投票中只看到参与人数，结束后才看到想要与不想要各多少。
      </p>

      {query.isError ? (
        <ErrorBlock onRetry={() => void query.refetch()} />
      ) : query.isLoading ? (
        <div className="flex flex-col gap-2">
          {Array.from({ length: 5 }, (_, index) => (
            <Skeleton key={index} className="h-24 rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <Empty className="rounded-xl border border-dashed py-14">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Lightbulb />
            </EmptyMedia>
            <EmptyTitle>{phase ? `没有${PROPOSAL_PHASE_LABEL[phase]}的提议` : "还没有新功能提议"}</EmptyTitle>
            <EmptyDescription>用户提交的公开提议会显示在这里。可在「设置」顶部管理提议提交，在「设置 → 分类」中选择公开的分类。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <ul className={cn("flex flex-col gap-2 transition-opacity", query.isPlaceholderData && "opacity-60")}>
          {items.map((item) => (
            <ProposalRow key={item.id} item={item} active={item.id === openId} onOpen={() => void setOpenId(item.id)} />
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

      <ProposalSheet id={openId} items={items} onSelect={(id) => void setOpenId(id)} />
    </div>
  );
}

/** 右侧抽屉里的提议详情：与反馈台同一套会话（DeskThread），资料栏按需浮在上面 */
function ProposalSheet({ id, items, onSelect }: { id: number | null; items: TicketItem[]; onSelect: (id: number | null) => void }) {
  const desk = useDesk();
  const router = useRouter();
  const composerRef = useRef<DeskComposerHandle>(null);
  const [panelOpen, setPanelOpen] = useState(false);
  const [panelTab, setPanelTab] = useState<ContextTab>("user");
  const index = id ? items.findIndex((item) => item.id === id) : -1;
  const step = useCallback(
    (direction: 1 | -1) => {
      const next = items[index + direction];
      if (next) onSelect(next.id);
    },
    [items, index, onSelect]
  );

  return (
    <Sheet
      open={id !== null}
      onOpenChange={(open) => {
        if (!open) {
          setPanelOpen(false);
          onSelect(null);
        }
      }}
    >
      <SheetContent side="right" showCloseButton={false} className="w-full gap-0 p-0 sm:max-w-3xl">
        <SheetTitle className="sr-only">提议详情</SheetTitle>
        <div className="relative h-full overflow-hidden bg-background">
          {id !== null ? (
            <DeskThread
              key={id}
              ticketId={id}
              onClose={() => onSelect(null)}
              onStep={step}
              canStep={{ prev: index > 0, next: index >= 0 && index < items.length - 1 }}
              composerRef={composerRef}
              panelOpen={panelOpen}
              onTogglePanel={() => setPanelOpen((open) => !open)}
              onShowUser={() => {
                setPanelTab("user");
                setPanelOpen(true);
              }}
              onCompose={(mode) => composerRef.current?.focus(mode)}
            >
              {(ticket) =>
                panelOpen ? (
                  <aside className="absolute inset-y-0 right-0 z-30 w-[min(20rem,100%)] border-l bg-background shadow-xl">
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      onClick={() => setPanelOpen(false)}
                      aria-label="收起资料"
                      className="absolute right-2 top-2.5 z-10"
                    >
                      <X />
                    </Button>
                    <DeskContextPanel
                      ticket={ticket}
                      tab={panelTab}
                      onTabChange={setPanelTab}
                      // 资料栏里点开提议人的其他反馈：普通反馈去反馈台
                      onOpenFeedback={(other) => router.push(deskLink(desk, other))}
                    />
                  </aside>
                ) : null
              }
            </DeskThread>
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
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

function ProposalRow({ item, active, onOpen }: { item: TicketItem; active: boolean; onOpen: () => void }) {
  const stats = item.proposal;
  return (
    <li>
      <button
        type="button"
        onClick={onOpen}
        aria-current={active ? "true" : undefined}
        className={cn(
          "flex w-full flex-col gap-4 rounded-xl border bg-card p-4 text-left outline-none transition-colors hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring/40 md:flex-row md:items-center",
          active && "border-primary/40 bg-muted/40"
        )}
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
              {item.messageCount > 1 ? (
                <>
                  <span aria-hidden>·</span>
                  <span>{item.messageCount - 1} 条回复</span>
                </>
              ) : null}
            </div>
          </div>
        </div>
        {stats ? <VotePanel stats={stats} /> : null}
      </button>
    </li>
  );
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
