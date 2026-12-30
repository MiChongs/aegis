"use client";

import { useCallback, useMemo } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { motion, useReducedMotion } from "motion/react";
import { ArrowRight, Lock, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { LoadingState } from "@/components/ui/data-state";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { storageTargetKey, type StorageTarget } from "@/lib/api/storage-center";
import type { AppSummary } from "@/lib/api/types";
import { usePermissionsLoading } from "@/lib/permissions";
import { useStorageOverviewQuery } from "@/lib/storage-center-hooks";
import { StorageScopeProvider, useStorageScope } from "@/lib/storage-scope";
import { storageTabs, type StorageTab } from "@/lib/storage-tabs";
import { cn } from "@/lib/utils";
import { FileManagerPanel } from "./file-manager";
import { StorageCDNPanel } from "./storage-cdn-panel";
import { StorageEventsPanel } from "./storage-events-panel";
import { StorageEmpty } from "./storage-kit";
import { StorageMigrationsPanel } from "./storage-migrations-panel";
import { StorageOverviewPanel } from "./storage-overview-panel";
import { StoragePoolsPanel } from "./storage-pools-panel";
import { StorageRulesPanel } from "./storage-rules-panel";
import { StorageAppPicker, StorageScopeSwitch } from "./storage-scope-switch";
import { StorageSourcesPanel } from "./storage-sources-panel";
import { StorageUsagePanel } from "./storage-usage-panel";

export type StorageNavigate = (tab: StorageTab, params?: Record<string, string | number>) => void;

const PANELS: Record<StorageTab, (props: { onNavigate: StorageNavigate }) => React.ReactNode> = {
  overview: StorageOverviewPanel,
  sources: StorageSourcesPanel,
  pools: StoragePoolsPanel,
  files: FileManagerPanel,
  rules: StorageRulesPanel,
  cdn: StorageCDNPanel,
  migrations: StorageMigrationsPanel,
  usage: StorageUsagePanel,
  events: StorageEventsPanel
};

/** 存储中心外壳。平台与应用共用，差别只在作用域：接口、权限与可见页签都由它决定。 */
export function StorageShell({ target, app }: { target: StorageTarget; app?: AppSummary }) {
  return (
    <StorageScopeProvider target={target}>
      <ShellBody app={app} />
    </StorageScopeProvider>
  );
}

function ShellBody({ app }: { app?: AppSummary }) {
  const { target, can } = useStorageScope();
  const permissionsLoading = usePermissionsLoading();
  const router = useRouter();
  const pathname = usePathname();
  const requested = useSearchParams().get("tab");
  const reduced = useReducedMotion();

  const tabs = useMemo(() => storageTabs(target.kind).filter((item) => can(item.action)), [target.kind, can]);
  const tab = tabs.find((item) => item.key === requested)?.key ?? tabs[0]?.key;
  const overview = useStorageOverviewQuery({ live: tab === "overview" || tab === "pools" }).data;
  const unhealthy = overview?.totals.unhealthy ?? 0;

  // 换页签时只带明确给出的参数：上一个页签的筛选不跟过来
  const navigate = useCallback<StorageNavigate>(
    (next, params) => {
      const search = new URLSearchParams({ tab: next });
      for (const [key, value] of Object.entries(params ?? {})) search.set(key, String(value));
      router.replace(`${pathname}?${search}`, { scroll: false });
    },
    [router, pathname]
  );

  if (permissionsLoading) return <LoadingState title="加载存储中心" />;

  return (
    <div className="page-stack">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h1 className="text-lg font-semibold tracking-tight">{app ? "应用存储" : "平台存储"}</h1>
        <StorageScopeSwitch kind={target.kind} />
        {app ? <StorageAppPicker app={app} tab={tab ?? "overview"} /> : null}
        <div className="ml-auto flex items-center gap-2">
          {overview?.writeTarget ? (
            <span className="hidden h-8 items-center gap-1.5 rounded-lg border bg-card px-2.5 text-xs md:flex">
              <span className="text-muted-foreground">写入</span>
              <ArrowRight className="size-3 text-muted-foreground" />
              <span className="max-w-40 truncate font-medium">{overview.writeTarget.name}</span>
              {app && overview.writeTarget.scope === "global" ? <span className="text-muted-foreground">平台</span> : null}
            </span>
          ) : null}
          <RefreshButton />
        </div>
      </header>

      {!tab ? (
        <StorageEmpty icon={Lock} title="没有存储权限" />
      ) : (
        <Tabs value={tab} onValueChange={(next) => navigate(next as StorageTab)} className="gap-5">
          <div className="-mx-1 overflow-x-auto border-b px-1 [scrollbar-width:none]">
            <TabsList variant="line" className="h-10 justify-start gap-1 p-0">
              {tabs.map((item) => (
                <TabsTrigger key={item.key} value={item.key} className="h-10 flex-none px-3 after:hidden">
                  <item.icon className="size-4" />
                  {item.title}
                  {item.key === "overview" && unhealthy > 0 ? (
                    <span className="grid min-w-4 place-items-center rounded-full bg-red-500 px-1 text-[10px] leading-4 font-semibold text-white">
                      {unhealthy}
                    </span>
                  ) : null}
                  {item.key === tab ? (
                    <motion.span
                      layoutId="storage-tab"
                      className="absolute inset-x-2 bottom-0 h-0.5 rounded-full bg-foreground"
                      transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 500, damping: 40 }}
                    />
                  ) : null}
                </TabsTrigger>
              ))}
            </TabsList>
          </div>
          {tabs.map((item) => {
            const Panel = PANELS[item.key];
            return (
              <TabsContent key={item.key} value={item.key}>
                <motion.div
                  initial={reduced ? false : { opacity: 0, y: 6 }}
                  animate={{ opacity: 1, y: 0 }}
                  transition={{ duration: 0.18, ease: "easeOut" }}
                >
                  <Panel onNavigate={navigate} />
                </motion.div>
              </TabsContent>
            );
          })}
        </Tabs>
      )}
    </div>
  );
}

/** 刷新当前作用域已显示的全部数据 */
function RefreshButton() {
  const { target } = useStorageScope();
  const queryClient = useQueryClient();
  const queryKey = ["storage", storageTargetKey(target)];
  const fetching = useIsFetching({ queryKey }) > 0;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button size="icon-sm" variant="outline" aria-label="刷新" onClick={() => queryClient.invalidateQueries({ queryKey })}>
          <RefreshCw className={cn("size-3.5", fetching && "animate-spin")} />
        </Button>
      </TooltipTrigger>
      <TooltipContent>刷新</TooltipContent>
    </Tooltip>
  );
}
