"use client";

import type { ReactNode } from "react";
import Link from "next/link";
import { ExternalLink, LogOut } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CountryFlag } from "@/components/ui/country-flag";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { formatShortTime, relativeTime } from "@/components/users/detail/user-detail-shared";
import type { OnlinePresenceConnection, OnlineUserItem } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { SOURCE_VARS, formatCount } from "./live-shared";
import { OnlineIdentity, SourceBadge, connectionsOf, describeClient, displayName, isStale, locationOf } from "./online-user-shared";
import { ClientIcon, durationSince, shortId } from "./session-shared";

/** 一位在线用户的全部设备。服务端每人最多回传 5 台，超出时注明总数。 */
export function OnlineUserSheet({
  item,
  open,
  appKey,
  appName,
  onOpenChange,
  onKick
}: {
  item: OnlineUserItem | null;
  open: boolean;
  appKey?: string;
  appName: string;
  onOpenChange: (open: boolean) => void;
  onKick: (item: OnlineUserItem) => void;
}) {
  const connections = item ? connectionsOf(item) : [];
  return (
    <Sheet open={open && item !== null} onOpenChange={onOpenChange}>
      <SheetContent className={cn("w-full gap-0 sm:max-w-md", SOURCE_VARS)}>
        {item ? (
          <>
            <SheetHeader className="border-b p-5">
              <SheetTitle className="sr-only">{displayName(item)}</SheetTitle>
              <SheetDescription className="sr-only">在线设备</SheetDescription>
              <OnlineIdentity item={item} large />
              <div className="mt-4 grid grid-cols-3 gap-2 text-center">
                <Stat label="设备" value={formatCount(item.connections)} />
                <Stat label="实时连接" value={formatCount(item.realtimeConnections)} />
                <Stat label="在线时长" value={durationSince(item.connectedAt) || "未知"} />
              </div>
              <div className="mt-3 flex gap-2">
                {appKey ? (
                  <Button asChild variant="outline" size="sm" className="flex-1">
                    <Link href={`/app-users/${encodeURIComponent(appKey)}/${item.userId}`}>
                      <ExternalLink className="size-3.5" />
                      用户详情
                    </Link>
                  </Button>
                ) : null}
                <Button variant="outline" size="sm" className="flex-1 text-destructive hover:text-destructive" disabled={!appKey} onClick={() => onKick(item)}>
                  <LogOut className="size-3.5" />
                  强制下线
                </Button>
              </div>
            </SheetHeader>
            <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-5">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>{appName}</span>
                {item.connections > connections.length ? <span>最近活跃的 {connections.length} 台</span> : null}
              </div>
              {connections.map((conn) => (
                <DeviceCard key={conn.connectionId} conn={conn} />
              ))}
            </div>
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0 rounded-xl bg-foreground/[0.04] px-2 py-2">
      <div className="truncate text-sm font-semibold tabular-nums">{value}</div>
      <div className="text-[11px] text-muted-foreground">{label}</div>
    </div>
  );
}

function DeviceCard({ conn }: { conn: OnlinePresenceConnection }) {
  const client = describeClient(conn);
  const realtime = conn.source !== "http";
  const location = locationOf(conn);
  return (
    <article className="rounded-xl border p-3.5">
      <div className="flex items-start gap-2.5">
        <ClientIcon kind={client.kind} className="mt-0.5" />
        <div className="min-w-0 flex-1 text-sm font-medium break-words" title={conn.userAgent}>{client.label}</div>
        <SourceBadge source={realtime ? "ws" : "http"} />
      </div>
      <dl className="mt-3 grid grid-cols-[4.5rem_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-xs">
        <Fact label="位置">
          {location ? (
            <span className="flex items-center gap-1.5">
              <CountryFlag code={conn.countryCode} size={14} />
              <span className="truncate">{location}</span>
            </span>
          ) : null}
        </Fact>
        <Fact label="IP 地址" mono>{conn.ip}</Fact>
        <Fact label="运营商">{conn.isp}</Fact>
        <Fact label="设备标识" mono>{conn.deviceId}</Fact>
        <Fact label="上线时间">{`${formatShortTime(conn.connectedAt)}，${durationSince(conn.connectedAt) || "未知"}`}</Fact>
        <Fact label={realtime ? "最近心跳" : "最近请求"}>
          <span className="flex items-center gap-2">
            {relativeTime(conn.lastSeenAt)}
            {isStale(conn) ? <Badge variant="warning" size="sm">心跳延迟</Badge> : null}
          </span>
        </Fact>
        {realtime ? <Fact label="接入节点" mono>{conn.serverId ? shortId(conn.serverId) : null}</Fact> : null}
      </dl>
    </article>
  );
}

function Fact({ label, mono, children }: { label: string; mono?: boolean; children?: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className={mono && children ? "min-w-0 truncate font-mono" : "min-w-0 truncate"} title={typeof children === "string" ? children : undefined}>
        {children || <span className="text-muted-foreground">未上报</span>}
      </dd>
    </>
  );
}
