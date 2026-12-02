"use client";

import { useState } from "react";
import { ArrowDown, ArrowUp, Copy, Grid3x3, ListOrdered, Plus, ShieldCheck, Stethoscope, Trash2, Users } from "lucide-react";
import { FieldGroup, SectionCard } from "@/components/apps/app-config-primitives";
import { Section } from "@/components/users/detail/kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  NUMBER_TIERS,
  type NumberCatalog,
  type NumberIssue,
  type NumberIssueLevel,
  type NumberPreview,
  type NumberRule,
  type NumberSettings
} from "@/lib/api/user-number";
import { cn } from "@/lib/utils";
import { NumberAccessEditor, NumberAccessMatrix } from "./number-rule-access";
import { NumberRuleEditor } from "./number-rule-editor";
import { NumberRulePreview, type NumberProbe } from "./number-rule-preview";
import { audienceLabel, audiencesOf, blankRule, copyRule, describeMatcher, ISSUE_META } from "./number-rule-shared";
import { NumberSaveBar } from "./number-save-bar";
import { NumberSettingsLogSection } from "./number-settings-log";
import { NumberTierBadge } from "./number-shared";

/**
 * 「规则」视图（docs/user-number.md「号码规则」）：规则列表（顺序即优先级）、选中规则的编辑与对照表、
 * 对照总览、预览、体检结论与改动日志。
 *
 * 规则与设置是同一份草稿（区块骨架持有），保存走同一个保存条：规则的增删改只是草稿里 rules 数组的变化。
 * 体检与预览是同一个请求（骨架里防抖后发），结论按 ruleId 挂到规则上，点一条跳到那条规则。
 */

const ISSUE_ORDER: NumberIssueLevel[] = ["error", "warning", "info"];

export function NumberRulesPanel({
  appKey,
  settings,
  saved,
  catalog,
  loading,
  dirty,
  canWrite,
  localError,
  issues,
  checking,
  probe,
  onProbeChange,
  preview,
  previewFetching,
  previewError,
  onChange,
  onReset,
  onSaved
}: {
  appKey: string;
  settings: NumberSettings;
  saved?: NumberSettings;
  catalog?: NumberCatalog;
  loading: boolean;
  dirty: boolean;
  canWrite: boolean;
  localError: string | null;
  issues: NumberIssue[];
  checking: boolean;
  probe: NumberProbe;
  onProbeChange: (next: NumberProbe) => void;
  preview?: NumberPreview;
  previewFetching: boolean;
  previewError: unknown;
  onChange: (next: NumberSettings) => void;
  onReset: () => void;
  onSaved: () => void;
}) {
  const rules = settings.rules ?? [];
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const selectedIndex = Math.max(
    0,
    rules.findIndex((rule) => rule.id === selectedId)
  );
  const selected = rules[selectedIndex] as NumberRule | undefined;
  const readOnly = !canWrite;
  const audiences = audiencesOf(catalog?.rules);
  const patterns = catalog?.patterns ?? [];
  const tiers = catalog?.tiers?.length ? catalog.tiers : NUMBER_TIERS;
  const maxRules = catalog?.rules?.maxRules ?? 100;

  const setRules = (next: NumberRule[]) => onChange({ ...settings, rules: next });
  const updateRule = (index: number, next: NumberRule) => setRules(rules.map((rule, i) => (i === index ? next : rule)));

  const select = (id: string) => {
    setSelectedId(id);
    window.requestAnimationFrame(() => document.getElementById("number-rule-editor")?.scrollIntoView({ behavior: "smooth", block: "start" }));
  };

  const add = () => {
    const rule = blankRule();
    setRules([...rules, rule]);
    setSelectedId(rule.id);
  };

  const duplicate = (index: number) => {
    const rule = copyRule(rules[index]);
    setRules([...rules.slice(0, index + 1), rule, ...rules.slice(index + 1)]);
    setSelectedId(rule.id);
  };

  const remove = (index: number) => {
    const next = rules.filter((_, i) => i !== index);
    setRules(next);
    setSelectedId(next[Math.min(index, next.length - 1)]?.id ?? null);
  };

  const move = (index: number, delta: number) => {
    const target = index + delta;
    if (target < 0 || target >= rules.length) return;
    const next = [...rules];
    [next[index], next[target]] = [next[target], next[index]];
    setRules(next);
  };

  const issuesByRule = new Map<string, NumberIssue[]>();
  for (const issue of issues) {
    if (!issue.ruleId) continue;
    issuesByRule.set(issue.ruleId, [...(issuesByRule.get(issue.ruleId) ?? []), issue]);
  }

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-64 w-full rounded-2xl" />
        <Skeleton className="h-48 w-full rounded-2xl" />
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <IssuesCard issues={issues} rules={rules} checking={checking} onSelect={select} />

      <div className="grid gap-4 xl:grid-cols-[340px_minmax(0,1fr)]">
        <SectionCard
          icon={<ListOrdered className="size-4" />}
          title="规则"
          aside={
            <span className="flex items-center gap-2">
              <Badge variant="outline">
                {rules.length} / {maxRules}
              </Badge>
              {readOnly ? null : (
                <Button size="sm" className="h-8 gap-1.5" disabled={rules.length >= maxRules} onClick={add}>
                  <Plus className="size-3.5" />
                  新增
                </Button>
              )}
            </span>
          }
        >
          {rules.length === 0 ? (
            <p className="py-6 text-center text-xs text-muted-foreground">暂无规则</p>
          ) : (
            <ul className="-mx-2 space-y-1">
              {rules.map((rule, index) => {
                const ruleIssues = issuesByRule.get(rule.id) ?? [];
                const errorCount = ruleIssues.filter((issue) => issue.level === "error").length;
                const warnCount = ruleIssues.filter((issue) => issue.level === "warning").length;
                const access = rule.access ?? [];
                const who = access.length
                  ? access.map((row) => audienceLabel(row.audience, row.tierId, audiences)).join("、")
                  : rule.exclusive
                    ? "仅管理员指定"
                    : "无对照";
                const active = selected?.id === rule.id;
                return (
                  <li key={rule.id}>
                    <div
                      role="button"
                      tabIndex={0}
                      onClick={() => setSelectedId(rule.id)}
                      onKeyDown={(event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          setSelectedId(rule.id);
                        }
                      }}
                      className={cn(
                        "group rounded-xl px-2 py-2 transition-colors",
                        active ? "bg-emerald-500/10 ring-1 ring-inset ring-emerald-500/30" : "hover:bg-muted"
                      )}
                    >
                      <div className="flex items-center gap-2">
                        <span className="w-5 shrink-0 text-center font-mono text-[10px] text-muted-foreground tabular-nums">{index + 1}</span>
                        <span className={cn("min-w-0 flex-1 truncate text-xs font-medium", !rule.enabled && "text-muted-foreground line-through")}>
                          {rule.name || "未命名"}
                        </span>
                        {errorCount ? <span className="size-2 shrink-0 rounded-full bg-red-500" aria-label={`${errorCount} 条错误`} /> : null}
                        {!errorCount && warnCount ? <span className="size-2 shrink-0 rounded-full bg-amber-500" aria-label={`${warnCount} 条提醒`} /> : null}
                        <span onClick={(event) => event.stopPropagation()} onKeyDown={(event) => event.stopPropagation()}>
                          <Switch
                            checked={rule.enabled}
                            disabled={readOnly}
                            aria-label={rule.enabled ? "停用" : "启用"}
                            onCheckedChange={(enabled) => updateRule(index, { ...rule, enabled })}
                            className="scale-75"
                          />
                        </span>
                      </div>
                      <div className="mt-1 space-y-1 pl-7">
                        <div className="truncate text-[11px] text-muted-foreground">{describeMatcher(rule.match, patterns)}</div>
                        <div className="flex flex-wrap items-center gap-1">
                          {rule.tier !== undefined && rule.tier !== null ? <NumberTierBadge tier={rule.tier} tiers={tiers} /> : null}
                          {rule.exclusive ? (
                            <Badge variant="danger" size="sm" className="gap-0.5">
                              <ShieldCheck className="size-3" />
                              独占
                            </Badge>
                          ) : null}
                          <span className="inline-flex min-w-0 items-center gap-1 text-[11px] text-muted-foreground">
                            <Users className="size-3 shrink-0" />
                            <span className="truncate">{who}</span>
                          </span>
                        </div>
                      </div>
                      {readOnly ? null : (
                        <div
                          className={cn("mt-1 flex justify-end gap-0.5 pl-7", active ? "flex" : "hidden group-hover:flex group-focus-within:flex")}
                          onClick={(event) => event.stopPropagation()}
                          onKeyDown={(event) => event.stopPropagation()}
                        >
                          <IconAction label="上移" disabled={index === 0} onClick={() => move(index, -1)}>
                            <ArrowUp className="size-3" />
                          </IconAction>
                          <IconAction label="下移" disabled={index === rules.length - 1} onClick={() => move(index, 1)}>
                            <ArrowDown className="size-3" />
                          </IconAction>
                          <IconAction label="复制" disabled={rules.length >= maxRules} onClick={() => duplicate(index)}>
                            <Copy className="size-3" />
                          </IconAction>
                          <IconAction label="删除" destructive onClick={() => remove(index)}>
                            <Trash2 className="size-3" />
                          </IconAction>
                        </div>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </SectionCard>

        <div id="number-rule-editor" className="min-w-0 scroll-mt-4">
          {selected ? (
            <SectionCard icon={<ShieldCheck className="size-4" />} title={`第 ${selectedIndex + 1} 条：${selected.name || "未命名"}`}>
              <div className="space-y-5">
                <NumberRuleEditor
                  rule={selected}
                  catalog={catalog?.rules}
                  patterns={patterns}
                  tiers={tiers}
                  appRetention={settings.retention}
                  disabled={readOnly}
                  onChange={(next) => updateRule(selectedIndex, next)}
                />
                <FieldGroup label="尾数规则与会员档位对照">
                  <NumberAccessEditor
                    access={selected.access ?? []}
                    audiences={audiences}
                    costKinds={catalog?.rules?.costKinds}
                    disabled={readOnly}
                    onChange={(access) => updateRule(selectedIndex, { ...selected, access })}
                  />
                </FieldGroup>
                {(issuesByRule.get(selected.id) ?? []).length ? (
                  <IssueList issues={issuesByRule.get(selected.id) ?? []} />
                ) : null}
              </div>
            </SectionCard>
          ) : (
            <SectionCard icon={<ShieldCheck className="size-4" />} title="规则">
              <p className="py-10 text-center text-xs text-muted-foreground">暂无规则</p>
            </SectionCard>
          )}
        </div>
      </div>

      <SectionCard icon={<Grid3x3 className="size-4" />} title="对照总览">
        <NumberAccessMatrix rules={rules} audiences={audiences} patterns={patterns} selectedId={selected?.id} onSelect={select} />
      </SectionCard>

      <NumberRulePreview
        appKey={appKey}
        probe={probe}
        onProbeChange={onProbeChange}
        preview={preview}
        fetching={previewFetching}
        error={previewError}
        tiers={tiers}
        defaultLength={settings.defaultLength}
        appRetention={settings.retention}
        onSelectRule={select}
      />

      <NumberSettingsLogSection appKey={appKey} />

      <NumberSaveBar
        appKey={appKey}
        settings={settings}
        saved={saved}
        dirty={dirty}
        canWrite={canWrite}
        localError={localError}
        issues={issues}
        checking={checking}
        onReset={onReset}
        onSaved={onSaved}
      />
    </div>
  );
}

function IconAction({
  label,
  disabled,
  destructive,
  onClick,
  children
}: {
  label: string;
  disabled?: boolean;
  destructive?: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <Button
      size="icon"
      variant="ghost"
      title={label}
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className={cn("size-6 text-muted-foreground", destructive && "hover:text-destructive")}
    >
      {children}
    </Button>
  );
}

/** 体检结论按 error / warning / info 分组；带 ruleId 的点了跳到那条规则 */
function IssuesCard({
  issues,
  rules,
  checking,
  onSelect
}: {
  issues: NumberIssue[];
  rules: NumberRule[];
  checking: boolean;
  onSelect: (id: string) => void;
}) {
  const counts = ISSUE_ORDER.map((level) => ({ level, count: issues.filter((issue) => issue.level === level).length }));
  return (
    <Section
      title="体检"
      icon={Stethoscope}
      tone={counts[0].count ? "danger" : counts[1].count ? "warning" : "success"}
      actions={
        <span className="flex items-center gap-1.5">
          {checking ? <span className="text-[11px] text-muted-foreground">体检中</span> : null}
          {counts.map(({ level, count }) =>
            count ? (
              <Badge key={level} variant={level === "error" ? "danger" : level === "warning" ? "warning" : "info"} size="sm">
                {ISSUE_META[level].label} {count}
              </Badge>
            ) : null
          )}
          {issues.length === 0 && !checking ? <Badge variant="success" size="sm">未发现问题</Badge> : null}
        </span>
      }
    >
      {issues.length ? (
        <div className="space-y-3">
          {ISSUE_ORDER.map((level) => {
            const group = issues.filter((issue) => issue.level === level);
            if (!group.length) return null;
            return <IssueList key={level} issues={group} rules={rules} onSelect={onSelect} />;
          })}
        </div>
      ) : null}
    </Section>
  );
}

function IssueList({ issues, rules, onSelect }: { issues: NumberIssue[]; rules?: NumberRule[]; onSelect?: (id: string) => void }) {
  return (
    <ul className="space-y-1">
      {issues.map((issue, index) => {
        const meta = ISSUE_META[issue.level] ?? ISSUE_META.info;
        const Icon = meta.icon;
        const target = issue.ruleId && rules?.some((rule) => rule.id === issue.ruleId) ? issue.ruleId : null;
        const body = (
          <>
            <Icon className={cn("mt-0.5 size-3.5 shrink-0", meta.className)} />
            <span className="min-w-0 flex-1">{issue.message}</span>
          </>
        );
        return (
          <li key={`${issue.level}-${issue.ruleId ?? ""}-${index}`}>
            {target && onSelect ? (
              <button type="button" onClick={() => onSelect(target)} className="flex w-full items-start gap-2 rounded-lg px-2 py-1 text-left text-xs hover:bg-accent/40">
                {body}
              </button>
            ) : (
              <div className="flex items-start gap-2 px-2 py-1 text-xs">{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
