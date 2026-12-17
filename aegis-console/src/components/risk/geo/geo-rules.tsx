"use client";

import { useMemo, useState } from "react";
import { toast } from "sonner";
import { FlaskConical, Loader2, Pencil, Plus, Power, PowerOff, ShieldBan, Trash2 } from "lucide-react";

import { useBanModes } from "@/components/firewall/bans/ban-format";
import { CardEmpty } from "@/components/overview/overview-kit";
import { ChipInput, Field, NumberField, Panel, Segmented, TabStack } from "@/components/traffic/traffic-kit";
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
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { GeoAction, GeoPreview, GeoRuleInput, GeoRuleView, GeoTarget } from "@/lib/api/risk-geo";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import { usePermissionChecker } from "@/lib/permissions";
import { useBatchGeoRules, useGeoRules, useGeoZones, usePreviewGeo, useSaveGeoRule } from "@/lib/risk-geo-hooks";
import { cn } from "@/lib/utils";

import { ACTION_META, GeoActionBadge, RegionChip, RegionPicker, TARGET_LABEL, errorText } from "./geo-kit";
import { PreviewResult } from "./geo-zones";

/**
 * ③ 访问策略：主服务防火墙对每个请求按这些规则判定（IP 精确封禁之后）。
 * 优先级大的先判，第一条命中的拦截或放行规则定结论，观察规则只记录；
 * 只要有一条启用的放行规则，没命中任何放行规则的地址一律拦截。
 */
export function GeoRules({ app }: { app?: number }) {
  const rules = useGeoRules();
  const zones = useGeoZones();
  const batch = useBatchGeoRules();
  const modes = useBanModes();
  const can = usePermissionChecker();
  const canWrite = can("system:risk:write");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<GeoRuleView | "new" | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<string[] | null>(null);

  const list = useMemo(() => rules.data ?? [], [rules.data]);
  const zoneName = useMemo(() => new Map((zones.data ?? []).map((z) => [z.key, z.name])), [zones.data]);
  const hasAllow = list.some((r) => r.enabled && !r.expired && r.action === "allow");
  const allSelected = list.length > 0 && list.every((r) => selected.has(r.id));

  const run = (ids: string[], action: "enable" | "disable" | "delete") =>
    batch.mutate(
      { ids, action },
      {
        onSuccess: (r) => {
          toast.success(`${action === "delete" ? "已删除" : action === "enable" ? "已启用" : "已停用"} ${r.affected} 条（发布后生效）`);
          setSelected(new Set());
        },
        onError: (e) => toast.error(errorText(e, "操作失败")),
      }
    );

  const toggle = (id: string, on: boolean) =>
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });

  return (
    <TabStack>
      <Panel
        icon={ShieldBan}
        tone="rose"
        title="访问规则"
        aside={
          <>
            {hasAllow ? <Badge variant="warning" size="sm">仅允许名单生效中</Badge> : null}
            {canWrite ? (
              <Button size="sm" onClick={() => setEditing("new")}>
                <Plus />
                新建规则
              </Button>
            ) : null}
          </>
        }
        bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0"
      >
        {selected.size > 0 && canWrite ? (
          <div className="flex min-w-0 flex-wrap items-center gap-2 border-t bg-muted/40 px-4 py-2 sm:px-5">
            <span className="text-xs text-muted-foreground">已选 {selected.size} 条</span>
            <Button size="sm" variant="outline" className="h-7" disabled={batch.isPending} onClick={() => run([...selected], "enable")}>
              <Power />
              启用
            </Button>
            <Button size="sm" variant="outline" className="h-7" disabled={batch.isPending} onClick={() => run([...selected], "disable")}>
              <PowerOff />
              停用
            </Button>
            <Button size="sm" variant="outline" className="h-7 text-destructive" disabled={batch.isPending} onClick={() => setConfirmDelete([...selected])}>
              <Trash2 />
              删除
            </Button>
          </div>
        ) : null}
        {rules.isLoading ? (
          <div className="space-y-2 border-t p-4">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
        ) : list.length === 0 ? (
          <div className="border-t p-4">
            <CardEmpty icon={ShieldBan} title="暂无访问规则" />
          </div>
        ) : (
          <div className="overflow-x-auto border-t">
            <Table>
              <TableHeader>
                <TableRow>
                  {canWrite ? (
                    <TableHead className="w-10 pl-4 sm:pl-5">
                      <Checkbox
                        checked={allSelected ? true : selected.size ? "indeterminate" : false}
                        onCheckedChange={(on) => setSelected(on ? new Set(list.map((r) => r.id)) : new Set())}
                        aria-label="全选"
                      />
                    </TableHead>
                  ) : null}
                  <TableHead>规则</TableHead>
                  <TableHead>匹配</TableHead>
                  <TableHead>动作</TableHead>
                  <TableHead className="text-right">优先级</TableHead>
                  <TableHead>到期</TableHead>
                  <TableHead className="text-right">24 小时命中</TableHead>
                  <TableHead>启用</TableHead>
                  <TableHead className="w-10" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {list.map((r) => (
                  <TableRow key={r.id} className={cn((!r.enabled || r.expired) && "text-muted-foreground")}>
                    {canWrite ? (
                      <TableCell className="pl-4 sm:pl-5">
                        <Checkbox checked={selected.has(r.id)} onCheckedChange={(on) => toggle(r.id, !!on)} aria-label="选择" />
                      </TableCell>
                    ) : null}
                    <TableCell className="max-w-[220px]">
                      <div className="truncate font-medium">{r.name}</div>
                      {r.reason ? <div className="truncate text-xs text-muted-foreground">{r.reason}</div> : null}
                    </TableCell>
                    <TableCell className="max-w-[320px]">
                      <TargetSummary rule={r} zoneName={(k) => zoneName.get(k) ?? k} />
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-1.5">
                        <GeoActionBadge action={r.action} />
                        {r.action === "block" ? <span className="text-xs text-muted-foreground">{modes.short(r.mode)}</span> : null}
                      </div>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{r.priority}</TableCell>
                    <TableCell className="text-xs whitespace-nowrap">
                      {r.expiresAt ? (
                        <span className={cn(r.expired && "text-destructive")} title={formatDateTimeMinute(r.expiresAt)}>
                          {r.expired ? "已过期" : formatRelative(r.expiresAt)}
                        </span>
                      ) : (
                        "长期"
                      )}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{r.hits24h.toLocaleString("zh-CN")}</TableCell>
                    <TableCell>
                      <Switch checked={r.enabled} disabled={!canWrite || batch.isPending} onCheckedChange={(on) => run([r.id], on ? "enable" : "disable")} aria-label="启用" />
                    </TableCell>
                    <TableCell>
                      <Button size="icon" variant="ghost" className="size-7" onClick={() => setEditing(r)} aria-label="编辑">
                        <Pencil className="size-3.5" />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </Panel>

      {editing ? (
        <RuleDialog
          key={editing === "new" ? "new" : editing.id}
          app={app}
          rule={editing === "new" ? null : editing}
          canWrite={canWrite}
          onClose={() => setEditing(null)}
        />
      ) : null}

      <AlertDialog open={!!confirmDelete} onOpenChange={(o) => !o && setConfirmDelete(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除 {confirmDelete?.length ?? 0} 条访问规则</AlertDialogTitle>
            <AlertDialogDescription>从草稿里删除，发布后生效。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction className="bg-destructive text-white hover:bg-destructive/90" onClick={() => confirmDelete && run(confirmDelete, "delete")}>
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </TabStack>
  );
}

function TargetSummary({ rule, zoneName }: { rule: GeoRuleInput; zoneName: (k: string) => string }) {
  const label = <Badge variant="outline" size="sm" className="shrink-0">{TARGET_LABEL[rule.target]}</Badge>;
  switch (rule.target) {
    case "region":
      return (
        <div className="flex min-w-0 flex-wrap items-center gap-1">
          {label}
          {(rule.regions ?? []).slice(0, 3).map((r) => (
            <RegionChip key={`${r.country}|${r.province}|${r.city}`} region={r} />
          ))}
          {(rule.regions?.length ?? 0) > 3 ? <span className="text-xs text-muted-foreground">等 {rule.regions!.length} 个</span> : null}
        </div>
      );
    case "asn":
      return <Line label={label} text={(rule.asns ?? []).map((a) => `AS${a}`).join("、")} mono />;
    case "isp":
      return <Line label={label} text={(rule.isps ?? []).join("、")} />;
    case "zone":
      return <Line label={label} text={(rule.zones ?? []).map(zoneName).join("、")} />;
  }
}

function Line({ label, text, mono }: { label: React.ReactNode; text: string; mono?: boolean }) {
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      {label}
      <span className={cn("truncate text-xs", mono && "font-mono")}>{text}</span>
    </div>
  );
}

const EXPIRY_PRESETS = [
  { value: "never", label: "长期" },
  { value: "1d", label: "1 天" },
  { value: "7d", label: "7 天" },
  { value: "30d", label: "30 天" },
  { value: "custom", label: "指定时间" },
] as const;
type Expiry = (typeof EXPIRY_PRESETS)[number]["value"];

function toLocalInput(iso?: string | null) {
  if (!iso) return "";
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

const EMPTY_RULE: GeoRuleInput = { name: "", target: "region", regions: [], action: "block", mode: "", reason: "", priority: 0, enabled: true, expiresAt: null };

function RuleDialog({ app, rule, canWrite, onClose }: { app?: number; rule: GeoRuleView | null; canWrite: boolean; onClose: () => void }) {
  const zones = useGeoZones();
  const modes = useBanModes();
  const save = useSaveGeoRule();
  const backtest = usePreviewGeo();
  const [form, setForm] = useState<GeoRuleInput>(() =>
    rule
      ? { name: rule.name, target: rule.target, regions: rule.regions ?? [], asns: rule.asns ?? [], isps: rule.isps ?? [], zones: rule.zones ?? [], action: rule.action, mode: rule.mode ?? "", reason: rule.reason ?? "", priority: rule.priority, enabled: rule.enabled, expiresAt: rule.expiresAt ?? null }
      : EMPTY_RULE
  );
  const [expiry, setExpiry] = useState<Expiry>(rule?.expiresAt ? "custom" : "never");
  const [custom, setCustom] = useState(toLocalInput(rule?.expiresAt));
  const [preview, setPreview] = useState<GeoPreview | null>(null);

  const set = <K extends keyof GeoRuleInput>(k: K, v: GeoRuleInput[K]) => {
    setForm((f) => ({ ...f, [k]: v }));
    setPreview(null);
  };

  // 到期时刻在提交时才算（预设是「从现在起」），渲染里不读时钟
  const resolveExpiry = () => {
    const day = 86400_000;
    switch (expiry) {
      case "never":
        return null;
      case "1d":
        return new Date(Date.now() + day).toISOString();
      case "7d":
        return new Date(Date.now() + 7 * day).toISOString();
      case "30d":
        return new Date(Date.now() + 30 * day).toISOString();
      case "custom":
        return custom ? new Date(custom).toISOString() : null;
    }
  };

  const values = (() => {
    switch (form.target) {
      case "region":
        return { regions: form.regions ?? [] };
      case "asn":
        return { asns: form.asns ?? [] };
      case "isp":
        return { isps: form.isps ?? [] };
      case "zone":
        return { zones: form.zones ?? [] };
    }
  })();
  const payload: GeoRuleInput = {
    name: form.name.trim(),
    target: form.target,
    ...values,
    action: form.action,
    mode: form.action === "block" ? form.mode || "" : "",
    reason: form.reason?.trim(),
    priority: form.priority,
    enabled: form.enabled,
    expiresAt: null,
  };
  const hasValues = Object.values(values)[0].length > 0;
  const valid = !!payload.name && hasValues && (expiry !== "custom" || !!custom);

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{rule ? "编辑访问规则" : "新建访问规则"}</DialogTitle>
        </DialogHeader>
        <div className="@container flex min-w-0 flex-col gap-4">
          <div className="grid min-w-0 gap-3 @xl:grid-cols-[1fr_auto]">
            <Field label="名称">
              <Input className="h-8" value={form.name} onChange={(e) => set("name", e.target.value)} placeholder="例如：只允许大陆与港澳" />
            </Field>
            <Field label="优先级（大的先判）">
              <NumberField className="w-28" value={form.priority} min={-1000} max={1000} onChange={(v) => set("priority", Math.round(v))} />
            </Field>
          </div>

          <Field label="匹配">
            <Segmented
              value={form.target}
              options={(Object.keys(TARGET_LABEL) as GeoTarget[]).map((t) => ({ value: t, label: TARGET_LABEL[t] }))}
              onChange={(t) => set("target", t)}
            />
          </Field>
          {form.target === "region" ? (
            <RegionPicker value={form.regions ?? []} onChange={(r) => set("regions", r)} />
          ) : form.target === "asn" ? (
            <ChipInput
              value={(form.asns ?? []).map(String)}
              onChange={(v) => set("asns", v.map((s) => Number(s.replace(/^AS/i, ""))).filter((n) => Number.isInteger(n) && n > 0))}
              normalize={(s) => s.replace(/^AS/i, "")}
              placeholder="ASN 号，回车添加，如 4134"
            />
          ) : form.target === "isp" ? (
            <ChipInput value={form.isps ?? []} onChange={(v) => set("isps", v)} mono={false} placeholder="运营商或机构名关键词，如 阿里、Amazon" />
          ) : (
            <div className="flex min-w-0 flex-wrap gap-1.5">
              {(zones.data ?? []).length === 0 ? (
                <span className="text-xs text-muted-foreground">暂无区域</span>
              ) : (
                (zones.data ?? []).map((z) => {
                  const on = (form.zones ?? []).includes(z.key);
                  return (
                    <button
                      key={z.key}
                      type="button"
                      onClick={() => set("zones", on ? (form.zones ?? []).filter((k) => k !== z.key) : [...(form.zones ?? []), z.key])}
                      className={cn("rounded-md border px-2 py-1 text-xs transition-colors", on ? "border-primary bg-primary/10 text-primary" : "hover:bg-muted")}
                    >
                      {z.name}
                    </button>
                  );
                })
              )}
            </div>
          )}

          <div className="flex min-w-0 flex-wrap items-end gap-3">
            <Field label="动作">
              <Segmented
                value={form.action}
                options={(Object.keys(ACTION_META) as GeoAction[]).map((a) => ({ value: a, label: ACTION_META[a].label }))}
                onChange={(a) => set("action", a)}
              />
            </Field>
            {form.action === "block" ? (
              <Field label="响应方式">
                <Select value={form.mode || "default"} onValueChange={(v) => set("mode", v === "default" ? "" : v)}>
                  <SelectTrigger size="sm" className="h-8 w-44">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="default">{modes.label("")}</SelectItem>
                    {modes.modes.map((m) => (
                      <SelectItem key={m.value} value={m.value}>
                        {m.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            ) : null}
          </div>
          {form.action === "allow" ? (
            <p className="text-xs text-amber-600 dark:text-amber-400">启用后，没命中任何放行规则的地址一律拦截</p>
          ) : null}

          <Field label="到期">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <Segmented value={expiry} options={EXPIRY_PRESETS} onChange={(v) => { setExpiry(v); setPreview(null); }} />
              {expiry === "custom" ? <Input type="datetime-local" className="h-8 w-52" value={custom} onChange={(e) => setCustom(e.target.value)} /> : null}
            </div>
          </Field>
          <Field label="原因（写进防火墙事件）">
            <Input className="h-8" value={form.reason ?? ""} onChange={(e) => set("reason", e.target.value)} />
          </Field>
          <div className="flex items-center gap-2">
            <Switch checked={form.enabled} onCheckedChange={(on) => set("enabled", on)} id="geo-rule-enabled" />
            <label htmlFor="geo-rule-enabled" className="text-sm">启用</label>
          </div>

          <section className="flex min-w-0 flex-col gap-3 rounded-xl border border-dashed p-3">
            <div className="flex items-center gap-2">
              <FlaskConical className="size-4 text-muted-foreground" />
              <span className="text-sm font-medium">近 30 天回测</span>
              <Button
                size="sm"
                variant="outline"
                className="ml-auto"
                disabled={!hasValues || backtest.isPending}
                onClick={() =>
                  backtest.mutate(
                    { rule: { ...payload, name: payload.name || "preview", expiresAt: null }, days: 30, appId: app },
                    { onSuccess: setPreview, onError: (e) => toast.error(errorText(e, "回测失败")) }
                  )
                }
              >
                {backtest.isPending ? <Loader2 className="animate-spin" /> : <FlaskConical />}
                估算命中
              </Button>
            </div>
            {preview ? <PreviewResult preview={preview} /> : null}
          </section>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            取消
          </Button>
          {canWrite ? (
            <Button
              disabled={!valid || save.isPending}
              onClick={() =>
                save.mutate(
                  { id: rule?.id, rule: { ...payload, expiresAt: resolveExpiry() } },
                  {
                    onSuccess: () => {
                      toast.success("已保存到草稿");
                      onClose();
                    },
                    onError: (e) => toast.error(errorText(e, "保存失败")),
                  }
                )
              }
            >
              {save.isPending ? <Loader2 className="animate-spin" /> : null}
              保存
            </Button>
          ) : null}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

