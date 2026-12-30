"use client";

import { useState } from "react";
import { PieChart } from "lucide-react";
import { Skeleton } from "@/components/ui/skeleton";
import { useLive } from "@/lib/online-live/hooks";
import type { LiveDimensionKey } from "@/lib/online-live/types";
import { cn } from "@/lib/utils";
import { DIMENSION_TABS, Panel, PanelEmpty, Segmented, ShareBar, bucketLabel, formatCount } from "./live-shared";
import type { OnlineState } from "./online-state";

const OPTIONS = DIMENSION_TABS.map((d) => ({ value: d.key, label: d.label }));

/** 在线设备的分布，点一项查看对应的用户。「其他」是截断后的合计，不能下钻。 */
export function OnlineDistribution({ app, onOpen, className }: { app: number; onOpen: OnlineState["drill"]; className?: string }) {
  const [tab, setTab] = useState<LiveDimensionKey>("platform");
  const dims = useLive((s) => (app ? (s.snapshot?.focus?.appid === app ? s.snapshot.focus.dims : undefined) : s.snapshot?.dims));
  const truncated = useLive((s) => s.snapshot?.truncated);
  const buckets = dims?.[tab] ?? [];
  const total = buckets.reduce((sum, b) => sum + b.count, 0);

  return (
    <Panel
      title="设备分布"
      icon={<PieChart />}
      className={className}
      extra={truncated ? <span className="text-[11px] text-muted-foreground">按最近活跃的 5 万台统计</span> : null}
    >
      <div className="overflow-x-auto px-4 py-1 [scrollbar-width:none]">
        <Segmented label="分布维度" value={tab} options={OPTIONS} onChange={setTab} />
      </div>
      {!dims ? (
        <div className="space-y-3 p-4">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-7 w-full rounded-lg" />
          ))}
        </div>
      ) : buckets.length === 0 ? (
        <PanelEmpty>暂无在线设备</PanelEmpty>
      ) : (
        <ul className="px-2 pt-1 pb-3">
          {buckets.map((b) => {
            const share = total > 0 ? b.count / total : 0;
            const muted = b.key === "" || b.key === "*";
            return (
              <li key={b.key}>
                <button
                  type="button"
                  disabled={b.key === "*"}
                  className="block w-full rounded-lg px-2 py-1.5 text-left transition-colors enabled:hover:bg-foreground/[0.04]"
                  onClick={() => onOpen({ [tab]: b.key })}
                >
                  <span className="flex items-baseline justify-between gap-3 text-xs">
                    <span className={cn("truncate", muted ? "text-muted-foreground" : "font-medium")}>{bucketLabel(b.key, tab)}</span>
                    <span className="shrink-0 text-muted-foreground tabular-nums">
                      <span className="text-foreground">{formatCount(b.count)}</span>
                      <span className="ml-2 inline-block w-11 text-right">{(share * 100).toFixed(share < 0.1 ? 1 : 0)}%</span>
                    </span>
                  </span>
                  <span className="mt-1.5 block"><ShareBar share={share} muted={muted} /></span>
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}
