"use client";

import { Fragment, useState } from "react";
import { Check, TriangleAlert } from "lucide-react";

import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import type { OrgBuiltinRole, OrgRole } from "@/lib/api/organization";
import { cn } from "@/lib/utils";
import { EmptyState } from "../org-kit";
import { Panel, Toolbar, useOrgMeta } from "../section-kit";
import { expandPermissions } from "./permission-meta";

type Column = { key: string; name: string; builtin: boolean; held: Set<string> };

/** 角色 × 权限对比。列可以点掉，只留要比的几个；「只看差异」隐去所有列都一样的行 */
export function RoleMatrix({ builtin, roles, onOpen }: {
  builtin: OrgBuiltinRole[];
  roles: OrgRole[];
  onOpen: (key: string) => void;
}) {
  const { meta } = useOrgMeta();
  const [hidden, setHidden] = useState<string[]>([]);
  const [diffOnly, setDiffOnly] = useState(false);

  const columns: Column[] = [
    ...builtin.map((r) => ({
      key: r.key, name: r.name, builtin: true, held: new Set(expandPermissions(meta, meta?.rolePermissions[r.key] ?? [])),
    })),
    ...roles.map((r) => ({ key: r.id, name: r.name, builtin: false, held: new Set(expandPermissions(meta, r.permissions)) })),
  ];
  const shown = columns.filter((c) => !hidden.includes(c.key));
  const differs = (code: string) => new Set(shown.map((c) => c.held.has(code))).size > 1;
  const groups = (meta?.permissionCatalog ?? [])
    .map((g) => ({ ...g, permissions: g.permissions.filter((p) => !diffOnly || differs(p.code)) }))
    .filter((g) => g.permissions.length > 0);

  return (
    <div className="grid gap-3">
      <Toolbar>
        <div role="group" aria-label="对比的角色" className="flex flex-wrap gap-1.5">
          {columns.map((c) => {
            const on = !hidden.includes(c.key);
            return (
              <button
                key={c.key}
                type="button"
                aria-pressed={on}
                onClick={() => setHidden(on ? [...hidden, c.key] : hidden.filter((k) => k !== c.key))}
                className={cn(
                  "h-7 rounded-full border px-3 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/50",
                  on ? "border-foreground/30 bg-card font-medium" : "text-muted-foreground line-through",
                )}
              >
                {c.name}
              </button>
            );
          })}
        </div>
        <Label className="ml-auto flex h-8 items-center gap-2 text-xs font-normal">
          <Checkbox checked={diffOnly} onCheckedChange={(on) => setDiffOnly(on === true)} />
          只看差异
        </Label>
      </Toolbar>
      <Panel>
        {shown.length === 0 || groups.length === 0 ? <EmptyState icon={Check} title={shown.length === 0 ? "暂无角色" : "暂无差异"} /> : (
          <div className="max-h-[70svh] overflow-auto">
            <table className="w-full border-separate border-spacing-0 text-sm">
              <thead>
                <tr>
                  <th scope="col" className="sticky top-0 left-0 z-20 min-w-44 border-b bg-card px-4 py-3 text-left text-xs font-medium text-muted-foreground">权限</th>
                  {shown.map((c) => (
                    <th key={c.key} scope="col" className="sticky top-0 z-10 min-w-24 border-b bg-card px-2 py-3 text-center text-xs font-medium">
                      <button
                        type="button"
                        onClick={() => onOpen(c.key)}
                        className="max-w-28 truncate rounded px-1 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50"
                      >
                        {c.name}
                      </button>
                      <span className="block font-normal text-muted-foreground tabular-nums">{c.held.size}</span>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {groups.map((g) => (
                  <Fragment key={g.key}>
                    <tr>
                      <th scope="rowgroup" className="sticky left-0 z-[1] bg-muted px-4 py-1.5 text-left text-xs font-medium">{g.name}</th>
                      <td colSpan={shown.length} className="bg-muted" />
                    </tr>
                    {g.permissions.map((p) => (
                      <tr key={p.code} className="group/row">
                        <th scope="row" className="sticky left-0 z-[1] border-b bg-card px-4 py-2 text-left font-normal group-hover/row:bg-accent">
                          <span className="flex items-center gap-1.5">
                            {p.name}
                            {p.danger ? <TriangleAlert aria-label="高危" className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" /> : null}
                          </span>
                        </th>
                        {shown.map((c) => (
                          <td key={c.key} className="border-b px-2 py-2 text-center group-hover/row:bg-accent">
                            {c.held.has(p.code) ? (
                              <Check aria-label="有" className="mx-auto size-4 text-emerald-600 dark:text-emerald-400" />
                            ) : (
                              <span aria-label="无" role="img" className="mx-auto block h-px w-2.5 bg-muted-foreground/40" />
                            )}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}
