"use client";

import { useState } from "react";
import { AppWindow } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useLive } from "@/lib/online-live/hooks";
import { Panel, PanelEmpty, formatCount } from "./live-shared";

const COLLAPSED = 8;

/** 应用排行：条长按在线人数，条内按来源分两段。点一行切到该应用。 */
export function AppRanking({ onOpen, className }: { onOpen: (appId: number) => void; className?: string }) {
  const apps = useLive((s) => s.snapshot?.apps);
  const [expanded, setExpanded] = useState(false);
  const rows = apps ?? [];
  const max = Math.max(...rows.map((a) => a.users), 1);

  return (
    <Panel
      title="应用排行"
      icon={<AppWindow />}
      className={className}
      extra={<span className="text-xs text-muted-foreground tabular-nums">{apps ? `${rows.length} 个应用` : ""}</span>}
    >
      {!apps ? (
        <div className="space-y-3 p-4">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-8 w-full rounded-lg" />
          ))}
        </div>
      ) : rows.length === 0 ? (
        <PanelEmpty>暂无在线应用</PanelEmpty>
      ) : (
        <ol className="flex-1 px-2 pt-1 pb-3">
          {(expanded ? rows : rows.slice(0, COLLAPSED)).map((app, index) => {
            const realtime = Math.min(app.realtimeUsers, app.users);
            return (
              <li key={app.appid}>
                <button
                  type="button"
                  className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left transition-colors hover:bg-foreground/[0.04]"
                  onClick={() => onOpen(app.appid)}
                >
                  <span className="w-4 shrink-0 text-center text-xs text-muted-foreground tabular-nums">{index + 1}</span>
                  <span className="min-w-0 flex-1">
                    <span className="flex items-baseline justify-between gap-3 text-xs">
                      <span className="truncate font-medium">{app.name || `应用 #${app.appid}`}</span>
                      <span className="shrink-0 text-muted-foreground tabular-nums">
                        <span className="text-foreground">{formatCount(app.users)}</span> 人，{formatCount(app.connections)} 台
                      </span>
                    </span>
                    <span
                      className="mt-1.5 flex h-1.5 gap-0.5"
                      style={{ width: `${Math.max((app.users / max) * 100, 2)}%` }}
                      title={`实时连接 ${formatCount(realtime)}，接口活跃 ${formatCount(app.users - realtime)}`}
                    >
                      {realtime > 0 ? <span className="rounded-full bg-(--online-realtime)" style={{ flexGrow: realtime }} /> : null}
                      {app.users > realtime ? (
                        <span className="rounded-full bg-(--online-activity)" style={{ flexGrow: app.users - realtime }} />
                      ) : null}
                    </span>
                  </span>
                </button>
              </li>
            );
          })}
        </ol>
      )}
      {rows.length > COLLAPSED ? (
        <div className="border-t px-4 py-1.5">
          <Button variant="ghost" size="sm" className="h-7 w-full text-xs" onClick={() => setExpanded(!expanded)}>
            {expanded ? "收起" : `全部 ${rows.length} 个`}
          </Button>
        </div>
      ) : null}
    </Panel>
  );
}
