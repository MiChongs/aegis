"use client";

import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { userInitials } from "@/components/users/detail/user-detail-shared";
import type { OnlinePresenceConnection, OnlineUserItem } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { SourceDot, sourceLabel } from "./live-shared";
import { parseClient, type ClientInfo } from "./session-shared";

/** 实时连接的心跳超过这个间隔仍未刷新：连接可能已断，只是还没被清理。接口活跃没有心跳，不适用。 */
const STALE_MS = 2 * 60_000;

export function isStale(conn: Pick<OnlinePresenceConnection, "source" | "lastSeenAt">) {
  if (conn.source === "http") return false;
  const at = new Date(conn.lastSeenAt).getTime();
  return !Number.isNaN(at) && Date.now() - at > STALE_MS;
}

export function connectionsOf(item: OnlineUserItem): OnlinePresenceConnection[] {
  if (item.connectionSamples?.length) return item.connectionSamples;
  return item.sampleConnection ? [item.sampleConnection] : [];
}

export function displayName(item: OnlineUserItem) {
  return item.nickname || item.account || `用户 #${item.userId}`;
}

/** 客户端描述：优先用会话上报的设备与系统，没有再解析 UA。 */
export function describeClient(conn?: OnlinePresenceConnection): ClientInfo {
  const parsed = parseClient(conn?.userAgent);
  if (!conn) return parsed;
  const os = [conn.os || conn.platform, conn.osVersion].filter(Boolean).join(" ");
  const parts = [conn.deviceName || conn.deviceModel, os, conn.appVersion ? `v${conn.appVersion}` : ""].filter(Boolean);
  if (parts.length === 0) return parsed;
  const mobile = /android|ios|harmony/i.test(conn.platform || conn.os || "");
  return { ...parsed, label: parts.join(" / "), kind: mobile ? "mobile" : parsed.kind };
}

export function locationOf(conn?: OnlinePresenceConnection) {
  const parts: string[] = [];
  for (const part of [conn?.country, conn?.region, conn?.city]) {
    if (part && parts.at(-1) !== part) parts.push(part);
  }
  return parts.join(" ");
}

export function SourceBadge({ source }: { source: "ws" | "http" }) {
  return (
    <span className="inline-flex h-6 items-center gap-1.5 rounded-full border px-2 text-[11px] whitespace-nowrap">
      <SourceDot source={source} />
      {sourceLabel(source)}
    </span>
  );
}

export function OnlineIdentity({ item, large }: { item: OnlineUserItem; large?: boolean }) {
  return (
    <span className="flex min-w-0 items-center gap-3">
      <Avatar className={cn("border", large ? "size-11 rounded-2xl" : "size-9 rounded-xl")}>
        <AvatarFallback className="rounded-[inherit] text-[11px] font-medium">{userInitials(item.nickname, item.account)}</AvatarFallback>
      </Avatar>
      <span className="min-w-0">
        <span className={cn("block truncate font-medium", large ? "text-base" : "text-sm")}>{displayName(item)}</span>
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          {item.account && item.nickname ? <span className="truncate">{item.account}</span> : null}
          <span className="shrink-0 tabular-nums">ID {item.userId}</span>
        </span>
      </span>
    </span>
  );
}
