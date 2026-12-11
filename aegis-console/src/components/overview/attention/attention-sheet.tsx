"use client";

import { useRef } from "react";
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
import { AttentionFilterMenu } from "./attention-filter";
import { AlertStrip, QueueIcon, formatDue, formatWaited, queueFacts } from "./attention-kit";

/**
 * 全部待处理：卡片里放不下的完整视图。左边分组导航（窄屏变成顶部一行胶囊），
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
  const total = queues.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.count), 0);
  const urgent = queues.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.urgent), 0);
  const groups = ATTENTION_GROUPS.map((meta) => {
    const items = queues.filter((queue) => queue.group === meta.key);
    return { ...meta, queues: items, count: items.reduce((sum, queue) => sum + (queue.failed ? 0 : queue.count), 0) };
  }).filter((group) => group.queues.length > 0);

  // 只滚面板自己的滚动区；scrollIntoView 会连带滚动外层
  const jump = (key: string) => {
    const container = scrollRef.current;
    const target = container?.querySelector<HTMLElement>(`[data-group="${key}"]`);
    if (container && target) {
      container.scrollTo({ top: target.offsetTop - container.offsetTop - 12, behavior: "smooth" });
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="w-[820px] gap-0 p-0">
        <SheetHeader className="flex-row items-center gap-3 border-b px-5 py-4 pr-14">
          <div className="min-w-0 flex-1">
            <SheetTitle className="text-base">全部待处理</SheetTitle>
            <SheetDescription className="text-xs tabular-nums">
              {total.toLocaleString("zh-CN")} 项{urgent > 0 ? ` · 紧急 ${urgent.toLocaleString("zh-CN")}` : ""}
              {now ? ` · 更新于 ${formatCompact(now, "")}` : ""}
            </SheetDescription>
          </div>
          {fetching ? <Spinner className="size-3.5 text-muted-foreground" /> : null}
          <AttentionFilterMenu value={filter} onChange={onFilterChange} />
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
            <nav aria-label="分组" className="flex shrink-0 gap-1.5 overflow-x-auto border-b px-5 py-2.5 md:w-44 md:flex-col md:gap-0.5 md:border-r md:border-b-0 md:px-2.5 md:py-3">
              {groups.map((group) => (
                <button
                  key={group.key}
                  type="button"
                  onClick={() => jump(group.key)}
                  className="flex shrink-0 items-center gap-2 rounded-md border px-2.5 py-1 text-xs transition-colors hover:bg-muted md:border-transparent md:py-2 md:text-[13px]"
                >
                  <span className={cn("size-2 rounded-[3px]", GROUP_DOT[group.tone])} />
                  <span className="md:flex-1 md:text-left">{group.label}</span>
                  <span className="font-data text-[11px] text-muted-foreground tabular-nums">{group.count.toLocaleString("zh-CN")}</span>
                </button>
              ))}
              {alerts.length > 0 ? (
                <button
                  type="button"
                  onClick={() => jump("alerts")}
                  className="flex shrink-0 items-center gap-2 rounded-md border px-2.5 py-1 text-xs transition-colors hover:bg-muted md:border-transparent md:py-2 md:text-[13px]"
                >
                  <span className="size-2 rounded-[3px] bg-rose-500" />
                  <span className="md:flex-1 md:text-left">提醒</span>
                </button>
              ) : null}
            </nav>

            <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
              <div className="flex flex-col gap-6">
                {groups.map((group) => (
                  <section key={group.key} data-group={group.key} className="flex flex-col gap-3">
                    <h3 className="text-xs font-medium text-muted-foreground">
                      {group.label} · <span className="tabular-nums">{group.count.toLocaleString("zh-CN")}</span>
                    </h3>
                    {group.queues.map((queue) => (
                      <QueueSection key={queue.key} queue={queue} now={now} />
                    ))}
                  </section>
                ))}
                {alerts.length > 0 ? (
                  <section data-group="alerts" className="flex flex-col gap-3">
                    <h3 className="text-xs font-medium text-muted-foreground">提醒</h3>
                    <div className="rounded-xl border px-4 py-3">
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
  primary: "bg-primary"
};

function QueueSection({ queue, now }: { queue: AttentionQueue; now: number }) {
  const meta = queueMeta(queue.key);
  if (!meta) return null;
  const facts = queue.failed ? ["统计失败"] : queueFacts(queue, now);
  const hasApps = queue.apps.length > 0;

  return (
    <article className="overflow-hidden rounded-xl border">
      <header className="flex items-center gap-3 border-b bg-muted/40 px-4 py-3">
        <QueueIcon queue={queue} />
        <div className="min-w-0 flex-1">
          <h4 className="truncate text-sm font-medium">{meta.label}</h4>
          <p className="truncate text-[11px] text-muted-foreground">{facts.join(" · ")}</p>
        </div>
        {queue.urgent > 0 && !queue.failed && meta.urgent ? (
          <span className="shrink-0 rounded-md bg-rose-500/10 px-1.5 py-0.5 text-[11px] font-medium text-rose-600 tabular-nums dark:text-rose-400">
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
            <div className="min-w-0 border-b px-4 py-3 md:border-r md:border-b-0">
              <p className="mb-1.5 text-[11px] text-muted-foreground">按应用</p>
              <Table className="text-xs">
                <TableHeader>
                  <TableRow className="hover:bg-transparent">
                    <TableHead className="h-7 px-0 text-[11px] font-normal">应用</TableHead>
                    <TableHead className="h-7 px-0 text-right text-[11px] font-normal">数量</TableHead>
                    <TableHead className="h-7 px-0 text-right text-[11px] font-normal">紧急</TableHead>
                    <TableHead className="h-7 px-0 text-right text-[11px] font-normal">最久</TableHead>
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
                      <TableCell className="px-0 py-1.5 text-right font-data text-rose-600 tabular-nums dark:text-rose-400">
                        {app.urgent > 0 ? app.urgent.toLocaleString("zh-CN") : ""}
                      </TableCell>
                      <TableCell className="px-0 py-1.5 text-right text-muted-foreground">{formatWaited(app.oldestAt, now)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          ) : null}
          <div className="min-w-0 px-4 py-3">
            <p className="mb-1.5 text-[11px] text-muted-foreground">等得最久</p>
            <ul className="flex flex-col">
              {queue.items.map((item) => (
                <li key={item.id}>
                  <Link
                    href={itemHref(queue, item)}
                    className="flex min-w-0 items-center gap-2 rounded-md py-1.5 text-xs hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
                  >
                    <span className={cn("size-1.5 shrink-0 rounded-full", item.urgent ? "bg-rose-500" : "bg-muted-foreground/40")} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-foreground/90">{item.title || item.id}</span>
                      {item.subtitle || item.appName ? (
                        <span className="block truncate text-[11px] text-muted-foreground">
                          {[item.appName, item.subtitle].filter(Boolean).join(" · ")}
                        </span>
                      ) : null}
                    </span>
                    <span className={cn("shrink-0 tabular-nums", item.urgent ? "text-rose-600 dark:text-rose-400" : "text-muted-foreground")}>
                      {item.dueAt ? formatDue(item.dueAt, now) : formatWaited(item.at, now)}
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
