"use client";

import { CheckCircle2, CircleAlert, XCircle } from "lucide-react";
import { Skeleton } from "@/components/ui/skeleton";
import { useReleaseChecklistQuery, useReleaseReachQuery } from "@/lib/release-hooks";
import type { ReleaseReachInput } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { Blank, DATA_FONT, errorText, formatNumber, percent } from "./release-shared";

const ICONS = {
  ok: <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />,
  warning: <CircleAlert className="size-4 text-amber-600 dark:text-amber-400" />,
  error: <XCircle className="size-4 text-destructive" />
};

export function ReleaseChecklistView({ appKey, releaseId }: { appKey: string; releaseId: number }) {
  const query = useReleaseChecklistQuery(appKey, releaseId);
  if (query.isPending) return <Skeleton className="h-32 w-full" />;
  if (!query.data) return <Blank>{errorText(query.error, "检查失败")}</Blank>;
  return (
    <ul className="space-y-2.5">
      {query.data.items.map((item) => (
        <li key={item.key} className="flex gap-2.5 text-sm">
          <span className="mt-0.5 shrink-0" role="img" aria-label={item.level === "ok" ? "通过" : item.level === "warning" ? "注意" : "有问题"}>
            {ICONS[item.level as keyof typeof ICONS] ?? ICONS.warning}
          </span>
          <div className="min-w-0">
            <div>{item.title}</div>
            {item.message ? <div className="break-words text-xs text-muted-foreground">{item.message}</div> : null}
          </div>
        </li>
      ))}
    </ul>
  );
}

/** 受众预估：用近期活跃客户端按同一套判定算一遍 */
export function ReachView({ appKey, input }: { appKey: string; input: ReleaseReachInput | null }) {
  const query = useReleaseReachQuery(appKey, input);
  if (!input) return <Blank className="py-4">填写版本码后预估</Blank>;
  if (query.isError) return <p className="text-sm text-destructive">{errorText(query.error, "预估失败")}</p>;
  if (!query.data) return <Skeleton className="h-28 w-full" />;
  const { days, total, sampled, targeted, reached, reasons } = query.data;
  if (!sampled) return <Blank className="py-4">近 {days} 天暂无活跃客户端</Blank>;
  const rows = [
    { label: "符合定向", value: targeted },
    { label: "进入灰度", value: reached }
  ];
  return (
    <div className={cn("space-y-4", query.isFetching && "opacity-60")}>
      <div>
        <div className="flex items-baseline gap-2">
          <span className={cn("text-3xl font-semibold tracking-tight", DATA_FONT)}>{percent(reached, sampled)}</span>
          <span className="text-xs text-muted-foreground">约 {formatNumber(Math.round((reached / sampled) * total))} 个客户端</span>
        </div>
        <div className="mt-1 text-xs text-muted-foreground">
          近 {days} 天活跃 {formatNumber(total)}
          {sampled < total ? `，抽样 ${formatNumber(sampled)}` : ""}
        </div>
      </div>
      <div className="space-y-2">
        {rows.map((row) => (
          <div key={row.label} className="space-y-1">
            <div className="flex justify-between text-xs">
              <span className="text-muted-foreground">{row.label}</span>
              <span className={DATA_FONT}>{percent(row.value, sampled)}</span>
            </div>
            <div className="h-1.5 overflow-hidden rounded-full bg-muted">
              <div className="h-full rounded-full bg-foreground" style={{ width: `${(row.value / sampled) * 100}%` }} />
            </div>
          </div>
        ))}
      </div>
      {reasons.length ? (
        <ul className="space-y-1 border-t pt-3 text-xs">
          {reasons.slice(0, 6).map((row) => (
            <li key={row.reason} className="flex justify-between gap-3">
              <span className="min-w-0 truncate text-muted-foreground" title={row.reason}>
                {row.reason}
              </span>
              <span className={DATA_FONT}>{formatNumber(row.count)}</span>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
