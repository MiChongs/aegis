"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { motion, useReducedMotion } from "motion/react";
import { Building2, Check, ChevronsUpDown, LayoutGrid } from "lucide-react";

import { AppMark } from "@/components/service-desk/desk-app-rail";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import type { AppSummary } from "@/lib/api/types";
import { useGlobalPermissionChecker, usePermissionChecker } from "@/lib/permissions";
import { riskReadCodes, type RiskScopeKind } from "@/lib/risk-permissions";
import { cn } from "@/lib/utils";

const SCOPES = [
  { kind: "platform", label: "平台", icon: Building2, href: "/risk-control/platform" },
  { kind: "app", label: "应用", icon: LayoutGrid, href: "/risk-control/app" },
] as const;

/** 平台 / 应用切换。只有一边的权限时不出现。 */
export function RiskScopeSwitch({ kind }: { kind: RiskScopeKind }) {
  const canGlobal = useGlobalPermissionChecker();
  const canAny = usePermissionChecker();
  const reduced = useReducedMotion();
  if (!canGlobal(riskReadCodes("platform")) || !canAny(riskReadCodes("app"))) return null;
  return (
    <nav aria-label="风控作用域" className="flex rounded-lg bg-muted p-0.5">
      {SCOPES.map((scope) => {
        const active = scope.kind === kind;
        return (
          <Link
            key={scope.kind}
            href={scope.href}
            aria-current={active ? "page" : undefined}
            className={cn(
              "relative flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-colors",
              active ? "text-foreground" : "text-muted-foreground hover:text-foreground"
            )}
          >
            {active ? (
              <motion.span
                layoutId="risk-scope"
                className="absolute inset-0 rounded-md border bg-card"
                transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 500, damping: 40 }}
              />
            ) : null}
            <scope.icon className="relative size-3.5" />
            <span className="relative">{scope.label}</span>
          </Link>
        );
      })}
    </nav>
  );
}

/** 应用选择器：应用页切换作用域，平台页按应用筛选（allowAll 时可回到全部应用）。 */
export function RiskAppPicker({ value, allowAll, onSelect }: { value?: number; allowAll?: boolean; onSelect: (app?: AppSummary) => void }) {
  const [open, setOpen] = useState(false);
  const { data } = useAdminAppsQuery();
  const apps = useMemo(() => data ?? [], [data]);
  const current = value ? apps.find((item) => item.id === value) : undefined;
  const choose = (app?: AppSummary) => {
    setOpen(false);
    onSelect(app);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="选择应用"
          className="flex h-8 max-w-56 min-w-0 items-center gap-2 rounded-lg border bg-card px-2.5 text-xs font-medium transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          {current ? <AppMark appid={current.id} name={current.name} className="size-4.5 text-[10px]" /> : <LayoutGrid className="size-3.5 text-muted-foreground" />}
          <span className="truncate">{current?.name ?? (value ? `应用 #${value}` : "全部应用")}</span>
          <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-0">
        <Command>
          <CommandInput placeholder="搜索应用" />
          <CommandList>
            <CommandEmpty>暂无匹配应用</CommandEmpty>
            <CommandGroup>
              {allowAll ? (
                <CommandItem value="全部应用" onSelect={() => choose()}>
                  <LayoutGrid className="size-4 text-muted-foreground" />
                  <span className="flex-1">全部应用</span>
                  <Check className={cn("size-4", value ? "opacity-0" : "opacity-100")} />
                </CommandItem>
              ) : null}
              {apps.map((item) => (
                <CommandItem key={item.id} value={`${item.name} ${item.appKey} ${item.id}`} onSelect={() => choose(item)}>
                  <AppMark appid={item.id} name={item.name} />
                  <span className="min-w-0 flex-1 truncate">{item.name}</span>
                  <span className="font-mono text-[11px] text-muted-foreground">{item.id}</span>
                  <Check className={cn("size-4", item.id === value ? "opacity-100" : "opacity-0")} />
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
