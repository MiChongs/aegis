import { cn } from "@/lib/utils";

/** 用量 / 上限。达到 90% 变琥珀，满额变红；没有上限时只显示数值 */
export function UsageBar({ used, limit, className }: { used: number; limit: number; className?: string }) {
  if (limit <= 0) return null;
  const ratio = Math.min(1, used / limit);
  return (
    <div
      role="meter"
      aria-label="用量"
      aria-valuemin={0}
      aria-valuemax={limit}
      aria-valuenow={Math.min(used, limit)}
      className={cn("h-1.5 overflow-hidden rounded-full bg-muted", className)}
    >
      <div
        className={cn("h-full rounded-full", ratio >= 1 ? "bg-red-500" : ratio >= 0.9 ? "bg-amber-500" : "bg-foreground/70")}
        style={{ width: `${Math.max(ratio * 100, used > 0 ? 3 : 0)}%` }}
      />
    </div>
  );
}

export function UsageText({ used, limit }: { used: number; limit: number }) {
  return (
    <span className="tabular-nums">
      {used.toLocaleString("zh-CN")}
      {limit > 0 ? <span className="text-muted-foreground"> / {limit.toLocaleString("zh-CN")}</span> : null}
    </span>
  );
}
