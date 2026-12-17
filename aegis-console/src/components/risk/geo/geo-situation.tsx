"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import type { IControl, LngLatBoundsLike, Map as MapLibreInstance } from "maplibre-gl";
import { MapboxOverlay } from "@deck.gl/mapbox";
import { ScatterplotLayer } from "@deck.gl/layers";
import { HeatmapLayer } from "@deck.gl/aggregation-layers";
import type { Layer, PickingInfo } from "@deck.gl/core";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { Crosshair, Flame, MapPinned, Radar } from "lucide-react";

import { CardEmpty } from "@/components/overview/overview-kit";
import { MapLibreMap } from "@/components/maps/maplibre-map";
import { Panel, Segmented, TabStack } from "@/components/traffic/traffic-kit";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { CountryFlag } from "@/components/ui/country-flag";
import { Skeleton } from "@/components/ui/skeleton";
import type { ClusterKind, GeoCluster, GeoHeatCell, HeatKind } from "@/lib/api/risk-geo";
import { formatWith } from "@/lib/datetime";
import { useGeoClusters, useGeoHeatmap, useGeoOverview, useGeoRules } from "@/lib/risk-geo-hooks";
import { useRiskRules } from "@/lib/risk-hooks";

import { countryName, placeText } from "./geo-kit";

const KINDS: Array<{ value: HeatKind; label: string }> = [
  { value: "login", label: "登录" },
  { value: "anomaly", label: "异地登录" },
  { value: "risk", label: "风控拦截" },
  { value: "block", label: "防火墙拦截" },
];

const HOURS = [
  { value: "24", label: "24 小时" },
  { value: "168", label: "7 天" },
  { value: "720", label: "30 天" },
] as const;

/** 每种热力的配色：登录冷色、异常暖色、拦截红色 */
const RAMP: Record<HeatKind, Array<[number, number, number, number]>> = {
  login: [[14, 165, 233, 30], [14, 165, 233, 110], [56, 189, 248, 170], [99, 102, 241, 210], [139, 92, 246, 235], [168, 85, 247, 255]],
  anomaly: [[245, 158, 11, 30], [245, 158, 11, 110], [249, 115, 22, 170], [234, 88, 12, 210], [220, 38, 38, 235], [190, 18, 60, 255]],
  risk: [[244, 63, 94, 30], [244, 63, 94, 110], [225, 29, 72, 170], [190, 18, 60, 210], [159, 18, 57, 235], [136, 19, 55, 255]],
  block: [[239, 68, 68, 30], [239, 68, 68, 110], [220, 38, 38, 170], [185, 28, 28, 210], [153, 27, 27, 235], [127, 29, 29, 255]],
};

const CLUSTER_KIND: Record<HeatKind, ClusterKind> = { login: "risk", anomaly: "anomaly", risk: "risk", block: "block" };

const TREND_CONFIG = {
  block: { label: "防火墙拦截", color: "#e11d48" },
  monitor: { label: "观察命中", color: "#0284c7" },
  anomaly: { label: "异地登录", color: "#f59e0b" },
} satisfies ChartConfig;

const TOOLTIP_STYLE = {
  backgroundColor: "var(--popover)",
  color: "var(--popover-foreground)",
  border: "1px solid var(--border)",
  borderRadius: "8px",
  fontSize: "12px",
  padding: "6px 8px",
};

/**
 * ⑤ 态势地图：落点热力（登录、异地登录、风控拦截、防火墙地理拦截），来源聚集区，近 24 小时的逐小时趋势。
 * 点地图上的一个地方或右边的一个聚集区，跳到决策流水并按那里的属地筛。
 */
export function GeoSituation({ app }: { app?: number }) {
  const router = useRouter();
  const [kind, setKind] = useState<HeatKind>("login");
  const [hours, setHours] = useState<(typeof HOURS)[number]["value"]>("24");
  const heat = useGeoHeatmap({ kind, hours: Number(hours), app });
  const clusters = useGeoClusters({ kind: CLUSTER_KIND[kind], hours: Math.min(Number(hours), 720), app });
  const overview = useGeoOverview(app);
  const cells = useMemo(() => heat.data?.cells ?? [], [heat.data]);
  const max = useMemo(() => cells.reduce((m, c) => Math.max(m, c.count), 1), [cells]);

  const openDecisions = useCallback(
    (p: { country?: string; province?: string; city?: string }) => {
      const q = new URLSearchParams({ tab: "decisions" });
      if (app) q.set("app", String(app));
      if (p.country) q.set("country", p.country);
      if (p.province) q.set("province", p.province);
      if (p.city) q.set("city", p.city);
      router.push(`/risk-control?${q.toString()}`);
    },
    [app, router]
  );

  // ── 地图与 deck.gl 覆盖层 ──
  const mapRef = useRef<MapLibreInstance | null>(null);
  const overlayRef = useRef<MapboxOverlay | null>(null);
  const openRef = useRef(openDecisions);
  useEffect(() => {
    openRef.current = openDecisions;
  }, [openDecisions]);
  const [ready, setReady] = useState(false);
  const handleReady = useCallback((map: MapLibreInstance) => {
    const overlay = new MapboxOverlay({
      interleaved: false,
      layers: [],
      getTooltip: (info: PickingInfo) => {
        const c = info.object as GeoHeatCell | undefined;
        if (!c) return null;
        return { html: `<div><b>${escapeHtml(placeText(c, true))}</b></div><div>${c.count.toLocaleString("zh-CN")} 次</div>`, style: TOOLTIP_STYLE };
      },
      onClick: (info: PickingInfo) => {
        const c = info.object as GeoHeatCell | undefined;
        if (c) openRef.current(c);
      },
    });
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
    if (!cells.length) return [];
    return [
      new HeatmapLayer<GeoHeatCell>({
        id: `geo-heat-${kind}`,
        data: cells,
        getPosition: (d) => [d.lng, d.lat],
        getWeight: (d) => d.count,
        radiusPixels: 42,
        intensity: 1.05,
        aggregation: "SUM",
        colorRange: RAMP[kind],
      }),
      new ScatterplotLayer<GeoHeatCell>({
        id: `geo-points-${kind}`,
        data: cells,
        getPosition: (d) => [d.lng, d.lat],
        getRadius: (d) => 3 + 10 * Math.sqrt(d.count / max),
        radiusUnits: "pixels",
        // 半透明的白点只当点击目标，不压住热力
        getFillColor: [255, 255, 255, 40],
        stroked: true,
        getLineColor: [255, 255, 255, 120],
        lineWidthMinPixels: 1,
        pickable: true,
      }),
    ];
  }, [cells, kind, max]);
  useEffect(() => {
    if (ready) overlayRef.current?.setProps({ layers });
  }, [ready, layers]);

  const focus = (c: GeoCluster) =>
    mapRef.current?.fitBounds(
      [[c.lng - 1.2, c.lat - 1.2], [c.lng + 1.2, c.lat + 1.2]] as LngLatBoundsLike,
      { padding: 40, maxZoom: 7, duration: 500 }
    );

  const trend = useMemo(
    () => (overview.data?.trend ?? []).map((p) => ({ ...p, label: formatWith(p.hour, { hour: "2-digit", minute: "2-digit", hour12: false }) })),
    [overview.data?.trend]
  );

  return (
    <TabStack>
      <div className="grid min-w-0 gap-4 @5xl:grid-cols-[minmax(0,8fr)_minmax(0,4fr)]">
        <Panel
          icon={MapPinned}
          tone="sky"
          title="落点热力"
          aside={
            <>
              <Segmented value={kind} options={KINDS} onChange={setKind} />
              <Segmented value={hours} options={HOURS} onChange={setHours} />
            </>
          }
        >
          <div className="flex min-w-0 flex-col gap-3">
            <MapLibreMap className="h-[460px]" zoom={1.6} onMapReady={handleReady}>
              {!heat.isLoading && cells.length === 0 ? (
                <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
                  <span className="rounded-full border bg-card px-4 py-1.5 text-xs text-muted-foreground">暂无数据</span>
                </div>
              ) : null}
            </MapLibreMap>
            <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
              <span className="tabular-nums">合计 {(heat.data?.total ?? 0).toLocaleString("zh-CN")} 次</span>
              {(heat.data?.countries ?? []).slice(0, 6).map((c) => (
                <span key={c.country} className="flex items-center gap-1">
                  <CountryFlag code={c.country} size={12} />
                  {countryName(c.country)}
                  <span className="tabular-nums">{c.count.toLocaleString("zh-CN")}</span>
                </span>
              ))}
            </div>
          </div>
        </Panel>

        <div className="flex min-w-0 flex-col gap-4">
          <Panel icon={Radar} tone="rose" title="来源聚集区">
            {clusters.isLoading ? (
              <Skeleton className="h-48" />
            ) : (clusters.data ?? []).length === 0 ? (
              <CardEmpty icon={Radar} title="暂无聚集" />
            ) : (
              <ClusterList clusters={clusters.data ?? []} kind={CLUSTER_KIND[kind]} onFocus={focus} onOpen={openDecisions} />
            )}
          </Panel>
          <Panel icon={Flame} tone="amber" title="近 24 小时">
            {trend.length ? (
              <ChartContainer config={TREND_CONFIG} className="aspect-auto h-[180px] w-full">
                <BarChart data={trend} margin={{ top: 6, right: 6, bottom: 0, left: 0 }}>
                  <CartesianGrid vertical={false} strokeDasharray="3 3" />
                  <XAxis dataKey="label" tickLine={false} axisLine={false} tickMargin={8} minTickGap={36} />
                  <YAxis tickLine={false} axisLine={false} width={36} allowDecimals={false} />
                  <ChartTooltip content={<ChartTooltipContent indicator="dot" />} />
                  <Bar dataKey="block" stackId="geo" fill="var(--color-block)" isAnimationActive={false} />
                  <Bar dataKey="monitor" stackId="geo" fill="var(--color-monitor)" isAnimationActive={false} />
                  <Bar dataKey="anomaly" stackId="geo" fill="var(--color-anomaly)" radius={[3, 3, 0, 0]} isAnimationActive={false} />
                </BarChart>
              </ChartContainer>
            ) : (
              <CardEmpty icon={Flame} title="暂无数据" />
            )}
          </Panel>
        </div>
      </div>
    </TabStack>
  );
}

function ClusterList({
  clusters,
  kind,
  onFocus,
  onOpen,
}: {
  clusters: GeoCluster[];
  kind: ClusterKind;
  onFocus: (c: GeoCluster) => void;
  onOpen: (p: { country?: string; province?: string }) => void;
}) {
  // 聚集区的 top：风控拦截是规则键，防火墙拦截是访问规则 ID；都换成名字
  const riskRules = useRiskRules();
  const geoRules = useGeoRules();
  const ruleName = useMemo(() => {
    const m = new Map<string, string>();
    for (const r of riskRules.data ?? []) m.set(r.key, r.name);
    for (const r of geoRules.data ?? []) m.set(r.id, r.name);
    return m;
  }, [riskRules.data, geoRules.data]);
  const max = clusters[0]?.hits ?? 1;

  return (
    <ul className="flex max-h-[320px] min-w-0 flex-col gap-1.5 overflow-y-auto">
      {clusters.slice(0, 20).map((c) => (
        <li key={c.cell} className="group flex min-w-0 flex-col gap-1 rounded-lg border px-2.5 py-2">
          <div className="flex min-w-0 items-center gap-2">
            <CountryFlag code={c.country} size={13} />
            <button type="button" className="min-w-0 flex-1 truncate text-left text-sm hover:underline" onClick={() => onOpen({ country: c.country, province: c.province })}>
              {placeText({ country: c.country, province: c.province }, true)}
            </button>
            <button type="button" className="text-muted-foreground opacity-60 hover:text-foreground group-hover:opacity-100" onClick={() => onFocus(c)} aria-label="定位">
              <Crosshair className="size-3.5" />
            </button>
            <span className="shrink-0 text-xs tabular-nums">{c.hits.toLocaleString("zh-CN")}</span>
          </div>
          <div className="h-1 overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-rose-500/70" style={{ width: `${Math.max(4, (c.hits / max) * 100)}%` }} />
          </div>
          <div className="flex min-w-0 flex-wrap gap-x-3 text-[11px] text-muted-foreground">
            <span>{c.places} 个地点</span>
            {kind !== "block" ? <span>{c.ips} 个地址 · {c.users} 个账号</span> : null}
            {c.top ? <span className="truncate">常见：{ruleName.get(c.top) ?? c.top}</span> : null}
          </div>
        </li>
      ))}
    </ul>
  );
}

function escapeHtml(s: string) {
  return s.replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch] as string);
}
