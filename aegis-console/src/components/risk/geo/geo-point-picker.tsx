"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import * as maplibregl from "maplibre-gl";
import type { Map as MapLibreInstance, MapMouseEvent } from "maplibre-gl";
import { MapPin, X } from "lucide-react";

import { MapLibreMap } from "@/components/maps/maplibre-map";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

export type GeoPoint = { lat: number; lng: number };

const round = (v: number) => Math.round(v * 10000) / 10000;

/**
 * ⑦ 模拟器的「假设位置」：在地图上点一下定位置。
 * 风控按城市精度把它当作这次请求的位置（区域判定、与登录画像的距离都用它），属地名称仍按 IP 或模拟器里填的写法。
 */
export function GeoPointPicker({ value, onChange }: { value: GeoPoint | null; onChange: (next: GeoPoint | null) => void }) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<GeoPoint | null>(value);
  const markerRef = useRef<maplibregl.Marker | null>(null);
  const mapRef = useRef<MapLibreInstance | null>(null);

  const place = useCallback((p: GeoPoint | null) => {
    const map = mapRef.current;
    if (!map) return;
    if (!p) {
      markerRef.current?.remove();
      markerRef.current = null;
      return;
    }
    if (!markerRef.current) markerRef.current = new maplibregl.Marker({ color: "#f59e0b" }).setLngLat([p.lng, p.lat]).addTo(map);
    else markerRef.current.setLngLat([p.lng, p.lat]);
  }, []);

  const handleReady = useCallback(
    (map: MapLibreInstance) => {
      mapRef.current = map;
      map.on("click", (e: MapMouseEvent) => {
        const p = { lat: round(e.lngLat.lat), lng: round(e.lngLat.lng) };
        setDraft(p);
        place(p);
      });
      place(draft);
    },
    // 地图只挂一次；之后的位置由点击与 place 更新
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [place]
  );

  useEffect(() => {
    if (!open) {
      markerRef.current = null;
      mapRef.current = null;
    }
  }, [open]);

  return (
    <div className="flex min-w-0 items-center gap-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="h-8"
        onClick={() => {
          setDraft(value);
          setOpen(true);
        }}
      >
        <MapPin />
        {value ? `${value.lat}, ${value.lng}` : "地图选点"}
      </Button>
      {value ? (
        <Button type="button" size="icon" variant="ghost" className="size-7" onClick={() => onChange(null)} aria-label="清除假设位置">
          <X />
        </Button>
      ) : null}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>假设位置</DialogTitle>
          </DialogHeader>
          {open ? (
            <MapLibreMap className="h-[420px]" zoom={value ? 5 : 2.6} center={value ? [value.lng, value.lat] : [105, 33]} onMapReady={handleReady} drawCursor />
          ) : null}
          <DialogFooter className="items-center">
            <span className="mr-auto text-xs text-muted-foreground tabular-nums">{draft ? `纬度 ${draft.lat}，经度 ${draft.lng}` : "在地图上点一下"}</span>
            <Button variant="outline" onClick={() => setOpen(false)}>
              取消
            </Button>
            <Button
              disabled={!draft}
              onClick={() => {
                onChange(draft);
                setOpen(false);
              }}
            >
              确定
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
