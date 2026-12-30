"use client";

import { Fragment } from "react";
import { Loader2, ShieldAlert, UserRound, Workflow } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { ReleaseHistoryEntry } from "@/lib/api/types";
import { formatDate, formatDateTimeMinute } from "@/lib/datetime";
import { useReleaseHistoryQuery } from "@/lib/release-hooks";
import { cn } from "@/lib/utils";
import { Blank, DATA_FONT, errorText, formatBps, HISTORY_ACTIONS, platformLabel } from "./release-shared";

const FIELDS: Record<string, string> = {
  version: "版本名",
  versionCode: "版本码",
  title: "标题",
  notes: "更新说明",
  toolChanges: "工具变更",
  platform: "平台",
  channel: "渠道",
  minOsVersion: "最低系统",
  updateType: "更新类型",
  minSupportedCode: "最低支持版本",
  visibility: "可见范围",
  targeting: "定向",
  rollout: "放量",
  assets: "安装包"
};

function describe(entry: ReleaseHistoryEntry): string {
  const d = entry.detail ?? {};
  const bps = (key: string) => (typeof d[key] === "number" ? formatBps(d[key] as number) : "");
  switch (entry.action) {
    case "updated":
      return Array.isArray(d.fields) ? (d.fields as string[]).map((field) => FIELDS[field] ?? field).join("、") : "";
    case "duplicated":
      return d.from ? `复制自 ${String(d.from)}` : "";
    case "published":
      return bps("bps") ? `灰度 ${bps("bps")}` : "";
    case "scheduled":
      return typeof d.publishAt === "string" ? formatDateTimeMinute(d.publishAt) : "";
    case "rollout":
    case "stage_advanced":
      return bps("fromBps") ? `${bps("fromBps")} → ${bps("bps")}` : bps("bps");
    case "plan":
      return [d.enabled ? `${Number(d.stages ?? 0)} 个阶段` : "手动放量", d.guard ? "熔断开启" : ""].filter(Boolean).join("，");
    case "guard_paused":
      return typeof d.failurePct === "number" ? `失败率 ${Number(d.failurePct).toFixed(1)}%，上限 ${Number(d.maxFailurePct)}%` : "";
    default:
      return typeof d.reason === "string" ? d.reason : "";
  }
}

/** 时间线；不给 releaseId 时为整个应用的操作历史 */
export function ReleaseHistory({ appKey, releaseId, onOpen }: { appKey: string; releaseId?: number; onOpen?: (id: number) => void }) {
  const query = useReleaseHistoryQuery(appKey, releaseId);
  const items = query.data?.pages.flatMap((page) => page.items) ?? [];
  if (query.isPending) return <Skeleton className="h-64 w-full rounded-xl" />;
  if (query.isError) return <Blank>{errorText(query.error, "加载失败")}</Blank>;
  if (!items.length) return <Blank>暂无操作历史</Blank>;
  return (
    <div>
      <ol className="relative space-y-1 before:absolute before:inset-y-3 before:left-[0.9375rem] before:w-px before:bg-border">
        {items.map((entry, index) => {
          const day = formatDate(entry.createdAt);
          const Icon = entry.action === "guard_paused" ? ShieldAlert : entry.adminId || entry.adminName ? UserRound : Workflow;
          const detail = describe(entry);
          return (
            <Fragment key={entry.id}>
              {index === 0 || formatDate(items[index - 1]!.createdAt) !== day ? (
                <li className="relative bg-card py-2 pl-11 text-xs font-medium text-muted-foreground">{day}</li>
              ) : null}
              <li className="relative flex gap-3 py-2">
                <span className={cn("z-[1] grid size-8 shrink-0 place-items-center rounded-full border bg-card", entry.action === "guard_paused" && "border-destructive/40 text-destructive")}>
                  <Icon className="size-3.5" />
                </span>
                <div className="min-w-0 flex-1 pt-1">
                  <div className="flex flex-wrap items-baseline gap-x-2 text-sm">
                    <span className="font-medium">{HISTORY_ACTIONS[entry.action] ?? entry.action}</span>
                    {releaseId ? null : (
                      <button type="button" className={cn("rounded underline-offset-4 hover:underline", DATA_FONT)} disabled={entry.action === "deleted"} onClick={() => onOpen?.(entry.releaseId)}>
                        {entry.version}
                      </button>
                    )}
                    {releaseId ? null : <span className="text-xs text-muted-foreground">{platformLabel(entry.platform)}</span>}
                    <time className="ml-auto text-xs text-muted-foreground">{formatDateTimeMinute(entry.createdAt).slice(-5)}</time>
                  </div>
                  <div className="text-xs text-muted-foreground">
                    {entry.adminName || "系统"}
                    {detail ? <span className="ml-2 break-words text-foreground/80">{detail}</span> : null}
                  </div>
                </div>
              </li>
            </Fragment>
          );
        })}
      </ol>
      {query.hasNextPage ? (
        <Button variant="outline" size="sm" className="mt-4 w-full" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
          {query.isFetchingNextPage ? <Loader2 className="size-3.5 animate-spin" /> : null}
          加载更多
        </Button>
      ) : null}
    </div>
  );
}
