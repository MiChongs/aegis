"use client";

import { useMemo, useState } from "react";
import { Check, ChevronLeft, ChevronRight, Circle, Globe2, Hexagon, Landmark, MapPin, Plus, X, type LucideIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { CountryFlag } from "@/components/ui/country-flag";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import type { GeoAction, GeoPlace, GeoPrecision, GeoRegion, GeoSignal, GeoTarget, ZoneKind } from "@/lib/api/risk-geo";
import { useGeoCountries, useGeoProvinces } from "@/lib/risk-geo-hooks";
import { cn } from "@/lib/utils";

/**
 * 地理风控页签的共用件：说法、配色、地名写法与行政区选择器。
 * 属地名称以风控平台的离线数据（netgeo）为准：国家是 ISO 代码，国内省市写全称，境外是英文。
 */

// ── 说法与配色 ──

export const ZONE_KIND: Record<ZoneKind, { label: string; icon: LucideIcon }> = {
  polygon: { label: "多边形", icon: Hexagon },
  circle: { label: "圆形", icon: Circle },
  regions: { label: "行政区", icon: Landmark },
};

export const PRECISION_LABEL: Record<GeoPrecision, string> = { city: "城市级", province: "省级", country: "国家级" };

export const TARGET_LABEL: Record<GeoTarget, string> = { region: "地区", asn: "ASN", isp: "运营商", zone: "区域" };

export const ACTION_META: Record<GeoAction, { label: string; tone: "danger" | "success" | "info"; color: string }> = {
  block: { label: "拦截", tone: "danger", color: "#e11d48" },
  allow: { label: "放行", tone: "success", color: "#059669" },
  monitor: { label: "观察", tone: "info", color: "#0284c7" },
};

export const SIGNAL_LABEL: Record<GeoSignal, string> = {
  impossible_travel: "不可能旅行",
  new_country: "新国家",
  new_province: "新省份",
  new_city: "新城市",
  far_from_home: "远离常住地",
};

/** 区域在地图上的颜色：按引用它的规则动作，没被引用的用中性色 */
export const ZONE_NEUTRAL = "#6366f1";

export function GeoActionBadge({ action }: { action: GeoAction }) {
  const m = ACTION_META[action];
  return <Badge variant={m.tone} size="sm">{m.label}</Badge>;
}

// ── 地名 ──

const regionNames = typeof Intl !== "undefined" && "DisplayNames" in Intl ? new Intl.DisplayNames(["zh-CN"], { type: "region" }) : null;

/** 国家代码 → 中文名（港澳台单独写） */
export function countryName(code?: string) {
  const cc = (code ?? "").toUpperCase();
  if (!cc) return "";
  if (cc === "HK") return "中国香港";
  if (cc === "MO") return "中国澳门";
  if (cc === "TW") return "中国台湾";
  try {
    return regionNames?.of(cc) ?? cc;
  } catch {
    return cc;
  }
}

/** 地点的一行写法：省市同名（直辖市）只写一次，国内不写国家 */
export function placeText(p: Pick<GeoPlace, "country" | "province" | "city"> | GeoRegion | undefined, withCountry = false) {
  if (!p) return "";
  const parts: string[] = [];
  if (p.country && (withCountry || p.country !== "CN")) parts.push(countryName(p.country));
  if (p.province) parts.push(p.province);
  if (p.city && p.city !== p.province) parts.push(p.city);
  return parts.join(" ") || countryName(p.country);
}

export function regionKey(r: GeoRegion) {
  return `${r.country}|${r.province ?? ""}|${r.city ?? ""}`;
}

export function RegionChip({ region, onRemove }: { region: GeoRegion; onRemove?: () => void }) {
  return (
    <span className="inline-flex h-6 max-w-full min-w-0 items-center gap-1 rounded-md border bg-muted/40 pr-1 pl-1.5 text-xs">
      <CountryFlag code={region.country} size={13} />
      <span className="truncate">{placeText(region, true)}</span>
      {!region.province ? <span className="shrink-0 text-muted-foreground">全境</span> : null}
      {onRemove ? (
        <button type="button" onClick={onRemove} className="shrink-0 rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="移除">
          <X className="size-3" />
        </button>
      ) : null}
    </span>
  );
}

// ── 行政区选择器 ──

/**
 * 两级选择：先选国家，再在这个国家的省份与城市里选。
 * 选「全境」= 整个国家；省份行选整省；展开省份选具体城市。已选的项打勾，再点一次取消。
 */
export function RegionPicker({
  value,
  onChange,
  className,
  placeholder = "添加地区",
}: {
  value: GeoRegion[];
  onChange: (next: GeoRegion[]) => void;
  className?: string;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [country, setCountry] = useState("");
  const [province, setProvince] = useState("");
  const countries = useGeoCountries();
  const provinces = useGeoProvinces(country);
  const chosen = useMemo(() => new Set(value.map(regionKey)), [value]);

  const toggle = (r: GeoRegion) => {
    const k = regionKey(r);
    onChange(chosen.has(k) ? value.filter((v) => regionKey(v) !== k) : [...value, r]);
  };
  const back = () => {
    if (province) setProvince("");
    else setCountry("");
  };
  const currentProvince = provinces.data?.find((p) => p.province === province);

  return (
    <div className={cn("flex min-w-0 flex-col gap-2", className)}>
      {value.length ? (
        <div className="flex min-w-0 flex-wrap gap-1.5">
          {value.map((r) => (
            <RegionChip key={regionKey(r)} region={r} onRemove={() => toggle(r)} />
          ))}
        </div>
      ) : null}
      <Popover
        open={open}
        onOpenChange={(o) => {
          setOpen(o);
          if (!o) {
            setCountry("");
            setProvince("");
          }
        }}
      >
        <PopoverTrigger asChild>
          <Button type="button" variant="outline" size="sm" className="h-8 w-fit">
            <Plus />
            {placeholder}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-80 p-0" align="start">
          <Command key={`${country}|${province}`}>
            {country ? (
              <div className="flex items-center gap-1 border-b px-2 py-1.5 text-xs">
                <Button type="button" variant="ghost" size="icon" className="size-6" onClick={back} aria-label="返回">
                  <ChevronLeft className="size-3.5" />
                </Button>
                <CountryFlag code={country} size={13} />
                <span className="truncate font-medium">{countryName(country)}</span>
                {province ? <span className="truncate text-muted-foreground">/ {province}</span> : null}
              </div>
            ) : null}
            <CommandInput placeholder={!country ? "国家或代码" : province ? "城市" : "省份或城市"} />
            <CommandList className="max-h-72">
              <CommandEmpty>没有匹配的地区</CommandEmpty>
              {!country ? (
                countries.isLoading ? (
                  <div className="space-y-1 p-2">
                    <Skeleton className="h-7" />
                    <Skeleton className="h-7" />
                  </div>
                ) : (
                  <CommandGroup>
                    {(countries.data ?? []).map((c) => (
                      <CommandItem key={c.country} value={`${c.country} ${countryName(c.country)}`} onSelect={() => setCountry(c.country)}>
                        <CountryFlag code={c.country} size={14} />
                        <span className="min-w-0 flex-1 truncate">{countryName(c.country)}</span>
                        <span className="font-mono text-[11px] text-muted-foreground">{c.country}</span>
                        <ChevronRight className="size-3.5 text-muted-foreground" />
                      </CommandItem>
                    ))}
                  </CommandGroup>
                )
              ) : !province ? (
                <>
                  <CommandGroup>
                    <CommandItem value={`__all ${countryName(country)}`} onSelect={() => toggle({ country })}>
                      <Globe2 className="size-3.5" />
                      <span className="flex-1">{countryName(country)}全境</span>
                      {chosen.has(regionKey({ country })) ? <Check className="size-3.5" /> : null}
                    </CommandItem>
                  </CommandGroup>
                  {provinces.isLoading ? (
                    <div className="space-y-1 p-2">
                      <Skeleton className="h-7" />
                      <Skeleton className="h-7" />
                    </div>
                  ) : (
                    <CommandGroup heading="省份">
                      {(provinces.data ?? []).map((p) => {
                        const r = { country, province: p.province };
                        return (
                          <CommandItem key={p.province} value={`${p.province} ${p.cities.map((c) => c.city).join(" ")}`} onSelect={() => toggle(r)}>
                            <MapPin className="size-3.5" />
                            <span className="min-w-0 flex-1 truncate">{p.province}</span>
                            {chosen.has(regionKey(r)) ? <Check className="size-3.5" /> : null}
                            {p.cities.length ? (
                              <button
                                type="button"
                                className="rounded px-1 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setProvince(p.province);
                                }}
                              >
                                {p.cities.length} 个城市
                              </button>
                            ) : null}
                          </CommandItem>
                        );
                      })}
                    </CommandGroup>
                  )}
                </>
              ) : (
                <CommandGroup heading="城市">
                  {(currentProvince?.cities ?? []).map((c) => {
                    const r = { country, province, city: c.city };
                    return (
                      <CommandItem key={c.city} value={c.city} onSelect={() => toggle(r)}>
                        <span className="min-w-0 flex-1 truncate">{c.city}</span>
                        {c.precision !== "city" ? <span className="text-[11px] text-muted-foreground">{PRECISION_LABEL[c.precision]}</span> : null}
                        {chosen.has(regionKey(r)) ? <Check className="size-3.5" /> : null}
                      </CommandItem>
                    );
                  })}
                </CommandGroup>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </div>
  );
}

// ── 数值 ──

export function formatKm(km: number) {
  if (!Number.isFinite(km)) return "—";
  if (km >= 100) return `${Math.round(km).toLocaleString("zh-CN")} 公里`;
  if (km >= 1) return `${km.toFixed(1)} 公里`;
  return `${Math.round(km * 1000)} 米`;
}

export function formatDuration(minutes: number) {
  if (!Number.isFinite(minutes)) return "—";
  if (minutes < 60) return `${Math.max(1, Math.round(minutes))} 分钟`;
  if (minutes < 48 * 60) return `${(minutes / 60).toFixed(minutes < 600 ? 1 : 0)} 小时`;
  return `${Math.round(minutes / 1440)} 天`;
}

export function errorText(error: unknown, fallback: string) {
  if (error && typeof error === "object" && "message" in error && typeof (error as { message: unknown }).message === "string") {
    const m = (error as { message: string }).message.trim();
    if (m) return m;
  }
  return fallback;
}
