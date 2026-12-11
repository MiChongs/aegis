"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { ArrowRight, CircleCheck, ListChecks, RefreshCw } from "lucide-react";
import { AutoSkeleton } from "@/components/ui/auto-skeleton";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { AttentionFilter, AttentionGroup, AttentionQueue } from "@/lib/api/attention";
import { useDashboardAttentionQuery } from "@/lib/attention-hooks";
import { formatCompact } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { CardEmpty, OverviewCard } from "../overview-kit";
import { ATTENTION_GROUPS, itemHref, queueHref, queueMeta } from "./attention-catalog";
import { AttentionFilterMenu } from "./attention-filter";
import { AlertStrip, AppStack, QueueIcon, appBreakdown, formatWaited, pickFirst, queueFacts, sortQueues, urgencyText } from "./attention-kit";
import { AttentionSheet } from "./attention-sheet";

/**
 * 待处理：各业务里等着当前管理员动手的队列（docs/dashboard-attention.md，控制台约定见 aegis-console/CLAUDE.md「待处理」）。
 *
 * 自上而下：标题行（总数与超时数、应用范围、刷新、全部）→ 最先处理（已超时且等得最久的一条）→
 * 分组胶囊 → 队列行（点整行展开最久的几条与按应用分布，默认展开第一行）→ 安全提醒。
 * 手机上标题行只留「全部」，队列行点了直接去处理页，不展开。
 * 卡片与左边的趋势同高：队列列表不参与撑高（contain: size），在卡片里滚动；完整内容在「全部待处理」面板。
 */
export function AttentionCard({ className }: { className?: string }) {
  const [filter, setFilter] = useState<AttentionFilter>({});
  const [group, setGroup] = useState<AttentionGroup | "all">("all");
  // undefined：还没动过，展开当前列表的第一行；null：全部收起
  const [expanded, setExpanded] = useState<string | null | undefined>(undefined);
  const [sheetOpen, setSheetOpen] = useState(false);
  const query = useDashboardAttentionQuery(filter);
  const now = query.dataUpdatedAt;

  const queues = useMemo(() => sortQueues(query.data?.queues ?? []), [query.data]);
  const alerts = query.data?.alerts ?? [];
  const total = queues.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.count), 0);
  const urgent = queues.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.urgent), 0);
  const first = useMemo(() => pickFirst(queues), [queues]);

  const groups = ATTENTION_GROUPS.map((meta) => ({
    ...meta,
    count: queues.filter((queue) => queue.group === meta.key && !queue.failed).reduce((sum, queue) => sum + queue.count, 0)
  })).filter((item) => item.count > 0);
  // 当前分组被处理空了就回到「全部」
  const activeGroup = group !== "all" && groups.some((item) => item.key === group) ? group : "all";
  const shown = activeGroup === "all" ? queues : queues.filter((queue) => queue.group === activeGroup);
  const openKey = expanded === undefined ? shown.find((queue) => !queue.failed)?.key : expanded;

  const loading = query.isLoading;
  const empty = !loading && queues.length === 0;

  return (
    <OverviewCard
      icon={ListChecks}
      tone={urgent > 0 ? "rose" : total > 0 ? "amber" : "muted"}
      title="待处理"
      description={
        loading ? undefined : total > 0 ? (
          <span className="tabular-nums">
            {total.toLocaleString("zh-CN")} 项
            {urgent > 0 ? <span className="text-rose-600 dark:text-rose-400"> · 超时 {urgent.toLocaleString("zh-CN")}</span> : null}
          </span>
        ) : null
      }
      className={cn("lg:h-full", className)}
      contentClassName="gap-3 px-0 sm:px-0"
      action={
        <>
          <AttentionFilterMenu value={filter} onChange={setFilter} className="hidden sm:inline-flex" />
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label="刷新"
                className="hidden sm:inline-flex"
                onClick={() => void query.refetch()}
                disabled={query.isFetching}
              >
                {query.isFetching && !loading ? <Spinner className="size-3" /> : <RefreshCw />}
              </Button>
            </TooltipTrigger>
            <TooltipContent>{now ? `更新于 ${formatCompact(now, "")}` : "刷新"}</TooltipContent>
          </Tooltip>
          <Button variant="ghost" size="xs" className="text-muted-foreground" onClick={() => setSheetOpen(true)} disabled={loading}>
            全部
            <ArrowRight />
          </Button>
        </>
      }
      footer={alerts.length > 0 ? <AlertStrip alerts={alerts} /> : undefined}
    >
      {loading ? (
        // 骨架只在首次加载时出现；加载完直接渲染在卡片内容区里，列表才能接上卡片的高度（AutoSkeleton 会多包几层）
        <AutoSkeleton loading>
          <ul className="flex flex-col gap-0.5 px-2">
            {PLACEHOLDER.map((queue) => (
              <QueueRow key={queue.key} queue={queue} now={0} open={false} onToggle={() => undefined} />
            ))}
          </ul>
        </AutoSkeleton>
      ) : empty ? (
        <CardEmpty icon={CircleCheck} title="暂无待处理事项" />
      ) : (
        <>
          {first ? (
            <div className="mx-4 flex flex-col gap-0.5 rounded-[10px] border border-rose-200/70 bg-rose-50 px-3 py-2.5 sm:mx-5 sm:flex-row sm:items-center sm:gap-2.5 dark:border-rose-500/20 dark:bg-rose-500/10">
              <span className="shrink-0 self-start text-[11px] font-semibold text-rose-700 sm:self-auto sm:rounded-[5px] sm:bg-rose-100 sm:px-1.5 sm:py-0.5 dark:text-rose-300 sm:dark:bg-rose-500/20">
                最先处理
              </span>
              <div className="min-w-0 flex-1">
                <p className="truncate text-[13px] font-medium">
                  {queueMeta(first.queue.key)?.label} · {first.item.title || first.item.id}
                </p>
                <div className="mt-1 flex items-center gap-2 sm:mt-0">
                  <p className="min-w-0 flex-1 truncate text-[11px] text-rose-800/80 dark:text-rose-300/80">
                    {[first.item.appName, urgencyText(first.queue, first.item, now)].filter(Boolean).join(" · ")}
                  </p>
                  <Button asChild size="sm" className="shrink-0 sm:hidden">
                    <Link href={itemHref(first.queue, first.item)}>处理</Link>
                  </Button>
                </div>
              </div>
              <Button asChild size="xs" className="hidden shrink-0 sm:inline-flex">
                <Link href={itemHref(first.queue, first.item)}>处理</Link>
              </Button>
            </div>
          ) : null}

          {groups.length > 0 ? (
            <div role="tablist" aria-label="分组" className="-mb-1 flex gap-1.5 overflow-x-auto px-4 sm:flex-wrap sm:px-5">
              <GroupChip label="全部" count={total} active={activeGroup === "all"} onClick={() => setGroup("all")} />
              {groups.map((item) => (
                <GroupChip
                  key={item.key}
                  label={item.label}
                  count={item.count}
                  active={activeGroup === item.key}
                  onClick={() => setGroup(item.key)}
                />
              ))}
            </div>
          ) : null}

          <ul className="flex max-h-[28rem] min-h-0 flex-col gap-0.5 overflow-y-auto px-1.5 sm:px-2 lg:max-h-none lg:min-h-[12rem] lg:flex-1 lg:[contain:size]">
            {shown.map((queue) => (
              <QueueRow
                key={queue.key}
                queue={queue}
                now={now}
                open={openKey === queue.key}
                onToggle={() => setExpanded(openKey === queue.key ? null : queue.key)}
              />
            ))}
          </ul>
        </>
      )}

      <AttentionSheet
        open={sheetOpen}
        onOpenChange={setSheetOpen}
        queues={queues}
        alerts={alerts}
        filter={filter}
        onFilterChange={setFilter}
        now={now}
        fetching={query.isFetching}
      />
    </OverviewCard>
  );
}

function GroupChip({ label, count, active, onClick }: { label: string; count: number; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={cn(
        "inline-flex h-7.5 shrink-0 items-center gap-1.5 rounded-full border px-2.5 text-xs transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none sm:h-6.5 sm:px-[9px]",
        active ? "border-foreground bg-foreground text-background" : "border-border bg-background text-foreground/80 hover:bg-muted"
      )}
    >
      {label}
      <span className={cn("font-data text-[11px] tabular-nums", active ? "text-background/75" : "text-muted-foreground")}>
        {count.toLocaleString("zh-CN")}
      </span>
    </button>
  );
}

const ROW_FOCUS = "focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none";

/**
 * 队列行。桌面点整行展开或收起（展开里有「前往处理」）；手机点了直接去处理页。
 * 统计失败的行没有可展开的内容，桌面上也直接去处理页。
 */
function QueueRow({ queue, now, open, onToggle }: { queue: AttentionQueue; now: number; open: boolean; onToggle: () => void }) {
  const meta = queueMeta(queue.key);
  if (!meta) return null;
  const href = queueHref(queue);
  const facts = queue.failed ? ["统计失败"] : queueFacts(queue, now);
  const body = (
    <>
      <QueueIcon queue={queue} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px] font-medium">{meta.label}</span>
        <span className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-muted-foreground">
          <AppStack apps={queue.apps} className="hidden sm:inline-flex" />
          <span className="truncate">{facts.join(" · ")}</span>
        </span>
      </span>
      {queue.urgent > 0 && !queue.failed && meta.urgent ? (
        <span className="shrink-0 rounded-[5px] bg-rose-500/10 px-1.5 py-0.5 text-[11px] text-rose-700 tabular-nums dark:text-rose-400">
          {meta.urgent(queue.urgent)}
        </span>
      ) : null}
      <span className="min-w-7 shrink-0 text-right font-data text-[15px] font-semibold tabular-nums">
        {queue.failed ? "—" : queue.count.toLocaleString("zh-CN")}
      </span>
    </>
  );
  const rowClass = "w-full items-center gap-2.5 rounded-[9px] px-2.5 text-left transition-colors hover:bg-muted/60";

  return (
    <li>
      <Link href={href} className={cn("flex min-h-11 py-2.5 sm:hidden", rowClass, ROW_FOCUS)}>
        {body}
      </Link>
      {queue.failed ? (
        <Link href={href} className={cn("hidden py-2 sm:flex", rowClass, ROW_FOCUS)}>
          {body}
        </Link>
      ) : (
        <button type="button" aria-expanded={open} onClick={onToggle} className={cn("hidden py-2 sm:flex", rowClass, ROW_FOCUS)}>
          {body}
        </button>
      )}
      {open && !queue.failed ? (
        <div className="mt-0.5 mr-2.5 mb-2 ml-12 hidden flex-col gap-1.5 rounded-[9px] border px-2.5 py-2 sm:flex">
          {queue.items.slice(0, 3).map((item) => (
            <Link
              key={item.id}
              href={itemHref(queue, item)}
              className={cn("flex min-w-0 items-center gap-2 rounded-sm text-xs text-foreground/90 hover:text-foreground", ROW_FOCUS)}
            >
              <span className="min-w-0 flex-1 truncate">{item.title || item.subtitle || item.id}</span>
              <span className="shrink-0 text-muted-foreground/80 tabular-nums">{formatWaited(item.at, now)}</span>
            </Link>
          ))}
          <div className={cn("flex items-center gap-2 text-xs", queue.items.length > 0 && "border-t pt-1.5")}>
            <span className="min-w-0 flex-1 truncate text-muted-foreground">{appBreakdown(queue.apps)}</span>
            <Link href={href} className="shrink-0 text-primary hover:underline">
              前往处理
            </Link>
          </div>
        </div>
      ) : null}
    </li>
  );
}

/** 加载期间给骨架量尺寸用的占位行（内容不可见，长度接近真实值） */
const PLACEHOLDER: AttentionQueue[] = (["feedback_open", "ticket_open", "order_unfulfilled", "ban_appeal", "crash_issue"] as const).map(
  (key, index) => ({
    key,
    group: "desk",
    count: 10 + index,
    urgent: 0,
    facets: { unassigned: 12, mine: 3, suggested: 2, reports: 40, stuck: 1 },
    apps: [],
    items: []
  })
);
