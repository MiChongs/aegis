"use client";

import { Archive, Gift, Inbox, Plus, Timer, Trash2, Users, Zap } from "lucide-react";
import { FieldGroup, NumberField, SectionCard, SwitchRow } from "@/components/apps/app-config-primitives";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  defaultShortApplyPolicy,
  defaultShortPolicy,
  NUMBER_LIMITS,
  type NumberAudience,
  type NumberProfile,
  type NumberRetention,
  type NumberShortApplyPolicy,
  type NumberShortPolicy
} from "@/lib/api/user-number";
import { audienceKey, AudienceSelect, ChipMultiSelect, nextAudience } from "./number-rule-shared";

/**
 * 设置视图里与号码规则配套的三张卡：短号、默认保留策略、档位方案。
 * 三者都挂在同一份设置草稿上，与规则一起整份保存（后端 usernumber.Settings.Validate 同一套边界）。
 */

const MAX_PROFILES = 20;
const MAX_SHORT_QUOTA = 100000;
const MAX_APPLY_HOLD_DAYS = 30;
const MAX_APPLY_REJECT_COOLDOWN = 720;

const toInt = (value: string) => {
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) ? parsed : 0;
};

/** 短号（1–4 位）：开放开关、开放位数、物品发放可发、各位数配额（0 不限） */
export function ShortPolicyCard({
  value,
  shortMax = NUMBER_LIMITS.shortMaxLength,
  audiences,
  disabled,
  onChange
}: {
  value?: NumberShortPolicy;
  shortMax?: number;
  audiences: NumberAudience[];
  disabled: boolean;
  onChange: (next: NumberShortPolicy) => void;
}) {
  const policy = value ?? defaultShortPolicy();
  const quotas = Array.from({ length: shortMax }, (_, i) => policy.quotas?.[i] ?? 0);
  const lengths = Array.from({ length: shortMax }, (_, i) => i + 1);
  const patch = (next: Partial<NumberShortPolicy>) => onChange({ ...policy, quotas, ...next });

  return (
    <SectionCard icon={<Zap className="size-4" />} title={`短号（1–${shortMax} 位）`}>
      <div className="space-y-4">
        <div className="grid gap-2 sm:grid-cols-2">
          <SwitchRow label="对用户开放" checked={policy.enabled} disabled={disabled} onChange={(enabled) => patch({ enabled })} />
          <SwitchRow
            label="物品发放可发短号"
            icon={<Gift className="size-3.5" />}
            checked={policy.grant}
            disabled={disabled}
            onChange={(grant) => patch({ grant })}
          />
        </div>
        <FieldGroup label="开放位数">
          <ChipMultiSelect
            options={lengths.map((length) => ({ value: length, label: `${length} 位` }))}
            value={policy.lengths ?? []}
            disabled={disabled || !policy.enabled}
            onChange={(next) => patch({ lengths: next })}
          />
        </FieldGroup>
        <FieldGroup label="配额" hint="0 不限">
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            {lengths.map((length, index) => (
              <NumberField
                key={length}
                label={`${length} 位`}
                unit="个"
                min={0}
                max={MAX_SHORT_QUOTA}
                value={String(quotas[index])}
                disabled={disabled}
                onChange={(raw) => {
                  const next = [...quotas];
                  next[index] = Math.max(0, toInt(raw));
                  patch({ quotas: next });
                }}
              />
            ))}
          </div>
        </FieldGroup>
        <ShortApplyFields
          value={policy.apply}
          lengths={lengths}
          audiences={audiences}
          disabled={disabled}
          onChange={(apply) => patch({ apply })}
        />
      </div>
    </SectionCard>
  );
}

/**
 * 短号申请：用户在号码页提交、管理员在意见反馈的「短号申请」页签里发放。与上面的「对用户开放」互相独立，
 * 只开申请时用户自选与摇号仍拿不到短号。「谁能申请」与号码规则同一套受众，不在受众里的人看不到申请入口。
 */
function ShortApplyFields({
  value,
  lengths,
  audiences,
  disabled,
  onChange
}: {
  value?: NumberShortApplyPolicy;
  lengths: number[];
  audiences: NumberAudience[];
  disabled: boolean;
  onChange: (next: NumberShortApplyPolicy) => void;
}) {
  const apply = value ?? defaultShortApplyPolicy();
  const patch = (next: Partial<NumberShortApplyPolicy>) => onChange({ ...apply, ...next });
  return (
    <div className="space-y-4 border-t pt-4">
      <SwitchRow
        label="开放短号申请"
        icon={<Inbox className="size-3.5" />}
        checked={apply.enabled}
        disabled={disabled}
        onChange={(enabled) => patch({ enabled })}
      />
      <FieldGroup label="谁能申请" hint="不在其中的用户看不到申请入口">
        <AudienceSelect
          audiences={audiences}
          value={{ audience: apply.audience ?? "all", tierId: apply.tierId }}
          used={[]}
          disabled={disabled || !apply.enabled}
          onChange={(next) => patch({ audience: next.audience, tierId: next.audience === "tier" ? next.tierId : undefined })}
        />
      </FieldGroup>
      <FieldGroup label="可申请的位数">
        <ChipMultiSelect
          options={lengths.map((length) => ({ value: length, label: `${length} 位` }))}
          value={apply.lengths ?? []}
          disabled={disabled || !apply.enabled}
          onChange={(next) => patch({ lengths: next })}
        />
      </FieldGroup>
      <div className="grid gap-3 sm:grid-cols-2">
        <NumberField
          label="号码锁定"
          unit="天"
          min={1}
          max={MAX_APPLY_HOLD_DAYS}
          value={String(apply.holdDays)}
          hint="到期没处理自动过期，号码放出"
          disabled={disabled || !apply.enabled}
          onChange={(raw) => patch({ holdDays: toInt(raw) })}
        />
        <NumberField
          label="未发放后再次申请"
          unit="小时"
          min={0}
          max={MAX_APPLY_REJECT_COOLDOWN}
          value={String(apply.rejectCooldownHours)}
          hint="0 不限"
          disabled={disabled || !apply.enabled}
          onChange={(raw) => patch({ rejectCooldownHours: Math.max(0, toInt(raw)) })}
        />
      </div>
    </div>
  );
}

/** 默认保留策略：失去规则资格后已持有的号码照常持有，或宽限期后收回（规则写「跟随应用默认」时用它） */
export function RetentionCard({
  value,
  disabled,
  onChange
}: {
  value?: NumberRetention;
  disabled: boolean;
  onChange: (next: NumberRetention) => void;
}) {
  const mode = value?.mode === "reclaim" ? "reclaim" : "keep";
  return (
    <SectionCard icon={<Archive className="size-4" />} title="默认保留策略">
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">失去资格后</Label>
          <Select
            value={mode}
            disabled={disabled}
            onValueChange={(next) => onChange(next === "reclaim" ? { mode: "reclaim", graceDays: value?.graceDays ?? 7 } : { mode: "keep" })}
          >
            <SelectTrigger size="sm" className="h-9 w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="keep" className="text-xs">
                照常持有
              </SelectItem>
              <SelectItem value="reclaim" className="text-xs">
                宽限期后收回
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        {mode === "reclaim" ? (
          <NumberField
            label="宽限期"
            unit="天"
            min={0}
            max={3650}
            value={String(value?.graceDays ?? 0)}
            hint="0 为下一轮巡检即收回"
            disabled={disabled}
            onChange={(raw) => onChange({ mode: "reclaim", graceDays: Math.max(0, toInt(raw)) })}
          />
        ) : null}
      </div>
    </SectionCard>
  );
}

/** 档位方案：按受众覆盖换号冷却，一个人命中多条时取最短的 */
export function ProfilesCard({
  value,
  audiences,
  fallbackDays,
  disabled,
  onChange
}: {
  value?: NumberProfile[] | null;
  audiences: NumberAudience[];
  fallbackDays: number;
  disabled: boolean;
  onChange: (next: NumberProfile[]) => void;
}) {
  const profiles = value ?? [];
  const used = profiles.map((p) => audienceKey(p.audience, p.tierId));
  const candidate = nextAudience(audiences, used);

  const update = (index: number, next: NumberProfile) => onChange(profiles.map((item, i) => (i === index ? next : item)));

  const add = () => {
    if (!candidate) return;
    onChange([
      ...profiles,
      { audience: candidate.audience, ...(candidate.audience === "tier" ? { tierId: candidate.tierId } : {}), cooldownDays: fallbackDays }
    ]);
  };

  return (
    <SectionCard
      icon={<Users className="size-4" />}
      title="档位方案"
      aside={
        disabled ? null : (
          <Button size="sm" variant="outline" className="h-8 gap-1.5" disabled={!candidate || profiles.length >= MAX_PROFILES} onClick={add}>
            <Plus className="size-3.5" />
            添加
          </Button>
        )
      }
    >
      {profiles.length === 0 ? (
        <p className="py-2 text-center text-xs text-muted-foreground">暂无方案，所有人冷却 {fallbackDays} 天</p>
      ) : (
        <div className="space-y-2">
          <div className="grid grid-cols-[minmax(0,1fr)_140px_32px] gap-2 px-1 text-[11px] text-muted-foreground">
            <span>受众</span>
            <span className="inline-flex items-center gap-1">
              <Timer className="size-3" />
              换号冷却（天）
            </span>
            <span />
          </div>
          {profiles.map((profile, index) => (
            <div key={`${audienceKey(profile.audience, profile.tierId)}-${index}`} className="grid grid-cols-[minmax(0,1fr)_140px_32px] items-center gap-2">
              <AudienceSelect
                audiences={audiences}
                value={profile}
                used={used}
                disabled={disabled}
                onChange={(next) => update(index, { audience: next.audience, ...(next.audience === "tier" ? { tierId: next.tierId } : {}), cooldownDays: profile.cooldownDays })}
              />
              <Input
                type="number"
                inputMode="numeric"
                min={0}
                max={365}
                value={String(profile.cooldownDays)}
                disabled={disabled}
                onChange={(event) => update(index, { ...profile, cooldownDays: Math.max(0, toInt(event.target.value)) })}
                className="h-8 font-mono text-xs tabular-nums"
              />
              <Button
                size="icon"
                variant="ghost"
                className="size-8 text-muted-foreground hover:text-destructive"
                disabled={disabled}
                aria-label="删除"
                onClick={() => onChange(profiles.filter((_, i) => i !== index))}
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          ))}
        </div>
      )}
    </SectionCard>
  );
}

/** 三张卡的边界校验，与 usernumber.Settings.Validate 一致 */
export function validatePolicy(s: {
  short?: NumberShortPolicy;
  profiles?: NumberProfile[] | null;
  retention?: NumberRetention;
}): string | null {
  if ((s.short?.quotas ?? []).some((q) => q > MAX_SHORT_QUOTA)) return `短号配额每个位数不超过 ${MAX_SHORT_QUOTA}`;
  const apply = s.short?.apply;
  if (apply) {
    if (apply.holdDays < 1 || apply.holdDays > MAX_APPLY_HOLD_DAYS) return `短号申请的锁定天数须在 1–${MAX_APPLY_HOLD_DAYS} 天之间`;
    if (apply.rejectCooldownHours < 0 || apply.rejectCooldownHours > MAX_APPLY_REJECT_COOLDOWN) {
      return `不发放后再次申请的间隔须在 0–${MAX_APPLY_REJECT_COOLDOWN} 小时之间`;
    }
    if (apply.enabled && (apply.lengths ?? []).length === 0) return "开放短号申请时至少要选一种位数";
    if (apply.audience === "tier" && !(apply.tierId && apply.tierId > 0)) return "短号申请限定「会员档位」时要选一个档位";
  }
  const profiles = s.profiles ?? [];
  if (profiles.length > MAX_PROFILES) return `档位方案最多 ${MAX_PROFILES} 条`;
  const seen = new Set<string>();
  for (const p of profiles) {
    if (p.audience === "tier" && !(p.tierId && p.tierId > 0)) return "档位方案「会员档位」要选一个档位";
    if (p.cooldownDays < 0 || p.cooldownDays > 365) return "档位方案的换号冷却须在 0–365 天之间";
    const key = audienceKey(p.audience, p.tierId);
    if (seen.has(key)) return "档位方案里同一类人只能有一条";
    seen.add(key);
  }
  if (s.retention?.mode === "reclaim" && ((s.retention.graceDays ?? 0) < 0 || (s.retention.graceDays ?? 0) > 3650)) {
    return "默认宽限期须在 0–3650 天之间";
  }
  return null;
}
