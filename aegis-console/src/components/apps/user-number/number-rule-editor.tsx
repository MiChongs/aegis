"use client";

import { useState } from "react";
import { Crown, Power, ShieldCheck, X } from "lucide-react";
import { FieldGroup, SwitchRow } from "@/components/apps/app-config-primitives";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import {
  NUMBER_LIMITS,
  type NumberMatcher,
  type NumberPattern,
  type NumberRetention,
  type NumberRule,
  type NumberRuleCatalog,
  type NumberTierSpec
} from "@/lib/api/user-number";
import { cn } from "@/lib/utils";
import { ChipMultiSelect, describeMatcher, MATCHER_KIND_FALLBACK, retentionLabel } from "./number-rule-shared";

/**
 * 一条号码规则的编辑区：名称与备注、匹配方式及其参数、等级覆盖、独占、保留策略。
 * 对照表在 number-rule-access.tsx，这里不管「谁能拿」。
 *
 * 匹配参数的校验与后端 Matcher.validate 同一套说法，只做输入时的提示；整份设置的结论以体检为准。
 */

const MAX_VALUES = 50;
const NO_TIER = "none";

const ANCHOR_FALLBACK = [
  { key: "tail", label: "尾部" },
  { key: "head", label: "开头" },
  { key: "full", label: "整号" },
  { key: "any", label: "任意位置" }
];

const BIRTHDAY_FALLBACK = [
  { key: "mmdd", label: "月日（MMDD）" },
  { key: "yymmdd", label: "年月日（YYMMDD）" },
  { key: "yyyymmdd", label: "完整日期（YYYYMMDD）" }
];

/** 与后端 regexAllowed 同一个字符子集（Go RE2 与 Postgres ARE 语义一致的那部分） */
const REGEX_ALLOWED = /^(?:[0-9[\]()|^$.{},?*+-]|\\d|\(\?:)*$/;

/** 换匹配方式时只保留位数，其余参数按新方式重置（避免把上一种方式的参数一起存进去） */
function switchKind(matcher: NumberMatcher, kind: string): NumberMatcher {
  const next: NumberMatcher = { kind, ...(matcher.lengths?.length ? { lengths: matcher.lengths } : {}) };
  if (kind === "pattern") next.patterns = [];
  if (kind === "tail" || kind === "prefix" || kind === "contains") next.values = matcher.values ?? [];
  if (kind === "template") {
    next.template = "";
    next.anchor = "tail";
  }
  if (kind === "birthday") next.format = "mmdd";
  if (kind === "regex") next.regex = "";
  return next;
}

/** 匹配参数的即时提示（与后端 Matcher.validate 的说法一致） */
export function matcherProblem(m: NumberMatcher): string | null {
  switch (m.kind) {
    case "length":
      return m.lengths?.length ? null : "「按位数」要至少选一个位数";
    case "pattern":
      return m.patterns?.length ? null : "「内置规律」要至少选一条规律";
    case "tail":
    case "prefix":
    case "contains": {
      const values = m.values ?? [];
      if (!values.length || values.length > MAX_VALUES) return `号段要填 1–${MAX_VALUES} 个`;
      if (m.kind === "prefix" && values.some((v) => v.startsWith("0"))) return "开头号段不能以 0 开头";
      return null;
    }
    case "template": {
      const t = m.template ?? "";
      if (!/^[A-Zx0-9]{1,12}$/.test(t)) return "模板只能用大写字母 A–Z、x 与数字，1–12 位";
      if (new Set(t.replace(/[^A-Z]/g, "")).size > 9) return "模板里不同的字母最多 9 个";
      if ((m.anchor === "head" || m.anchor === "full") && t.startsWith("0")) return "从开头套的模板不能以 0 开头";
      return null;
    }
    case "regex": {
      const re = m.regex ?? "";
      if (!re || re.length > 200) return "正则不能为空且不超过 200 个字符";
      if (!REGEX_ALLOWED.test(re)) return "正则只能使用数字、\\d、[]、()、(?:)、|、^、$、.、量词";
      try {
        new RegExp(re);
      } catch {
        return "正则写错了";
      }
      return null;
    }
  }
  return null;
}

export function NumberRuleEditor({
  rule,
  catalog,
  patterns,
  tiers,
  appRetention,
  disabled,
  onChange
}: {
  rule: NumberRule;
  catalog?: NumberRuleCatalog;
  patterns: NumberPattern[];
  tiers: NumberTierSpec[];
  appRetention?: NumberRetention;
  disabled: boolean;
  onChange: (next: NumberRule) => void;
}) {
  const patch = (next: Partial<NumberRule>) => onChange({ ...rule, ...next });
  const kinds = catalog?.matcherKinds?.length ? catalog.matcherKinds : MATCHER_KIND_FALLBACK;
  const retentions = catalog?.retentions?.length
    ? catalog.retentions
    : [
        { key: "inherit", label: "跟随应用默认" },
        { key: "keep", label: "照常持有" },
        { key: "reclaim", label: "宽限期后收回" }
      ];
  const problem = matcherProblem(rule.match);
  const retentionMode = rule.retention?.mode || "inherit";

  return (
    <div className="space-y-4">
      <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">名称</Label>
          <Input
            value={rule.name}
            maxLength={40}
            disabled={disabled}
            placeholder="例如：SVIP 尾号 88"
            onChange={(event) => patch({ name: event.target.value })}
            className={cn("h-9 text-sm", !rule.name.trim() && "ring-1 ring-red-500/50")}
          />
        </div>
        <div className="flex items-end">
          <SwitchRow label="启用" icon={<Power className="size-3.5" />} checked={rule.enabled} disabled={disabled} onChange={(enabled) => patch({ enabled })} />
        </div>
      </div>

      <FieldGroup label="匹配" hint={describeMatcher(rule.match, patterns)}>
        <div className="space-y-3 rounded-xl bg-muted/50 p-3">
          <div className="space-y-1.5">
            <Label className="text-[11px] font-medium">方式</Label>
            <div className="flex flex-wrap gap-1.5">
              {kinds.map((kind) => (
                <button
                  key={kind.key}
                  type="button"
                  disabled={disabled}
                  onClick={() => kind.key !== rule.match.kind && patch({ match: switchKind(rule.match, kind.key) })}
                  className={cn(
                    "rounded-lg border px-2.5 py-1 text-xs transition-colors disabled:pointer-events-none disabled:opacity-50",
                    rule.match.kind === kind.key
                      ? "border-foreground/20 bg-background font-medium text-foreground shadow-sm"
                      : "border-transparent text-muted-foreground hover:text-foreground"
                  )}
                >
                  {kind.label}
                </button>
              ))}
            </div>
          </div>
          <MatcherParams matcher={rule.match} catalog={catalog} patterns={patterns} disabled={disabled} onChange={(match) => patch({ match })} />
          <div className="space-y-1.5">
            <Label className="text-[11px] font-medium">{rule.match.kind === "length" ? "位数" : "限定位数"}</Label>
            <ChipMultiSelect
              options={Array.from({ length: NUMBER_LIMITS.hardMaxLength }, (_, i) => ({
                value: i + 1,
                label: `${i + 1}`,
                muted: i + 1 <= NUMBER_LIMITS.shortMaxLength
              }))}
              value={rule.match.lengths ?? []}
              disabled={disabled}
              onChange={(lengths) => patch({ match: { ...rule.match, lengths } })}
            />
          </div>
          {problem ? <p className="text-[11px] text-red-600 dark:text-red-400">{problem}</p> : null}
        </div>
      </FieldGroup>

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label className="inline-flex items-center gap-1 text-[11px] font-medium">
            <Crown className="size-3" />
            等级
          </Label>
          <Select
            value={rule.tier === undefined || rule.tier === null ? NO_TIER : String(rule.tier)}
            disabled={disabled}
            onValueChange={(value) => {
              if (value === NO_TIER) {
                const next = { ...rule };
                delete next.tier;
                onChange(next);
              } else {
                patch({ tier: Number(value) });
              }
            }}
          >
            <SelectTrigger size="sm" className="h-9 w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NO_TIER} className="text-xs">
                不覆盖（按规律判）
              </SelectItem>
              {tiers.map((tier) => (
                <SelectItem key={tier.key} value={String(tier.level)} className="text-xs">
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2 rounded-full" style={{ backgroundColor: tier.color }} aria-hidden />
                    {tier.name}
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex items-end">
          <SwitchRow
            label="独占"
            icon={<ShieldCheck className="size-3.5" />}
            checked={rule.exclusive}
            disabled={disabled}
            onChange={(exclusive) => patch({ exclusive })}
          />
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">失去资格后</Label>
          <Select
            value={retentionMode}
            disabled={disabled}
            onValueChange={(mode) =>
              patch({ retention: mode === "reclaim" ? { mode, graceDays: rule.retention?.graceDays ?? 7 } : { mode } })
            }
          >
            <SelectTrigger size="sm" className="h-9 w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {retentions.map((item) => (
                <SelectItem key={item.key} value={item.key} className="text-xs">
                  {item.key === "inherit" ? retentionLabel({ mode: "inherit" }, appRetention) : item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {retentionMode === "reclaim" ? (
          <div className="space-y-1.5">
            <Label className="text-[11px] font-medium">宽限期（天）</Label>
            <Input
              type="number"
              inputMode="numeric"
              min={0}
              max={3650}
              value={String(rule.retention?.graceDays ?? 0)}
              disabled={disabled}
              onChange={(event) => {
                const days = Number.parseInt(event.target.value, 10);
                patch({ retention: { mode: "reclaim", graceDays: Number.isFinite(days) ? Math.max(0, days) : 0 } });
              }}
              className="h-9 font-mono text-xs tabular-nums"
            />
          </div>
        ) : null}
      </div>

      <div className="space-y-1.5">
        <Label className="text-[11px] font-medium">备注</Label>
        <Textarea
          value={rule.note ?? ""}
          rows={2}
          maxLength={200}
          disabled={disabled}
          onChange={(event) => patch({ note: event.target.value })}
          className="text-xs"
        />
      </div>
    </div>
  );
}

function MatcherParams({
  matcher,
  catalog,
  patterns,
  disabled,
  onChange
}: {
  matcher: NumberMatcher;
  catalog?: NumberRuleCatalog;
  patterns: NumberPattern[];
  disabled: boolean;
  onChange: (next: NumberMatcher) => void;
}) {
  switch (matcher.kind) {
    case "pattern":
      return (
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">规律</Label>
          <ChipMultiSelect
            options={patterns.map((p) => ({ value: p.key, label: p.name, title: p.example, muted: p.tier === -1 }))}
            value={matcher.patterns ?? []}
            disabled={disabled}
            onChange={(next) => onChange({ ...matcher, patterns: next })}
          />
        </div>
      );
    case "tail":
    case "prefix":
    case "contains":
      return (
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">{matcher.kind === "tail" ? "尾号" : matcher.kind === "prefix" ? "开头" : "包含"}</Label>
          <ValuesInput
            values={matcher.values ?? []}
            disabled={disabled}
            noLeadingZero={matcher.kind === "prefix"}
            onChange={(values) => onChange({ ...matcher, values })}
          />
        </div>
      );
    case "template": {
      const anchors = catalog?.anchors?.length ? catalog.anchors : ANCHOR_FALLBACK;
      return (
        <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_160px]">
          <div className="space-y-1.5">
            <Label className="text-[11px] font-medium">模板</Label>
            <Input
              value={matcher.template ?? ""}
              maxLength={12}
              disabled={disabled}
              placeholder="AABB、xABAB、520x"
              onChange={(event) => onChange({ ...matcher, template: event.target.value.replace(/[^A-Za-z0-9]/g, "").replace(/[a-wyz]/g, (c) => c.toUpperCase()) })}
              className="h-8 font-mono text-xs tracking-wider"
            />
          </div>
          <div className="space-y-1.5">
            <Label className="text-[11px] font-medium">位置</Label>
            <Select value={matcher.anchor || "tail"} disabled={disabled} onValueChange={(anchor) => onChange({ ...matcher, anchor })}>
              <SelectTrigger size="sm" className="h-8 w-full text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {anchors.map((item) => (
                  <SelectItem key={item.key} value={item.key} className="text-xs">
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
      );
    }
    case "birthday": {
      const formats = catalog?.birthdays?.length ? catalog.birthdays : BIRTHDAY_FALLBACK;
      return (
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">日期格式</Label>
          <Select value={matcher.format || "mmdd"} disabled={disabled} onValueChange={(format) => onChange({ ...matcher, format })}>
            <SelectTrigger size="sm" className="h-8 w-full text-xs sm:w-60">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {formats.map((item) => (
                <SelectItem key={item.key} value={item.key} className="text-xs">
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      );
    }
    case "regex":
      return (
        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">正则</Label>
          <Input
            value={matcher.regex ?? ""}
            maxLength={200}
            disabled={disabled}
            placeholder="^1[0-9]{3}8$"
            onChange={(event) => onChange({ ...matcher, regex: event.target.value })}
            className="h-8 font-mono text-xs"
          />
        </div>
      );
  }
  return null;
}

/** 多值号段输入：回车、逗号、空格提交一个，点 × 删除；只收数字 */
function ValuesInput({
  values,
  disabled,
  noLeadingZero,
  onChange
}: {
  values: string[];
  disabled: boolean;
  noLeadingZero?: boolean;
  onChange: (next: string[]) => void;
}) {
  const [text, setText] = useState("");

  const commit = (raw: string) => {
    const items = raw
      .split(/[\s,，、;；]+/)
      .map((item) => item.replace(/\D/g, "").slice(0, NUMBER_LIMITS.hardMaxLength))
      .filter((item) => item && !(noLeadingZero && item.startsWith("0")));
    if (!items.length) {
      setText("");
      return;
    }
    const next = [...values];
    for (const item of items) if (!next.includes(item) && next.length < MAX_VALUES) next.push(item);
    onChange(next);
    setText("");
  };

  return (
    <div
      className={cn(
        "flex min-h-9 flex-wrap items-center gap-1.5 rounded-md border border-input bg-background px-2 py-1.5",
        disabled && "pointer-events-none opacity-50"
      )}
    >
      {values.map((value) => (
        <span key={value} className="inline-flex items-center gap-0.5 rounded bg-muted px-1.5 py-0.5 font-mono text-xs tabular-nums">
          {value}
          <button type="button" aria-label={`删除 ${value}`} className="text-muted-foreground hover:text-foreground" onClick={() => onChange(values.filter((v) => v !== value))}>
            <X className="size-3" />
          </button>
        </span>
      ))}
      <input
        value={text}
        inputMode="numeric"
        disabled={disabled || values.length >= MAX_VALUES}
        placeholder={values.length ? "" : "输入后回车，如 88、520、1314"}
        onChange={(event) => {
          const raw = event.target.value;
          if (/[\s,，、;；]/.test(raw)) commit(raw);
          else setText(raw.replace(/\D/g, ""));
        }}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
            commit(text);
          } else if (event.key === "Backspace" && !text && values.length) {
            onChange(values.slice(0, -1));
          }
        }}
        onBlur={() => text && commit(text)}
        onPaste={(event) => {
          event.preventDefault();
          commit(event.clipboardData.getData("text"));
        }}
        className="min-w-24 flex-1 bg-transparent font-mono text-xs outline-none placeholder:font-sans placeholder:text-muted-foreground"
      />
    </div>
  );
}
