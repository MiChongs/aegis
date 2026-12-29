"use client";

import { useMemo, useState, type ReactNode } from "react";
import Link from "next/link";
import { ArrowDown, ArrowUp, ArrowUpRight, Crown, ListOrdered, Plus, Save, Trash2 } from "lucide-react";
import { notify } from "@/lib/notify";
import { feedbackDeskHref } from "@/lib/feedback-routing";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAdminVipTiersQuery } from "@/lib/vip-hooks";
import { useSaveTicketQueuePolicyMutation, useTicketQueuePolicyQuery } from "@/lib/ticket-queue-hooks";
import type { TicketQueueMode, TicketQueuePolicy } from "@/lib/api/ticket-queue";
import type { TicketKind, TicketPriority } from "@/lib/api/tickets";
import type { VipTier } from "@/lib/api/vip";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { KIND_LABEL, PRIORITY_LABEL, formatDateTime } from "../ticket-shared";
import {
  Field,
  ListSkeleton,
  PRIORITIES,
  PRIORITY_TONE,
  SectionEmpty,
  SectionError,
  SectionHeader,
  SwitchRow,
  reportError
} from "./settings-shared";

// 排队：按应用配置的处理顺序（后端 docs/ticket-queue.md，接口在 lib/api/ticket-queue.ts）。
//
// 数据流与「反馈奖励」一致：读策略 → 以 updatedAt 为 key 播种本地表单 → 保存后用返回值写回缓存，
// key 变了表单就按服务端结果重新播种（服务端会整理字段，比如空通道名回落成「普通通道」）。
// 会员通道的档位取该应用现有的会员档位（/apps/:appkey/vip/tiers），顺序即档位高低，严格分级按它排；
// 同一档位只能配一个通道，选过的不再出现在「添加」菜单里。
// 数值边界与后端 NormalizeQueuePolicy 一致，前端先校验一遍给就近提示，最终以后端为准。
// 改策略要该应用的「工单配置」权限，能不能保存以后端为准。

const LABEL_MAX = 24;
const NOTICE_MAX = 200;
const BOOST_MAX = 60 * 24 * 30;
const CAPACITY_MAX = 500;
const LENGTH_MAX = 1_000_000;
const QUEUE_KINDS: TicketKind[] = ["feedback", "ticket"];

const MODES: { value: TicketQueueMode; label: string; hint: string }[] = [
  { value: "weighted", label: "提前量", hint: "会员当作提前 N 分钟提交，普通用户等够久也能排到。" },
  { value: "strict", label: "严格分级", hint: "高档位永远优先，同档位先到先得。" }
];

type LevelRow = { tierId: number; label: string; boost: string; tierName?: string };

type QueueDraft = {
  enabled: boolean;
  kinds: TicketKind[];
  mode: TicketQueueMode;
  levels: LevelRow[];
  baseLabel: string;
  priorityBoost: Record<TicketPriority, string>;
  autoDispatch: boolean;
  agentCapacity: string;
  maxLength: string;
  showPosition: boolean;
  showEstimate: boolean;
  notice: string;
};

const toNumber = (value: string) => (value.trim() === "" ? 0 : Number(value));
const digitsOnly = (value: string) => value.replace(/[^\d]/g, "");
const runeLength = (value: string) => Array.from(value.trim()).length;

function formFromPolicy(policy: TicketQueuePolicy): QueueDraft {
  const boost = policy.priorityBoost ?? {};
  return {
    enabled: policy.enabled,
    kinds: policy.kinds?.length ? policy.kinds : ["feedback"],
    mode: policy.mode === "strict" ? "strict" : "weighted",
    levels: (policy.levels ?? []).map((level) => ({
      tierId: level.tierId,
      label: level.label ?? "",
      boost: level.boostMinutes ? String(level.boostMinutes) : "",
      tierName: level.tierName
    })),
    baseLabel: policy.baseLabel ?? "",
    priorityBoost: {
      urgent: boost.urgent ? String(boost.urgent) : "",
      high: boost.high ? String(boost.high) : "",
      normal: boost.normal ? String(boost.normal) : "",
      low: boost.low ? String(boost.low) : ""
    },
    autoDispatch: policy.autoDispatch,
    agentCapacity: policy.agentCapacity ? String(policy.agentCapacity) : "",
    maxLength: policy.maxLength ? String(policy.maxLength) : "",
    showPosition: policy.showPosition,
    showEstimate: policy.showEstimate,
    notice: policy.notice ?? ""
  };
}

function validate(form: QueueDraft): string {
  if (form.enabled && form.kinds.length === 0) return "开启排队时至少选择一种类型";
  for (const level of form.levels) {
    if (runeLength(level.label) > LABEL_MAX) return `通道名不能超过 ${LABEL_MAX} 字`;
    if (toNumber(level.boost) > BOOST_MAX) return `提前量不能超过 ${BOOST_MAX} 分钟`;
  }
  if (runeLength(form.baseLabel) > LABEL_MAX) return `通道名不能超过 ${LABEL_MAX} 字`;
  for (const priority of PRIORITIES) {
    if (toNumber(form.priorityBoost[priority]) > BOOST_MAX) return `提前量不能超过 ${BOOST_MAX} 分钟`;
  }
  if (toNumber(form.agentCapacity) > CAPACITY_MAX) return `每人同时处理上限不能超过 ${CAPACITY_MAX}`;
  if (toNumber(form.maxLength) > LENGTH_MAX) return `队列上限不能超过 ${LENGTH_MAX}`;
  if (runeLength(form.notice) > NOTICE_MAX) return `排队说明不能超过 ${NOTICE_MAX} 字`;
  return "";
}

export function QueueSection({ appId }: { appId: number }) {
  const policyQuery = useTicketQueuePolicyQuery(appId);

  if (appId === 0) {
    return (
      <div className="space-y-4">
        <SectionHeader title="排队" />
        <SectionEmpty icon={ListOrdered} title="排队按应用配置" description="请在上方选择一个应用。" />
      </div>
    );
  }
  if (policyQuery.isError) return <SectionError error={policyQuery.error} onRetry={() => void policyQuery.refetch()} />;
  if (!policyQuery.data) return <ListSkeleton rows={4} />;

  const policy = policyQuery.data;
  return <QueueForm key={`${appId}-${policy.updatedAt ?? "default"}`} appId={appId} policy={policy} />;
}

function QueueForm({ appId, policy }: { appId: number; policy: TicketQueuePolicy }) {
  const saveMut = useSaveTicketQueuePolicyMutation();
  const [form, setForm] = useState<QueueDraft>(() => formFromPolicy(policy));
  const error = validate(form);
  const set = (patch: Partial<QueueDraft>) => setForm((current) => ({ ...current, ...patch }));

  // 会员档位：/apps/:appkey 同时接受 appKey 与数字应用 ID，优先用 appKey 以便与会员区块共用缓存
  const appsQuery = useAdminAppsQuery();
  const appKey = appsQuery.data?.find((app) => app.id === appId)?.appKey ?? (appsQuery.isLoading ? null : String(appId));
  const tiersQuery = useAdminVipTiersQuery(appKey);
  const tiers = useMemo(() => [...(tiersQuery.data ?? [])].sort((a, b) => a.sortOrder - b.sortOrder), [tiersQuery.data]);
  const tierName = (tierId: number, fallback?: string) => tiers.find((tier) => tier.id === tierId)?.name ?? fallback ?? `档位 #${tierId}`;

  const save = async () => {
    if (error) return;
    const priorityBoost: Partial<Record<TicketPriority, number>> = {};
    for (const priority of PRIORITIES) {
      const minutes = toNumber(form.priorityBoost[priority]);
      if (minutes > 0) priorityBoost[priority] = minutes;
    }
    try {
      await saveMut.mutateAsync({
        appid: appId,
        enabled: form.enabled,
        kinds: form.kinds.length ? form.kinds : ["feedback"],
        mode: form.mode,
        levels: form.levels.map((level) => ({ tierId: level.tierId, label: level.label.trim(), boostMinutes: toNumber(level.boost) })),
        baseLabel: form.baseLabel.trim(),
        priorityBoost,
        autoDispatch: form.autoDispatch,
        agentCapacity: toNumber(form.agentCapacity),
        maxLength: toNumber(form.maxLength),
        showPosition: form.showPosition,
        showEstimate: form.showEstimate,
        notice: form.notice.trim()
      });
      notify.success(form.enabled ? "排队已保存并开启" : "排队已保存（未开启）");
    } catch (failure) {
      reportError(failure, "保存失败");
    }
  };

  const numberInput = (value: string, onChange: (next: string) => void, label: string, placeholder = "0") => (
    <Input
      inputMode="numeric"
      value={value}
      onChange={(event) => onChange(digitsOnly(event.target.value))}
      placeholder={placeholder}
      aria-label={label}
      className="h-8 tabular-nums"
    />
  );

  const toggleKind = (kind: TicketKind, on: boolean) =>
    set({ kinds: on ? QUEUE_KINDS.filter((item) => item === kind || form.kinds.includes(item)) : form.kinds.filter((item) => item !== kind) });

  const patchLevel = (index: number, patch: Partial<LevelRow>) =>
    set({ levels: form.levels.map((level, i) => (i === index ? { ...level, ...patch } : level)) });
  const moveLevel = (index: number, direction: -1 | 1) => {
    const target = index + direction;
    if (target < 0 || target >= form.levels.length) return;
    const levels = [...form.levels];
    [levels[index], levels[target]] = [levels[target], levels[index]];
    set({ levels });
  };
  const removeLevel = (index: number) => set({ levels: form.levels.filter((_, i) => i !== index) });
  const addLevel = (tier: VipTier) => {
    if (form.levels.some((level) => level.tierId === tier.id)) return;
    set({ levels: [...form.levels, { tierId: tier.id, label: "", boost: "", tierName: tier.name }] });
  };
  const available = tiers.filter((tier) => !form.levels.some((level) => level.tierId === tier.id));
  const weighted = form.mode === "weighted";
  const deskKind = policy.enabled ? (policy.kinds.includes("feedback") ? "feedback" : policy.kinds[0]) : undefined;

  return (
    <div className="space-y-5">
      <SectionHeader
        title="排队"
        description="开启后新提交的单先进队列，按会员档位与优先级排出处理顺序。"
        action={
          <>
            {deskKind ? (
              <Button size="sm" variant="outline" asChild>
                <Link href={feedbackDeskHref(deskKind, { app: appId, queue: "true" })}>
                  查看队列
                  <ArrowUpRight />
                </Link>
              </Button>
            ) : null}
            <Button size="sm" disabled={Boolean(error) || saveMut.isPending} onClick={() => void save()}>
              <Save />
              保存
            </Button>
          </>
        }
      />

      <SwitchRow
        title="开启排队"
        description={
          policy.configured
            ? `上次由 ${policy.updatedByName || "管理员"} 于 ${formatDateTime(policy.updatedAt)} 修改`
            : "尚未配置：下面是推荐的默认值，保存后生效"
        }
        control={<Switch checked={form.enabled} onCheckedChange={(enabled) => set({ enabled })} aria-label="开启排队" />}
      />

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">排队类型</h3>
        <div className="flex flex-wrap gap-2">
          {QUEUE_KINDS.map((kind) => {
            const checked = form.kinds.includes(kind);
            return (
              <label
                key={kind}
                className={cn(
                  "flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm transition-colors",
                  checked ? "border-primary/50 bg-primary/5" : "hover:bg-accent/40"
                )}
              >
                <Checkbox checked={checked} onCheckedChange={(value) => toggleKind(kind, value === true)} />
                {KIND_LABEL[kind]}
              </label>
            );
          })}
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">排序模式</h3>
        <RadioGroup value={form.mode} onValueChange={(value) => set({ mode: value as TicketQueueMode })} className="grid gap-2 sm:grid-cols-2">
          {MODES.map((mode) => (
            <label
              key={mode.value}
              className={cn(
                "flex cursor-pointer items-start gap-3 rounded-xl border p-3 transition-colors",
                form.mode === mode.value ? "border-primary/50 bg-primary/5" : "hover:bg-accent/40"
              )}
            >
              <RadioGroupItem value={mode.value} className="mt-0.5" />
              <span className="flex flex-col gap-0.5">
                <span className="text-sm font-medium">{mode.label}</span>
                <span className="text-xs text-muted-foreground">{mode.hint}</span>
              </span>
            </label>
          ))}
        </RadioGroup>
      </div>

      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-medium text-foreground">会员通道</h3>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="sm" variant="outline" disabled={!available.length}>
                <Plus />
                添加会员通道
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-52">
              <DropdownMenuLabel className="text-xs text-muted-foreground">选择会员档位</DropdownMenuLabel>
              {available.map((tier) => (
                <DropdownMenuItem key={tier.id} onSelect={() => addLevel(tier)}>
                  <Crown className="text-amber-500" />
                  <span className="min-w-0 flex-1 truncate">{tier.name}</span>
                  <span className="text-xs tabular-nums text-muted-foreground">{tier.members} 人</span>
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
        <p className="text-xs text-muted-foreground">
          {weighted ? "靠前的档位高；同时持有多个档位时按最高的算。" : "靠前的档位高，严格按此顺序优先。"}
        </p>

        {tiersQuery.isError ? (
          <p className="text-xs text-destructive">会员档位读取失败，无法添加新通道</p>
        ) : !tiersQuery.isLoading && appKey && tiers.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            该应用还没有会员档位，
            <Link href={`/apps/${encodeURIComponent(appKey)}?tab=vip`} className="text-primary underline-offset-4 hover:underline">
              去配置
            </Link>
          </p>
        ) : null}

        <div className="divide-y overflow-hidden rounded-xl border bg-card">
          {form.levels.map((level, index) => {
            const name = tierName(level.tierId, level.tierName);
            return (
              <div key={level.tierId} className="flex flex-wrap items-center gap-3 px-3 py-2.5">
                <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-amber-500/10 text-xs font-semibold tabular-nums text-amber-700 dark:text-amber-300">
                  {index + 1}
                </span>
                <span className="flex w-28 min-w-0 shrink-0 items-center gap-1.5 text-sm text-foreground">
                  <Crown className="size-3.5 shrink-0 text-amber-500" />
                  <span className="truncate" title={name}>
                    {name}
                  </span>
                </span>
                <Input
                  value={level.label}
                  onChange={(event) => patchLevel(index, { label: event.target.value })}
                  placeholder={name}
                  aria-label={`${name}的通道名`}
                  maxLength={LABEL_MAX}
                  className="h-8 min-w-32 flex-1"
                />
                {weighted ? (
                  <div className="flex shrink-0 items-center gap-1.5">
                    <span className="text-xs text-muted-foreground">提前</span>
                    <div className="w-20">{numberInput(level.boost, (boost) => patchLevel(index, { boost }), `${name}的提前量`)}</div>
                    <span className="text-xs text-muted-foreground">分钟</span>
                  </div>
                ) : null}
                <div className="flex shrink-0 items-center">
                  <IconAction label="上移" disabled={index === 0} onClick={() => moveLevel(index, -1)}>
                    <ArrowUp />
                  </IconAction>
                  <IconAction label="下移" disabled={index === form.levels.length - 1} onClick={() => moveLevel(index, 1)}>
                    <ArrowDown />
                  </IconAction>
                  <IconAction label="删除" danger onClick={() => removeLevel(index)}>
                    <Trash2 />
                  </IconAction>
                </div>
              </div>
            );
          })}
          <div className="flex flex-wrap items-center gap-3 bg-muted/30 px-3 py-2.5">
            <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted text-xs text-muted-foreground">—</span>
            <span className="w-28 shrink-0 text-sm text-muted-foreground">普通通道</span>
            <Input
              value={form.baseLabel}
              onChange={(event) => set({ baseLabel: event.target.value })}
              placeholder="普通通道"
              aria-label="普通通道名称"
              maxLength={LABEL_MAX}
              className="h-8 min-w-32 flex-1"
            />
          </div>
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">优先级提前量</h3>
        <p className="text-xs text-muted-foreground">按单子的优先级再提前若干分钟，两种模式都生效。</p>
        <div className="grid gap-3 sm:grid-cols-4">
          {PRIORITIES.map((priority) => (
            <Field key={priority} label={PRIORITY_LABEL[priority]}>
              <div className="flex items-center gap-1.5">
                <span aria-hidden className={cn("size-2 shrink-0 rounded-full", PRIORITY_TONE[priority])} />
                {numberInput(
                  form.priorityBoost[priority],
                  (value) => set({ priorityBoost: { ...form.priorityBoost, [priority]: value } }),
                  `${PRIORITY_LABEL[priority]}的提前量`
                )}
                <span className="shrink-0 text-xs text-muted-foreground">分钟</span>
              </div>
            </Field>
          ))}
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">派单</h3>
        <SwitchRow
          title="自动派单"
          description="处理组成员手上的未结单少于上限时，把队首派给负载最低的人"
          control={<Switch checked={form.autoDispatch} onCheckedChange={(autoDispatch) => set({ autoDispatch })} aria-label="自动派单" />}
        />
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label="每人同时处理上限">{numberInput(form.agentCapacity, (agentCapacity) => set({ agentCapacity }), "每人同时处理上限", "5")}</Field>
          <Field label="队列上限" hint="满了拒收新单；留空或 0 表示不限">
            {numberInput(form.maxLength, (maxLength) => set({ maxLength }), "队列上限", "不限")}
          </Field>
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">用户端</h3>
        <SwitchRow
          title="显示排队位置"
          control={<Switch checked={form.showPosition} onCheckedChange={(showPosition) => set({ showPosition })} aria-label="显示排队位置" />}
        />
        <SwitchRow
          title="显示预计等待"
          control={<Switch checked={form.showEstimate} onCheckedChange={(showEstimate) => set({ showEstimate })} aria-label="显示预计等待" />}
        />
        <Field
          label="排队说明"
          hint={
            <span className={cn("tabular-nums", runeLength(form.notice) > NOTICE_MAX && "text-destructive")}>
              {runeLength(form.notice)} / {NOTICE_MAX}
            </span>
          }
        >
          <Textarea
            value={form.notice}
            onChange={(event) => set({ notice: event.target.value })}
            placeholder="如：工作日 9:00–18:00 处理，节假日顺延"
            aria-label="排队说明"
            rows={3}
            className="resize-none text-sm"
          />
        </Field>
      </div>

      {error ? <p className="text-sm text-destructive">{error}</p> : null}
    </div>
  );
}

function IconAction({
  label,
  disabled,
  danger,
  onClick,
  children
}: {
  label: string;
  disabled?: boolean;
  danger?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          size="icon-sm"
          variant="ghost"
          aria-label={label}
          disabled={disabled}
          onClick={onClick}
          className={cn("text-muted-foreground", danger && "hover:text-destructive")}
        >
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}
