"use client";

import { useCallback, useMemo, type ReactNode } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { motion, useReducedMotion } from "motion/react";
import { Lock, PowerOff, RefreshCw, ShieldCheck, ShieldHalf, ShieldOff } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { LoadingState } from "@/components/ui/data-state";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { RiskControlView } from "@/lib/api/risk";
import type { AppSummary } from "@/lib/api/types";
import { formatShortDateTime } from "@/lib/datetime";
import { usePermissionsLoading } from "@/lib/permissions";
import { useRiskCaseStats, useRiskControl, useUpdateRiskControl } from "@/lib/risk-hooks";
import { RiskScopeProvider, useRiskScope } from "@/lib/risk-scope";
import { riskTabs, type RiskTab } from "@/lib/risk-tabs";
import { cn } from "@/lib/utils";

import { BanAppeals } from "./appeals/ban-appeals";
import { PlatformBans } from "./appeals/platform-bans";
import { RiskCases } from "./cases";
import { RiskControlPanel } from "./control";
import { RiskDecisions, errorText } from "./decisions";
import { RiskFeatures } from "./features";
import { RiskGeo } from "./geo/geo-tab";
import { RiskGraphExplorer } from "./graph-explorer";
import { CardEmpty } from "./kit/surface";
import { RiskLists } from "./lists";
import { RiskModels } from "./models";
import { RiskAccounts } from "./ops/risk-accounts";
import { RiskOverview } from "./overview";
import { RiskPatterns } from "./patterns";
import { RiskAppPicker, RiskScopeSwitch } from "./risk-scope-switch";
import { RiskScenes } from "./scenes";
import { RiskSystem } from "./system";

export type RiskNavigate = (tab: RiskTab, params?: Record<string, string | number>) => void;

const PANELS: Record<RiskTab, (p: { app?: number; go: RiskNavigate }) => ReactNode> = {
  overview: ({ app, go }) => <RiskOverview app={app} onNavigate={go} />,
  decisions: ({ app }) => <RiskDecisions app={app} />,
  graph: ({ app }) => <RiskGraphExplorer app={app} />,
  cases: ({ app }) => <RiskCases app={app} />,
  accounts: ({ app }) => <RiskAccounts app={app} />,
  lists: ({ app }) => <RiskLists app={app} />,
  appeals: ({ app }) => <BanAppeals app={app} />,
  "platform-bans": () => <PlatformBans />,
  scenes: () => <RiskScenes />,
  features: () => <RiskFeatures />,
  geo: ({ app }) => <RiskGeo app={app} />,
  patterns: () => <RiskPatterns />,
  models: () => <RiskModels />,
  control: ({ go }) => <RiskControlPanel onNavigate={go} />,
  system: () => <RiskSystem />,
};

/** 风控平台外壳。平台与应用共用，接口、权限与可见页签由作用域决定；页签与筛选同步到地址。 */
export function RiskShell({ app }: { app?: AppSummary }) {
  return (
    <RiskScopeProvider appId={app?.id ?? null}>
      <ShellBody app={app} />
    </RiskScopeProvider>
  );
}

function ShellBody({ app }: { app?: AppSummary }) {
  const { kind, can } = useRiskScope();
  const permissionsLoading = usePermissionsLoading();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const reduced = useReducedMotion();

  const tabs = useMemo(() => riskTabs(kind).filter((item) => can(item.action)), [kind, can]);
  const tab = tabs.find((item) => item.key === params.get("tab")) ?? tabs[0];
  const groups = useMemo(() => [...new Set(tabs.map((item) => item.group))], [tabs]);
  const siblings = tabs.filter((item) => item.group === tab?.group);

  const rawApp = Number(params.get("app"));
  const filterApp = !app && tab?.filterApp && rawApp > 0 ? rawApp : undefined;
  const appId = app?.id ?? filterApp;

  const control = useRiskControl(can("control.read")).data;
  const pending = useRiskCaseStats(appId, can("case.read")).data?.pending ?? 0;

  // 换页签时只带应用筛选和明确给出的参数：上一个页签的条件不跟过来
  const go = useCallback<RiskNavigate>(
    (next, extra) => {
      const search = new URLSearchParams({ tab: next });
      if (!app && rawApp > 0) search.set("app", String(rawApp));
      for (const [key, value] of Object.entries(extra ?? {})) search.set(key, String(value));
      router.replace(`${pathname}?${search}`, { scroll: false });
    },
    [router, pathname, app, rawApp]
  );

  if (permissionsLoading) return <LoadingState title="加载风控平台" />;

  const badge = (n: number) =>
    n > 0 ? (
      <span className="grid min-w-4.5 place-items-center rounded-full bg-red-600 px-1 text-[10px] leading-4 font-semibold text-white tabular-nums">{n > 99 ? "99+" : n}</span>
    ) : null;

  return (
    <div className="page-stack">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h1 className="text-lg font-semibold tracking-tight">{app ? "应用风控" : "平台风控"}</h1>
        <RiskScopeSwitch kind={kind} />
        {app ? (
          <RiskAppPicker value={app.id} onSelect={(next) => next && router.push(`/risk-control/app/${encodeURIComponent(next.appKey)}?tab=${tab?.key ?? "overview"}`)} />
        ) : tab?.filterApp ? (
          <RiskAppPicker
            allowAll
            value={filterApp}
            onSelect={(next) => {
              const search = new URLSearchParams(params.toString());
              if (next) search.set("app", String(next.id));
              else search.delete("app");
              router.replace(`${pathname}?${search}`, { scroll: false });
            }}
          />
        ) : null}
        <div className="ml-auto flex items-center gap-2">
          {control ? <StatusPill view={control} onClick={() => go("control")} /> : null}
          <RefreshButton />
        </div>
      </header>

      {control ? <OffBanner view={control} isApp={!!app} canSwitch={can("control.write")} /> : null}

      {!tab ? (
        <div className="rounded-xl border bg-card">
          <CardEmpty icon={Lock} title="没有风控权限" />
        </div>
      ) : (
        <>
          <nav aria-label="风控页签" className="flex min-w-0 flex-col gap-x-4 gap-y-2 border-b md:flex-row md:items-center">
            {groups.length > 1 ? (
              <div className="flex w-fit shrink-0 rounded-lg bg-muted p-0.5 md:mb-2">
                {groups.map((group) => {
                  const active = group === tab.group;
                  return (
                    <button
                      key={group}
                      type="button"
                      aria-pressed={active}
                      onClick={() => !active && go(tabs.find((item) => item.group === group)!.key)}
                      className={cn(
                        "relative flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/50",
                        active ? "text-foreground" : "text-muted-foreground hover:text-foreground"
                      )}
                    >
                      {active ? (
                        <motion.span
                          layoutId="risk-group"
                          className="absolute inset-0 rounded-md border bg-card"
                          transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 500, damping: 40 }}
                        />
                      ) : null}
                      <span className="relative">{group}</span>
                      {group === "处置" && !active ? <span className="relative">{badge(pending)}</span> : null}
                    </button>
                  );
                })}
              </div>
            ) : null}
            <div className="flex min-w-0 overflow-x-auto [scrollbar-width:none]">
              {siblings.map((item) => {
                const active = item.key === tab.key;
                return (
                  <button
                    key={item.key}
                    type="button"
                    aria-current={active ? "page" : undefined}
                    onClick={() => !active && go(item.key)}
                    className={cn(
                      "relative flex h-10 shrink-0 items-center gap-1.5 px-3 text-sm font-medium transition-colors outline-none focus-visible:text-foreground",
                      active ? "text-foreground" : "text-muted-foreground hover:text-foreground"
                    )}
                  >
                    <item.icon className="size-4" />
                    {item.title}
                    {item.key === "cases" ? badge(pending) : null}
                    {active ? (
                      <motion.span
                        layoutId="risk-tab"
                        className="absolute inset-x-2 bottom-0 h-0.5 rounded-full bg-foreground"
                        transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 500, damping: 40 }}
                      />
                    ) : null}
                  </button>
                );
              })}
            </div>
          </nav>
          <motion.div
            key={tab.key}
            initial={reduced ? false : { opacity: 0, y: 6 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.18, ease: "easeOut" }}
            className="min-w-0"
          >
            {PANELS[tab.key]({ app: appId, go })}
          </motion.div>
        </>
      )}
    </div>
  );
}

/** 当前作用域的风控状态：全开、部分关闭、已关闭 */
function StatusPill({ view, onClick }: { view: RiskControlView; onClick: () => void }) {
  const on = view.modules.filter((m) => view.verdicts[m.key]?.on).length;
  const state = on === 0 ? "off" : on < view.modules.length ? "partial" : "on";
  const Icon = state === "off" ? ShieldOff : state === "partial" ? ShieldHalf : ShieldCheck;
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex h-8 items-center gap-1.5 rounded-lg border bg-card px-2.5 text-xs font-medium transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/40"
    >
      <Icon className={cn("size-3.5", state === "on" ? "text-emerald-600 dark:text-emerald-400" : state === "partial" ? "text-amber-600 dark:text-amber-400" : "text-red-600 dark:text-red-400")} />
      {state === "on" ? "风控已开启" : state === "off" ? "风控已关闭" : `已开启 ${on}/${view.modules.length}`}
    </button>
  );
}

function OffBanner({ view, isApp, canSwitch }: { view: RiskControlView; isApp: boolean; canSwitch: boolean }) {
  const update = useUpdateRiskControl();
  const byPlatform = isApp && view.platform?.enabled === false;
  if (view.settings.enabled && !byPlatform) return null;
  const s = view.settings;
  const meta = byPlatform ? [] : [s.updatedBy, s.updatedAt ? formatShortDateTime(s.updatedAt) : "", s.reason].filter(Boolean);
  return (
    <div role="status" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-red-500/30 bg-red-500/5 px-4 py-3">
      <PowerOff className="size-4 shrink-0 text-red-600 dark:text-red-400" />
      <p className="min-w-0 flex-1 text-sm">
        <span className="font-medium">{byPlatform ? "平台风控已关闭，本应用的风控不生效" : isApp ? "本应用风控已关闭" : "平台风控已关闭，全部应用的风控不生效"}</span>
        {meta.length ? <span className="ml-3 text-xs text-muted-foreground">{meta.join("，")}</span> : null}
      </p>
      {!byPlatform && canSwitch ? (
        <Button
          size="sm"
          disabled={update.isPending}
          onClick={() =>
            update.mutate({ enabled: true }, { onSuccess: () => toast.success("风控已开启"), onError: (e) => toast.error(errorText(e, "开启失败")) })
          }
        >
          开启
        </Button>
      ) : null}
    </div>
  );
}

function RefreshButton() {
  const queryClient = useQueryClient();
  const fetching = useIsFetching({ queryKey: ["risk"] }) > 0;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          size="icon-sm"
          variant="outline"
          aria-label="刷新"
          onClick={() => queryClient.invalidateQueries({ predicate: (q) => /^(risk|ban-appeal|platform-ban)/.test(String(q.queryKey[0])) })}
        >
          <RefreshCw className={cn("size-3.5", fetching && "animate-spin")} />
        </Button>
      </TooltipTrigger>
      <TooltipContent>刷新</TooltipContent>
    </Tooltip>
  );
}
