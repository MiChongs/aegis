"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { GeoJSONSource, LngLatBoundsLike, Map as MapLibreInstance } from "maplibre-gl";
import { bbox, centroid, circle as turfCircle, distance, featureCollection, point } from "@turf/turf";
import type { Feature, Polygon } from "geojson";
import { TerraDraw, TerraDrawCircleMode, TerraDrawPolygonMode, TerraDrawSelectMode, type GeoJSONStoreFeatures } from "terra-draw";
import { TerraDrawMapLibreGLAdapter } from "terra-draw-maplibre-gl-adapter";
import { Circle, Eraser, Hexagon, MousePointer2 } from "lucide-react";

import { MapLibreMap } from "@/components/maps/maplibre-map";
import { Button } from "@/components/ui/button";
import type { GeoGeometry, GeoZone } from "@/lib/api/risk-geo";
import { cn } from "@/lib/utils";

import { ZONE_NEUTRAL } from "./geo-kit";

/**
 * 区域的地图编辑器。
 *
 * 多边形与圆形的绘制、拖动顶点、增删顶点、整体平移、圆形缩放交给 Terra Draw（MIT）：
 *   - 多边形：单击逐点、点回起点或回车完成；选中后拖顶点、拖中点加顶点、右键删顶点、拖动整个图形
 *   - 圆形：第一下定圆心、移动看半径、第二下完成；选中后拖动或从圆心缩放
 * 圆按球面画（projection: globe），与风控平台的球面距离判定一致；存的是圆心与半径，
 * 圆心取 64 个顶点的形心、半径取圆心到顶点的最大距离。
 * 其余区域画在普通 MapLibre 图层上（只读的参照），正在编辑的这个不重复画。
 */

export type ZoneShape =
  | { kind: "polygon"; geometry?: GeoGeometry }
  | { kind: "circle"; centerLat?: number; centerLng?: number; radiusKm?: number };

type Tool = "polygon" | "circle" | "select";

const EDIT_COLOR = "#f59e0b";
const CTX_SOURCE = "geo-zone-context";

/** 一个区域的可画形状（行政区没有形状） */
export function zoneFeature(z: GeoZone): Feature<Polygon | GeoJSON.MultiPolygon> | null {
  if (z.kind === "polygon" && z.geometry) return { type: "Feature", properties: { key: z.key, name: z.name }, geometry: z.geometry as Polygon | GeoJSON.MultiPolygon };
  if (z.kind === "circle" && z.radiusKm && z.centerLat !== undefined && z.centerLng !== undefined) {
    const c = turfCircle([z.centerLng, z.centerLat], z.radiusKm, { units: "kilometers", steps: 64 });
    return { ...c, properties: { key: z.key, name: z.name } };
  }
  return null;
}

function storeFeatures(shape: ZoneShape): GeoJSONStoreFeatures[] {
  if (shape.kind === "polygon" && shape.geometry) {
    const polys = shape.geometry.type === "Polygon" ? [shape.geometry.coordinates] : shape.geometry.coordinates;
    return polys.map((coordinates) => ({ type: "Feature", geometry: { type: "Polygon", coordinates }, properties: { mode: "polygon" } }));
  }
  if (shape.kind === "circle" && shape.radiusKm && shape.centerLat !== undefined && shape.centerLng !== undefined) {
    const c = turfCircle([shape.centerLng, shape.centerLat], shape.radiusKm, { units: "kilometers", steps: 64 });
    return [{ type: "Feature", geometry: c.geometry, properties: { mode: "circle", radiusKilometers: shape.radiusKm } }];
  }
  return [];
}

/** 从 Terra Draw 的存储里取回形状（过滤掉选择点、中点等辅助要素） */
function readShape(draw: TerraDraw, kind: "polygon" | "circle"): ZoneShape {
  const features = draw
    .getSnapshot()
    .filter((f) => f.geometry.type === "Polygon" && f.properties.mode === kind) as Array<GeoJSONStoreFeatures & { geometry: Polygon }>;
  if (kind === "circle") {
    const f = features[features.length - 1];
    if (!f) return { kind: "circle" };
    const ring = f.geometry.coordinates[0].slice(0, -1);
    const c = centroid(featureCollection(ring.map((p) => point(p)))).geometry.coordinates;
    const radius = Math.max(...ring.map((p) => distance(c, p, { units: "kilometers" })));
    return { kind: "circle", centerLng: round(c[0]), centerLat: round(c[1]), radiusKm: Math.round(radius * 1000) / 1000 };
  }
  if (!features.length) return { kind: "polygon" };
  const polys = features.map((f) => f.geometry.coordinates.map((ring) => ring.map((p) => [round(p[0]), round(p[1])])));
  return { kind: "polygon", geometry: polys.length === 1 ? { type: "Polygon", coordinates: polys[0] } : { type: "MultiPolygon", coordinates: polys } };
}

const round = (v: number) => Math.round(v * 1e6) / 1e6;

export function ZoneMapEditor({
  shape,
  onChange,
  context,
  className,
}: {
  /** 正在编辑的形状；kind 决定能用哪种画法 */
  shape: ZoneShape;
  onChange: (next: ZoneShape) => void;
  /** 作参照的其余区域 */
  context: GeoZone[];
  className?: string;
}) {
  const mapRef = useRef<MapLibreInstance | null>(null);
  const drawRef = useRef<TerraDraw | null>(null);
  const kindRef = useRef(shape.kind);
  const onChangeRef = useRef(onChange);
  const [ready, setReady] = useState(false);
  const [tool, setTool] = useState<Tool>("select");
  // 自己发出去的改动会以 shape 的形式回来，这时不必把存储清空重填（会打断正在进行的拖拽）
  const echoRef = useRef<string>("");

  useEffect(() => {
    onChangeRef.current = onChange;
  }, [onChange]);
  useEffect(() => {
    kindRef.current = shape.kind;
  }, [shape.kind]);

  const emit = useCallback(() => {
    const draw = drawRef.current;
    if (!draw) return;
    const next = readShape(draw, kindRef.current);
    echoRef.current = JSON.stringify(next);
    onChangeRef.current(next);
  }, []);

  const handleReady = useCallback(
    (map: MapLibreInstance) => {
      mapRef.current = map;
      map.addSource(CTX_SOURCE, { type: "geojson", data: featureCollection([]) });
      map.addLayer({ id: `${CTX_SOURCE}-fill`, type: "fill", source: CTX_SOURCE, paint: { "fill-color": ZONE_NEUTRAL, "fill-opacity": 0.08 } });
      map.addLayer({ id: `${CTX_SOURCE}-line`, type: "line", source: CTX_SOURCE, paint: { "line-color": ZONE_NEUTRAL, "line-width": 1, "line-dasharray": [2, 2] } });

      const editable = { draggable: true, coordinates: { midpoints: true, draggable: true, deletable: true } };
      const draw = new TerraDraw({
        adapter: new TerraDrawMapLibreGLAdapter({ map, coordinatePrecision: 6 }),
        modes: [
          new TerraDrawPolygonMode({ styles: { fillColor: EDIT_COLOR, fillOpacity: 0.18, outlineColor: EDIT_COLOR, outlineWidth: 2 } }),
          new TerraDrawCircleMode({ projection: "globe", styles: { fillColor: EDIT_COLOR, fillOpacity: 0.18, outlineColor: EDIT_COLOR, outlineWidth: 2 } }),
          new TerraDrawSelectMode({
            flags: {
              polygon: { feature: editable },
              circle: { feature: { draggable: true, coordinates: { resizable: "center-fixed" } } },
            },
            styles: {
              selectedPolygonColor: EDIT_COLOR,
              selectedPolygonFillOpacity: 0.24,
              selectedPolygonOutlineColor: EDIT_COLOR,
              selectedPolygonOutlineWidth: 2,
              selectionPointColor: "#ffffff",
              selectionPointOutlineColor: EDIT_COLOR,
              midPointColor: EDIT_COLOR,
              midPointOutlineColor: "#ffffff",
            },
          }),
        ],
      });
      draw.start();
      draw.setMode("select");
      draw.on("finish", (id, ctx) => {
        // 新画完一个圆：圆形区域只有一个圆，先删掉之前的
        if (ctx.action === "draw" && ctx.mode === "circle") {
          const others = draw
            .getSnapshot()
            .filter((f) => f.properties.mode === "circle" && f.id !== id)
            .map((f) => f.id as string);
          if (others.length) draw.removeFeatures(others);
        }
        emit();
        if (ctx.action === "draw") {
          draw.setMode("select");
          setTool("select");
        }
      });
      draw.on("change", (_ids, type) => {
        if (type === "delete") emit();
      });
      drawRef.current = draw;
      setReady(true);
    },
    [emit]
  );

  useEffect(
    () => () => {
      drawRef.current?.stop();
      drawRef.current = null;
    },
    []
  );

  // 外部换了区域或画法：清空存储，按新形状重填并把视野移过去
  const shapeKey = JSON.stringify(shape);
  useEffect(() => {
    const draw = drawRef.current;
    if (!ready || !draw) return;
    if (echoRef.current === shapeKey) return;
    echoRef.current = shapeKey;
    draw.clear();
    const feats = storeFeatures(shape);
    if (feats.length) {
      draw.addFeatures(feats);
      const b = bbox(featureCollection(feats as Feature[]));
      mapRef.current?.fitBounds([[b[0], b[1]], [b[2], b[3]]] as LngLatBoundsLike, { padding: 48, maxZoom: 11, duration: 400 });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- 形状用序列化后的值比较
  }, [ready, shapeKey]);

  // 参照区域
  const ctxData = useMemo(() => featureCollection(context.map(zoneFeature).filter((f): f is NonNullable<typeof f> => !!f)), [context]);
  useEffect(() => {
    const map = mapRef.current;
    if (!ready || !map) return;
    (map.getSource(CTX_SOURCE) as GeoJSONSource | undefined)?.setData(ctxData);
  }, [ready, ctxData]);

  const pick = (next: Tool) => {
    const draw = drawRef.current;
    if (!draw) return;
    setTool(next);
    draw.setMode(next);
  };
  const clear = () => {
    drawRef.current?.clear();
    emit();
  };

  return (
    <MapLibreMap className={cn("h-[420px]", className)} zoom={2.6} center={[105, 33]} onMapReady={handleReady} drawCursor={tool !== "select"}>
      <div className="absolute top-3 left-3 z-10 flex items-center gap-1 rounded-lg border bg-card p-1 shadow-sm">
          <ToolButton active={tool === "select"} onClick={() => pick("select")} label="选择与编辑">
            <MousePointer2 />
          </ToolButton>
          {shape.kind === "polygon" ? (
            <ToolButton active={tool === "polygon"} onClick={() => pick("polygon")} label="画多边形">
              <Hexagon />
            </ToolButton>
          ) : (
            <ToolButton active={tool === "circle"} onClick={() => pick("circle")} label="画圆">
              <Circle />
            </ToolButton>
          )}
          <ToolButton active={false} onClick={clear} label="清除">
            <Eraser />
          </ToolButton>
      </div>
    </MapLibreMap>
  );
}

function ToolButton({ active, onClick, label, children }: { active: boolean; onClick: () => void; label: string; children: React.ReactNode }) {
  return (
    <Button type="button" size="icon" variant={active ? "secondary" : "ghost"} className="size-7" onClick={onClick} title={label} aria-label={label}>
      {children}
    </Button>
  );
}
