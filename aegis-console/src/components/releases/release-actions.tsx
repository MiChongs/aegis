"use client";

import { useState, type ReactNode } from "react";
import { CalendarClock, Copy, FastForward, Loader2, Pause, Play, Rocket, SlidersHorizontal, Trash2, Undo2, type LucideIcon } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import type { Release } from "@/lib/api/types";
import { toLocalInputValue } from "@/lib/datetime";
import {
  useAdvanceReleaseMutation,
  useBulkReleasesMutation,
  useDeleteReleaseMutation,
  useDuplicateReleaseMutation,
  usePublishReleaseMutation,
  useReleaseRolloutMutation,
  useReleaseRolloutPlanMutation,
  useTransitionReleaseMutation
} from "@/lib/release-hooks";
import { cn } from "@/lib/utils";
import { ReleaseChecklistView } from "./release-checklist";
import { emptyPlan, planError, RolloutPlanEditor } from "./release-rollout";
import { DATA_FONT, errorText, formatBps, localInputToIso, RELEASE_PERMISSIONS, RELEASE_PLATFORMS, Segmented } from "./release-shared";

export type ReleaseActionKind = "publish" | "rollout" | "advance" | "pause" | "resume" | "revoke" | "duplicate" | "delete";
export type BulkAction = "publish" | "pause" | "resume" | "revoke";

export const RELEASE_ACTIONS: Record<ReleaseActionKind, { label: string; icon: LucideIcon; danger?: boolean }> = {
  publish: { label: "发布", icon: Rocket },
  rollout: { label: "调整放量", icon: SlidersHorizontal },
  advance: { label: "进入下一阶段", icon: FastForward },
  pause: { label: "暂停", icon: Pause },
  resume: { label: "恢复下发", icon: Play },
  duplicate: { label: "复制版本", icon: Copy },
  revoke: { label: "撤回", icon: Undo2, danger: true },
  delete: { label: "删除", icon: Trash2, danger: true }
};

/** 此刻能做的动作，规则与后端各接口的前置状态一致 */
export function availableActions(release: Release, can: (permission: string) => boolean): ReleaseActionKind[] {
  const status = release.effectiveStatus;
  const out: ReleaseActionKind[] = [];
  if (can(RELEASE_PERMISSIONS.publish)) {
    if (["draft", "revoked", "scheduled"].includes(status) && (release.assets.length > 0 || release.platform === "web")) out.push("publish");
    if (status === "paused") out.push("resume");
    if (status !== "revoked") out.push("rollout");
    const plan = release.rolloutPlan;
    if (status === "published" && plan?.enabled && release.rolloutStage < plan.stages.length - 1) out.push("advance");
    if (status === "published" || status === "scheduled") out.push("pause");
  }
  if (can(RELEASE_PERMISSIONS.write)) out.push("duplicate");
  if (can(RELEASE_PERMISSIONS.publish) && !["revoked", "draft"].includes(status)) out.push("revoke");
  if (can(RELEASE_PERMISSIONS.delete) && status !== "published") out.push("delete");
  return out;
}

type Pending = { kind: ReleaseActionKind; release: Release; seq: number };

/** 版本动作与它们的弹窗。列表、工作区共用，页面里挂一次 [dialogs]。 */
export function useReleaseActions(appKey: string, options: { onDuplicated?: (release: Release) => void; onDeleted?: () => void } = {}) {
  const [pending, setPending] = useState<Pending | null>(null);
  const transition = useTransitionReleaseMutation(appKey);
  const run = (kind: ReleaseActionKind, release: Release) => {
    if (kind !== "resume") return setPending((current) => ({ kind, release, seq: (current?.seq ?? 0) + 1 }));
    transition.mutate(
      { releaseId: release.id, action: "resume" },
      { onSuccess: () => toast.success(`${release.version} 已恢复下发`), onError: (error) => toast.error(errorText(error, "恢复失败")) }
    );
  };
  const close = () => setPending(null);
  const props = pending ? { appKey, release: pending.release, onClose: close } : null;
  const dialogs = !pending || !props ? null : (
    <div key={pending.seq} className="contents">
      {pending.kind === "publish" ? <PublishDialog {...props} /> : null}
      {pending.kind === "rollout" ? <RolloutDialog {...props} /> : null}
      {pending.kind === "advance" ? <AdvanceDialog {...props} /> : null}
      {pending.kind === "pause" || pending.kind === "revoke" ? <TransitionDialog {...props} action={pending.kind} /> : null}
      {pending.kind === "duplicate" ? <DuplicateDialog {...props} onDone={options.onDuplicated} /> : null}
      {pending.kind === "delete" ? <DeleteDialog {...props} onDone={options.onDeleted} /> : null}
    </div>
  );
  return { run, dialogs };
}

type DialogProps = { appKey: string; release: Release; onClose: () => void };

function Shell({
  title,
  description,
  onClose,
  wide,
  children,
  submit,
  busy,
  disabled,
  danger,
  onSubmit
}: {
  title: ReactNode;
  description?: string;
  onClose: () => void;
  wide?: boolean;
  children?: ReactNode;
  submit: string;
  busy?: boolean;
  disabled?: boolean;
  danger?: boolean;
  onSubmit: () => void;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className={cn("max-h-[90vh] overflow-y-auto", wide ? "sm:max-w-2xl" : "sm:max-w-md")} {...(description ? {} : { "aria-describedby": undefined })}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description ? <DialogDescription>{description}</DialogDescription> : null}
        </DialogHeader>
        {children}
        <DialogFooter>
          <Button variant="outline" size="sm" disabled={busy} onClick={onClose}>
            取消
          </Button>
          <Button size="sm" variant={danger ? "destructive" : "default"} disabled={busy || disabled} onClick={onSubmit}>
            {busy ? <Loader2 className="size-3.5 animate-spin" /> : null}
            {submit}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function PublishDialog({ appKey, release, onClose }: DialogProps) {
  const publish = usePublishReleaseMutation(appKey);
  const [mode, setMode] = useState<"now" | "later">(release.effectiveStatus === "scheduled" ? "later" : "now");
  const [at, setAt] = useState(toLocalInputValue(release.publishAt));
  const submit = async () => {
    const publishAt = mode === "later" ? localInputToIso(at) : null;
    if (mode === "later" && (!publishAt || Date.parse(publishAt) <= Date.now())) return toast.error("选择一个将来的时间");
    try {
      await publish.mutateAsync({ releaseId: release.id, publishAt });
      toast.success(publishAt ? `${release.version} 已预约发布` : `${release.version} 已发布`);
      onClose();
    } catch (error) {
      toast.error(errorText(error, "发布失败"));
    }
  };
  const first = release.rolloutPlan?.enabled ? release.rolloutPlan.stages[0]?.bps : release.rolloutBps;
  return (
    <Shell title={<>发布 <span className={DATA_FONT}>{release.version}</span></>} onClose={onClose} busy={publish.isPending} submit={mode === "later" ? "预约发布" : "立即发布"} onSubmit={() => void submit()}>
      <div className="space-y-4">
        <Segmented
          label="发布方式"
          className="flex w-full"
          value={mode}
          onChange={setMode}
          options={[
            { value: "now", label: <><Rocket className="size-3.5" />立即发布</> },
            { value: "later", label: <><CalendarClock className="size-3.5" />定时发布</> }
          ]}
        />
        {mode === "later" ? <Input type="datetime-local" aria-label="发布时间" value={at} onChange={(event) => setAt(event.target.value)} /> : null}
        <div className="flex items-center justify-between rounded-lg bg-muted px-3 py-2 text-sm">
          <span className="text-muted-foreground">{release.rolloutPlan?.enabled ? "首阶段" : "灰度比例"}</span>
          <span className={cn("font-medium", DATA_FONT)}>{formatBps(first)}</span>
        </div>
        <div className="rounded-lg border p-3">
          <ReleaseChecklistView appKey={appKey} releaseId={release.id} />
        </div>
      </div>
    </Shell>
  );
}

function RolloutDialog({ appKey, release, onClose }: DialogProps) {
  const savePlan = useReleaseRolloutPlanMutation(appKey);
  const saveBps = useReleaseRolloutMutation(appKey);
  const [plan, setPlan] = useState(release.rolloutPlan ?? emptyPlan());
  const [bps, setBps] = useState(release.rolloutBps);
  const planChanged = JSON.stringify(plan) !== JSON.stringify(release.rolloutPlan ?? emptyPlan());
  const bpsChanged = !plan.enabled && bps !== release.rolloutBps;
  const submit = async () => {
    const issue = planError(plan);
    if (issue) return toast.error(issue);
    try {
      if (planChanged) await savePlan.mutateAsync({ releaseId: release.id, plan });
      if (bpsChanged) await saveBps.mutateAsync({ releaseId: release.id, rolloutBps: bps });
      toast.success("放量已更新");
      onClose();
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
    }
  };
  return (
    <Shell wide title={<>放量 <span className={DATA_FONT}>{release.version}</span></>} onClose={onClose} busy={savePlan.isPending || saveBps.isPending} disabled={!planChanged && !bpsChanged} submit="保存" onSubmit={() => void submit()}>
      <RolloutPlanEditor plan={plan} bps={bps} onPlan={setPlan} onBps={setBps} />
    </Shell>
  );
}

function AdvanceDialog({ appKey, release, onClose }: DialogProps) {
  const advance = useAdvanceReleaseMutation(appKey);
  const next = release.rolloutPlan?.stages[release.rolloutStage + 1];
  return (
    <Shell
      title="进入下一阶段"
      description={`灰度比例从 ${formatBps(release.rolloutBps)} 提高到 ${formatBps(next?.bps)}。`}
      onClose={onClose}
      busy={advance.isPending}
      submit="确认"
      onSubmit={() =>
        advance.mutate(release.id, {
          onSuccess: () => {
            toast.success(`已放量到 ${formatBps(next?.bps)}`);
            onClose();
          },
          onError: (error) => toast.error(errorText(error, "操作失败"))
        })
      }
    />
  );
}

const TRANSITIONS = {
  pause: { title: "暂停", done: "已暂停", description: "客户端将不再收到这个版本。" },
  revoke: { title: "撤回", done: "已撤回", description: "客户端将不再收到这个版本，已安装的不受影响。" }
};

function TransitionDialog({ appKey, release, action, onClose }: DialogProps & { action: "pause" | "revoke" }) {
  const transition = useTransitionReleaseMutation(appKey);
  const [reason, setReason] = useState("");
  const copy = TRANSITIONS[action];
  return (
    <Shell
      title={<>{copy.title} <span className={DATA_FONT}>{release.version}</span></>}
      description={copy.description}
      danger={action === "revoke"}
      onClose={onClose}
      busy={transition.isPending}
      submit={copy.title}
      onSubmit={() =>
        transition.mutate(
          { releaseId: release.id, action, reason: reason.trim() || undefined },
          {
            onSuccess: () => {
              toast.success(`${release.version} ${copy.done}`);
              onClose();
            },
            onError: (error) => toast.error(errorText(error, "操作失败"))
          }
        )
      }
    >
      <Textarea aria-label="原因" placeholder="原因（选填）" maxLength={200} rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
    </Shell>
  );
}

function DuplicateDialog({ appKey, release, onClose, onDone }: DialogProps & { onDone?: (release: Release) => void }) {
  const duplicate = useDuplicateReleaseMutation(appKey);
  const [version, setVersion] = useState(release.version);
  const [code, setCode] = useState(String(release.versionCode + 1));
  const [platform, setPlatform] = useState(release.platform);
  const valid = version.trim() && Number(code) > 0;
  return (
    <Shell
      title="复制为新草稿"
      description="安装包不会一起复制。"
      onClose={onClose}
      busy={duplicate.isPending}
      disabled={!valid}
      submit="复制"
      onSubmit={() =>
        duplicate.mutate(
          { releaseId: release.id, version: version.trim(), versionCode: Number(code), platform },
          {
            onSuccess: (created) => {
              toast.success("已复制为草稿");
              onClose();
              onDone?.(created);
            },
            onError: (error) => toast.error(errorText(error, "复制失败"))
          }
        )
      }
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="duplicate-version">版本名</Label>
          <Input id="duplicate-version" value={version} onChange={(event) => setVersion(event.target.value)} />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="duplicate-code">版本码</Label>
          <Input id="duplicate-code" className={DATA_FONT} inputMode="numeric" value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))} />
        </div>
        <div className="space-y-1.5 sm:col-span-2">
          <Label>平台</Label>
          <Select value={platform} onValueChange={setPlatform}>
            <SelectTrigger className="w-full" aria-label="平台">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RELEASE_PLATFORMS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
    </Shell>
  );
}

function DeleteDialog({ appKey, release, onClose, onDone }: DialogProps & { onDone?: () => void }) {
  const remove = useDeleteReleaseMutation(appKey);
  return (
    <Shell
      danger
      title={<>删除 <span className={DATA_FONT}>{release.version}</span></>}
      description="版本与它的统计会被永久删除。"
      onClose={onClose}
      busy={remove.isPending}
      submit="删除"
      onSubmit={() =>
        remove.mutate(release.id, {
          onSuccess: () => {
            toast.success(`${release.version} 已删除`);
            onClose();
            onDone?.();
          },
          onError: (error) => toast.error(errorText(error, "删除失败"))
        })
      }
    />
  );
}

export function BulkDialog({ appKey, action, releases, onClose, onDone }: { appKey: string; action: BulkAction; releases: Release[]; onClose: () => void; onDone: () => void }) {
  const bulk = useBulkReleasesMutation(appKey);
  const [reason, setReason] = useState("");
  const [failed, setFailed] = useState<Array<{ id: number; message?: string }>>([]);
  const name = (id: number) => releases.find((item) => item.id === id)?.version ?? `#${id}`;
  const submit = async () => {
    try {
      const results = await bulk.mutateAsync({ ids: releases.map((item) => item.id), action, reason: reason.trim() || undefined });
      const errors = results.filter((item) => !item.ok);
      const ok = results.length - errors.length;
      if (ok) toast.success(`${RELEASE_ACTIONS[action].label}：${ok} 个成功`);
      if (!errors.length) {
        onDone();
        onClose();
      } else setFailed(errors);
    } catch (error) {
      toast.error(errorText(error, "操作失败"));
    }
  };
  const finished = failed.length > 0;
  return (
    <Shell
      title={`${RELEASE_ACTIONS[action].label} ${releases.length} 个版本`}
      danger={action === "revoke"}
      onClose={() => {
        if (finished) onDone();
        onClose();
      }}
      busy={bulk.isPending}
      submit={finished ? "完成" : RELEASE_ACTIONS[action].label}
      onSubmit={() => {
        if (!finished) return void submit();
        onDone();
        onClose();
      }}
    >
      {finished ? (
        <ul className="divide-y rounded-lg border text-sm">
          {failed.map((item) => (
            <li key={item.id} className="flex gap-3 px-3 py-2">
              <span className={cn("shrink-0 font-medium", DATA_FONT)}>{name(item.id)}</span>
              <span className="text-destructive">{item.message}</span>
            </li>
          ))}
        </ul>
      ) : (
        <div className="space-y-3">
          <div className="flex flex-wrap gap-1.5">
            {releases.map((item) => (
              <span key={item.id} className={cn("rounded-md bg-muted px-2 py-1 text-xs", DATA_FONT)}>
                {item.version}
              </span>
            ))}
          </div>
          {action === "pause" || action === "revoke" ? (
            <Textarea aria-label="原因" placeholder="原因（选填）" maxLength={200} rows={2} value={reason} onChange={(event) => setReason(event.target.value)} />
          ) : null}
        </div>
      )}
    </Shell>
  );
}
