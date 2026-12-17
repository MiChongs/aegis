"use client";

import { useMemo, useState } from "react";
import { area as turfArea } from "@turf/turf";
import { toast } from "sonner";
import { FlaskConical, Layers, Loader2, Plus, Save, Search, Trash2 } from "lucide-react";

import { CardEmpty } from "@/components/overview/overview-kit";
import { Field, NumberField, Panel, Segmented, TabStack } from "@/components/traffic/traffic-kit";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import type { GeoPrecision, GeoPreview, GeoZone, GeoZoneView, ZoneKind } from "@/lib/api/risk-geo";
import { formatRelative } from "@/lib/datetime";
import { usePermissionChecker } from "@/lib/permissions";
import { useDeleteGeoZone, useGeoZones, usePreviewGeo, useSaveGeoZone } from "@/lib/risk-geo-hooks";
import { cn } from "@/lib/utils";

import { PRECISION_LABEL, RegionPicker, ZONE_KIND, errorText, placeText } from "./geo-kit";
import { ZoneMapEditor, zoneFeature, type ZoneShape } from "./geo-zone-map";

const KEY_PATTERN = /^[a-z][a-z0-9_]{1,39}$/;

const EMPTY: GeoZone = { key: "", name: "", kind: "polygon", minPrecision: "city", note: "" };

/**
 * ② 区域库：左边区域列表，右边编辑器。
 * 多边形与圆形在地图上画（其余区域作虚线参照），行政区按国家 → 省份 → 城市勾选；
 * 保存只进草稿，运行条上发布后才生效。回测按近 N 天的风控决策估算覆盖面，不保存。
 */
export function GeoZones({ app }: { app?: number }) {
  const zones = useGeoZones();
  const can = usePermissionChecker();
  const canWrite = can("system:risk:write");
  const [selected, setSelected] = useState<string | null>(null);
  const [draft, setDraft] = useState<GeoZone | null>(null);
  const [query, setQuery] = useState("");

  const list = useMemo(() => zones.data ?? [], [zones.data]);
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q ? list.filter((z) => z.name.toLowerCase().includes(q) || z.key.includes(q)) : list;
  }, [list, query]);
  const original = list.find((z) => z.key === selected) ?? null;

  const open = (z: GeoZoneView) => {
    setSelected(z.key);
    setDraft(toZone(z));
  };
  const create = () => {
    let n = list.length + 1;
    while (list.some((z) => z.key === `zone_${n}`)) n++;
    setSelected(null);
    setDraft({ ...EMPTY, key: `zone_${n}` });
  };

  return (
    <TabStack>
      <div className="grid min-w-0 gap-4 @5xl:grid-cols-[minmax(0,4fr)_minmax(0,8fr)]">
        <Panel
          icon={Layers}
          tone="violet"
          title="区域"
          aside={
            canWrite ? (
              <Button size="sm" onClick={create}>
                <Plus />
                新建
              </Button>
            ) : null
          }
          bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0"
        >
          <div className="border-t px-4 py-3 sm:px-5">
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input className="h-8 pl-8 text-xs" placeholder="名称或键" value={query} onChange={(e) => setQuery(e.target.value)} />
            </div>
          </div>
          {zones.isLoading ? (
            <div className="space-y-2 p-4">
              <Skeleton className="h-12" />
              <Skeleton className="h-12" />
            </div>
          ) : filtered.length === 0 ? (
            <div className="p-4">
              <CardEmpty icon={Layers} title="暂无区域" />
            </div>
          ) : (
            <ul className="flex max-h-[560px] min-w-0 flex-col overflow-y-auto border-t">
              {filtered.map((z) => {
                const Kind = ZONE_KIND[z.kind].icon;
                return (
                  <li key={z.key}>
                    <button
                      type="button"
                      onClick={() => open(z)}
                      className={cn(
                        "flex w-full min-w-0 items-center gap-3 border-b px-4 py-2.5 text-left transition-colors hover:bg-muted/50 sm:px-5",
                        selected === z.key && "bg-muted"
                      )}
                    >
                      <Kind className="size-4 shrink-0 text-muted-foreground" />
                      <span className="flex min-w-0 flex-1 flex-col">
                        <span className="truncate text-sm font-medium">{z.name}</span>
                        <span className="truncate font-mono text-[11px] text-muted-foreground">{z.key}</span>
                      </span>
                      {z.rules.length ? <Badge variant="secondary" size="sm">{z.rules.length} 条规则</Badge> : null}
                      <span className="shrink-0 text-[11px] text-muted-foreground">{formatRelative(z.updatedAt)}</span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </Panel>

        {draft ? (
          <ZoneEditor
            key={selected ?? `new:${draft.key}`}
            app={app}
            initial={draft}
            original={original}
            isNew={!original}
            others={list.filter((z) => z.key !== original?.key)}
            canWrite={canWrite}
            onSaved={(key) => setSelected(key)}
            onDeleted={() => {
              setSelected(null);
              setDraft(null);
            }}
          />
        ) : (
          <Panel title="编辑区域" className="min-h-[300px]">
            <CardEmpty icon={Layers} title="选择或新建一个区域" />
          </Panel>
        )}
      </div>
    </TabStack>
  );
}

function toZone(z: GeoZoneView): GeoZone {
  return {
    key: z.key,
    name: z.name,
    kind: z.kind,
    geometry: z.geometry,
    centerLat: z.centerLat,
    centerLng: z.centerLng,
    radiusKm: z.radiusKm,
    regions: z.regions ?? [],
    minPrecision: z.minPrecision || "city",
    note: z.note ?? "",
  };
}

function shapeOf(z: GeoZone): ZoneShape {
  return z.kind === "circle" ? { kind: "circle", centerLat: z.centerLat, centerLng: z.centerLng, radiusKm: z.radiusKm } : { kind: "polygon", geometry: z.geometry };
}

function ZoneEditor({
  app,
  initial,
  original,
  isNew,
  others,
  canWrite,
  onSaved,
  onDeleted,
}: {
  app?: number;
  initial: GeoZone;
  original: GeoZoneView | null;
  isNew: boolean;
  others: GeoZone[];
  canWrite: boolean;
  onSaved: (key: string) => void;
  onDeleted: () => void;
}) {
  const [zone, setZone] = useState<GeoZone>(initial);
  const [days, setDays] = useState<"7" | "30" | "90">("30");
  const [preview, setPreview] = useState<GeoPreview | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const save = useSaveGeoZone();
  const remove = useDeleteGeoZone();
  const backtest = usePreviewGeo();

  const set = <K extends keyof GeoZone>(k: K, v: GeoZone[K]) => {
    setZone((z) => ({ ...z, [k]: v }));
    setPreview(null);
  };
  const setShape = (s: ZoneShape) => {
    setZone((z) =>
      s.kind === "circle"
        ? { ...z, centerLat: s.centerLat, centerLng: s.centerLng, radiusKm: s.radiusKm }
        : { ...z, geometry: s.geometry }
    );
    setPreview(null);
  };
  const setKind = (kind: ZoneKind) =>
    setZone((z) => ({ ...z, kind, geometry: undefined, centerLat: undefined, centerLng: undefined, radiusKm: undefined, regions: kind === "regions" ? z.regions ?? [] : [] }));

  const keyError = !KEY_PATTERN.test(zone.key) ? "小写字母开头，只用小写字母、数字、下划线，2–40 位" : isNew && others.some((o) => o.key === zone.key) ? "键已存在" : null;
  const shapeReady =
    zone.kind === "regions" ? (zone.regions?.length ?? 0) > 0 : zone.kind === "circle" ? !!zone.radiusKm && zone.centerLat !== undefined : !!zone.geometry;
  const valid = !keyError && !!zone.name.trim() && shapeReady;
  const dirty = isNew || JSON.stringify(zone) !== JSON.stringify(original ? toZone(original) : null);
  const areaKm2 = useMemo(() => {
    const f = zoneFeature(zone);
    return f ? turfArea(f) / 1e6 : 0;
  }, [zone]);
  const referenced = original?.rules ?? [];

  const payload = (): GeoZone => ({
    ...zone,
    name: zone.name.trim(),
    note: zone.note?.trim(),
    regions: zone.kind === "regions" ? zone.regions : undefined,
    minPrecision: zone.kind === "regions" ? undefined : zone.minPrecision,
  });

  return (
    <Panel
      title={isNew ? "新建区域" : zone.name || zone.key}
      aside={
        <>
          {!isNew && referenced.length ? <Badge variant="secondary" size="sm">被 {referenced.join("、")} 引用</Badge> : null}
          {canWrite && !isNew ? (
            <Button size="sm" variant="ghost" className="text-destructive" disabled={referenced.length > 0 || remove.isPending} onClick={() => setConfirmDelete(true)}>
              <Trash2 />
              删除
            </Button>
          ) : null}
          {canWrite ? (
            <Button
              size="sm"
              disabled={!valid || !dirty || save.isPending}
              onClick={() =>
                save.mutate(payload(), {
                  onSuccess: (z) => {
                    toast.success("已保存到草稿");
                    onSaved(z.key);
                  },
                  onError: (e) => toast.error(errorText(e, "保存失败")),
                })
              }
            >
              {save.isPending ? <Loader2 className="animate-spin" /> : <Save />}
              保存
            </Button>
          ) : null}
        </>
      }
    >
      <div className="flex min-w-0 flex-col gap-4">
        <div className="grid min-w-0 gap-3 @2xl:grid-cols-2">
          <Field label="名称">
            <Input className="h-8" value={zone.name} onChange={(e) => set("name", e.target.value)} placeholder="例如：华东核心城市" />
          </Field>
          <Field label={'键（表达式里写 "键" in geo.zones）'} error={zone.key ? keyError : null}>
            <Input className="h-8 font-mono" value={zone.key} disabled={!isNew} onChange={(e) => set("key", e.target.value.toLowerCase())} />
          </Field>
        </div>
        <div className="flex min-w-0 flex-wrap items-end gap-3">
          <Field label="画法">
            <Segmented
              value={zone.kind}
              options={(Object.keys(ZONE_KIND) as ZoneKind[]).map((k) => ({ value: k, label: ZONE_KIND[k].label }))}
              onChange={setKind}
            />
          </Field>
          {zone.kind !== "regions" ? (
            <Field label="最低落点精度">
              <Select value={zone.minPrecision ?? "city"} onValueChange={(v) => set("minPrecision", v as GeoPrecision)}>
                <SelectTrigger size="sm" className="h-8 w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(Object.keys(PRECISION_LABEL) as GeoPrecision[]).map((p) => (
                    <SelectItem key={p} value={p}>
                      {PRECISION_LABEL[p]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          ) : null}
          {zone.kind === "circle" ? (
            <>
              <Field label="圆心纬度">
                <NumberField className="w-28" value={zone.centerLat ?? 0} min={-90} max={90} step={0.0001} onChange={(v) => set("centerLat", v)} />
              </Field>
              <Field label="圆心经度">
                <NumberField className="w-28" value={zone.centerLng ?? 0} min={-180} max={180} step={0.0001} onChange={(v) => set("centerLng", v)} />
              </Field>
              <Field label="半径">
                <NumberField className="w-28" value={zone.radiusKm ?? 0} min={0} max={5000} step={1} suffix="公里" onChange={(v) => set("radiusKm", v)} />
              </Field>
            </>
          ) : null}
          {zone.kind !== "regions" && areaKm2 > 0 ? (
            <span className="pb-2 text-xs text-muted-foreground tabular-nums">面积约 {Math.round(areaKm2).toLocaleString("zh-CN")} 平方公里</span>
          ) : null}
        </div>

        {zone.kind === "regions" ? (
          <Field label="行政区">
            <RegionPicker value={zone.regions ?? []} onChange={(r) => set("regions", r)} />
          </Field>
        ) : (
          <ZoneMapEditor shape={shapeOf(zone)} onChange={setShape} context={others} />
        )}

        <Field label="备注">
          <Textarea rows={2} value={zone.note ?? ""} onChange={(e) => set("note", e.target.value)} />
        </Field>

        <section className="flex min-w-0 flex-col gap-3 rounded-xl border border-dashed p-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <FlaskConical className="size-4 text-muted-foreground" />
            <span className="text-sm font-medium">回测</span>
            <Segmented value={days} options={[{ value: "7", label: "7 天" }, { value: "30", label: "30 天" }, { value: "90", label: "90 天" }]} onChange={(v) => { setDays(v); setPreview(null); }} />
            <Button
              size="sm"
              variant="outline"
              className="ml-auto"
              disabled={!shapeReady || backtest.isPending}
              onClick={() =>
                backtest.mutate(
                  { zone: { ...payload(), key: KEY_PATTERN.test(zone.key) ? zone.key : "preview", name: zone.name || "preview" }, days: Number(days), appId: app },
                  { onSuccess: setPreview, onError: (e) => toast.error(errorText(e, "回测失败")) }
                )
              }
            >
              {backtest.isPending ? <Loader2 className="animate-spin" /> : <FlaskConical />}
              估算覆盖面
            </Button>
          </div>
          {preview ? <PreviewResult preview={preview} /> : null}
        </section>
      </div>

      <AlertDialog open={confirmDelete} onOpenChange={setConfirmDelete}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除区域「{zone.name}」</AlertDialogTitle>
            <AlertDialogDescription>从草稿里删除，发布后生效。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() =>
                remove.mutate(zone.key, {
                  onSuccess: () => {
                    toast.success("已删除");
                    onDeleted();
                  },
                  onError: (e) => toast.error(errorText(e, "删除失败")),
                })
              }
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  );
}

/** 回测结果：覆盖的决策、账号、地址、登录与已被拦的次数，以及覆盖最多的地方 */
export function PreviewResult({ preview }: { preview: GeoPreview }) {
  const m = preview.matched;
  const share = preview.total ? (m.decisions / preview.total) * 100 : 0;
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div className="grid min-w-0 grid-cols-2 gap-2 @2xl:grid-cols-5">
        <Metric label="决策" value={m.decisions} sub={`占 ${share.toFixed(share < 1 ? 2 : 1)}%`} />
        <Metric label="账号" value={m.users} />
        <Metric label="地址" value={m.ips} />
        <Metric label="登录" value={m.logins} />
        <Metric label="已被拦截" value={m.blocked} />
      </div>
      {preview.outside ? (
        <p className="text-xs text-muted-foreground">
          不在这些地区、会被仅允许名单拦下的决策 {preview.outside.decisions.toLocaleString("zh-CN")} 次、账号 {preview.outside.users.toLocaleString("zh-CN")} 个
        </p>
      ) : null}
      {preview.top.length ? (
        <ul className="grid min-w-0 gap-1 text-xs @2xl:grid-cols-2">
          {preview.top.slice(0, 10).map((p) => (
            <li key={`${p.country}|${p.province}|${p.city}`} className="flex min-w-0 items-center justify-between gap-2 rounded-md bg-muted/40 px-2 py-1">
              <span className="truncate">{placeText(p, true)}</span>
              <span className="shrink-0 tabular-nums text-muted-foreground">{p.count.toLocaleString("zh-CN")}</span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-xs text-muted-foreground">近 {preview.days} 天没有落在这里的决策</p>
      )}
    </div>
  );
}

function Metric({ label, value, sub }: { label: string; value: number; sub?: string }) {
  return (
    <div className="flex min-w-0 flex-col rounded-lg border bg-card px-3 py-2">
      <span className="text-[11px] text-muted-foreground">{label}</span>
      <span className="text-lg leading-6 font-semibold tabular-nums">{value.toLocaleString("zh-CN")}</span>
      {sub ? <span className="text-[11px] text-muted-foreground">{sub}</span> : null}
    </div>
  );
}
