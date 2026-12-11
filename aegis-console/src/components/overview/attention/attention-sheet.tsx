"use client";

import { useRef, useState } from "react";
import Link from "next/link";
import { CircleCheck } from "lucide-react";
import { AppMark } from "@/components/service-desk/desk-app-rail";
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Spinner } from "@/components/ui/spinner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { AttentionAlert, AttentionFilter, AttentionQueue } from "@/lib/api/attention";
import { formatCompact } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { ATTENTION_GROUPS, itemHref, queueHref, queueMeta } from "./attention-catalog";
import { AttentionFilterMenu, AttentionOwnedToggle } from "./attention-filter";
import { AlertStrip, formatWaited } from "./attention-kit";

/**
 * 全部待处理：卡片里放不下的完整视图。左边分组导航（跟着滚动高亮当前分组；窄屏变成顶部一行胶囊），
 * 右边每类队列一张卡：按应用的分布表 + 等得最久的几条。应用范围与卡片共用。
 */
export function AttentionSheet({
  open,
  onOpenChange,
  queues,
  alerts,
  filter,
  onFilterChange,
  now,
  fetching
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  queues: AttentionQueue[];
  alerts: AttentionAlert[];
  filter: AttentionFilter;
  onFilterChange: (next: AttentionFilter) => void;
  now: number;
  fetching: boolean;
}) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const [current, setCurrent] = useState<string | null>(null);
  const total = queues.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.count), 0);
  const urgent = queues.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.urgent), 0);
  const groups = ATTENTION_GROUPS.map((meta) => {
    const items = queues.filter((queue) => queue.group === meta.key);
    return { ...meta, queues: items, count: items.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.count), 0) };
  }).filter((group) => group.queues.length > 0);
  const sections = [...groups.map((group) => group.key as string), ...(alerts.length > 0 ? ["alerts"] : [])];
  const active = current && sections.includes(current) ? current : sections[0];

  // 只滚面板自己的滚动区；scrollIntoView 会连带滚动外层。滚动区是 relative，各分组的 offsetTop 相对它计算
  const jump = (key: string) => {
    const container = scrollRef.current;
    const target = container?.querySelector<HTMLElement>(`[data-group="${key}"]`);
    if (container && target) {
      setCurrent(key);
      container.scrollTo({ top: target.offsetTop - 12, behavior: "smooth" });
    }
  };

  // 滚动时高亮顶部所在的分组；滚到底时高亮最后一个（最后一组可能矮到顶不上去）
  const onScroll = () => {
    const container = scrollRef.current;
    if (!container) return;
    const nodes = Array.from(container.querySelectorAll<HTMLElement>("[data-group]"));
    if (nodes.length === 0) return;
    const atBottom = container.scrollTop + container.clientHeight >= container.scrollHeight - 2;
    let key = nodes[0]!.dataset.group ?? null;
    for (const node of nodes) {
      if (node.offsetTop - container.scrollTop <= 24) key = node.dataset.group ?? key;
    }
    if (atBottom) key = nodes[nodes.length - 1]!.dataset.group ?? key;
    if (key !== current) setCurrent(key);
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="w-[780px] gap-0 p-0">
        <SheetHeader className="flex-row items-center gap-3 border-b px-5 py-4 pr-14">
          <div className="min-w-0 flex-1">
            <SheetTitle className="text-[17px] font-semibold">全部待处理</SheetTitle>
            <SheetDescription className="text-xs tabular-nums">
              {total.toLocaleString("zh-CN")} 项{urgent > 0 ? ` · 超时 ${urgent.toLocaleString("zh-CN")}` : ""}
              {now ? ` · 更新于 ${formatCompact(now, "")}` : ""}
            </SheetDescription>
          </div>
          {fetching ? <Spinner className="size-3.5 text-muted-foreground" /> : null}
          <AttentionOwnedToggle value={filter} onChange={onFilterChange} className="hidden sm:inline-flex" />
          <AttentionFilterMenu value={filter} onChange={onFilterChange} withOwned={false} size="sm" />
        </SheetHeader>

        {groups.length === 0 ? (
          <Empty className="flex-1">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <CircleCheck />
              </EmptyMedia>
              <EmptyTitle className="text-sm">暂无待处理事项</EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <div className="flex min-h-0 flex-1 flex-col md:flex-row">
            <nav aria-label="分组" className="flex shrink-0 gap-1.5 overflow-x-auto border-b px-5 py-2.5 md:w-42 md:flex-col md:gap-0.5 md:border-r md:border-b-0 md:px-2.5 md:py-3">
              {groups.map((group) => (
                <NavItem
                  key={group.key}
                  label={group.label}
                  count={group.count}
                  dot={GROUP_DOT[group.tone]}
                  active={active === group.key}
                  onClick={() => jump(group.key)}
                />
              ))}
              {alerts.length > 0 ? (
                <NavItem label="提醒" count={alerts.length} dot="bg-rose-500" active={active === "alerts"} onClick={() => jump("alerts")} />
              ) : null}
            </nav>

            <div ref={scrollRef} onScroll={onScroll} className="relative min-h-0 flex-1 overflow-y-auto px-5 pt-4 pb-6">
              <div className="flex flex-col gap-6">
                {groups.map((group) => (
                  <section key={group.key} data-group={group.key} className="flex flex-col gap-3.5">
                    <h3 className="text-xs font-semibold text-muted-foreground">
                      {group.label} · <span className="tabular-nums">{group.count.toLocaleString("zh-CN")}</span>
                    </h3>
                    {group.queues.map((queue) => (
                      <QueueSection key={queue.key} queue={queue} now={now} />
                    ))}
                  </section>
                ))}
                {alerts.length > 0 ? (
                  <section data-group="alerts" className="flex flex-col gap-3.5">
                    <h3 className="text-xs font-semibold text-muted-foreground">提醒</h3>
                    <div className="rounded-xl border px-3.5 py-3">
                      <AlertStrip alerts={alerts} />
                    </div>
                  </section>
                ) : null}
              </div>
            </div>
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

const GROUP_DOT: Record<string, string> = {
  sky: "bg-sky-500",
  emerald: "bg-emerald-500",
  violet: "bg-violet-500",
  amber: "bg-amber-500",
  muted: "bg-muted-foreground"
};

function NavItem({ label, count, dot, active, onClick }: { label: string; count: number; dot: string; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-current={active ? "true" : undefined}
      onClick={onClick}
      className={cn(
        "flex shrink-0 items-center gap-2 rounded-lg border px-2.5 py-1 text-xs transition-colors hover:bg-muted md:border-transparent md:py-2 md:text-[13px]",
        active && "bg-muted"
      )}
    >
      <span className={cn("size-2 rounded-[3px]", dot)} />
      <span className="md:flex-1 md:text-left">{label}</span>
      <span className="font-data text-xs text-muted-foreground tabular-nums">{count.toLocaleString("zh-CN")}</span>
    </button>
  );
}

function QueueSection({ queue, now }: { queue: AttentionQueue; now: number }) {
  const meta = queueMeta(queue.key);
  if (!meta) return null;
  const hasApps = queue.apps.length > 0;

  return (
    <article className="overflow-hidden rounded-xl border">
      <header className="flex items-center gap-2.5 border-b bg-muted/40 px-3.5 py-3">
        <h4 className="min-w-0 flex-1 truncate text-sm font-semibold">{meta.label}</h4>
        {queue.failed ? <span className="shrink-0 text-[11px] text-muted-foreground">统计失败</span> : null}
        {queue.urgent > 0 && !queue.failed && meta.urgent ? (
          <span className="shrink-0 rounded-[5px] bg-rose-500/10 px-1.5 py-0.5 text-[11px] text-rose-700 tabular-nums dark:text-rose-400">
            {meta.urgent(queue.urgent)}
          </span>
        ) : null}
        <span className="font-data text-base font-semibold tabular-nums">{queue.failed ? "—" : queue.count.toLocaleString("zh-CN")}</span>
        <Link href={queueHref(queue)} className="shrink-0 text-xs text-primary hover:underline">
          前往处理
        </Link>
      </header>

      {queue.failed ? null : (
        <div className={cn("grid", hasApps && "md:grid-cols-2")}>
          {hasApps ? (
            <div className="min-w-0 border-b px-3.5 py-2.5 md:border-r md:border-b-0">
              <p className="mb-1.5 text-[11px] text-muted-foreground">按应用</p>
              <Table className="text-xs">
                <TableHeader>
                  <TableRow className="hover:bg-transparent">
                    <TableHead className="h-6 px-0 text-[11px] font-normal text-muted-foreground/70">应用</TableHead>
                    <TableHead className="h-6 px-0 text-right text-[11px] font-normal text-muted-foreground/70">数量</TableHead>
                    <TableHead className="h-6 px-0 text-right text-[11px] font-normal text-muted-foreground/70">超时</TableHead>
                    <TableHead className="h-6 px-0 text-right text-[11px] font-normal text-muted-foreground/70">最久</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {queue.apps.map((app) => (
                    <TableRow key={app.appid}>
                      <TableCell className="max-w-0 px-0 py-1.5">
                        <Link href={queueHref(queue, app)} className="flex min-w-0 items-center gap-1.5 hover:underline">
                          <AppMark appid={app.appid} name={app.name || app.appKey} className="size-4 rounded-[4px] text-[9px]" />
                          <span className="truncate">{app.name || app.appKey}</span>
                        </Link>
                      </TableCell>
                      <TableCell className="px-0 py-1.5 text-right font-data tabular-nums">{app.count.toLocaleString("zh-CN")}</TableCell>
                      <TableCell
                        className={cn(
                          "px-0 py-1.5 text-right font-data tabular-nums",
                          app.urgent > 0 ? "text-rose-700 dark:text-rose-400" : "text-muted-foreground/70"
                        )}
                      >
                        {app.urgent > 0 ? app.urgent.toLocaleString("zh-CN") : "—"}
                      </TableCell>
                      <TableCell className="px-0 py-1.5 text-right text-muted-foreground">{formatWaited(app.oldestAt, now)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          ) : null}
          <div className="min-w-0 px-3.5 py-2.5">
            <p className="mb-1.5 text-[11px] text-muted-foreground">等得最久</p>
            <ul className="flex flex-col gap-0.5">
              {queue.items.map((item) => (
                <li key={item.id}>
                  <Link
                    href={itemHref(queue, item)}
                    className="flex min-w-0 items-center gap-2 rounded-sm py-1 text-xs text-foreground/90 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
                  >
                    <span className="min-w-0 flex-1 truncate">{item.title || item.subtitle || item.id}</span>
                    <span className={cn("shrink-0 tabular-nums", item.urgent ? "text-rose-700 dark:text-rose-400" : "text-muted-foreground")}>
                      {formatWaited(item.at, now)}
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </div>
        </div>
      )}
    </article>
  );
}
