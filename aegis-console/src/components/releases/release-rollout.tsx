"use client";

import { useState } from "react";
import { ChevronsRight, Plus, ShieldAlert, Trash2 } from "lucide-react";
import type { Release, ReleaseRolloutPlan } from "@/lib/api/types";
import { formatRelative } from "@/lib/datetime";
import { useNow } from "@/components/firewall/bans/ban-format";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";
import { BPS_FULL, DATA_FONT, formatBps, formatHold, Segmented } from "./release-shared";

/**
 * 灰度的展示与编辑。
 *
 * RolloutRail 是发布中心的主视觉：有计划时一段一个阶段，当前段按停留时间推进；
 * 没有计划时是一条按比例填充的轨道。比例全部用万分位。
 */

const HOLD_OPTIONS = [0, 30, 60, 180, 360, 720, 1440, 2880, 4320, 10080];

export const PLAN_TEMPLATES: Array<{ key: string; label: string; stages: ReleaseRolloutPlan["stages"] }> = [
  { key: "steady", label: "稳妥 5 段", stages: [[100, 1440], [500, 1440], [2000, 1440], [5000, 1440], [10000, 0]] },
  { key: "fast", label: "快速 3 段", stages: [[500, 180], [3000, 360], [10000, 0]] },
  { key: "canary", label: "小流量验证", stages: [[10, 360], [100, 1440], [1000, 1440], [10000, 0]] },
  { key: "manual", label: "逐级手动", stages: [[500, 0], [2500, 0], [10000, 0]] }
].map((item) => ({ ...item, stages: (item.stages as number[][]).map(([bps, holdMinutes]) => ({ bps, holdMinutes })) }));

export const DEFAULT_GUARD: ReleaseRolloutPlan["guard"] = { enabled: false, minSamples: 50, maxFailurePct: 10, windowDays: 3 };

export function emptyPlan(): ReleaseRolloutPlan {
  return { enabled: false, stages: [], guard: { ...DEFAULT_GUARD } };
}

export function planError(plan: ReleaseRolloutPlan): string | null {
  if (plan.enabled) {
    if (!plan.stages.length) return "至少添加一个阶段";
    let last = 0;
    for (const [index, stage] of plan.stages.entries()) {
      if (stage.bps <= last || stage.bps > BPS_FULL) return `第 ${index + 1} 阶段的比例要大于前一阶段且不超过 100%`;
      last = stage.bps;
    }
  }
  if (plan.guard.enabled) {
    if (!(plan.guard.minSamples >= 1)) return "填写熔断的最低样本数";
    if (!(plan.guard.maxFailurePct > 0 && plan.guard.maxFailurePct < 100)) return "熔断的失败率要在 0 到 100 之间";
  }
  return null;
}

type RailRelease = Pick<
  Release,
  "rolloutBps" | "rolloutPlan" | "rolloutStage" | "rolloutStageAt" | "rolloutNextAt" | "effectiveStatus"
>;

export function RolloutRail({ release, compact, className }: { release: RailRelease; compact?: boolean; className?: string }) {
  const now = useNow();
  const plan = release.rolloutPlan;
  const live = release.effectiveStatus === "published";
  const tone = live ? "bg-emerald-500" : release.effectiveStatus === "paused" ? "bg-amber-500" : "bg-foreground/35";

  if (!plan?.enabled || !plan.stages.length) {
    return (
      <div className={cn("flex items-center gap-3", className)}>
        <div className={cn("flex-1 overflow-hidden rounded-full bg-muted", compact ? "h-1.5" : "h-2.5")}>
          <div className={cn("h-full rounded-full", tone)} style={{ width: `${Math.max(release.rolloutBps / 100, release.rolloutBps ? 1.5 : 0)}%` }} />
        </div>
        <span className={cn("shrink-0 text-right", DATA_FONT, compact ? "w-12 text-xs" : "text-sm font-medium")}>{formatBps(release.rolloutBps)}</span>
      </div>
    );
  }

  const started = Boolean(release.rolloutStageAt);
  const from = release.rolloutStageAt ? Date.parse(release.rolloutStageAt) : 0;
  const to = release.rolloutNextAt ? Date.parse(release.rolloutNextAt) : 0;
  const progress = to > from ? Math.min(1, Math.max(0.04, (now - from) / (to - from))) : 1;

  const stages = (
    <ol className={cn("flex gap-1", compact ? "min-w-0 flex-1" : className)} aria-label="放量阶段">
      {plan.stages.map((stage, index) => {
        const current = started && index === release.rolloutStage;
        const done = started && index < release.rolloutStage;
        return (
          <li key={index} className="min-w-0 flex-1" aria-current={current ? "step" : undefined}>
            <div className={cn("overflow-hidden rounded-[3px] bg-muted", compact ? "h-1.5" : "h-2.5")}>
              <div className={cn("h-full rounded-[3px]", done || current ? tone : "bg-transparent")} style={{ width: done ? "100%" : current ? `${progress * 100}%` : 0 }} />
            </div>
            {compact ? null : (
              <div className="mt-2 space-y-0.5 text-xs">
                <div className={cn(DATA_FONT, current ? "font-semibold text-foreground" : "text-muted-foreground")}>{formatBps(stage.bps)}</div>
                <div className="truncate text-muted-foreground">
                  {done
                    ? "已完成"
                    : current && release.rolloutNextAt
                      ? formatRelative(release.rolloutNextAt, "", now)
                      : index === plan.stages.length - 1
                        ? "完成"
                        : formatHold(stage.holdMinutes)}
                </div>
              </div>
            )}
          </li>
        );
      })}
    </ol>
  );
  if (!compact) return stages;
  return (
    <div className={cn("flex items-center gap-3", className)}>
      {stages}
      <span className={cn("w-12 shrink-0 text-right text-xs", DATA_FONT)}>{formatBps(release.rolloutBps)}</span>
    </div>
  );
}

/** 比例输入：滑杆按常用档位走，输入框可填两位小数 */
export function BpsInput({ value, onChange, disabled, label = "灰度比例" }: { value: number; onChange: (bps: number) => void; disabled?: boolean; label?: string }) {
  const [text, setText] = useState<string | null>(null);
  const stops = [0, 10, 50, 100, 200, 500, 1000, 1500, 2000, 3000, 4000, 5000, 6000, 7000, 8000, 9000, 10000];
  let nearest = 0;
  stops.forEach((stop, index) => {
    if (Math.abs(stop - value) < Math.abs(stops[nearest] - value)) nearest = index;
  });
  const commit = () => {
    if (text !== null) {
      const pct = Number(text);
      if (text.trim() && Number.isFinite(pct)) onChange(Math.round(Math.min(100, Math.max(0, pct)) * 100));
    }
    setText(null);
  };
  return (
    <div className="flex items-center gap-4">
      <Slider
        aria-label={label}
        disabled={disabled}
        min={0}
        max={stops.length - 1}
        step={1}
        value={[nearest]}
        onValueChange={([index]) => onChange(stops[index])}
      />
      <div className="relative w-24 shrink-0">
        <Input
          aria-label={label}
          disabled={disabled}
          inputMode="decimal"
          className={cn("h-9 pr-7 text-right", DATA_FONT)}
          value={text ?? String(value / 100)}
          onChange={(event) => setText(event.target.value.replace(/[^\d.]/g, ""))}
          onBlur={commit}
          onKeyDown={(event) => event.key === "Enter" && commit()}
        />
        <span className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">%</span>
      </div>
    </div>
  );
}

export function RolloutPlanEditor({
  plan,
  bps,
  onPlan,
  onBps
}: {
  plan: ReleaseRolloutPlan;
  bps: number;
  onPlan: (plan: ReleaseRolloutPlan) => void;
  onBps: (bps: number) => void;
}) {
  const setStage = (index: number, patch: Partial<ReleaseRolloutPlan["stages"][number]>) =>
    onPlan({ ...plan, stages: plan.stages.map((stage, i) => (i === index ? { ...stage, ...patch } : stage)) });
  const mode = plan.enabled ? "plan" : "manual";

  return (
    <div className="space-y-5">
      <Segmented
        label="放量方式"
        value={mode}
        onChange={(next) => {
          if (next === mode) return;
          onPlan({ ...plan, enabled: next === "plan", stages: plan.stages.length ? plan.stages : PLAN_TEMPLATES[0].stages });
        }}
        options={[
          { value: "manual", label: "固定比例" },
          { value: "plan", label: "分阶段放量" }
        ]}
      />

      {plan.enabled ? (
        <div className="space-y-3">
          <div className="flex flex-wrap gap-1.5">
            {PLAN_TEMPLATES.map((template) => (
              <Button key={template.key} type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onPlan({ ...plan, stages: template.stages })}>
                {template.label}
              </Button>
            ))}
          </div>
          <PlanStairs stages={plan.stages} />
          <ol className="divide-y rounded-lg border">
            {plan.stages.map((stage, index) => (
              <li key={index} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2">
                <span className={cn("w-5 text-xs text-muted-foreground", DATA_FONT)}>{index + 1}</span>
                <StagePercent value={stage.bps} onChange={(value) => setStage(index, { bps: value })} />
                {index === plan.stages.length - 1 ? (
                  <span className="text-xs text-muted-foreground">最后阶段</span>
                ) : (
                  <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    停留
                    <Select value={String(stage.holdMinutes)} onValueChange={(value) => setStage(index, { holdMinutes: Number(value) })}>
                      <SelectTrigger size="sm" className="h-8 w-32 text-xs text-foreground" aria-label="停留时间">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {[...new Set([...HOLD_OPTIONS, stage.holdMinutes])]
                          .sort((a, b) => a - b)
                          .map((minutes) => (
                            <SelectItem key={minutes} value={String(minutes)}>
                              {minutes ? formatHold(minutes) : "手动推进"}
                            </SelectItem>
                          ))}
                      </SelectContent>
                    </Select>
                  </div>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="ml-auto size-8 text-muted-foreground"
                  aria-label={`删除第 ${index + 1} 阶段`}
                  disabled={plan.stages.length <= 1}
                  onClick={() => onPlan({ ...plan, stages: plan.stages.filter((_, i) => i !== index) })}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </li>
            ))}
          </ol>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-8 text-xs"
            disabled={plan.stages.length >= 20}
            onClick={() => {
              const last = plan.stages.at(-1);
              const before = plan.stages.at(-2)?.bps ?? 0;
              // 末段已是全量时插在它前面，其余情况接在后面
              const stages = !last
                ? [{ bps: 1000, holdMinutes: 1440 }]
                : last.bps >= BPS_FULL
                  ? [...plan.stages.slice(0, -1), { bps: Math.max(before + 1, Math.round((before + BPS_FULL) / 2)), holdMinutes: 1440 }, last]
                  : [...plan.stages.slice(0, -1), { ...last, holdMinutes: last.holdMinutes || 1440 }, { bps: BPS_FULL, holdMinutes: 0 }];
              onPlan({ ...plan, stages });
            }}
          >
            <Plus className="size-3.5" />
            添加阶段
          </Button>
        </div>
      ) : (
        <BpsInput value={bps} onChange={onBps} />
      )}

      <div className="rounded-lg border">
        <label className="flex items-center gap-2.5 px-3 py-2.5 text-sm">
          <ShieldAlert className="size-4 text-muted-foreground" />
          失败率过高时自动暂停
          <Switch className="ml-auto" checked={plan.guard.enabled} onCheckedChange={(enabled) => onPlan({ ...plan, guard: { ...plan.guard, enabled } })} />
        </label>
        {plan.guard.enabled ? (
          <div className="grid gap-3 border-t px-3 py-3 sm:grid-cols-3">
            <GuardField label="失败率高于（%）" value={plan.guard.maxFailurePct} decimal onChange={(maxFailurePct) => onPlan({ ...plan, guard: { ...plan.guard, maxFailurePct } })} />
            <GuardField label="最低样本数" value={plan.guard.minSamples} onChange={(minSamples) => onPlan({ ...plan, guard: { ...plan.guard, minSamples } })} />
            <div className="space-y-1.5 text-xs text-muted-foreground">
              统计窗口
              <Select value={String(plan.guard.windowDays)} onValueChange={(value) => onPlan({ ...plan, guard: { ...plan.guard, windowDays: Number(value) } })}>
                <SelectTrigger className="h-9 w-full text-foreground" aria-label="统计窗口">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {[...new Set([1, 3, 7, 14, plan.guard.windowDays])].sort((a, b) => a - b).map((days) => (
                    <SelectItem key={days} value={String(days)}>近 {days} 天</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  );
}

/** 阶梯示意：横向一段一阶，高度是比例（开方，让小流量阶段看得见） */
function PlanStairs({ stages }: { stages: ReleaseRolloutPlan["stages"] }) {
  const total = stages.slice(0, -1).reduce((sum, stage) => sum + stage.holdMinutes, 0);
  const manual = stages.slice(0, -1).some((stage) => stage.holdMinutes <= 0);
  return (
    <div className="rounded-lg bg-muted/40 p-3">
      <div className="flex h-24 items-end gap-0.5">
        {stages.map((stage, index) => (
          <div key={index} className="flex h-full min-w-0 flex-1 flex-col justify-end gap-1">
            <span className={cn("truncate text-center text-[11px] text-muted-foreground", DATA_FONT)}>{formatBps(stage.bps)}</span>
            <div className="rounded-t bg-emerald-500/80" style={{ height: `${Math.max(3, Math.sqrt(Math.min(stage.bps, BPS_FULL) / BPS_FULL) * 72)}px` }} />
          </div>
        ))}
      </div>
      <p className="mt-2 flex items-center gap-1 text-xs text-muted-foreground">
        <ChevronsRight className="size-3.5" />
        {manual ? "含手动推进的阶段" : `${formatHold(total)}后进入最后阶段`}
      </p>
    </div>
  );
}

function StagePercent({ value, onChange }: { value: number; onChange: (bps: number) => void }) {
  const [text, setText] = useState<string | null>(null);
  return (
    <div className="relative w-24">
      <Input
        aria-label="阶段比例"
        inputMode="decimal"
        className={cn("h-8 pr-7 text-right text-sm", DATA_FONT)}
        value={text ?? String(value / 100)}
        onChange={(event) => {
          const next = event.target.value.replace(/[^\d.]/g, "");
          setText(next);
          if (next && Number.isFinite(Number(next))) onChange(Math.round(Math.min(100, Number(next)) * 100));
        }}
        onBlur={() => setText(null)}
      />
      <span className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">%</span>
    </div>
  );
}

function GuardField({ label, value, decimal, onChange }: { label: string; value: number; decimal?: boolean; onChange: (value: number) => void }) {
  const [text, setText] = useState<string | null>(null);
  return (
    <label className="space-y-1.5 text-xs text-muted-foreground">
      {label}
      <Input
        inputMode={decimal ? "decimal" : "numeric"}
        className={cn("h-9 text-foreground", DATA_FONT)}
        value={text ?? String(value)}
        onChange={(event) => {
          const next = event.target.value.replace(decimal ? /[^\d.]/g : /\D/g, "");
          setText(next);
          if (Number.isFinite(Number(next))) onChange(Number(next));
        }}
        onBlur={() => setText(null)}
      />
    </label>
  );
}
