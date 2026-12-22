"use client";

import { useMemo } from "react";
import { FolderPlus, Plus, Trash2, X } from "lucide-react";
import type { ReleaseCondition, ReleaseRule, ReleaseRuleCatalog, ReleaseRuleField } from "@/lib/api/types";
import { useReleaseClientStatsQuery, useReleaseRuleCatalogQuery } from "@/lib/release-hooks";
import { useAdminVipTiersQuery } from "@/lib/vip-hooks";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { DevicePicker, LocalePicker, ModelPicker, RegionPicker, TokenPicker, UserPicker, displayName } from "./release-audience";
import { COMMON_ABIS, Segmented } from "./release-shared";

/**
 * 定向规则构建器。字段、运算符、可选值全部来自后端目录（/releases/catalog），这里不另抄。
 * 取值能选就不手填：品牌、系统、版本来自近期活跃客户端，档位来自会员配置。
 */

const ATTRIBUTE = "__attribute__";
const NO_VALUE = new Set(["exists", "not_exists"]);
const SINGLE = new Set(["eq", "neq", "gt", "gte", "lt", "lte", "is"]);

export function emptyRule(): ReleaseRule {
  return { match: "all", conditions: [], groups: [] };
}

export function isEmptyRule(rule?: ReleaseRule | null): boolean {
  return !rule || (!rule.conditions?.length && (rule.groups ?? []).every(isEmptyRule));
}

export function countConditions(rule?: ReleaseRule | null): number {
  return rule ? (rule.conditions?.length ?? 0) + (rule.groups ?? []).reduce((sum, group) => sum + countConditions(group), 0) : 0;
}

/** 提交前去掉空组；整条规则为空时返回 null */
export function pruneRule(rule?: ReleaseRule | null): ReleaseRule | null {
  if (!rule || isEmptyRule(rule)) return null;
  return { ...rule, groups: (rule.groups ?? []).map(pruneRule).filter((group): group is ReleaseRule => group !== null) };
}

export function ruleError(rule?: ReleaseRule | null): string | null {
  if (!rule) return null;
  for (const cond of rule.conditions ?? []) {
    if (!cond.field || cond.field === "attr.") return "填写自定义属性的名称";
    const filled = cond.values.filter((value) => value.trim());
    if (!NO_VALUE.has(cond.op) && filled.length < (cond.op === "between" ? 2 : 1)) return "有条件没有填写取值";
  }
  for (const group of rule.groups ?? []) {
    const error = ruleError(group);
    if (error) return error;
  }
  return null;
}

function fieldOf(catalog: ReleaseRuleCatalog, key: string): ReleaseRuleField | undefined {
  if (key.startsWith(catalog.attributePrefix)) {
    return { key, title: key.slice(catalog.attributePrefix.length), group: "自定义", type: "string", source: "client", ops: catalog.attributeOps };
  }
  return catalog.fields.find((field) => field.key === key);
}

/** 一句话读出规则，列表与详情里用 */
export function describeRule(rule: ReleaseRule | null | undefined, catalog?: ReleaseRuleCatalog): string {
  if (!rule || isEmptyRule(rule)) return "所有人";
  const parts = (rule.conditions ?? []).map((cond) => {
    const field = catalog ? fieldOf(catalog, cond.field) : undefined;
    const op = catalog?.ops.find((item) => item.value === cond.op)?.label ?? cond.op;
    const title = field?.title ?? cond.field;
    if (NO_VALUE.has(cond.op)) return `${title} ${op}`;
    if (field?.type === "bool") return cond.values[0] === "true" ? title : `非${title}`;
    const names = cond.values.map(
      (value) => field?.options?.find((option) => option.value === value)?.label ?? (field?.suggest === "region" ? displayName("region", value) : value)
    );
    const shown = cond.op === "between" ? names.join(" 至 ") : names.slice(0, 3).join("、") + (names.length > 3 ? ` 等 ${names.length} 项` : "");
    return `${title} ${op} ${shown}`;
  });
  for (const group of rule.groups ?? []) {
    if (!isEmptyRule(group)) parts.push(`（${describeRule(group, catalog)}）`);
  }
  const text = parts.join(rule.match === "any" ? " 或 " : " 且 ");
  return rule.not ? `不满足：${text}` : text;
}

export function RuleBuilder({ appKey, value, onChange }: { appKey: string; value: ReleaseRule; onChange: (rule: ReleaseRule) => void }) {
  const catalog = useReleaseRuleCatalogQuery(appKey);
  if (!catalog.data) return <Skeleton className="h-28 rounded-lg" />;
  return <RuleGroup appKey={appKey} catalog={catalog.data} rule={value} depth={1} onChange={onChange} />;
}

function RuleGroup({
  appKey,
  catalog,
  rule,
  depth,
  onChange,
  onRemove
}: {
  appKey: string;
  catalog: ReleaseRuleCatalog;
  rule: ReleaseRule;
  depth: number;
  onChange: (rule: ReleaseRule) => void;
  onRemove?: () => void;
}) {
  const conditions = rule.conditions ?? [];
  const groups = rule.groups ?? [];
  const joiner = rule.match === "any" ? "或" : "且";
  return (
    <div className={cn("rounded-lg border", depth > 1 && "bg-muted/30")}>
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <Segmented label="条件关系" value={rule.match} onChange={(match) => onChange({ ...rule, match })} options={[{ value: "all", label: "全部满足" }, { value: "any", label: "任一满足" }]} />
        <Button type="button" variant={rule.not ? "default" : "outline"} size="sm" className="h-7 text-xs" aria-pressed={Boolean(rule.not)} onClick={() => onChange({ ...rule, not: !rule.not })}>
          取反
        </Button>
        {onRemove ? (
          <Button type="button" variant="ghost" size="icon" className="ml-auto size-7 text-muted-foreground" aria-label="删除条件组" onClick={onRemove}>
            <Trash2 className="size-3.5" />
          </Button>
        ) : null}
      </div>
      <div className="space-y-2 p-3">
        {conditions.map((cond, index) => (
          <div key={index} className="flex gap-2">
            <span className="w-5 shrink-0 pt-2 text-center text-xs text-muted-foreground">{index ? joiner : ""}</span>
            <ConditionRow
              appKey={appKey}
              catalog={catalog}
              cond={cond}
              onChange={(next) => onChange({ ...rule, conditions: conditions.map((item, i) => (i === index ? next : item)) })}
              onRemove={() => onChange({ ...rule, conditions: conditions.filter((_, i) => i !== index) })}
            />
          </div>
        ))}
        {groups.map((group, index) => (
          <div key={`group-${index}`} className="flex gap-2">
            <span className="w-5 shrink-0 pt-3 text-center text-xs text-muted-foreground">{index || conditions.length ? joiner : ""}</span>
            <div className="min-w-0 flex-1">
              <RuleGroup
                appKey={appKey}
                catalog={catalog}
                rule={group}
                depth={depth + 1}
                onChange={(next) => onChange({ ...rule, groups: groups.map((item, i) => (i === index ? next : item)) })}
                onRemove={() => onChange({ ...rule, groups: groups.filter((_, i) => i !== index) })}
              />
            </div>
          </div>
        ))}
        <div className="flex gap-1 pl-7">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-8 text-xs"
            onClick={() => onChange({ ...rule, conditions: [...conditions, { field: "brand", op: "in", values: [] }] })}
          >
            <Plus className="size-3.5" />
            条件
          </Button>
          {depth < catalog.maxDepth ? (
            <Button type="button" variant="ghost" size="sm" className="h-8 text-xs" onClick={() => onChange({ ...rule, groups: [...groups, emptyRule()] })}>
              <FolderPlus className="size-3.5" />
              条件组
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  );
}

function ConditionRow({
  appKey,
  catalog,
  cond,
  onChange,
  onRemove
}: {
  appKey: string;
  catalog: ReleaseRuleCatalog;
  cond: ReleaseCondition;
  onChange: (cond: ReleaseCondition) => void;
  onRemove: () => void;
}) {
  const custom = cond.field.startsWith(catalog.attributePrefix);
  const field = fieldOf(catalog, cond.field);
  const groups = useMemo(() => {
    const map = new Map<string, ReleaseRuleField[]>();
    for (const item of catalog.fields) map.set(item.group, [...(map.get(item.group) ?? []), item]);
    return [...map];
  }, [catalog.fields]);
  const ops = field?.ops ?? [];

  const pickField = (key: string) => {
    if (key === ATTRIBUTE) return onChange({ field: catalog.attributePrefix, op: "in", values: [] });
    const next = fieldOf(catalog, key);
    if (next) onChange({ field: key, op: next.ops[0], values: next.type === "bool" ? ["true"] : [] });
  };

  return (
    <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] gap-2 sm:grid-cols-[9.5rem_7.5rem_minmax(0,1fr)_auto]">
      <Select value={custom ? ATTRIBUTE : cond.field} onValueChange={pickField}>
        <SelectTrigger className="h-9 w-full" aria-label="字段">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {groups.map(([name, fields]) => (
            <SelectGroup key={name}>
              <SelectLabel>{name}</SelectLabel>
              {fields.map((item) => (
                <SelectItem key={item.key} value={item.key}>{item.title}</SelectItem>
              ))}
            </SelectGroup>
          ))}
          <SelectGroup>
            <SelectLabel>自定义</SelectLabel>
            <SelectItem value={ATTRIBUTE}>自定义属性</SelectItem>
          </SelectGroup>
        </SelectContent>
      </Select>
      <Select
        value={cond.op}
        onValueChange={(op) => {
          const single = SINGLE.has(op);
          onChange({ ...cond, op, values: NO_VALUE.has(op) ? [] : single ? cond.values.slice(0, 1) : op === "between" ? cond.values.slice(0, 2) : cond.values });
        }}
      >
        <SelectTrigger className="col-start-1 h-9 w-full sm:col-auto" aria-label="运算符">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {ops.map((op) => (
            <SelectItem key={op} value={op}>{catalog.ops.find((item) => item.value === op)?.label ?? op}</SelectItem>
          ))}
        </SelectContent>
      </Select>
      <div className="col-span-2 min-w-0 space-y-2 sm:col-span-1">
        {custom ? (
          <Input
            className="h-9 font-mono"
            placeholder="属性名，如 channel"
            aria-label="属性名"
            value={cond.field.slice(catalog.attributePrefix.length)}
            onChange={(event) => onChange({ ...cond, field: catalog.attributePrefix + event.target.value.replace(/[^\w.-]/g, "") })}
          />
        ) : null}
        {field && !NO_VALUE.has(cond.op) ? <ValueInput appKey={appKey} field={field} cond={cond} onChange={(values) => onChange({ ...cond, values })} /> : null}
      </div>
      <Button type="button" variant="ghost" size="icon" className="col-start-2 row-start-1 size-9 text-muted-foreground sm:col-auto sm:row-auto" aria-label="删除条件" onClick={onRemove}>
        <X className="size-4" />
      </Button>
    </div>
  );
}

function ValueInput({ appKey, field, cond, onChange }: { appKey: string; field: ReleaseRuleField; cond: ReleaseCondition; onChange: (values: string[]) => void }) {
  if (field.type === "bool") {
    return (
      <Select value={cond.values[0] ?? "true"} onValueChange={(value) => onChange([value])}>
        <SelectTrigger className="h-9 w-full" aria-label="取值">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="true">是</SelectItem>
          <SelectItem value="false">否</SelectItem>
        </SelectContent>
      </Select>
    );
  }
  if (cond.op === "between" || SINGLE.has(cond.op)) {
    const slots = cond.op === "between" ? [0, 1] : [0];
    return (
      <div className="flex items-center gap-2">
        {slots.map((slot) => (
          <Input
            key={slot}
            className="h-9 font-mono"
            aria-label={slot ? "上限" : "取值"}
            inputMode={field.type === "number" ? "numeric" : undefined}
            placeholder={field.type === "version" ? "14.2" : slot ? "上限" : cond.op === "between" ? "下限" : ""}
            value={cond.values[slot] ?? ""}
            onChange={(event) => {
              const next = slots.map((item) => cond.values[item] ?? "");
              next[slot] = field.type === "number" ? event.target.value.replace(/[^\d-]/g, "") : event.target.value;
              onChange(next);
            }}
          />
        ))}
      </div>
    );
  }
  switch (field.suggest) {
    case "region":
      return <RegionPicker value={cond.values} onChange={onChange} />;
    case "locale":
      return <LocalePicker value={cond.values} onChange={onChange} />;
    case "model":
      return <ModelPicker value={cond.values} onChange={onChange} />;
    case "device":
      return <DevicePicker appKey={appKey} value={cond.values} onChange={onChange} />;
    case "user":
      return <UserPicker appKey={appKey} value={cond.values.map(Number).filter(Boolean)} onChange={(ids) => onChange(ids.map(String))} />;
    default:
      return <SuggestInput appKey={appKey} field={field} value={cond.values} onChange={onChange} />;
  }
}

/** 从活跃客户端、会员档位或目录选项里挑，也可以自己输入 */
function SuggestInput({ appKey, field, value, onChange }: { appKey: string; field: ReleaseRuleField; value: string[]; onChange: (values: string[]) => void }) {
  const kind = field.suggest;
  const fromClients = kind === "brand" || kind === "os" || kind === "versionCode";
  const clients = useReleaseClientStatsQuery(fromClients ? appKey : null, { days: 30 });
  const tiers = useAdminVipTiersQuery(kind === "tier" ? appKey : null);
  const items = useMemo(() => {
    if (field.options) return field.options.map((option) => ({ value: option.value, label: option.label }));
    if (kind === "abi") return COMMON_ABIS.filter((abi) => abi !== "universal").map((abi) => ({ value: abi, label: abi }));
    if (kind === "tier") return (tiers.data ?? []).map((tier) => ({ value: String(tier.id), label: tier.name }));
    if (kind === "brand") return (clients.data?.brands ?? []).map((item) => ({ value: item.value, label: item.value, hint: String(item.count) }));
    if (kind === "versionCode") return (clients.data?.versions ?? []).map((item) => ({ value: item.value, label: item.label ? `${item.label}（${item.value}）` : item.value, hint: String(item.count) }));
    if (kind === "os") return [...new Set((clients.data?.systems ?? []).map((item) => item.value.replace(/\s+[\d.]+.*$/, "")))].filter(Boolean).map((name) => ({ value: name, label: name }));
    return [];
  }, [clients.data, field.options, kind, tiers.data]);
  const labels = new Map(items.map((item) => [item.value, item.label]));
  return (
    <TokenPicker
      value={value}
      onChange={onChange}
      placeholder={`搜索或输入${field.title}`}
      addLabel="添加"
      emptyLabel=""
      options={items.length ? [{ group: "可选", items }] : []}
      allowCustom={!field.options && kind !== "tier"}
      normalize={field.type === "number" ? (text) => text.replace(/\D/g, "") : undefined}
      renderChip={(item) => <span className="truncate px-0.5">{labels.get(item) ?? item}</span>}
    />
  );
}
