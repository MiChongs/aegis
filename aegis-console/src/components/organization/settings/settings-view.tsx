"use client";

import { parseAsString, useQueryState } from "nuqs";
import { FileSpreadsheet, Gauge, IdCard, SlidersHorizontal, TriangleAlert, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { useOrg } from "@/lib/org-context";
import { cn } from "@/lib/utils";
import { DangerSettings } from "./danger-settings";
import { DataSettings } from "./data-settings";
import { ProfileSettings } from "./profile-settings";
import { QuotaSettings } from "./quota-settings";
import { RulesSettings } from "./rules-settings";

type Section = { key: string; title: string; icon: LucideIcon; panel: () => ReactNode; show: boolean };

export function SettingsView() {
  const { can, canPlatform } = useOrg();
  const [requested, setSection] = useQueryState("section", parseAsString.withOptions({ history: "replace" }));
  const sections: Section[] = [
    { key: "profile", title: "资料", icon: IdCard, panel: ProfileSettings, show: true },
    { key: "rules", title: "规则", icon: SlidersHorizontal, panel: RulesSettings, show: true },
    { key: "quota", title: "配额与有效期", icon: Gauge, panel: QuotaSettings, show: canPlatform("org:quota") },
    { key: "data", title: "导入导出", icon: FileSpreadsheet, panel: DataSettings, show: can("org:import") || can("org:export") },
    { key: "danger", title: "危险操作", icon: TriangleAlert, panel: DangerSettings, show: true },
  ];
  const visible = sections.filter((s) => s.show);
  const current = visible.find((s) => s.key === requested) ?? visible[0]!;
  const Panel = current.panel;

  return (
    <div className="grid items-start gap-4 lg:grid-cols-[12rem_minmax(0,1fr)] lg:gap-6">
      <nav aria-label="设置分类" className="-mx-1 flex gap-1 overflow-x-auto px-1 [scrollbar-width:none] lg:sticky lg:top-28 lg:flex-col lg:overflow-visible [&::-webkit-scrollbar]:hidden">
        {visible.map(({ key, title, icon: Icon }) => {
          const on = key === current.key;
          return (
            <button
              key={key}
              type="button"
              aria-current={on ? "true" : undefined}
              onClick={() => void setSection(key === visible[0]!.key ? null : key)}
              className={cn(
                "flex h-9 shrink-0 items-center gap-2 rounded-lg border border-transparent px-3 text-sm text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50",
                on && "border-border bg-card font-medium text-foreground",
              )}
            >
              <Icon className="size-4" />
              {title}
            </button>
          );
        })}
      </nav>
      <div className="min-w-0 max-w-3xl">
        <Panel />
      </div>
    </div>
  );
}
