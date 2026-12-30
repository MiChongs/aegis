"use client";

import { useState } from "react";
import Link from "next/link";
import { Activity, AppWindow, ArrowRight, Fence, Gavel, Gift, MapPinned, Power, ShieldAlert, UserPlus, Waypoints, Workflow, type LucideIcon } from "lucide-react";
import { toast } from "sonner";

import { AppMark } from "@/components/service-desk/desk-app-rail";
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import type { RiskControlPatch, RiskControlView, RiskModule, RiskVerdict } from "@/lib/api/risk";
import { formatShortDateTime } from "@/lib/datetime";
import { useRiskControl, useRiskScenes, useUpdateRiskControl } from "@/lib/risk-hooks";
import { useRiskScope } from "@/lib/risk-scope";
import type { RiskTab } from "@/lib/risk-tabs";
import { cn } from "@/lib/utils";

import { ErrorState, errorText } from "./decisions";
import { CardEmpty, Panel, TabStack } from "./kit/surface";

/**
 * 风控开关（docs/risk-center.md#风控开关）。平台与应用共用一页：
 * 总开关、六个模块、应用单独关闭的场景；平台另列出改过开关的应用。
 */

const MODULE_ICON: Record<RiskModule, LucideIcon> = {
  decision: Workflow, disposal: Gavel, register: UserPlus, geo: MapPinned, marketing: Gift, behavior: Waypoints,
};

/** 被哪一层关掉；应用自己关掉的由开关本身表达 */
const BY_LABEL: Partial<Record<NonNullable<RiskVerdict["by"]>, string>> = { platform: "平台已关闭", platform_module: "平台已关闭", app: "总开关已关闭" };

/** 关闭动作都先确认，带一句后果和原因 */
interface Pending { title: string; effect: string; patch: RiskControlPatch; bans?: boolean }

export function RiskControlPanel({ onNavigate }: { onNavigate: (tab: RiskTab) => void }) {
  const { isPlatform, can } = useRiskScope();
  const query = useRiskControl();
  const update = useUpdateRiskControl();
  const [pending, setPending] = useState<Pending | null>(null);
  const [reason, setReason] = useState("");
  const view = query.data;

  if (!view) {
    return query.isError ? (
      <div className="rounded-xl border bg-card">
        <ErrorState error={query.error} onRetry={() => query.refetch()} />
      </div>
    ) : (
      <TabStack>
        <Skeleton className="h-28 rounded-xl" />
        <div className="grid gap-3 @2xl:grid-cols-2 @5xl:grid-cols-3">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
      </TabStack>
    );
  }

  const s = view.settings;
  const writable = can("control.write") && !update.isPending;
  const save = (patch: RiskControlPatch, done: string) =>
    update.mutate(patch, { onSuccess: () => toast.success(done), onError: (e) => toast.error(errorText(e, "保存失败")) });
  // 总开关关着时改别的开关，保留当初填的关闭原因
  const keep = s.enabled ? undefined : s.reason;
  const ask = (next: Pending) => {
    setReason("");
    setPending(next);
  };

  const toggleAll = (on: boolean) =>
    on
      ? save({ enabled: true }, "风控已开启")
      : ask({
          title: isPlatform ? "关闭平台风控" : "关闭应用风控",
          effect: isPlatform ? "全部应用的风控立即停止生效。" : "本应用的全部风控立即停止生效。",
          patch: { enabled: false },
          bans: true,
        });
  const toggleModule = (key: RiskModule, name: string, on: boolean) =>
    on
      ? save({ modules: { [key]: true }, reason: keep }, `${name}已开启`)
      : ask({ title: `关闭${name}`, effect: `${isPlatform ? "全部应用" : "本应用"}的${name}立即停止生效。`, patch: { modules: { [key]: false } }, bans: key === "disposal" });

  const platformOff = !isPlatform && view.platform?.enabled === false;
  const live = s.enabled && !platformOff;
  const meta = [s.updatedBy, s.updatedAt ? formatShortDateTime(s.updatedAt) : "", s.reason].filter(Boolean).join("，");

  return (
    <TabStack>
      {!view.connected ? (
        <p className="flex items-center gap-2 rounded-xl border border-amber-500/30 bg-amber-500/5 px-4 py-3 text-sm">
          <ShieldAlert className="size-4 shrink-0 text-amber-600 dark:text-amber-400" />
          风控服务未接入，场景决策与行为分析的开关暂不会同步
        </p>
      ) : null}

      <section className="flex min-w-0 items-center gap-4 rounded-xl border bg-card p-4 sm:p-5">
        <span className={cn("grid size-12 shrink-0 place-items-center rounded-xl transition-colors", live ? "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400" : "bg-muted text-muted-foreground")}>
          <Power className="size-5" />
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="text-base font-semibold">{isPlatform ? "平台风控" : "应用风控"}{live ? "已开启" : "已关闭"}</h2>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">{platformOff ? "平台已关闭" : meta || "从未修改"}</p>
        </div>
        <Switch aria-label="风控总开关" checked={s.enabled} disabled={!writable} onCheckedChange={toggleAll} />
      </section>

      <div className="grid min-w-0 gap-3 @2xl:grid-cols-2 @5xl:grid-cols-3">
        {view.modules.map((m) => {
          const verdict = view.verdicts[m.key];
          const own = s.modules[m.key] !== false;
          const blockedBy = !verdict?.on && verdict?.by ? (isPlatform ? (verdict.by === "platform" ? "总开关已关闭" : "") : BY_LABEL[verdict.by]) : "";
          const Icon = MODULE_ICON[m.key] ?? Fence;
          return (
            <section key={m.key} className="flex min-w-0 items-start gap-3 rounded-xl border bg-card p-4">
              <Icon className={cn("mt-0.5 size-4.5 shrink-0", verdict?.on ? "text-foreground" : "text-muted-foreground/60")} />
              <div className="min-w-0 flex-1">
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                  <h3 className={cn("text-sm font-medium", !verdict?.on && "text-muted-foreground")}>{m.name}</h3>
                  {blockedBy && own ? <Badge variant="outline" size="sm">{blockedBy}</Badge> : null}
                </div>
                <p className="mt-1 text-xs leading-5 text-muted-foreground">{m.desc}</p>
              </div>
              <Switch aria-label={m.name} checked={own} disabled={!writable} onCheckedChange={(on) => toggleModule(m.key, m.name, on)} />
            </section>
          );
        })}
      </div>

      {isPlatform ? <ChangedApps view={view} /> : <SceneSwitches view={view} writable={writable} onChange={(scenesOff, done) => save({ scenesOff, reason: keep }, done)} />}

      <AlertDialog open={!!pending} onOpenChange={(open) => !open && setPending(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{pending?.title}</AlertDialogTitle>
            <AlertDialogDescription>
              {pending?.effect}
              {pending?.bans ? "已有的风控封禁不会自动解除。" : null}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <Input value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} placeholder="关闭原因" aria-label="关闭原因" />
          <AlertDialogFooter className="sm:justify-between">
            {pending?.bans && can("account.read") ? (
              <Button
                variant="ghost"
                onClick={() => {
                  setPending(null);
                  onNavigate("accounts");
                }}
              >
                查看已封账号
              </Button>
            ) : (
              <span />
            )}
            <div className="flex flex-col-reverse gap-2 sm:flex-row">
              <AlertDialogCancel>取消</AlertDialogCancel>
              <AlertDialogAction
                className="bg-destructive text-white hover:bg-destructive/90"
                onClick={() => pending && save({ ...pending.patch, reason: reason.trim() || keep }, "已关闭")}
              >
                关闭
              </AlertDialogAction>
            </div>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </TabStack>
  );
}

/** 应用单独关闭的业务场景 */
function SceneSwitches({ view, writable, onChange }: { view: RiskControlView; writable: boolean; onChange: (off: string[], done: string) => void }) {
  const scenes = useRiskScenes();
  const off = view.settings.scenesOff ?? [];
  const list = scenes.data ?? [];
  const decisionOn = view.verdicts.decision?.on;
  return (
    <Panel icon={Workflow} title="业务场景" bodyClassName="px-0 pb-0" aside={off.length ? <span className="text-xs text-muted-foreground tabular-nums">关闭 {off.length}</span> : null}>
      {scenes.isError ? (
        <ErrorState error={scenes.error} onRetry={() => scenes.refetch()} />
      ) : scenes.isLoading ? (
        <div className="grid gap-px border-t p-4 @2xl:grid-cols-2">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-9" />
          ))}
        </div>
      ) : list.length === 0 ? (
        <CardEmpty icon={Workflow} title="暂无场景" />
      ) : (
        <ul className="grid gap-px border-t bg-border @2xl:grid-cols-2 @5xl:grid-cols-3">
          {list.map((scene) => {
            const on = !off.includes(scene.key);
            return (
              <li key={scene.key} className="flex min-w-0 items-center gap-3 bg-card px-4 py-3">
                <span className={cn("min-w-0 flex-1 truncate text-sm", (!on || !decisionOn) && "text-muted-foreground")}>{scene.name}</span>
                {scene.live === false ? <Badge variant="outline" size="sm">未发布</Badge> : null}
                <Switch
                  size="sm"
                  aria-label={scene.name}
                  checked={on}
                  disabled={!writable}
                  onCheckedChange={(next) => onChange(next ? off.filter((k) => k !== scene.key) : [...off, scene.key], `${scene.name}已${next ? "开启" : "关闭"}`)}
                />
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}

/** 平台页：改过开关的应用 */
function ChangedApps({ view }: { view: RiskControlView }) {
  const apps = useAdminAppsQuery();
  const byId = new Map((apps.data ?? []).map((a) => [a.id, a]));
  const rows = [...(view.apps ?? [])].sort((a, b) => Number(a.settings.enabled) - Number(b.settings.enabled) || a.appId - b.appId);
  const nameOf = (key: string) => view.modules.find((m) => m.key === key)?.name ?? key;
  return (
    <Panel icon={AppWindow} title="已调整的应用" bodyClassName="px-0 pb-0" aside={rows.length ? <span className="text-xs text-muted-foreground tabular-nums">{rows.length}</span> : null}>
      {rows.length === 0 ? (
        <CardEmpty icon={Activity} title="全部应用均为开启" />
      ) : (
        <ul className="divide-y border-t">
          {rows.map(({ appId, settings }) => {
            const app = byId.get(appId);
            const closed = Object.entries(settings.modules).filter(([, on]) => on === false).map(([key]) => nameOf(key));
            const scenes = settings.scenesOff?.length ?? 0;
            const body = (
              <>
                <AppMark appid={appId} name={app?.name ?? String(appId)} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{app?.name ?? `应用 #${appId}`}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {[settings.updatedBy, settings.updatedAt ? formatShortDateTime(settings.updatedAt) : "", settings.reason].filter(Boolean).join("，")}
                  </span>
                </span>
                <span className="flex max-w-[50%] flex-wrap justify-end gap-1">
                  {!settings.enabled ? <Badge variant="danger" size="sm">已关闭</Badge> : null}
                  {settings.enabled ? closed.map((name) => <Badge key={name} variant="outline" size="sm">{name}已关闭</Badge>) : null}
                  {settings.enabled && scenes ? <Badge variant="outline" size="sm">关闭 {scenes} 个场景</Badge> : null}
                </span>
              </>
            );
            return (
              <li key={appId}>
                {app ? (
                  <Link href={`/risk-control/app/${encodeURIComponent(app.appKey)}?tab=control`} className="flex min-w-0 items-center gap-3 px-4 py-3 transition-colors hover:bg-accent/50">
                    {body}
                    <ArrowRight className="size-4 shrink-0 text-muted-foreground" />
                  </Link>
                ) : (
                  <div className="flex min-w-0 items-center gap-3 px-4 py-3">{body}</div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}
