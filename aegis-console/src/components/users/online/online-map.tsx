"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { IControl, Map as MapLibreInstance } from "maplibre-gl";
import { MapboxOverlay } from "@deck.gl/mapbox";
import { ArcLayer, ScatterplotLayer } from "@deck.gl/layers";
import { HeatmapLayer } from "@deck.gl/aggregation-layers";
import type { Layer, PickingInfo } from "@deck.gl/core";
import { ArrowRight, Crosshair, Flame, CircleDot, Globe2, Server, Spline, X } from "lucide-react";
import { useReducedMotion } from "motion/react";
import { useTheme } from "next-themes";
import { MapLibreMap } from "@/components/maps/maplibre-map";
import { ServerLocationDialog } from "@/components/maps/server-location-dialog";
import { Button } from "@/components/ui/button";
import { CountryFlag } from "@/components/ui/country-flag";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { coordsBounds, flagImgHtml } from "@/lib/geo/geo-map-shared";
import { useServerLocation } from "@/lib/geo/server-location";
import { useLive, useLiveClient } from "@/lib/online-live/hooks";
import type { LiveEvent, LiveGeoPoint } from "@/lib/online-live/types";
import { cn } from "@/lib/utils";
import { SOURCE_COLORS, SourceDot, formatCount } from "./live-shared";

/**
 * 在线用户实时地图（MapLibre 底图 + deck.gl 数据层）。
 *
 * 一个气泡是一个属地：面积按人数，颜色分「有实时连接」与「只有接口请求」。
 * 用户上下线时在所在地播放一圈扩散环。没有正在播放的环时不占用动画帧。
 */

type Rgb = [number, number, number];
type Pulse = { id: string; lng: number; lat: number; color: Rgb; start: number };

const PULSE_MS = 2200;
/** 同时播放的上限，瞬时大量上下线时只画最新的 */
const PULSE_LIMIT = 60;
const NO_POINTS: LiveGeoPoint[] = [];

const TOOLTIP_STYLE = {
  background: "var(--popover)",
  color: "var(--popover-foreground)",
  border: "1px solid var(--border)",
  borderRadius: "10px",
  padding: "8px 11px",
  fontSize: "12px",
  lineHeight: "18px",
  boxShadow: "0 6px 20px rgb(0 0 0 / 0.12)"
};

function rgb(hex: string): Rgb {
  const n = Number.parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function escapeHtml(value: string) {
  return value.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

export function pointKey(point: { lat: number; lng: number }) {
  return `${point.lat.toFixed(3)},${point.lng.toFixed(3)}`;
}

export function pointName(point: Pick<LiveGeoPoint, "country" | "region" | "city">) {
  return point.city || point.region || point.country || "未知地点";
}

function pointParent(point: LiveGeoPoint) {
  const name = pointName(point);
  return [point.country, point.region].filter((part) => part && part !== name).join(" ");
}

/** 按人数加权的球面平均方向 */
function weightedCenter(points: LiveGeoPoint[]): [number, number] {
  const rad = Math.PI / 180;
  let x = 0;
  let y = 0;
  let z = 0;
  for (const p of points) {
    x += p.users * Math.cos(p.lat * rad) * Math.cos(p.lng * rad);
    y += p.users * Math.cos(p.lat * rad) * Math.sin(p.lng * rad);
    z += p.users * Math.sin(p.lat * rad);
  }
  return [Math.atan2(y, x) / rad, Math.atan2(z, Math.hypot(x, y)) / rad];
}

export type MapFocus = { key: string; points: LiveGeoPoint[] };

export function OnlineMap({
  app,
  selected,
  focus,
  onSelect,
  onOpenPoint,
  className
}: {
  app: number;
  /** 选中的地点 key */
  selected: string | null;
  /** 外部要求取景的地点（点了国家或城市），key 变化即执行 */
  focus: MapFocus | null;
  onSelect: (key: string | null) => void;
  onOpenPoint: (key: string) => void;
  className?: string;
}) {
  const client = useLiveClient();
  const geo = useLive((s) => (s.geo?.app === app ? s.geo : undefined));
  const points = geo?.points ?? NO_POINTS;
  const server = useServerLocation();
  const reduced = useReducedMotion() ?? false;
  const dark = useTheme().resolvedTheme === "dark";

  const [map, setMap] = useState<MapLibreInstance | null>(null);
  const [mode, setMode] = useState<"bubble" | "heat">("bubble");
  const [arcs, setArcs] = useState(false);
  const [globe, setGlobe] = useState(false);
  const [serverOpen, setServerOpen] = useState(false);
  const overlayRef = useRef<MapboxOverlay | null>(null);
  const layersRef = useRef<Layer[]>([]);
  const pulsesRef = useRef<Pulse[]>([]);
  const frameRef = useRef(0);
  const onSelectRef = useRef(onSelect);

  useEffect(() => {
    onSelectRef.current = onSelect;
  }, [onSelect]);

  const colors = useMemo(() => {
    const theme = dark ? "dark" : "light";
    return { realtime: rgb(SOURCE_COLORS.realtime[theme]), activity: rgb(SOURCE_COLORS.activity[theme]) };
  }, [dark]);

  const handleReady = useCallback((instance: MapLibreInstance) => {
    const overlay = new MapboxOverlay({
      interleaved: false,
      layers: [],
      getTooltip: (info: PickingInfo) => {
        const point = info.object as LiveGeoPoint | undefined;
        if (!point || info.layer?.id !== "online-points") return null;
        const parent = pointParent(point);
        return {
          html:
            `<div style="font-weight:600">${flagImgHtml(point.countryCode)}${escapeHtml(pointName(point))}</div>` +
            (parent ? `<div style="opacity:.65">${escapeHtml(parent)}</div>` : "") +
            `<div style="margin-top:3px">${formatCount(point.users)} 人在线，${formatCount(point.connections)} 台设备</div>`,
          style: TOOLTIP_STYLE
        };
      },
      onClick: (info: PickingInfo) => {
        const point = info.layer?.id === "online-points" ? (info.object as LiveGeoPoint | undefined) : undefined;
        onSelectRef.current(point ? pointKey(point) : null);
      }
    });
    instance.addControl(overlay as unknown as IControl);
    overlayRef.current = overlay;
    setMap(instance);
  }, []);

  useEffect(
    () => () => {
      cancelAnimationFrame(frameRef.current);
      frameRef.current = 0;
      overlayRef.current?.finalize();
      overlayRef.current = null;
    },
    []
  );

  const layers = useMemo<Layer[]>(() => {
    if (points.length === 0) return [];
    const max = Math.max(...points.map((p) => p.users), 1);
    const out: Layer[] = [];
    if (mode === "heat") {
      const [r, g, b] = colors.realtime;
      out.push(
        new HeatmapLayer<LiveGeoPoint>({
          id: "online-heat",
          data: points,
          getPosition: (d) => [d.lng, d.lat],
          getWeight: (d) => d.users,
          radiusPixels: 46,
          intensity: 1.2,
          threshold: 0.03,
          colorRange: [40, 85, 130, 175, 215, 250].map((alpha) => [r, g, b, alpha] as [number, number, number, number])
        })
      );
    }
    if (arcs) {
      out.push(
        new ArcLayer<LiveGeoPoint>({
          id: "online-arcs",
          data: points,
          greatCircle: globe,
          getSourcePosition: (d) => [d.lng, d.lat],
          getTargetPosition: () => [server.lng, server.lat],
          getSourceColor: (d) => [...(d.realtime > 0 ? colors.realtime : colors.activity), 150],
          getTargetColor: [...colors.realtime, 40],
          getWidth: (d) => 1 + 2.5 * Math.sqrt(d.users / max),
          getHeight: 0.35,
          updateTriggers: { getSourceColor: colors, getTargetPosition: [server.lng, server.lat] }
        }),
        new ScatterplotLayer<{ lng: number; lat: number }>({
          id: "online-server",
          data: [server],
          getPosition: (d) => [d.lng, d.lat],
          getRadius: 5,
          radiusUnits: "pixels",
          getFillColor: dark ? [250, 250, 250] : [24, 24, 27],
          stroked: true,
          getLineColor: dark ? [24, 24, 27] : [255, 255, 255],
          getLineWidth: 2,
          lineWidthUnits: "pixels"
        })
      );
    }
    if (mode === "bubble") {
      out.push(
        new ScatterplotLayer<LiveGeoPoint>({
          id: "online-points",
          data: points,
          getPosition: (d) => [d.lng, d.lat],
          getRadius: (d) => 5 + 21 * Math.sqrt(d.users / max),
          radiusUnits: "pixels",
          getFillColor: (d) => [...(d.realtime > 0 ? colors.realtime : colors.activity), pointKey(d) === selected ? 215 : 120],
          stroked: true,
          getLineColor: (d) =>
            pointKey(d) === selected
              ? dark
                ? [250, 250, 250, 255]
                : [24, 24, 27, 255]
              : [...(d.realtime > 0 ? colors.realtime : colors.activity), 235],
          getLineWidth: (d) => (pointKey(d) === selected ? 2.5 : 1.25),
          lineWidthUnits: "pixels",
          pickable: true,
          transitions: reduced ? undefined : { getRadius: 500 },
          updateTriggers: {
            getRadius: max,
            getFillColor: [colors, selected],
            getLineColor: [colors, selected],
            getLineWidth: selected
          }
        })
      );
    }
    return out;
  }, [points, mode, arcs, globe, server, colors, dark, selected, reduced]);

  /** 画一帧：静态层加上仍在播放的扩散环；全部播完即停。 */
  const drawRef = useRef<(now: number) => void>(() => {});
  useEffect(() => {
    drawRef.current = (now: number) => {
      frameRef.current = 0;
      pulsesRef.current = pulsesRef.current.filter((p) => now - p.start < PULSE_MS);
      const pulses = pulsesRef.current;
      const progress = (p: Pulse) => Math.min(1, Math.max(0, (now - p.start) / PULSE_MS));
      overlayRef.current?.setProps({
        layers:
          pulses.length === 0
            ? layersRef.current
            : [
                ...layersRef.current,
                new ScatterplotLayer<Pulse>({
                  id: "online-pulses",
                  data: [...pulses],
                  getPosition: (d) => [d.lng, d.lat],
                  getRadius: (d) => 6 + 34 * (1 - (1 - progress(d)) ** 3),
                  radiusUnits: "pixels",
                  filled: false,
                  stroked: true,
                  getLineColor: (d) => [...d.color, Math.round(230 * (1 - progress(d)))],
                  getLineWidth: 2,
                  lineWidthUnits: "pixels"
                })
              ]
      });
      if (pulses.length > 0) frameRef.current = requestAnimationFrame((t) => drawRef.current(t));
    };
  }, []);

  useEffect(() => {
    layersRef.current = layers;
    // 播放中的下一帧会带上新图层，不必另画
    if (map && !frameRef.current) drawRef.current(performance.now());
  }, [map, layers]);

  useEffect(() => {
    if (!map || reduced) return;
    return client.onFrame((frame) => {
      if (frame.t !== "feed" || document.hidden) return;
      const now = performance.now();
      const fresh = ((frame.events as LiveEvent[] | null) ?? [])
        .filter((e) => !e.admin && (e.lat || e.lng))
        .map<Pulse>((e) => ({
          id: `${e.connectionId}:${e.kind}`,
          lng: e.lng ?? 0,
          lat: e.lat ?? 0,
          color: e.kind === "offline" ? [113, 113, 122] : e.source === "http" ? colors.activity : colors.realtime,
          start: now
        }));
      if (fresh.length === 0) return;
      pulsesRef.current = [...pulsesRef.current, ...fresh].slice(-PULSE_LIMIT);
      if (!frameRef.current) frameRef.current = requestAnimationFrame((t) => drawRef.current(t));
    });
  }, [client, map, reduced, colors]);

  useEffect(() => {
    if (map) map.setProjection({ type: globe ? "globe" : "mercator" });
  }, [map, globe]);

  // 切换投影后重新取景。只跟随 globe：地点刷新不能打断正在看的人
  const fittedGlobe = useRef(false);

  const fit = useCallback(
    (target: LiveGeoPoint[], animate = true) => {
      if (map && globe && target.length > 1) {
        // 地球只看得到半面：转到人数最集中的方向，而不是包围盒中心
        map.easeTo({ center: weightedCenter(target), zoom: 1.4, duration: animate && !reduced ? 900 : 0 });
        return;
      }
      const bounds = coordsBounds(target.map((p) => [p.lng, p.lat]));
      if (map && bounds) map.fitBounds(bounds, { padding: 70, maxZoom: 6, duration: animate && !reduced ? 900 : 0 });
    },
    [map, reduced, globe]
  );

  // 每个应用范围只在第一次拿到地点时自动取景，之后不打断正在看的人
  const fittedApp = useRef<number | null>(null);
  useEffect(() => {
    if (!map || points.length === 0 || fittedApp.current === app) return;
    fittedApp.current = app;
    fit(points, false);
  }, [map, points, app, fit]);

  useEffect(() => {
    if (fittedGlobe.current === globe) return;
    fittedGlobe.current = globe;
    fit(points);
  }, [globe, points, fit]);

  const handledFocus = useRef<string | null>(null);
  useEffect(() => {
    if (!focus || handledFocus.current === focus.key) return;
    handledFocus.current = focus.key;
    fit(focus.points);
  }, [focus, fit]);

  const active = selected ? points.find((p) => pointKey(p) === selected) : undefined;

  return (
    <div className={cn("relative min-h-0 overflow-hidden", className)}>
      <MapLibreMap className="h-full w-full rounded-none border-0" center={[60, 28]} zoom={1.3} onMapReady={handleReady}>
        <div className="absolute top-3 left-3 z-10 flex gap-1 rounded-lg border bg-card p-0.5 shadow-sm">
          <MapToggle label="气泡" active={mode === "bubble"} onClick={() => setMode("bubble")} icon={<CircleDot />} />
          <MapToggle
            label="热力"
            active={mode === "heat"}
            onClick={() => {
              setMode("heat");
              // 热力层只支持平面投影
              setGlobe(false);
              onSelect(null);
            }}
            icon={<Flame />}
          />
          <span className="my-1 w-px bg-border" />
          <MapToggle
            label="地球"
            active={globe}
            onClick={() => {
              setGlobe(!globe);
              if (!globe) setMode("bubble");
            }}
            icon={<Globe2 />}
          />
          <MapToggle label="到服务器的连线" active={arcs} onClick={() => setArcs(!arcs)} icon={<Spline />} />
          <MapToggle label="显示全部地点" onClick={() => fit(points)} icon={<Crosshair />} />
          {arcs ? (
            <MapToggle label="服务器位置" onClick={() => setServerOpen(true)} icon={<Server />} />
          ) : null}
        </div>

        {mode === "bubble" ? (
          <div className="pointer-events-none absolute bottom-12 left-3 z-10 flex gap-3 rounded-md border bg-card px-2.5 py-1.5 text-[11px] text-muted-foreground shadow-sm">
            <span className="flex items-center gap-1.5"><SourceDot source="ws" />有实时连接</span>
            <span className="flex items-center gap-1.5"><SourceDot source="http" />仅接口活跃</span>
          </div>
        ) : null}

        {active ? (
          <div className="absolute right-3 bottom-8 z-10 w-60 rounded-xl border bg-card p-3 shadow-lg">
            <div className="flex items-start gap-2">
              <CountryFlag code={active.countryCode} size={18} className="mt-0.5" />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-semibold">{pointName(active)}</div>
                <div className="truncate text-xs text-muted-foreground">{pointParent(active)}</div>
              </div>
              <Button variant="ghost" size="icon" className="-mt-1 -mr-1 size-6" aria-label="关闭" onClick={() => onSelect(null)}>
                <X className="size-3.5" />
              </Button>
            </div>
            <dl className="mt-3 grid grid-cols-3 gap-2 text-center">
              {[
                ["用户", active.users],
                ["设备", active.connections],
                ["实时", active.realtime]
              ].map(([label, value]) => (
                <div key={label} className="rounded-lg bg-foreground/[0.04] py-1.5">
                  <dd className="text-sm font-semibold tabular-nums">{formatCount(value as number)}</dd>
                  <dt className="text-[11px] text-muted-foreground">{label}</dt>
                </div>
              ))}
            </dl>
            <Button size="sm" className="mt-3 h-8 w-full text-xs" onClick={() => onOpenPoint(pointKey(active))}>
              查看用户
              <ArrowRight className="size-3.5" />
            </Button>
          </div>
        ) : null}

        {geo && points.length === 0 ? (
          <div className="pointer-events-none absolute inset-0 z-10 grid place-items-center">
            <span className="rounded-lg border bg-card px-3 py-1.5 text-xs text-muted-foreground shadow-sm">暂无可定位的在线用户</span>
          </div>
        ) : null}
      </MapLibreMap>
      <ServerLocationDialog
        open={serverOpen}
        onOpenChange={setServerOpen}
        value={server}
        description="连线汇聚到这里"
      />
    </div>
  );
}

function MapToggle({ label, active, onClick, icon }: { label: string; active?: boolean; onClick: () => void; icon: React.ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={label}
          aria-pressed={active}
          onClick={onClick}
          className={cn(
            "grid size-7 place-items-center rounded-md outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-3.5",
            active ? "bg-foreground text-background" : "text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
          )}
        >
          {icon}
        </button>
      </TooltipTrigger>
      <TooltipContent side="bottom">{label}</TooltipContent>
    </Tooltip>
  );
}
