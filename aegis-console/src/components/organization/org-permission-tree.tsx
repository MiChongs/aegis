"use client";

import { Check, Minus, TriangleAlert } from "lucide-react";

import { Checkbox } from "@/components/ui/checkbox";
import { Skeleton } from "@/components/ui/skeleton";
import { useOrgMetadataQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";

/** 权限勾选，完全由后端下发的目录驱动；value 里的 "*" 代表全部 */
export function PermissionTree({ value, onChange, readOnly, scopableOnly, allowed }: {
  value: string[];
  onChange?: (value: string[]) => void;
  readOnly?: boolean;
  /** 只列能限定到部门的权限 */
  scopableOnly?: boolean;
  /** 可授予的范围，超出的置灰；缺省不限 */
  allowed?: string[];
}) {
  const { data: meta } = useOrgMetadataQuery();
  if (!meta) {
    return (
      <div className="grid gap-3 sm:grid-cols-2">
        {[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-28 rounded-xl" />)}
      </div>
    );
  }

  const all = value.includes("*");
  const selected = new Set(value);
  const has = (code: string) => all || selected.has(code);
  const grantable = allowed && !allowed.includes("*") ? new Set(allowed) : null;
  const locked = readOnly || !onChange;
  const update = (codes: string[], on: boolean) => {
    const next = new Set(value);
    for (const code of codes) {
      if (on) next.add(code);
      else next.delete(code);
    }
    onChange?.([...next]);
  };

  return (
    <div className="grid items-start gap-3 sm:grid-cols-2">
      {meta.permissionCatalog.map((group) => {
        const items = group.permissions.filter((p) => !scopableOnly || p.scopable);
        if (items.length === 0) return null;
        const count = items.filter((p) => has(p.code)).length;
        const editable = items.filter((p) => !grantable || grantable.has(p.code));
        const full = editable.length > 0 && editable.every((p) => has(p.code));
        return (
          <fieldset key={group.key} className="min-w-0 rounded-xl border">
            <legend className="sr-only">{group.name}</legend>
            <div className="flex h-9 items-center gap-2 border-b px-3 text-sm font-medium">
              {locked ? null : (
                <Checkbox
                  aria-label={`全选${group.name}`}
                  checked={full ? true : count > 0 ? "indeterminate" : false}
                  disabled={editable.length === 0}
                  onCheckedChange={() => update(editable.map((p) => p.code), !full)}
                  className="data-[state=indeterminate]:border-primary data-[state=indeterminate]:[&_svg]:opacity-40"
                />
              )}
              <span className="min-w-0 flex-1 truncate">{group.name}</span>
              <span className="text-xs font-normal text-muted-foreground tabular-nums">{count}/{items.length}</span>
            </div>
            <div className="grid p-1">
              {items.map((p) => {
                const on = has(p.code);
                const disabled = Boolean(grantable && !grantable.has(p.code));
                const name = (
                  <>
                    <span className="min-w-0 flex-1">{p.name}</span>
                    {p.danger ? <TriangleAlert aria-label="高危" className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" /> : null}
                  </>
                );
                if (locked) {
                  return (
                    <div key={p.code} className={cn("flex min-h-8 items-center gap-2 px-2 text-sm", !on && "text-muted-foreground")}>
                      {on ? (
                        <Check aria-label="已授予" className="size-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
                      ) : (
                        <Minus aria-label="未授予" className="size-4 shrink-0 opacity-40" />
                      )}
                      {name}
                    </div>
                  );
                }
                return (
                  <label
                    key={p.code}
                    className={cn(
                      "flex min-h-8 items-center gap-2 rounded-lg px-2 text-sm",
                      disabled ? "cursor-not-allowed opacity-50" : "cursor-pointer hover:bg-accent",
                    )}
                  >
                    <Checkbox checked={on} disabled={disabled} onCheckedChange={(next) => update([p.code], next === true)} />
                    {name}
                  </label>
                );
              })}
            </div>
          </fieldset>
        );
      })}
    </div>
  );
}
