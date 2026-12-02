"use client";

import { AlertCircle, Info, TriangleAlert } from "lucide-react";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  numberRightName,
  type NumberAccess,
  type NumberAudience,
  type NumberAudienceKind,
  type NumberCost,
  type NumberIssueLevel,
  type NumberMatcher,
  type NumberPattern,
  type NumberRetention,
  type NumberRule,
  type NumberRuleCatalog
} from "@/lib/api/user-number";
import { cn } from "@/lib/utils";

/**
 * 号码规则的共享件：受众、匹配器说明、花费与保留策略文案、规则 ID、体检级别，以及多选片与受众下拉。
 * 文案与后端 usernumber.DescribeMatcher / CostLabel / AudienceLabel 同一口径：规则列表、对照总览、
 * 用户详情里看到的说明，与后端写进改动日志、下发给用户端的说明一致。
 */

/** 目录回来前的受众兜底（不含会员档位） */
export const BASE_AUDIENCES: NumberAudience[] = [
  { key: "all", audience: "all", label: "所有人" },
  { key: "nonmember", audience: "nonmember", label: "非会员" },
  { key: "member", audience: "member", label: "会员（不分档位）" },
  { key: "lifetime", audience: "lifetime", label: "永久会员" }
];

export const MATCHER_KIND_FALLBACK = [
  { key: "length", label: "按位数" },
  { key: "pattern", label: "内置规律" },
  { key: "tail", label: "尾号" },
  { key: "prefix", label: "开头" },
  { key: "contains", label: "包含" },
  { key: "template", label: "模板" },
  { key: "birthday", label: "生日" },
  { key: "regex", label: "正则" }
];

const ANCHOR_NAMES: Record<string, string> = { tail: "尾部", head: "开头", full: "整号", any: "任意位置" };

export function audiencesOf(catalog?: NumberRuleCatalog | null): NumberAudience[] {
  return catalog?.audiences?.length ? catalog.audiences : BASE_AUDIENCES;
}

/** 受众的唯一键：tier:12、member…… */
export function audienceKey(audience: string, tierId?: number | null) {
  return audience === "tier" ? `tier:${tierId ?? 0}` : audience;
}

/** 受众的名字；档位已被删除时写明 */
export function audienceLabel(audience: string, tierId: number | undefined | null, audiences: NumberAudience[]) {
  const key = audienceKey(audience, tierId);
  const found = audiences.find((item) => item.key === key);
  if (found) return found.label;
  if (audience === "tier") return `档位 #${tierId ?? 0}（已删除）`;
  return BASE_AUDIENCES.find((item) => item.key === key)?.label ?? audience;
}

/** 规则 ID：r + 10 位十六进制随机数（与 usernumber.NewRuleID 同形） */
export function newRuleId() {
  const bytes = new Uint8Array(5);
  crypto.getRandomValues(bytes);
  return `r${Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")}`;
}

export function blankRule(): NumberRule {
  return {
    id: newRuleId(),
    name: "新规则",
    enabled: true,
    match: { kind: "tail", values: [] },
    exclusive: false,
    access: [],
    retention: { mode: "inherit" }
  };
}

/** 复制一条规则：新 ID、名字加「副本」（不超过 40 字） */
export function copyRule(rule: NumberRule): NumberRule {
  const clone = JSON.parse(JSON.stringify(rule)) as NumberRule;
  return { ...clone, id: newRuleId(), name: Array.from(`${rule.name} 副本`).slice(0, 40).join("") };
}

/** 匹配器的一句话说明，与 usernumber.DescribeMatcher 一致 */
export function describeMatcher(m: NumberMatcher, patterns?: NumberPattern[] | null) {
  const parts: string[] = [];
  const values = (m.values ?? []).join(" / ");
  switch (m.kind) {
    case "pattern":
      parts.push((m.patterns ?? []).map((key) => patterns?.find((p) => p.key === key)?.name ?? key).join(" / "));
      break;
    case "tail":
      parts.push(`尾号 ${values}`);
      break;
    case "prefix":
      parts.push(`开头 ${values}`);
      break;
    case "contains":
      parts.push(`含 ${values}`);
      break;
    case "template":
      parts.push(`模板 ${m.template ?? ""}（${ANCHOR_NAMES[m.anchor || "tail"] ?? "尾部"}）`);
      break;
    case "birthday":
      parts.push(`生日尾号（${m.format || "mmdd"}）`);
      break;
    case "regex":
      parts.push(`正则 ${m.regex ?? ""}`);
      break;
  }
  if (m.lengths?.length) parts.push(`${m.lengths.join(" / ")} 位`);
  const text = parts.filter((part) => part.trim()).join("，");
  return text || "全部号码";
}

/** 花费的中文说明，与 usernumber.CostLabel 一致 */
export function costLabel(cost?: NumberCost | null) {
  switch (cost?.kind) {
    case "free":
      return "免费";
    case "right":
      return `${numberRightName(cost.right ?? "", cost.level ?? 0)} × ${cost.amount ?? 0}`;
    case "points":
      return `${cost.amount ?? 0} 积分`;
  }
  return "按等级用改号卡 / 靓号券";
}

/** 保留策略的中文说明；inherit 时带上应用默认的实际策略 */
export function retentionLabel(retention?: NumberRetention | null, appDefault?: NumberRetention | null): string {
  switch (retention?.mode) {
    case "keep":
      return "照常持有";
    case "reclaim":
      return retention.graceDays ? `宽限 ${retention.graceDays} 天后收回` : "失去资格即收回";
    case "inherit":
      return appDefault ? `跟随应用默认（${retentionLabel(appDefault)}）` : "跟随应用默认";
  }
  return "照常持有";
}

/** 判定结论里「拿不到」的原因 */
export const BLOCK_LABEL: Record<string, string> = {
  short_closed: "短号未开放",
  length: "位数不在范围",
  rule: "独占规则拦下",
  admin_only: "仅管理员指定"
};

export const ISSUE_META: Record<NumberIssueLevel, { label: string; icon: typeof AlertCircle; className: string }> = {
  error: { label: "错误", icon: AlertCircle, className: "text-red-600 dark:text-red-400" },
  warning: { label: "提醒", icon: TriangleAlert, className: "text-amber-600 dark:text-amber-400" },
  info: { label: "说明", icon: Info, className: "text-sky-600 dark:text-sky-400" }
};

/** 新增一行对照时默认给的受众：第一个还没用过的 */
export function nextAudience(audiences: NumberAudience[], used: string[]): NumberAudience | undefined {
  return audiences.find((item) => !used.includes(item.key));
}

export function accessFromAudience(audience: NumberAudience): NumberAccess {
  return {
    audience: audience.audience,
    ...(audience.audience === "tier" ? { tierId: audience.tierId } : {}),
    pick: true,
    draw: false,
    cost: { kind: "default" }
  };
}

/** 一组可多选的小片（位数、规律） */
export function ChipMultiSelect<T extends string | number>({
  options,
  value,
  onChange,
  disabled,
  className
}: {
  options: Array<{ value: T; label: string; title?: string; muted?: boolean }>;
  value: T[] | null | undefined;
  onChange: (next: T[]) => void;
  disabled?: boolean;
  className?: string;
}) {
  const selected = value ?? [];
  const toggle = (item: T) => {
    const next = selected.includes(item) ? selected.filter((v) => v !== item) : [...selected, item];
    const order = options.map((option) => option.value);
    onChange(next.sort((a, b) => order.indexOf(a) - order.indexOf(b)));
  };
  return (
    <div className={cn("flex flex-wrap gap-1.5", className)}>
      {options.map((option) => {
        const active = selected.includes(option.value);
        return (
          <button
            key={String(option.value)}
            type="button"
            title={option.title}
            disabled={disabled}
            aria-pressed={active}
            onClick={() => toggle(option.value)}
            className={cn(
              "rounded-lg border px-2 py-1 text-xs transition-colors disabled:pointer-events-none disabled:opacity-50",
              active
                ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                : "border-border bg-background text-muted-foreground hover:text-foreground",
              option.muted && !active && "opacity-60"
            )}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

/**
 * 受众下拉：值是受众键（tier:12），已被同一张表其他行用掉的键不可选。
 * 当前值不在目录里（档位已删除）时补一项，免得下拉显示成空白。
 */
export function AudienceSelect({
  audiences,
  value,
  used,
  disabled,
  onChange,
  className
}: {
  audiences: NumberAudience[];
  value: { audience: string; tierId?: number | null };
  used: string[];
  disabled?: boolean;
  onChange: (next: { audience: NumberAudienceKind; tierId?: number }) => void;
  className?: string;
}) {
  const current = audienceKey(value.audience, value.tierId);
  const options = audiences.some((item) => item.key === current)
    ? audiences
    : [
        ...audiences,
        {
          key: current,
          audience: value.audience as NumberAudienceKind,
          tierId: value.tierId ?? undefined,
          label: audienceLabel(value.audience, value.tierId, audiences)
        }
      ];
  return (
    <Select
      value={current}
      disabled={disabled}
      onValueChange={(key) => {
        const found = options.find((item) => item.key === key);
        if (found) onChange({ audience: found.audience, ...(found.audience === "tier" ? { tierId: found.tierId } : {}) });
      }}
    >
      <SelectTrigger size="sm" className={cn("h-8 w-full text-xs", className)}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((item) => (
          <SelectItem key={item.key} value={item.key} disabled={item.key !== current && used.includes(item.key)} className="text-xs">
            {item.label}
            {item.audience === "tier" ? <span className="ml-1 text-[10px] text-muted-foreground">档位</span> : null}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
