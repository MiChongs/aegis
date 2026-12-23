"use client";

import { Activity, ShieldCheck, Users } from "lucide-react";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { useAdminAppsQuery, useAdminSessionQuery } from "@/lib/admin-hooks";
import { useAuthStore } from "@/lib/auth-store";
import { OnlineLiveProvider, useLive, useLiveFocus } from "@/lib/online-live/hooks";
import { cn } from "@/lib/utils";
import { AdminSessionsView } from "./online/admin-sessions-view";
import { AppRanking } from "./online/app-ranking";
import { AppScopePicker } from "./online/app-scope-picker";
import { LiveStatusBadge, SOURCE_VARS, Segmented } from "./online/live-shared";
import { NodeLoad } from "./online/node-load";
import { OnlineDistribution } from "./online/online-distribution";
import { OnlineHero } from "./online/online-hero";
import { useOnlineState, type OnlineView } from "./online/online-state";
import { OnlineTrend } from "./online/online-trend";
import { OnlineUsers } from "./online/online-users";

/**
 * 在线会话。
 *
 * 整页数据来自一条加密 WebSocket（/api/admin/system/online/live）：快照约两秒一份、
 * 上下线动态半秒一批、地理分布变了才推，不轮询。在线用户有两种来源：建立了实时连接的，
 * 和没有接实时、按接口请求推断的（docs/online-live.md）。三个视图：
 *
 *   态势   —— 实时地图、动态、趋势、应用排行、设备分布、接入节点
 *   用户   —— 在线用户列表，可跨应用搜索筛选、看设备、强制下线
 *   管理员 —— 此刻开着控制台的管理员与全部登录会话（仅超级管理员）
 */
export function OnlinePanel() {
  return (
    <NuqsAdapter>
      <OnlineLiveProvider>
        <OnlineWorkspace />
      </OnlineLiveProvider>
    </NuqsAdapter>
  );
}

function OnlineWorkspace() {
  const state = useOnlineState();
  const operator = useAuthStore((s) => s.operator);
  const selfId = operator?.id != null ? Number(operator.id) : null;
  // 以服务端 ready 帧为准；连上之前先按本地资料显示入口
  const isSuperAdmin = useLive((s) => s.ready?.admin.isSuperAdmin ?? operator?.isSuperAdmin ?? false);
  const adminCount = useLive((s) => s.snapshot?.admins?.admins ?? 0);
  const apps = useAdminAppsQuery().data ?? [];
  const sessionQuery = useAdminSessionQuery();

  const view: OnlineView = state.view === "admins" && !isSuperAdmin ? "live" : state.view;
  const app = view === "admins" ? 0 : state.app;
  useLiveFocus(app);

  return (
    <div className={cn("space-y-4", SOURCE_VARS)}>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented
          label="视图"
          size="default"
          value={view}
          onChange={state.setView}
          options={[
            { value: "live", label: "态势", icon: <Activity /> },
            { value: "users", label: "用户", icon: <Users /> },
            ...(isSuperAdmin
              ? [
                  {
                    value: "admins" as const,
                    icon: <ShieldCheck />,
                    label: (
                      <>
                        管理员
                        {adminCount > 0 ? <span className="text-[11px] text-muted-foreground tabular-nums">{adminCount}</span> : null}
                      </>
                    )
                  }
                ]
              : [])
          ]}
        />
        {view !== "admins" ? <AppScopePicker apps={apps} value={state.app} onChange={state.setApp} /> : null}
        <div className="ml-auto"><LiveStatusBadge /></div>
      </div>

      {view === "live" ? (
        <>
          <OnlineHero state={state} />
          <OnlineTrend app={app} />
          <div className={cn("grid gap-4", app === 0 && "lg:grid-cols-2")}>
            {app === 0 ? <AppRanking onOpen={state.setApp} /> : null}
            <OnlineDistribution app={app} onOpen={state.drill} />
          </div>
          {app === 0 ? <NodeLoad /> : null}
        </>
      ) : view === "users" ? (
        <OnlineUsers state={state} apps={apps} />
      ) : (
        <AdminSessionsView currentSessionId={sessionQuery.data?.tokenId} selfId={selfId} />
      )}
    </div>
  );
}
