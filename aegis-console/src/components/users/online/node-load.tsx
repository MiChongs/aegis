"use client";

import { Server } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { useLive } from "@/lib/online-live/hooks";
import { Panel, PanelEmpty, ShareBar, formatCount } from "./live-shared";
import { shortId } from "./session-shared";

/** 接入节点（仅超级管理员）：每个服务实例承载的实时连接与控制台连接。 */
export function NodeLoad({ className }: { className?: string }) {
  const nodes = useLive((s) => s.snapshot?.nodes);
  const current = useLive((s) => s.ready?.node);
  if (!nodes) return null;
  const total = nodes.reduce((sum, n) => sum + n.connections, 0);

  return (
    <Panel
      title="接入节点"
      icon={<Server />}
      className={className}
      extra={<span className="text-xs text-muted-foreground tabular-nums">{nodes.length} 个</span>}
    >
      {nodes.length === 0 ? (
        <PanelEmpty className="min-h-20">暂无接入节点</PanelEmpty>
      ) : (
        <ul className="grid gap-x-6 gap-y-3 px-4 pt-2 pb-4 sm:grid-cols-2 xl:grid-cols-3">
          {nodes.map((n) => (
            <li key={n.serverId} className="min-w-0">
              <div className="flex min-w-0 items-center gap-2 text-xs">
                <span className="truncate font-mono" title={n.serverId}>{shortId(n.serverId, 8, 4)}</span>
                {n.serverId === current ? <Badge variant="outline" size="sm">当前</Badge> : null}
                <span className="ml-auto shrink-0 text-muted-foreground tabular-nums">
                  <span className="text-foreground">{formatCount(n.connections)}</span> 实时，{formatCount(n.admins)} 控制台
                </span>
              </div>
              <div className="mt-1.5"><ShareBar share={total > 0 ? n.connections / total : 0} /></div>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}
