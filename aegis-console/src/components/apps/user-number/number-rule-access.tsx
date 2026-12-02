"use client";

import { ArrowDown, ArrowUp, Plus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  NUMBER_TICKET_LEVELS,
  type NumberAccess,
  type NumberAudience,
  type NumberCost,
  type NumberKeyLabel,
  type NumberPattern,
  type NumberRule
} from "@/lib/api/user-number";
import { cn } from "@/lib/utils";
import { accessFromAudience, audienceKey, AudienceSelect, costLabel, describeMatcher, nextAudience } from "./number-rule-shared";
import { NumberTierBadge } from "./number-shared";

/**
 * 「尾数规则与会员档位对照」：一条规则对每一类人能不能自选、能不能摇到、自选花什么。
 *
 * 一个人命中同一条规则的多行对照时取最上面一行（后端 Rule.accessFor），所以行可以上下移。
 * 同一受众只能有一行（后端按 AudienceKey 去重报错），下拉里已用的受众不可选。
 */

const MAX_ACCESS = 20;
const MAX_COST_AMOUNT = 100;
const MAX_POINTS = 1_000_000_000;

const COST_KIND_FALLBACK: NumberKeyLabel[] = [
  { key: "default", label: "按等级用改号卡 / 靓号券" },
  { key: "free", label: "免费" },
  { key: "right", label: "指定权益 × 数量" },
  { key: "points", label: "积分" }
];

/** 指定权益的可选项：改号卡、四级靓号券、摇号次数（值写成 kind:level） */
const RIGHT_OPTIONS = [
  { value: "change:0", label: "改号卡" },
  ...NUMBER_TICKET_LEVELS.map((tier) => ({ value: `ticket:${tier.level}`, label: `${tier.name}靓号券`, color: tier.color })),
  { value: "draw:0", label: "摇号次数" }
];

function clampInt(raw: string, min: number, max: number) {
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isFinite(parsed)) return min;
  return Math.min(max, Math.max(min, parsed));
}

/** 换花费方式时补齐该方式需要的字段，其余清掉（与后端 normalize 一致） */
function switchCost(kind: string): NumberCost {
  if (kind === "right") return { kind, right: "change", level: 0, amount: 1 };
  if (kind === "points") return { kind, amount: 100 };
  return { kind };
}

export function NumberAccessEditor({
  access,
  audiences,
  costKinds,
  disabled,
  onChange
}: {
  access: NumberAccess[];
  audiences: NumberAudience[];
  costKinds?: NumberKeyLabel[];
  disabled: boolean;
  onChange: (next: NumberAccess[]) => void;
}) {
  const used = access.map((row) => audienceKey(row.audience, row.tierId));
  const candidate = nextAudience(audiences, used);
  const kinds = costKinds?.length ? costKinds : COST_KIND_FALLBACK;

  const update = (index: number, next: NumberAccess) => onChange(access.map((row, i) => (i === index ? next : row)));
  const move = (index: number, delta: number) => {
    const target = index + delta;
    if (target < 0 || target >= access.length) return;
    const next = [...access];
    [next[index], next[target]] = [next[target], next[index]];
    onChange(next);
  };

  return (
    <div className="space-y-2">
      {access.length === 0 ? (
        <p className="rounded-xl bg-muted/50 px-3 py-4 text-center text-xs text-muted-foreground">暂无对照</p>
      ) : (
        <div className="-mx-1 overflow-x-auto px-1">
          <table className="w-full min-w-[720px] text-xs">
            <thead>
              <tr className="text-[11px] text-muted-foreground">
                <th className="w-14 pb-1.5 text-left font-medium" />
                <th className="pb-1.5 text-left font-medium">受众</th>
                <th className="w-14 pb-1.5 text-center font-medium">自选</th>
                <th className="w-14 pb-1.5 text-center font-medium">摇到</th>
                <th className="w-20 pb-1.5 text-left font-medium">摇号权重</th>
                <th className="pb-1.5 text-left font-medium">花费</th>
                <th className="w-9 pb-1.5" />
              </tr>
            </thead>
            <tbody>
              {access.map((row, index) => (
                <tr key={`${audienceKey(row.audience, row.tierId)}-${index}`} className="border-t align-middle">
                  <td className="py-1.5 pr-1">
                    <div className="flex items-center">
                      <Button size="icon" variant="ghost" className="size-6" disabled={disabled || index === 0} aria-label="上移" onClick={() => move(index, -1)}>
                        <ArrowUp className="size-3" />
                      </Button>
                      <Button
                        size="icon"
                        variant="ghost"
                        className="size-6"
                        disabled={disabled || index === access.length - 1}
                        aria-label="下移"
                        onClick={() => move(index, 1)}
                      >
                        <ArrowDown className="size-3" />
                      </Button>
                    </div>
                  </td>
                  <td className="py-1.5 pr-2">
                    <AudienceSelect
                      audiences={audiences}
                      value={row}
                      used={used}
                      disabled={disabled}
                      className="min-w-36"
                      onChange={(next) => {
                        const copy: NumberAccess = { ...row, audience: next.audience };
                        if (next.audience === "tier") copy.tierId = next.tierId;
                        else delete copy.tierId;
                        update(index, copy);
                      }}
                    />
                  </td>
                  <td className="py-1.5 text-center">
                    <Checkbox checked={row.pick} disabled={disabled} onCheckedChange={(value) => update(index, { ...row, pick: value === true })} />
                  </td>
                  <td className="py-1.5 text-center">
                    <Checkbox
                      checked={row.draw}
                      disabled={disabled}
                      onCheckedChange={(value) => {
                        const draw = value === true;
                        const next = { ...row, draw };
                        if (!draw) delete next.drawWeight;
                        update(index, next);
                      }}
                    />
                  </td>
                  <td className="py-1.5 pr-2">
                    <Input
                      type="number"
                      inputMode="decimal"
                      min={0}
                      max={1000}
                      step={0.1}
                      value={row.draw ? String(row.drawWeight ?? 0) : ""}
                      placeholder="—"
                      disabled={disabled || !row.draw}
                      onChange={(event) => {
                        const weight = Number.parseFloat(event.target.value);
                        update(index, { ...row, drawWeight: Number.isFinite(weight) ? Math.min(1000, Math.max(0, weight)) : 0 });
                      }}
                      className="h-8 font-mono text-xs tabular-nums"
                    />
                  </td>
                  <td className="py-1.5 pr-2">
                    <CostEditor cost={row.cost} kinds={kinds} disabled={disabled} onChange={(cost) => update(index, { ...row, cost })} />
                  </td>
                  <td className="py-1.5">
                    <Button
                      size="icon"
                      variant="ghost"
                      className="size-8 text-muted-foreground hover:text-destructive"
                      disabled={disabled}
                      aria-label="删除"
                      onClick={() => onChange(access.filter((_, i) => i !== index))}
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {disabled ? null : (
        <Button
          size="sm"
          variant="outline"
          className="h-8 gap-1.5"
          disabled={!candidate || access.length >= MAX_ACCESS}
          onClick={() => candidate && onChange([...access, accessFromAudience(candidate)])}
        >
          <Plus className="size-3.5" />
          添加对照
        </Button>
      )}
    </div>
  );
}

function CostEditor({
  cost,
  kinds,
  disabled,
  onChange
}: {
  cost: NumberCost;
  kinds: NumberKeyLabel[];
  disabled: boolean;
  onChange: (next: NumberCost) => void;
}) {
  const kind = cost?.kind || "default";
  return (
    <div className="flex min-w-[260px] items-center gap-1.5">
      <Select value={kind} disabled={disabled} onValueChange={(next) => onChange(switchCost(next))}>
        <SelectTrigger size="sm" className={cn("h-8 text-xs", kind === "right" || kind === "points" ? "w-28" : "w-full")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {kinds.map((item) => (
            <SelectItem key={item.key} value={item.key} className="text-xs">
              {item.key === "default" ? "默认" : item.key === "right" ? "指定权益" : item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {kind === "right" ? (
        <>
          <Select
            value={`${cost.right || "change"}:${cost.right === "ticket" ? cost.level || 1 : 0}`}
            disabled={disabled}
            onValueChange={(value) => {
              const [right, level] = value.split(":");
              onChange({ ...cost, right, level: Number(level) });
            }}
          >
            <SelectTrigger size="sm" className="h-8 w-32 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RIGHT_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value} className="text-xs">
                  {"color" in option ? (
                    <span className="inline-flex items-center gap-1.5">
                      <span className="size-2 rounded-full" style={{ backgroundColor: option.color }} aria-hidden />
                      {option.label}
                    </span>
                  ) : (
                    option.label
                  )}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <span className="text-muted-foreground">×</span>
          <Input
            type="number"
            inputMode="numeric"
            min={1}
            max={MAX_COST_AMOUNT}
            value={String(cost.amount ?? 1)}
            disabled={disabled}
            onChange={(event) => onChange({ ...cost, amount: clampInt(event.target.value, 1, MAX_COST_AMOUNT) })}
            className="h-8 w-16 font-mono text-xs tabular-nums"
          />
        </>
      ) : null}
      {kind === "points" ? (
        <>
          <Input
            type="number"
            inputMode="numeric"
            min={1}
            max={MAX_POINTS}
            value={String(cost.amount ?? 1)}
            disabled={disabled}
            onChange={(event) => onChange({ ...cost, amount: clampInt(event.target.value, 1, MAX_POINTS) })}
            className="h-8 w-28 font-mono text-xs tabular-nums"
          />
          <span className="shrink-0 text-muted-foreground">积分</span>
        </>
      ) : null}
    </div>
  );
}

/**
 * 对照总览：行是规则（列表顺序即优先级），列是受众，格子里是规则对这一类人直接写的对照。
 * 这里只罗列配置；一个号码对一个人的实际结论要看预览（前面的规则会先接走或拦下）。
 */
export function NumberAccessMatrix({
  rules,
  audiences,
  patterns,
  selectedId,
  onSelect
}: {
  rules: NumberRule[];
  audiences: NumberAudience[];
  patterns: NumberPattern[];
  selectedId?: string;
  onSelect: (id: string) => void;
}) {
  if (!rules.length) return <p className="py-6 text-center text-xs text-muted-foreground">暂无规则</p>;
  return (
    <div className="-mx-4 overflow-x-auto sm:-mx-5">
      <table className="w-full text-xs" style={{ minWidth: 260 + audiences.length * 128 }}>
        <thead>
          <tr className="border-b bg-muted/30 text-muted-foreground">
            <th className="sticky left-0 z-[1] h-8 bg-muted px-4 text-left font-medium sm:pl-5">规则</th>
            {audiences.map((audience) => (
              <th key={audience.key} className="h-8 px-2 text-left font-medium whitespace-nowrap">
                {audience.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rules.map((rule, index) => (
            <tr
              key={rule.id}
              onClick={() => onSelect(rule.id)}
              className={cn(
                "cursor-pointer border-b last:border-b-0 hover:bg-accent/30",
                !rule.enabled && "opacity-50",
                rule.id === selectedId && "bg-emerald-500/5"
              )}
            >
              <td className="sticky left-0 z-[1] max-w-[260px] bg-card px-4 py-2 sm:pl-5">
                <div className="flex items-center gap-1.5">
                  <span className="w-5 shrink-0 font-mono text-[10px] text-muted-foreground tabular-nums">{index + 1}</span>
                  <span className="truncate font-medium">{rule.name || "未命名"}</span>
                  {rule.tier !== undefined && rule.tier !== null ? <NumberTierBadge tier={rule.tier} /> : null}
                </div>
                <div className="truncate pl-6.5 text-[10px] text-muted-foreground">{describeMatcher(rule.match, patterns)}</div>
              </td>
              {audiences.map((audience) => {
                const row = (rule.access ?? []).find((item) => audienceKey(item.audience, item.tierId) === audience.key);
                return (
                  <td key={audience.key} className="px-2 py-2 align-top">
                    {row ? (
                      <div className="space-y-0.5">
                        <div className="flex flex-wrap gap-1">
                          {row.pick ? <span className="rounded bg-emerald-500/10 px-1 text-[10px] text-emerald-700 dark:text-emerald-300">自选</span> : null}
                          {row.draw ? (
                            <span className="rounded bg-sky-500/10 px-1 text-[10px] text-sky-700 dark:text-sky-300">
                              摇号{row.drawWeight ? ` ${row.drawWeight}` : ""}
                            </span>
                          ) : null}
                          {!row.pick && !row.draw ? <span className="text-[10px] text-muted-foreground">仅保留资格</span> : null}
                        </div>
                        {row.pick ? <div className="text-[10px] text-muted-foreground">{costLabel(row.cost)}</div> : null}
                      </div>
                    ) : rule.exclusive ? (
                      <span className="text-[10px] text-red-600/80 dark:text-red-400/80">拦下</span>
                    ) : (
                      <span className="text-muted-foreground/60">—</span>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
