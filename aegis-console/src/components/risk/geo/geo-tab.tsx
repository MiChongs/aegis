"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Gauge, Layers, MapPinned, ShieldBan } from "lucide-react";

import { TabStack } from "@/components/traffic/traffic-kit";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import { GeoAnomalySettings } from "./geo-anomaly";
import { GeoRules } from "./geo-rules";
import { GeoSituation } from "./geo-situation";
import { GeoStrip } from "./geo-strip";
import { GeoZones } from "./geo-zones";

const SECTIONS = [
  { value: "situation", label: "态势", icon: MapPinned },
  { value: "rules", label: "访问规则", icon: ShieldBan },
  { value: "zones", label: "区域", icon: Layers },
  { value: "anomaly", label: "异地判定", icon: Gauge },
] as const;

type Section = (typeof SECTIONS)[number]["value"];

/**
 * 风控平台 → 地理（docs/risk-geo.md）。顶部运行条（生效版本、命中与拦截、发布），下面四块同步到 `?geo=`：
 * 态势地图、访问规则、区域、异地判定。区域、规则、阈值只改草稿，运行条上发布后才生效。
 */
export function RiskGeo({ app }: { app?: number }) {
  const params = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const raw = params.get("geo");
  const section: Section = SECTIONS.some((s) => s.value === raw) ? (raw as Section) : "situation";

  const go = (next: string) => {
    if (!next) return;
    const q = new URLSearchParams(params.toString());
    q.set("geo", next);
    router.replace(`${pathname}?${q.toString()}`, { scroll: false });
  };

  return (
    <TabStack>
      <GeoStrip app={app} />
      <ToggleGroup type="single" variant="outline" size="sm" value={section} onValueChange={go} className="w-fit flex-wrap">
        {SECTIONS.map(({ value, label, icon: Icon }) => (
          <ToggleGroupItem key={value} value={value} className="gap-1.5 px-3 text-xs">
            <Icon className="size-3.5" />
            {label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      {section === "situation" ? (
        <GeoSituation app={app} />
      ) : section === "rules" ? (
        <GeoRules app={app} />
      ) : section === "zones" ? (
        <GeoZones app={app} />
      ) : (
        <GeoAnomalySettings />
      )}
    </TabStack>
  );
}
