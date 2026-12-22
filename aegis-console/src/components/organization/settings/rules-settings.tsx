"use client";

import { useId, useState, type ReactNode } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { OrgRules } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgRulesMutation } from "@/lib/org-hooks";
import { SectionCard, toastError } from "../org-kit-base";
import { useOrgMeta } from "../section-kit";
import { SaveBar } from "./save-bar";

const clamp = (value: string, min: number, max: number) => Math.min(max, Math.max(min, Number(value.replace(/\D/g, "")) || min));

export function RulesSettings() {
  const id = useId();
  const { org, orgId, can, writable } = useOrg();
  const { meta } = useOrgMeta();
  const save = useOrgRulesMutation(orgId);
  const [draft, setDraft] = useState<OrgRules | null>(null);
  // 天数编辑时允许暂时为空，失焦再收进范围
  const [days, setDays] = useState<string | null>(null);
  const rules = draft ?? org.rules;
  const patch = (next: Partial<OrgRules>) => setDraft({ ...rules, ...next });
  const patchNo = (next: Partial<OrgRules["employeeNo"]>) => patch({ employeeNo: { ...rules.employeeNo, ...next } });
  const disabled = !writable || !can("org:rules:write");
  const dirty = draft !== null && JSON.stringify(draft) !== JSON.stringify(org.rules);
  const reset = () => {
    setDraft(null);
    setDays(null);
  };
  const { auto, prefix, digits } = rules.employeeNo;

  return (
    <SectionCard
      title="规则"
      actions={!disabled && meta ? (
        <Button type="button" size="xs" variant="ghost" onClick={() => { setDraft(meta.defaultRules); setDays(null); }}>恢复默认</Button>
      ) : undefined}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!dirty || save.isPending) return;
          save.mutate(rules, {
            onSuccess: () => {
              toast.success("已保存");
              reset();
            },
            onError: toastError,
          });
        }}
      >
        <fieldset disabled={disabled} className="min-w-0 divide-y">
          <Rule label="自动发放工号" htmlFor={`${id}-auto`}>
            <Switch id={`${id}-auto`} checked={auto} onCheckedChange={(on) => patchNo({ auto: on })} />
          </Rule>
          {auto ? (
            <Rule label="工号格式">
              <div className="flex flex-wrap items-center justify-end gap-2">
                <Input aria-label="前缀" placeholder="前缀" maxLength={16} className="w-28 font-mono" value={prefix} onChange={(e) => patchNo({ prefix: e.target.value.trim() })} />
                <ToggleGroup
                  type="single"
                  variant="outline"
                  aria-label="流水位数"
                  value={String(digits)}
                  onValueChange={(v) => v && patchNo({ digits: Number(v) })}
                >
                  {[...new Set([3, 4, 5, 6, 8, digits])].sort((a, b) => a - b).map((n) => (
                    <ToggleGroupItem key={n} value={String(n)} aria-label={`${n} 位`}>{n}</ToggleGroupItem>
                  ))}
                </ToggleGroup>
                <span className="rounded-md bg-muted px-2 py-1 font-mono text-xs text-muted-foreground" aria-label="示例">
                  {prefix}{"1".padStart(Math.max(1, digits), "0")}
                </span>
              </div>
            </Rule>
          ) : null}
          <Rule label="负责人管理所辖部门" htmlFor={`${id}-leader`}>
            <Switch id={`${id}-leader`} checked={rules.leaderManage} onCheckedChange={(on) => patch({ leaderManage: on })} />
          </Rule>
          <Rule label="成员可自行退出" htmlFor={`${id}-leave`}>
            <Switch id={`${id}-leave`} checked={rules.allowSelfLeave} onCheckedChange={(on) => patch({ allowSelfLeave: on })} />
          </Rule>
          <Rule label="成员可见范围">
            <ToggleGroup
              type="single"
              variant="outline"
              aria-label="成员可见范围"
              value={rules.memberVisibility}
              onValueChange={(v) => v && patch({ memberVisibility: v as OrgRules["memberVisibility"] })}
            >
              <ToggleGroupItem value="all">全组织</ToggleGroupItem>
              <ToggleGroupItem value="dept">所在部门</ToggleGroupItem>
            </ToggleGroup>
          </Rule>
          <Rule label="邀请有效天数" htmlFor={`${id}-days`}>
            <Input
              id={`${id}-days`}
              inputMode="numeric"
              className="w-24 text-right tabular-nums"
              value={days ?? String(rules.inviteExpireDays)}
              onChange={(e) => {
                const text = e.target.value.replace(/\D/g, "").slice(0, 2);
                setDays(text);
                if (text) patch({ inviteExpireDays: clamp(text, 1, 90) });
              }}
              onBlur={() => setDays(null)}
            />
          </Rule>
        </fieldset>
        <SaveBar dirty={dirty} pending={save.isPending} onReset={reset} />
      </form>
    </SectionCard>
  );
}

function Rule({ label, htmlFor, children }: { label: string; htmlFor?: string; children: ReactNode }) {
  return (
    <div className="flex min-h-15 flex-wrap items-center justify-between gap-x-6 gap-y-2 py-3">
      {htmlFor ? <label htmlFor={htmlFor} className="text-sm font-medium">{label}</label> : <span className="text-sm font-medium">{label}</span>}
      {children}
    </div>
  );
}
