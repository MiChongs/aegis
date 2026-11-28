"use client";

import { Crown, Pin } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

// 排队的小部件：收件箱行、队列视图、资料栏三处共用，样子与说法一致。
// 会员通道一律用琥珀（warning）+ 皇冠，普通通道用描边；置顶用蓝色（info）图钉。

/** 排队相关时间线事件的中文名（后端没给 summary 时用） */
export const QUEUE_EVENT_LABEL: Record<string, string> = {
  queued: "进入排队",
  queue_pinned: "在队列中置顶",
  queue_unpinned: "取消队列置顶",
  queue_claimed: "从队列领取",
  queue_dispatched: "自动派单"
};

export function isQueueEvent(event: string) {
  return Object.hasOwn(QUEUE_EVENT_LABEL, event);
}

/** 等待时长：分钟 → 「12 分钟 / 2 小时 5 分 / 3 天 4 小时」 */
export function formatWait(minutes?: number | null) {
  if (minutes === undefined || minutes === null || Number.isNaN(minutes)) return "—";
  const value = Math.max(0, Math.round(minutes));
  if (value < 1) return "不到 1 分钟";
  if (value < 60) return `${value} 分钟`;
  if (value < 1440) {
    const hours = Math.floor(value / 60);
    const rest = value % 60;
    return rest ? `${hours} 小时 ${rest} 分` : `${hours} 小时`;
  }
  const days = Math.floor(value / 1440);
  const hours = Math.floor((value % 1440) / 60);
  return hours ? `${days} 天 ${hours} 小时` : `${days} 天`;
}

/** 所在通道 */
export function QueueChannelBadge({ label, priority, className }: { label: string; priority: boolean; className?: string }) {
  return (
    <Badge variant={priority ? "warning" : "outline"} size="sm" className={cn(!priority && "text-muted-foreground", className)}>
      {priority ? <Crown /> : null}
      {label || (priority ? "会员通道" : "普通通道")}
    </Badge>
  );
}

export function QueuePinnedBadge({ className }: { className?: string }) {
  return (
    <Badge variant="info" size="sm" className={className}>
      <Pin />
      置顶
    </Badge>
  );
}

/** 收件箱行里的「排队第 N 位」 */
export function QueuePositionTag({ position, className }: { position: number; className?: string }) {
  return (
    <span
      title={`排队第 ${position} 位`}
      className={cn(
        "inline-flex h-4 shrink-0 items-center rounded bg-primary/10 px-1 text-[10px] font-medium leading-4 tabular-nums text-primary",
        className
      )}
    >
      排队第 {position} 位
    </span>
  );
}
