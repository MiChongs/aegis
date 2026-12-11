"use client";

import { Check, ChevronDown } from "lucide-react";
import { AppMark } from "@/components/service-desk/desk-app-rail";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import type { AttentionFilter } from "@/lib/api/attention";
import { cn } from "@/lib/utils";

/**
 * 应用范围：全部应用 / 我创建的应用 / 单个应用。待处理卡片与「全部待处理」面板共用同一个范围。
 * 面板把「我创建的应用」单独做成按钮（AttentionOwnedToggle），菜单里就不再列这一项（withOwned=false）。
 */
export function AttentionFilterMenu({
  value,
  onChange,
  withOwned = true,
  size = "xs",
  className
}: {
  value: AttentionFilter;
  onChange: (next: AttentionFilter) => void;
  withOwned?: boolean;
  size?: "xs" | "sm";
  className?: string;
}) {
  const appsQuery = useAdminAppsQuery();
  const apps = (appsQuery.data ?? []).filter((app) => app.appKey);
  const current = value.app ? apps.find((app) => app.appKey === value.app) : undefined;
  const label = value.owned && withOwned ? "我创建的应用" : current ? current.name : value.app ? value.app : "全部应用";

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size={size} className={cn("max-w-36 font-normal", className)}>
          <span className="truncate">{label}</span>
          <ChevronDown className="text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 w-56 overflow-y-auto">
        <FilterItem active={!value.app && !value.owned} onSelect={() => onChange({})}>
          全部应用
        </FilterItem>
        {withOwned ? (
          <FilterItem active={Boolean(value.owned)} onSelect={() => onChange({ owned: true })}>
            我创建的应用
          </FilterItem>
        ) : null}
        {apps.length > 0 ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">应用</DropdownMenuLabel>
            {apps.map((app) => (
              <FilterItem key={app.id} active={value.app === app.appKey} onSelect={() => onChange({ app: app.appKey })}>
                <AppMark appid={app.id} name={app.name} className="size-5 text-[10px]" />
                <span className="truncate">{app.name}</span>
              </FilterItem>
            ))}
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** 「我创建的应用」开关按钮：按下只看自己创建的应用，再按一次回到全部应用 */
export function AttentionOwnedToggle({
  value,
  onChange,
  className
}: {
  value: AttentionFilter;
  onChange: (next: AttentionFilter) => void;
  className?: string;
}) {
  const active = Boolean(value.owned);
  return (
    <Button
      variant="outline"
      size="sm"
      aria-pressed={active}
      onClick={() => onChange(active ? {} : { owned: true })}
      className={cn("font-normal", active && "border-foreground/40 bg-accent", className)}
    >
      {active ? <Check className="text-muted-foreground" /> : null}
      我创建的应用
    </Button>
  );
}

function FilterItem({ active, onSelect, children }: { active: boolean; onSelect: () => void; children: React.ReactNode }) {
  return (
    <DropdownMenuItem onSelect={onSelect} className="gap-2 text-xs">
      {children}
      <Check className={cn("ml-auto size-3.5", active ? "opacity-100" : "opacity-0")} />
    </DropdownMenuItem>
  );
}
