"use client";

import { useEffect, useMemo, useState } from "react";
import { Pause, Play, ShieldCheck } from "lucide-react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { Button } from "@/components/ui/button";
import { CountryFlag } from "@/components/ui/country-flag";
import { formatClockSeconds } from "@/lib/datetime";
import { useLive } from "@/lib/online-live/hooks";
import type { LiveEvent } from "@/lib/online-live/types";
import { cn } from "@/lib/utils";
import { PanelEmpty, formatDuration } from "./live-shared";

function since(at: string, now: number) {
  const seconds = Math.max(0, Math.floor((now - new Date(at).getTime()) / 1000));
  if (seconds < 5) return "刚刚";
  if (seconds < 60) return `${seconds} 秒前`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟前`;
  return formatClockSeconds(at);
}

/**
 * 上下线动态：服务端半秒一批推来，新的在上。可暂停查看，暂停期间照常累积。
 * 瞬时大量上下线时服务端只下发前 100 条，其余以「合并」数提示。
 */
export function LiveFeed({ showApp, onOpen }: { showApp?: boolean; onOpen?: (evt: LiveEvent) => void }) {
  const feed = useLive((s) => s.feed);
  const dropped = useLive((s) => s.dropped);
  const apps = useLive((s) => s.snapshot?.apps);
  const [frozen, setFrozen] = useState<LiveEvent[] | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const reduced = useReducedMotion();

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(timer);
  }, []);

  const names = useMemo(() => new Map((apps ?? []).map((a) => [a.appid, a.name || `应用 #${a.appid}`])), [apps]);
  const items = frozen ?? feed;
  const newest = frozen?.[0];
  const pending = frozen ? (newest ? Math.max(0, feed.indexOf(newest)) : feed.length) : 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {items.length === 0 ? (
        <PanelEmpty>暂无动态</PanelEmpty>
      ) : (
        <ul className="min-h-0 flex-1 overflow-y-auto px-2 [scrollbar-width:thin]">
          <AnimatePresence initial={false}>
            {items.map((evt) => (
              <motion.li
                key={`${evt.connectionId}:${evt.kind}:${evt.at}`}
                initial={reduced ? false : { opacity: 0, y: -8 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.2 }}
              >
                <FeedRow evt={evt} now={now} appName={showApp ? names.get(evt.appid) : undefined} onOpen={onOpen} />
              </motion.li>
            ))}
          </AnimatePresence>
        </ul>
      )}
      <div className="flex items-center justify-between gap-2 border-t px-4 py-1.5 text-[11px] text-muted-foreground">
        <span className="tabular-nums">{dropped > 0 ? `另有 ${dropped.toLocaleString("zh-CN")} 条已合并` : ""}</span>
        <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => setFrozen(frozen ? null : feed)}>
          {frozen ? <Play className="size-3" /> : <Pause className="size-3" />}
          {frozen ? (pending > 0 ? `继续（${pending} 条新动态）` : "继续") : "暂停"}
        </Button>
      </div>
    </div>
  );
}

function FeedRow({
  evt,
  now,
  appName,
  onOpen
}: {
  evt: LiveEvent;
  now: number;
  appName?: string;
  onOpen?: (evt: LiveEvent) => void;
}) {
  const online = evt.kind === "online";
  const who = evt.account || (evt.admin ? `管理员 #${evt.userId}` : `用户 #${evt.userId}`);
  const details = [
    evt.city || evt.location,
    evt.deviceName || evt.platform,
    !online && evt.duration ? `在线 ${formatDuration(evt.duration)}` : "",
    appName
  ].filter(Boolean);
  const openable = Boolean(onOpen) && !evt.admin && online;
  return (
    <button
      type="button"
      disabled={!openable}
      onClick={() => onOpen?.(evt)}
      className="flex w-full items-start gap-2.5 rounded-lg px-2 py-2 text-left transition-colors enabled:hover:bg-foreground/[0.04]"
    >
      <span
        className={cn(
          "mt-1.5 size-2 shrink-0 rounded-full",
          !online ? "bg-muted-foreground/40" : evt.source === "http" ? "bg-(--online-activity)" : "bg-(--online-realtime)"
        )}
      />
      <span className="min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-1.5 text-[13px]">
          {evt.admin ? <ShieldCheck className="size-3.5 shrink-0 text-muted-foreground" /> : null}
          <span className="truncate font-medium">{who}</span>
          <span className="shrink-0 text-xs text-muted-foreground">{online ? "上线" : "下线"}</span>
        </span>
        <span className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-muted-foreground" title={evt.ip}>
          {evt.countryCode ? <CountryFlag code={evt.countryCode} size={13} /> : null}
          <span className="truncate">{details.join("，")}</span>
        </span>
      </span>
      <span className="shrink-0 pt-0.5 text-[11px] text-muted-foreground tabular-nums" title={formatClockSeconds(evt.at)}>
        {since(evt.at, now)}
      </span>
    </button>
  );
}
