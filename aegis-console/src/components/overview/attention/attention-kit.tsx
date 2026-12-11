"use client";

import Link from "next/link";
import { AppMark } from "@/components/service-desk/desk-app-rail";
import { TONE_PLATE } from "@/components/apps/detail/app-detail-kit";
import type { AttentionAlert, AttentionApp, AttentionItem, AttentionQueue } from "@/lib/api/attention";
import { parseInstant } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { groupMeta, queueMeta } from "./attention-catalog";

/** 等了多久：只取一个单位（「5 天」「3 小时」「12 分钟」），行内放得下 */
export function formatWaited(at: string | null | undefined, now: number) {
  const date = parseInstant(at);
  if (!date) return "";
  const minutes = Math.max(0, Math.floor((now - date.getTime()) / 60000));
  if (minutes < 1) return "刚刚";
  if (minutes < 60) return `${minutes} 分钟`;
  if (minutes < 1440) return `${Math.floor(minutes / 60)} 小时`;
  return `${Math.floor(minutes / 1440)} 天`;
}

/**
 * 「最先处理」第二行的时长：截止时间已过的写超时多久（工单与反馈的截止是首次响应时限），
 * 其余写等了多久。
 */
export function urgencyText(queue: AttentionQueue, item: AttentionItem, now: number) {
  const due = parseInstant(item.dueAt);
  if (due && due.getTime() < now) {
    const prefix = queue.key === "ticket_open" || queue.key === "feedback_open" ? "首次响应已超时" : "已超时";
    return `${prefix} ${formatWaited(item.dueAt, now)}`;
  }
  return `已等 ${formatWaited(item.at, now)}`;
}

/**
 * 排序：有紧急的在前，其次等得最久的在前；取数失败的放最后（它的数字不可信）。
 */
export function sortQueues(queues: AttentionQueue[]) {
  return [...queues].sort((a, b) => {
    if (Boolean(a.failed) !== Boolean(b.failed)) return a.failed ? 1 : -1;
    if ((a.urgent > 0) !== (b.urgent > 0)) return a.urgent > 0 ? -1 : 1;
    const at = parseInstant(a.oldestAt)?.getTime() ?? Number.POSITIVE_INFINITY;
    const bt = parseInstant(b.oldestAt)?.getTime() ?? Number.POSITIVE_INFINITY;
    if (at !== bt) return at - bt;
    return b.count - a.count;
  });
}

/** 最先处理：所有队列里已紧急、等得最久的那一条 */
export function pickFirst(queues: AttentionQueue[]): { queue: AttentionQueue; item: AttentionItem } | null {
  let best: { queue: AttentionQueue; item: AttentionItem; at: number } | null = null;
  for (const queue of queues) {
    if (queue.failed) continue;
    for (const item of queue.items) {
      if (!item.urgent) continue;
      const at = parseInstant(item.at)?.getTime() ?? Number.POSITIVE_INFINITY;
      if (!best || at < best.at) best = { queue, item, at };
    }
  }
  return best ? { queue: best.queue, item: best.item } : null;
}

/** 队列图标：分组色调底 + 分组首字（服、交、发、安、平） */
export function QueueIcon({ queue }: { queue: AttentionQueue }) {
  const group = groupMeta(queue.group);
  return (
    <span aria-hidden className={cn("grid size-7 shrink-0 place-items-center rounded-[7px] text-xs font-semibold", TONE_PLATE[group.tone])}>
      {group.glyph}
    </span>
  );
}

/** 涉及的应用：最多叠三个首字色块，多出来的写「+N」 */
export function AppStack({ apps, max = 3, className }: { apps: AttentionApp[]; max?: number; className?: string }) {
  if (apps.length === 0) return null;
  const shown = apps.slice(0, max);
  const rest = apps.length - shown.length;
  return (
    <span className={cn("inline-flex shrink-0 items-center", className)} title={apps.map((app) => `${app.name} ${app.count}`).join(" · ")}>
      {shown.map((app, index) => (
        <AppMark
          key={app.appid}
          appid={app.appid}
          name={app.name || app.appKey}
          className={cn("size-4 rounded-[4px] text-[9px] ring-2 ring-card", index > 0 && "-ml-1")}
        />
      ))}
      {rest > 0 ? <span className="ml-1 text-[11px] text-muted-foreground tabular-nums">+{rest}</span> : null}
    </span>
  );
}

/** 按应用的分布写成一行：「远航 31 · 元匣 6」，超过三个折成「其他 N」 */
export function appBreakdown(apps: AttentionApp[], max = 3) {
  const head = apps.slice(0, max).map((app) => `${app.name || app.appKey} ${app.count.toLocaleString("zh-CN")}`);
  const rest = apps.slice(max).reduce((sum, app) => sum + app.count, 0);
  if (rest > 0) head.push(`其他 ${rest.toLocaleString("zh-CN")}`);
  return head.join(" · ");
}

const ALERT_META: Record<AttentionAlert["type"], { label: string; href: string; dot: string }> = {
  firewall_block: { label: "防火墙拦截", href: "/firewall?tab=events", dot: "bg-rose-500" },
  login_failed: { label: "登录失败", href: "/security", dot: "bg-amber-500" }
};

/** 安全提醒：近 24 小时的量，不是一条条待办，不计入总数 */
export function AlertStrip({ alerts }: { alerts: AttentionAlert[] }) {
  return (
    <div className="flex w-full min-w-0 items-center gap-4 text-[11px] text-muted-foreground">
      {alerts.map((alert) => {
        const meta = ALERT_META[alert.type];
        if (!meta) return null;
        return (
          <Link key={alert.type} href={meta.href} className="inline-flex items-center gap-1.5 hover:text-foreground">
            <span className={cn("size-1.5 rounded-full", meta.dot)} />
            {meta.label}
            <span className="font-data tabular-nums text-foreground/80">{compactCount(alert.count)}</span>
          </Link>
        );
      })}
      <span className="ml-auto shrink-0">近 24 小时</span>
    </div>
  );
}

function compactCount(value: number) {
  return value >= 10000 ? `${(value / 10000).toFixed(1).replace(/\.0$/, "")}万` : value.toLocaleString("zh-CN");
}

/** 行内补充说明：队列自己的说明 + 「最久 X」；now 取数据的取回时刻，渲染里不读时钟 */
export function queueFacts(queue: AttentionQueue, now: number) {
  const meta = queueMeta(queue.key);
  const facts = meta?.facets?.(queue) ?? [];
  const waited = formatWaited(queue.oldestAt, now);
  if (waited) facts.push(`最久 ${waited}`);
  return facts;
}
