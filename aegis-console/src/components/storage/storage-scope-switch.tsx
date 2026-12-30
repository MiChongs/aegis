"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { motion, useReducedMotion } from "motion/react";
import { Building2, Check, ChevronsUpDown, FolderLock } from "lucide-react";
import { AppMark } from "@/components/service-desk/desk-app-rail";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import type { AppSummary } from "@/lib/api/types";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useGlobalPermissionChecker, usePermissionChecker } from "@/lib/permissions";
import { storageReadCodes } from "@/lib/storage-permissions";
import { cn } from "@/lib/utils";

const SCOPES = [
  { kind: "platform", label: "平台", icon: Building2, href: "/storage/platform" },
  { kind: "app", label: "应用", icon: FolderLock, href: "/storage/app" }
] as const;

/** 平台 / 应用切换。只有一边的权限时不出现。 */
export function StorageScopeSwitch({ kind }: { kind: "platform" | "app" }) {
  const canGlobal = useGlobalPermissionChecker();
  const canAny = usePermissionChecker();
  const reduced = useReducedMotion();
  if (!canGlobal(storageReadCodes("platform")) || !canAny(storageReadCodes("app"))) return null;
  return (
    <nav aria-label="存储作用域" className="flex rounded-lg bg-muted p-0.5">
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
                layoutId="storage-scope"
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

/** 应用选择器：搜索名称、appKey 或 ID，切换后停在同一个页签。 */
export function StorageAppPicker({ app, tab }: { app: AppSummary; tab: string }) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const { data } = useAdminAppsQuery();
  const apps = useMemo(() => data ?? [], [data]);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="切换应用"
          className="flex h-9 min-w-0 max-w-64 items-center gap-2 rounded-lg border bg-card px-2.5 text-sm font-medium outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <AppMark appid={app.id} name={app.name} className="size-5 text-[10px]" />
          <span className="truncate">{app.name}</span>
          <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-0">
        <Command>
          <CommandInput placeholder="搜索应用" />
          <CommandList>
            <CommandEmpty>暂无匹配应用</CommandEmpty>
            <CommandGroup>
              {apps.map((item) => (
                <CommandItem
                  key={item.id}
                  value={`${item.name} ${item.appKey} ${item.id}`}
                  onSelect={() => {
                    setOpen(false);
                    router.push(`/storage/app/${encodeURIComponent(item.appKey)}?tab=${tab}`);
                  }}
                >
                  <AppMark appid={item.id} name={item.name} />
                  <span className="min-w-0 flex-1 truncate">{item.name}</span>
                  <span className="font-mono text-[11px] text-muted-foreground">{item.id}</span>
                  <Check className={cn("size-4", item.id === app.id ? "opacity-100" : "opacity-0")} />
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
