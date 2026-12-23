"use client";

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import NumberFlow from "@number-flow/react";
import { ArrowRight, Maximize2, Minimize2 } from "lucide-react";
import { CountryFlag } from "@/components/ui/country-flag";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useLive } from "@/lib/online-live/hooks";
import type { LiveGeoPoint } from "@/lib/online-live/types";
import { useIsClient } from "@/lib/use-client-value";
import { cn } from "@/lib/utils";
import { LiveFeed } from "./live-feed";
import { PanelEmpty, SOURCE_VARS, Segmented, ShareBar, formatCount } from "./live-shared";
import { OnlineMap, pointKey, pointName, type MapFocus } from "./online-map";
import type { OnlineState } from "./online-state";

type SideTab = "feed" | "country" | "place";

/** 态势主视觉：指标条、实时地图，右侧是动态与地区排行。可铺满窗口当大屏用。 */
export function OnlineHero({ state }: { state: OnlineState }) {
  return useIsClient() ? <HeroHost state={state} /> : null;
}

/**
 * 内容渲染在一个自建节点里，铺满窗口时把节点整个搬到 body 下：
 * 页面容器会限制 fixed 定位，而换挂载点会让地图的 WebGL 上下文重建，搬节点不会。
 */
function HeroHost({ state }: { state: OnlineState }) {
  const [host] = useState(() => document.createElement("div"));
  const [expanded, setExpanded] = useState(false);
  const slotRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    (expanded ? document.body : slotRef.current)?.append(host);
    return () => host.remove();
  }, [host, expanded]);

  return (
    <div ref={slotRef}>
      {createPortal(<Hero state={state} expanded={expanded} setExpanded={setExpanded} />, host)}
    </div>
  );
}

function Hero({
  state,
  expanded,
  setExpanded
}: {
  state: OnlineState;
  expanded: boolean;
  setExpanded: (expanded: boolean) => void;
}) {
  const { app, drill } = state;
  const [tab, setTab] = useState<SideTab>("feed");
  const [picked, setPicked] = useState<{ app: number; key: string } | null>(null);
  const [focus, setFocus] = useState<MapFocus | null>(null);
  const selected = picked?.app === app ? picked.key : null;
  const select = (key: string | null) => setPicked(key ? { app, key } : null);

  useEffect(() => {
    if (!expanded) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented) setExpanded(false);
    };
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    window.addEventListener("keydown", onKey);
    return () => {
      document.body.style.overflow = overflow;
      window.removeEventListener("keydown", onKey);
    };
  }, [expanded, setExpanded]);

  return (
    <section
      className={cn(
        "flex flex-col overflow-hidden border bg-card",
        SOURCE_VARS,
        expanded ? "fixed inset-0 z-40 rounded-none border-0" : "rounded-2xl"
      )}
    >
      <Metrics
        app={app}
        action={
          <Button
            variant="ghost"
            size="icon"
            className="size-8"
            aria-label={expanded ? "退出全窗口" : "铺满窗口"}
            title={expanded ? "退出全窗口" : "铺满窗口"}
            onClick={() => setExpanded(!expanded)}
          >
            {expanded ? <Minimize2 className="size-4" /> : <Maximize2 className="size-4" />}
          </Button>
        }
      />
      <div className={cn("grid border-t lg:grid-cols-[minmax(0,1fr)_21rem]", expanded && "min-h-0 flex-1 grid-rows-[minmax(0,1fr)_40%] lg:grid-rows-1")}>
        <OnlineMap
          app={app}
          selected={selected}
          focus={focus}
          onSelect={select}
          onOpenPoint={(key) => drill({ point: key })}
          className={expanded ? "h-full" : "h-[24rem] lg:h-[34rem]"}
        />
        <aside className={cn("flex min-h-0 flex-col border-t lg:border-t-0 lg:border-l", expanded ? "h-full" : "h-[24rem] lg:h-[34rem]")}>
          <div className="p-3 pb-2">
            <Segmented
              label="侧栏内容"
              value={tab}
              onChange={setTab}
              className="flex w-full *:flex-1 [&_button>span]:justify-center"
              options={[
                { value: "feed", label: "动态" },
                { value: "country", label: "国家" },
                { value: "place", label: "地点" }
              ]}
            />
          </div>
          {tab === "feed" ? (
            <LiveFeed showApp={app === 0} onOpen={(evt) => drill({}, String(evt.userId))} />
          ) : (
            <PlaceRanking
              key={tab}
              kind={tab}
              app={app}
              selected={selected}
              onFocus={(key, points) => {
                setFocus({ key, points });
                select(points.length === 1 ? pointKey(points[0]) : null);
              }}
              onOpen={drill}
            />
          )}
        </aside>
      </div>
    </section>
  );
}

function Metrics({ app, action }: { app: number; action: ReactNode }) {
  const snapshot = useLive((s) => s.snapshot);
  const scope = app ? (snapshot?.focus?.appid === app ? snapshot.focus : undefined) : snapshot?.totals;
  const users = scope?.users ?? 0;
  const realtime = Math.min(scope?.realtimeUsers ?? 0, users);
  const activity = users - realtime;
  const share = users > 0 ? realtime / users : 0;

  return (
    <div className="relative flex flex-wrap items-stretch gap-x-8 gap-y-4 px-5 py-4 pr-14">
      <div className="min-w-56">
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <span className="relative flex size-2">
            <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-500/60 motion-reduce:hidden" />
            <span className="relative inline-flex size-2 rounded-full bg-emerald-500" />
          </span>
          在线用户
        </div>
        {scope ? (
          <NumberFlow value={users} className="text-4xl leading-none font-semibold tracking-tight tabular-nums" />
        ) : (
          <Skeleton className="my-2 h-8 w-28" />
        )}
        <div className="mt-2 flex h-1.5 gap-0.5 overflow-hidden rounded-full bg-foreground/[0.06]">
          {users > 0 ? (
            <>
              {realtime > 0 ? (
                <span
                  className="rounded-full bg-(--online-realtime) transition-[width] duration-500 motion-reduce:transition-none"
                  style={{ width: `${share * 100}%` }}
                />
              ) : null}
              {activity > 0 ? <span className="min-w-1 flex-1 rounded-full bg-(--online-activity)" /> : null}
            </>
          ) : null}
        </div>
      </div>
      <Metric label="实时连接" value={scope && realtime} dot="bg-(--online-realtime)" />
      <Metric label="接口活跃" value={scope && activity} dot="bg-(--online-activity)" />
      <Metric label="在线设备" value={scope?.connections} />
      {app === 0 ? <Metric label="活跃应用" value={snapshot?.totals.apps} /> : null}
      {app === 0 && snapshot?.admins ? <Metric label="在线管理员" value={snapshot.admins.admins} /> : null}
      <div className="absolute top-3 right-3">{action}</div>
    </div>
  );
}

function Metric({ label, value, dot }: { label: string; value?: number; dot?: string }) {
  return (
    <div className="flex min-w-20 flex-col justify-center">
      <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
        {dot ? <span className={cn("size-2 rounded-full", dot)} /> : null}
        {label}
      </div>
      {value === undefined ? (
        <Skeleton className="mt-1.5 h-6 w-14" />
      ) : (
        <NumberFlow value={value} className="mt-0.5 text-xl leading-7 font-semibold tabular-nums" />
      )}
    </div>
  );
}

function PlaceRanking({
  kind,
  app,
  selected,
  onFocus,
  onOpen
}: {
  kind: "country" | "place";
  app: number;
  selected: string | null;
  onFocus: (key: string, points: LiveGeoPoint[]) => void;
  onOpen: OnlineState["drill"];
}) {
  const geo = useLive((s) => (s.geo?.app === app ? s.geo : undefined));
  const rows = useMemo(() => {
    if (!geo) return [];
    if (kind === "country") {
      return geo.countries.map((c) => ({
        key: c.code,
        code: c.code,
        name: c.name || c.code,
        users: c.users,
        points: geo.points.filter((p) => p.countryCode === c.code),
        filter: { countryCode: c.code }
      }));
    }
    return geo.points.map((p) => ({
      key: pointKey(p),
      code: p.countryCode,
      name: pointName(p),
      users: p.users,
      points: [p],
      filter: { point: pointKey(p) }
    }));
  }, [geo, kind]);

  if (!geo) {
    return (
      <div className="space-y-3 px-4 py-2">
        {Array.from({ length: 7 }).map((_, i) => (
          <Skeleton key={i} className="h-8 w-full rounded-lg" />
        ))}
      </div>
    );
  }
  if (rows.length === 0) return <PanelEmpty>暂无地区数据</PanelEmpty>;
  const max = Math.max(...rows.map((r) => r.users), 1);

  return (
    <>
      <ol className="min-h-0 flex-1 overflow-y-auto px-2 [scrollbar-width:thin]">
        {rows.map((row) => (
          <li
            key={row.key}
            className={cn(
              "group flex items-center gap-1 rounded-lg pr-1 transition-colors hover:bg-foreground/[0.04]",
              kind === "place" && row.key === selected && "bg-foreground/[0.06]"
            )}
          >
            <button
              type="button"
              className="min-w-0 flex-1 px-2 py-2 text-left"
              onClick={() => onFocus(`${row.key}:${Date.now()}`, row.points)}
            >
              <span className="flex items-center gap-2 text-xs">
                <CountryFlag code={row.code} size={16} />
                <span className="min-w-0 flex-1 truncate font-medium">{row.name}</span>
                <span className="tabular-nums">{formatCount(row.users)}</span>
              </span>
              <span className="mt-1.5 block"><ShareBar share={row.users / max} /></span>
            </button>
            <Button
              variant="ghost"
              size="icon"
              className="size-7 shrink-0 text-muted-foreground"
              aria-label={`查看${row.name}的在线用户`}
              title="查看用户"
              onClick={() => onOpen(row.filter)}
            >
              <ArrowRight className="size-3.5" />
            </Button>
          </li>
        ))}
      </ol>
      {geo.unlocated > 0 || (kind === "place" && geo.hidden) ? (
        <div className="flex gap-3 border-t px-4 py-2 text-[11px] text-muted-foreground tabular-nums">
          {geo.unlocated > 0 ? <span>未定位 {formatCount(geo.unlocated)} 人</span> : null}
          {kind === "place" && geo.hidden ? <span>另有 {formatCount(geo.hidden)} 个地点</span> : null}
        </div>
      ) : null}
    </>
  );
}
