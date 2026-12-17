"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { IControl, LngLatBoundsLike, Map as MapLibreInstance } from "maplibre-gl";
import { MapboxOverlay } from "@deck.gl/mapbox";
import { ArcLayer, ScatterplotLayer } from "@deck.gl/layers";
import type { Layer } from "@deck.gl/core";
import { Home, Pause, Play, Route, SkipBack } from "lucide-react";

import { MapLibreMap } from "@/components/maps/maplibre-map";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CountryFlag } from "@/components/ui/country-flag";
import { Skeleton } from "@/components/ui/skeleton";
import { Slider } from "@/components/ui/slider";
import type { GeoTrailPoint } from "@/lib/api/risk-geo";
import { formatDateTimeMinute } from "@/lib/datetime";
import { useGeoTrail } from "@/lib/risk-geo-hooks";
import { cn } from "@/lib/utils";

import { SIGNAL_LABEL, formatDuration, formatKm, placeText } from "./geo-kit";

const DAYS = [
  { value: "30", label: "30 天" },
  { value: "90", label: "90 天" },
  { value: "365", label: "1 年" },
] as const;

type Segment = { from: [number, number]; to: [number, number]; impossible: boolean };

/**
 * ⑥ 登录轨迹回放：账号近 N 天每次登录的落点按时间连成线，不可能旅行的一段标红；
 * 时间轴拖动或播放逐次回放，列表里同步高亮这一次，常住地画成圆（半径是常住范围）。
 * 落点是属地的代表坐标，同城的几次登录在同一个点上。
 */
export function GeoTrailReplay({ appId, userId }: { appId: number; userId: number }) {
  const [days, setDays] = useState<(typeof DAYS)[number]["value"]>("30");
  const trail = useGeoTrail({ app: appId, user: userId, days: Number(days) });
  const points = useMemo(() => (trail.data?.points ?? []).filter((p) => p.precision), [trail.data]);
  const [index, setIndex] = useState<number | null>(null);
  const [playing, setPlaying] = useState(false);
  const current = index === null ? points.length - 1 : Math.min(index, points.length - 1);
  const profile = trail.data?.profile;

  // 回放：每 0.8 秒前进一次，到最后一次停下
  const currentRef = useRef(current);
  useEffect(() => {
    currentRef.current = current;
  }, [current]);
  useEffect(() => {
    if (!playing) return;
    const last = points.length - 1;
    const timer = setInterval(() => {
      const next = currentRef.current + 1;
      setIndex(Math.min(next, last));
      if (next >= last) setPlaying(false);
    }, 800);
    return () => clearInterval(timer);
  }, [playing, points.length]);

  const segments = useMemo<Segment[]>(() => {
    const out: Segment[] = [];
    for (let i = 1; i <= current && i < points.length; i++) {
      const a = points[i - 1];
      const b = points[i];
      if (a.lat === b.lat && a.lng === b.lng) continue;
      out.push({ from: [a.lng, a.lat], to: [b.lng, b.lat], impossible: b.impossibleTravel });
    }
    return out;
  }, [points, current]);

  // ── 地图 ──
  const mapRef = useRef<MapLibreInstance | null>(null);
  const overlayRef = useRef<MapboxOverlay | null>(null);
  const [ready, setReady] = useState(false);
  const handleReady = useCallback((map: MapLibreInstance) => {
    const overlay = new MapboxOverlay({ interleaved: false, layers: [] });
    map.addControl(overlay as unknown as IControl);
    mapRef.current = map;
    overlayRef.current = overlay;
    setReady(true);
  }, []);
  useEffect(
    () => () => {
      overlayRef.current?.finalize();
      overlayRef.current = null;
    },
    []
  );

  const layers = useMemo<Layer[]>(() => {
    const out: Layer[] = [];
    const home = profile?.home;
    if (home?.la !== undefined && home.lo !== undefined) {
      out.push(
        new ScatterplotLayer({
          id: "trail-home",
          data: [home],
          getPosition: () => [home.lo as number, home.la as number],
          getRadius: Math.max(5, profile?.homeRadiusKm ?? 50) * 1000,
          radiusUnits: "meters",
          getFillColor: [16, 185, 129, 28],
          stroked: true,
          getLineColor: [16, 185, 129, 160],
          lineWidthMinPixels: 1,
        })
      );
    }
    out.push(
      new ArcLayer<Segment>({
        id: "trail-arcs",
        data: segments,
        greatCircle: true,
        getSourcePosition: (d) => d.from,
        getTargetPosition: (d) => d.to,
        getSourceColor: (d) => (d.impossible ? [225, 29, 72, 220] : [99, 102, 241, 120]),
        getTargetColor: (d) => (d.impossible ? [225, 29, 72, 255] : [139, 92, 246, 170]),
        getWidth: (d) => (d.impossible ? 3 : 1.5),
        widthUnits: "pixels",
        getHeight: 0.2,
      }),
      new ScatterplotLayer<GeoTrailPoint>({
        id: "trail-points",
        data: points.slice(0, current + 1),
        getPosition: (d) => [d.lng, d.lat],
        getRadius: (_d, { index: i }) => (i === current ? 9 : 4),
        radiusUnits: "pixels",
        getFillColor: (d, { index: i }) => (i === current ? [245, 158, 11, 255] : d.impossibleTravel ? [225, 29, 72, 220] : [99, 102, 241, 200]),
        stroked: true,
        getLineColor: [255, 255, 255, 220],
        lineWidthMinPixels: 1,
        updateTriggers: { getRadius: current, getFillColor: current },
      })
    );
    return out;
  }, [segments, points, current, profile]);
  useEffect(() => {
    if (ready) overlayRef.current?.setProps({ layers });
  }, [ready, layers]);

  // 数据换了：视野框住全部落点
  useEffect(() => {
    const map = mapRef.current;
    if (!ready || !map || !points.length) return;
    const lngs = points.map((p) => p.lng);
    const lats = points.map((p) => p.lat);
    map.fitBounds([[Math.min(...lngs), Math.min(...lats)], [Math.max(...lngs), Math.max(...lats)]] as LngLatBoundsLike, { padding: 60, maxZoom: 6, duration: 400 });
  }, [ready, points]);

  const select = (i: number) => {
    setPlaying(false);
    setIndex(i);
    const p = points[i];
    if (p) mapRef.current?.easeTo({ center: [p.lng, p.lat], duration: 400 });
  };

  const impossible = points.filter((p) => p.impossibleTravel).length;
  const flagged = points.filter((p) => p.anomaly?.length).length;

  return (
    <div className="@container flex min-w-0 flex-col gap-3">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Segmented value={days} options={DAYS} onChange={(v) => { setDays(v); setIndex(null); setPlaying(false); }} />
        <span className="text-xs text-muted-foreground tabular-nums">
          {points.length} 次登录
          {impossible ? <span className="ml-2 text-rose-600 dark:text-rose-400">不可能旅行 {impossible} 次</span> : null}
          {flagged ? <span className="ml-2 text-amber-600 dark:text-amber-400">判出异常 {flagged} 次</span> : null}
        </span>
        {profile?.home ? (
          <span className="ml-auto flex items-center gap-1 text-xs text-muted-foreground">
            <Home className="size-3.5 text-emerald-600" />
            常住 {placeText({ country: profile.home.c, province: profile.home.p, city: profile.home.t })}
            {profile.homeRadiusKm ? `（范围 ${formatKm(profile.homeRadiusKm)}）` : ""}
          </span>
        ) : null}
      </div>

      <div className="grid min-w-0 gap-3 @4xl:grid-cols-[minmax(0,7fr)_minmax(0,5fr)]">
        <div className="flex min-w-0 flex-col gap-2">
          <MapLibreMap className="h-[380px]" zoom={2.4} center={[105, 33]} onMapReady={handleReady}>
            {!trail.isLoading && points.length === 0 ? (
              <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
                <span className="rounded-full border bg-card px-4 py-1.5 text-xs text-muted-foreground">暂无登录轨迹</span>
              </div>
            ) : null}
          </MapLibreMap>
          {points.length > 1 ? (
            <div className="flex min-w-0 items-center gap-2">
              <Button size="icon" variant="outline" className="size-8" onClick={() => { setIndex(0); setPlaying(false); }} aria-label="回到开头">
                <SkipBack />
              </Button>
              <Button
                size="icon"
                className="size-8"
                onClick={() => {
                  if (!playing && current >= points.length - 1) setIndex(0);
                  setPlaying((p) => !p);
                }}
                aria-label={playing ? "暂停" : "播放"}
              >
                {playing ? <Pause /> : <Play />}
              </Button>
              <Slider className="flex-1" min={0} max={points.length - 1} step={1} value={[current]} onValueChange={([v]) => select(v)} aria-label="时间轴" />
              <span className="w-32 shrink-0 text-right text-xs tabular-nums text-muted-foreground">{formatDateTimeMinute(points[current]?.ts)}</span>
            </div>
          ) : null}
        </div>

        <ul className="flex max-h-[430px] min-w-0 flex-col overflow-y-auto rounded-xl border">
          {trail.isLoading ? (
            <li className="space-y-2 p-3">
              <Skeleton className="h-10" />
              <Skeleton className="h-10" />
            </li>
          ) : points.length === 0 ? (
            <li className="flex items-center justify-center gap-2 p-6 text-sm text-muted-foreground">
              <Route className="size-4" />
              暂无登录轨迹
            </li>
          ) : (
            points
              .map((p, i) => ({ p, i }))
              .reverse()
              .map(({ p, i }) => (
                <li key={p.id}>
                  <button
                    type="button"
                    onClick={() => select(i)}
                    className={cn("flex w-full min-w-0 flex-col gap-1 border-b px-3 py-2 text-left transition-colors hover:bg-muted/50", i === current && "bg-amber-500/10")}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <CountryFlag code={p.country} size={13} />
                      <span className="min-w-0 flex-1 truncate text-sm">{placeText(p, true)}</span>
                      <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">{formatDateTimeMinute(p.ts)}</span>
                    </span>
                    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
                      <span className="font-mono">{p.ip}</span>
                      {i > 0 && p.travelKm > 0 ? (
                        <span className={cn(p.impossibleTravel && "font-medium text-rose-600 dark:text-rose-400")}>
                          {formatDuration(p.gapMinutes)}内 {formatKm(p.travelKm)}
                          {p.speedKmh ? ` · ${Math.round(p.speedKmh).toLocaleString("zh-CN")} km/h` : ""}
                        </span>
                      ) : null}
                      {p.anomaly?.map((s) => (
                        <Badge key={s} variant="warning" size="sm">
                          {SIGNAL_LABEL[s] ?? s}
                        </Badge>
                      ))}
                    </span>
                  </button>
                </li>
              ))
          )}
        </ul>
      </div>
    </div>
  );
}
