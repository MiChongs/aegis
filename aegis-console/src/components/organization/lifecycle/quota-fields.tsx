"use client";

import { useId } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { Organization, OrgQuota } from "@/lib/api/organization";
import { fromLocalDateValue, localDateKey, toLocalDateInputValue } from "@/lib/datetime";
import { Field } from "../section-kit";

export type QuotaForm = { memberLimit: string; deptLimit: string; appLimit: string; expires: string };

export const EMPTY_QUOTA: QuotaForm = { memberLimit: "", deptLimit: "", appLimit: "", expires: "" };

const show = (n: number) => (n > 0 ? String(n) : "");

export function quotaFormOf(org: Pick<Organization, "quota" | "expiresAt">): QuotaForm {
  return {
    memberLimit: show(org.quota.memberLimit),
    deptLimit: show(org.quota.deptLimit),
    appLimit: show(org.quota.appLimit),
    expires: toLocalDateInputValue(org.expiresAt ?? null),
  };
}

/** 0 = 不限；有效期取当天结束，null = 长期 */
export function quotaPayload(form: QuotaForm): OrgQuota & { expiresAt: string | null } {
  return {
    memberLimit: Number(form.memberLimit) || 0,
    deptLimit: Number(form.deptLimit) || 0,
    appLimit: Number(form.appLimit) || 0,
    expiresAt: fromLocalDateValue(form.expires, "end") ?? null,
  };
}

const LIMITS = [
  ["memberLimit", "成员上限"],
  ["deptLimit", "部门上限"],
  ["appLimit", "应用上限"],
] as const;

function inYears(years: number) {
  const now = new Date();
  return localDateKey(new Date(now.getFullYear() + years, now.getMonth(), now.getDate()));
}

export function QuotaFields({ value, onChange, usage }: {
  value: QuotaForm;
  onChange: (value: QuotaForm) => void;
  /** 当前用量，显示在标签右侧 */
  usage?: { memberLimit: number; deptLimit: number; appLimit: number };
}) {
  const id = useId();
  return (
    <div className="grid gap-4">
      <div className="grid gap-3 sm:grid-cols-3">
        {LIMITS.map(([key, label]) => (
          <Field
            key={key}
            label={label}
            htmlFor={`${id}-${key}`}
            aside={usage ? <span className="text-xs text-muted-foreground tabular-nums">已用 {usage[key]}</span> : undefined}
          >
            <Input
              id={`${id}-${key}`}
              inputMode="numeric"
              placeholder="不限"
              value={value[key]}
              onChange={(e) => onChange({ ...value, [key]: e.target.value.replace(/\D/g, "").slice(0, 9) })}
            />
          </Field>
        ))}
      </div>
      <Field label="有效期至" htmlFor={`${id}-expires`}>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id={`${id}-expires`}
            type="date"
            className="w-44"
            value={value.expires}
            onChange={(e) => onChange({ ...value, expires: e.target.value })}
          />
          <Button type="button" size="sm" variant={value.expires ? "outline" : "secondary"} aria-pressed={!value.expires} onClick={() => onChange({ ...value, expires: "" })}>
            长期
          </Button>
          <Button type="button" size="sm" variant="outline" onClick={() => onChange({ ...value, expires: inYears(1) })}>1 年</Button>
          <Button type="button" size="sm" variant="outline" onClick={() => onChange({ ...value, expires: inYears(3) })}>3 年</Button>
        </div>
      </Field>
    </div>
  );
}
