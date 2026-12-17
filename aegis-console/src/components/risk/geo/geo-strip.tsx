"use client";

import { useState } from "react";
import { toast } from "sonner";
import { AlertTriangle, CircleSlash, History, Loader2, MoreHorizontal, Rocket, RotateCcw, ServerCog } from "lucide-react";

import { StatTile } from "@/components/traffic/traffic-kit";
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
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import type { GeoChanges, GeoDiff, GeoOverview } from "@/lib/api/risk-geo";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import { useGeoDraft, useGeoOverview, useGeoReleases, usePublishGeo, useRollbackGeo, useWithdrawGeo } from "@/lib/risk-geo-hooks";
import { usePermissionChecker } from "@/lib/permissions";
import { cn } from "@/lib/utils";

import { errorText } from "./geo-kit";

/**
 * ① 运行条：生效版本、决策实例加载的版本、区域与规则数、近 24 小时的命中与拦截，以及发布、历史版本、撤下。
 * 编辑只改草稿，这里是草稿生效的唯一入口；有编译问题时发布按钮不可用，问题逐条列在发布对话框里。
 */
export function GeoStrip({ app }: { app?: number }) {
  const overview = useGeoOverview(app);
  const can = usePermissionChecker();
  const canWrite = can("system:risk:write");
  const [publishOpen, setPublishOpen] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [withdrawOpen, setWithdrawOpen] = useState(false);
  const withdraw = useWithdrawGeo();
  const o = overview.data;

  if (overview.isLoading) {
    return <Skeleton className="h-[148px] rounded-2xl" />;
  }
  if (overview.isError || !o) {
    return (
      <section className="flex items-center gap-3 rounded-2xl border border-border bg-card p-4 text-sm text-muted-foreground">
        <AlertTriangle className="size-4 text-amber-500" />
        {errorText(overview.error, "地理风控概况读取失败")}
        <Button size="sm" variant="outline" className="ml-auto" onClick={() => overview.refetch()}>
          重试
        </Button>
      </section>
    );
  }

  const changeCount = countChanges(o.changes);
  const access = o.access24h;
  const active = o.counts.active;
  const activeRules = (active.block ?? 0) + (active.allow ?? 0) + (active.monitor ?? 0);
  const loaded = o.decisionLoaded?.geoPolicy;
  const mismatch = !!o.live && !!loaded && loaded !== o.live.version;

  return (
    <section className="flex min-w-0 flex-col gap-4 rounded-2xl border border-border bg-card p-4 sm:p-5">
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex min-w-0 items-center gap-2">
          {o.live ? (
            <>
              <Badge variant="success" size="default">生效 {o.live.version}</Badge>
              <span className="truncate text-xs text-muted-foreground" title={formatDateTimeMinute(o.live.publishedAt)}>
                {o.live.publishedBy || "—"} · {formatRelative(o.live.publishedAt)}
              </span>
            </>
          ) : (
            <Badge variant="outline" size="default">未发布</Badge>
          )}
        </div>
        {loaded ? (
          <span className={cn("flex items-center gap-1 text-xs", mismatch ? "text-amber-600 dark:text-amber-400" : "text-muted-foreground")}>
            <ServerCog className="size-3.5" />
            决策实例 {loaded === "unpublished" ? "未加载" : loaded.startsWith("error") ? "加载失败" : loaded}
          </span>
        ) : null}
        {changeCount ? <Badge variant="warning" size="sm">{changeCount} 项未发布</Badge> : null}
        {o.issues ? <Badge variant="danger" size="sm">{o.issues} 个问题</Badge> : null}
        <div className="ml-auto flex items-center gap-1.5">
          <Button size="sm" variant="outline" onClick={() => setHistoryOpen(true)}>
            <History />
            历史版本
          </Button>
          {canWrite ? (
            <>
              <Button size="sm" disabled={!o.changes.dirty} onClick={() => setPublishOpen(true)}>
                <Rocket />
                发布
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button size="icon" variant="ghost" className="size-8" aria-label="更多">
                    <MoreHorizontal />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem disabled={!o.live} variant="destructive" onSelect={() => setWithdrawOpen(true)}>
                    <CircleSlash />
                    撤下地理策略
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          ) : null}
        </div>
      </div>

      <div className="grid min-w-0 grid-cols-2 gap-2 @2xl:grid-cols-3 @5xl:grid-cols-6">
        <StatTile label="区域" value={o.counts.zones} />
        <StatTile label="启用的访问规则" value={activeRules}>
          <span className="truncate text-[11px] text-muted-foreground">
            拦截 {active.block ?? 0} · 放行 {active.allow ?? 0} · 观察 {active.monitor ?? 0}
          </span>
        </StatTile>
        <StatTile label="24 小时拦截" value={access?.block} tone={access?.block ? "danger" : "default"}>
          {access?.outside ? <span className="truncate text-[11px] text-muted-foreground">不在允许地区 {access.outside.toLocaleString("zh-CN")}</span> : null}
        </StatTile>
        <StatTile label="24 小时观察命中" value={access?.monitor} />
        <StatTile label="24 小时异地登录" value={o.anomalies24h} tone={o.anomalies24h ? "warn" : "default"} />
        <StatTile label="地理规则参与的决策" value={o.ruleDecisions24h} />
      </div>
      {o.analytics || o.analyticsError ? (
        <p className="text-xs text-muted-foreground">{o.analytics ?? `统计暂不可用：${o.analyticsError}`}</p>
      ) : null}

      <PublishDialog open={publishOpen} onOpenChange={setPublishOpen} overview={o} />
      <HistorySheet open={historyOpen} onOpenChange={setHistoryOpen} canWrite={canWrite} />
      <AlertDialog open={withdrawOpen} onOpenChange={setWithdrawOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>撤下地理策略</AlertDialogTitle>
            <AlertDialogDescription>防火墙不再按地理规则拦截，决策里没有区域、异地阈值回到默认。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() =>
                withdraw.mutate(undefined, {
                  onSuccess: () => toast.success("已撤下"),
                  onError: (e) => toast.error(errorText(e, "撤下失败")),
                })
              }
            >
              撤下
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

function countChanges(c: GeoChanges) {
  const n = (d: GeoDiff) => d.added.length + d.changed.length + d.removed.length;
  return n(c.zones) + n(c.rules) + (c.anomaly ? 1 : 0);
}

function PublishDialog({ open, onOpenChange, overview }: { open: boolean; onOpenChange: (o: boolean) => void; overview: GeoOverview }) {
  const draft = useGeoDraft(open);
  const publish = usePublishGeo();
  const [note, setNote] = useState("");
  const d = draft.data;
  const zoneName = new Map((d?.policy.zones ?? []).map((z) => [z.key, z.name]));
  const ruleName = new Map((d?.policy.rules ?? []).map((r) => [r.id, r.name]));
  const issues = d?.issues ?? [];

  const submit = () =>
    publish.mutate(note.trim(), {
      onSuccess: (r) => {
        toast.success(`已发布 ${r.version}`);
        setNote("");
        onOpenChange(false);
      },
      onError: (e) => toast.error(errorText(e, "发布失败")),
    });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>发布地理策略{overview.live ? `（当前 ${overview.live.version}）` : ""}</DialogTitle>
        </DialogHeader>
        {draft.isLoading || !d ? (
          <div className="space-y-2">
            <Skeleton className="h-5 w-2/3" />
            <Skeleton className="h-5 w-1/2" />
          </div>
        ) : (
          <div className="flex min-w-0 flex-col gap-3 text-sm">
            <ChangeGroup title="区域" diff={d.changes.zones} name={(k) => zoneName.get(k) ?? k} />
            <ChangeGroup title="访问规则" diff={d.changes.rules} name={(k) => ruleName.get(k) ?? k} />
            {d.changes.anomaly ? <p className="text-muted-foreground">异地判定阈值有改动</p> : null}
            {issues.length ? (
              <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-3">
                <p className="mb-1.5 font-medium text-destructive">有 {issues.length} 个问题，改完才能发布</p>
                <ul className="list-disc space-y-1 pl-4 text-xs">
                  {issues.map((i, n) => (
                    <li key={n}>{i.message}</li>
                  ))}
                </ul>
              </div>
            ) : null}
            <Textarea placeholder="发布说明" value={note} onChange={(e) => setNote(e.target.value)} rows={2} />
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button disabled={!d || issues.length > 0 || publish.isPending} onClick={submit}>
            {publish.isPending ? <Loader2 className="animate-spin" /> : <Rocket />}
            发布
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ChangeGroup({ title, diff, name }: { title: string; diff: GeoDiff; name: (k: string) => string }) {
  const rows = [
    ...diff.added.map((k) => ({ k, label: "新增", tone: "success" as const })),
    ...diff.changed.map((k) => ({ k, label: "修改", tone: "info" as const })),
    ...diff.removed.map((k) => ({ k, label: "删除", tone: "danger" as const })),
  ];
  if (!rows.length) return null;
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="text-xs text-muted-foreground">{title}</span>
      <ul className="flex min-w-0 flex-col gap-1">
        {rows.map((r) => (
          <li key={`${r.label}-${r.k}`} className="flex min-w-0 items-center gap-2">
            <Badge variant={r.tone} size="sm">{r.label}</Badge>
            <span className="truncate">{name(r.k)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function HistorySheet({ open, onOpenChange, canWrite }: { open: boolean; onOpenChange: (o: boolean) => void; canWrite: boolean }) {
  const releases = useGeoReleases(open);
  const rollback = useRollbackGeo();
  const [target, setTarget] = useState<{ id: number; version: string } | null>(null);
  const list = releases.data?.list ?? [];
  const liveId = releases.data?.liveId;

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full sm:max-w-md">
        <SheetHeader>
          <SheetTitle>历史版本</SheetTitle>
        </SheetHeader>
        <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-4 pb-4">
          {releases.isLoading ? (
            <Skeleton className="h-16" />
          ) : list.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted-foreground">暂无发布</p>
          ) : (
            list.map((r) => (
              <div key={r.id} className={cn("flex min-w-0 items-start gap-3 rounded-xl border p-3", r.id === liveId && "border-emerald-500/40 bg-emerald-500/5")}>
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-sm font-semibold">{r.version}</span>
                    {r.id === liveId ? <Badge variant="success" size="sm">生效中</Badge> : null}
                  </div>
                  <span className="text-xs text-muted-foreground">
                    {formatDateTimeMinute(r.publishedAt)} · {r.publishedBy || "—"} · 区域 {r.zones} · 规则 {r.rules}
                  </span>
                  {r.note ? <span className="text-xs">{r.note}</span> : null}
                </div>
                {canWrite && r.id !== liveId ? (
                  <Button size="sm" variant="outline" onClick={() => setTarget({ id: r.id, version: r.version })}>
                    <RotateCcw />
                    回到此版本
                  </Button>
                ) : null}
              </div>
            ))
          )}
        </div>
        <AlertDialog open={!!target} onOpenChange={(o) => !o && setTarget(null)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>回到 {target?.version}</AlertDialogTitle>
              <AlertDialogDescription>这个版本立即生效，草稿不变。</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>取消</AlertDialogCancel>
              <AlertDialogAction
                onClick={() =>
                  target &&
                  rollback.mutate(target.id, {
                    onSuccess: (r) => toast.success(`${r.version} 已生效`),
                    onError: (e) => toast.error(errorText(e, "回滚失败")),
                  })
                }
              >
                生效
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </SheetContent>
    </Sheet>
  );
}
