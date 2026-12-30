"use client";

import { useState } from "react";
import { Check, Minus, ShieldQuestion } from "lucide-react";

import { Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import type { OrgMemberAccess } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgMemberAccessQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { EmptyState } from "../org-kit";
import { Loadable, LoadError, Panel, placeholders, useOrgMeta } from "../section-kit";
import { allPermissions } from "../roles/permission-meta";

type Item = OrgMemberAccess["items"][number];
const PLACEHOLDER: Item[] = placeholders(8, (i) => ({
  code: `p-${i}`, name: "权限名称", group: i < 4 ? "分组一" : "分组二", wide: true, sources: ["权限来源"],
}));

/** 权限解释：每项权限有没有、从哪来、全组织生效还是只在部分部门 */
export function MemberAccessTab({ adminId }: { adminId: number }) {
  const { orgId } = useOrg();
  const { meta } = useOrgMeta();
  const query = useOrgMemberAccessQuery(orgId, adminId);
  const [view, setView] = useState<"held" | "missing" | "all">("held");
  if (query.error && !query.data) return <LoadError error={query.error} onRetry={() => query.refetch()} />;

  const items = query.data?.items ?? PLACEHOLDER;
  const held = items.filter((i) => i.sources.length > 0);
  const shown = view === "held" ? held : view === "missing" ? items.filter((i) => i.sources.length === 0) : items;
  const groups = new Map<string, Item[]>();
  for (const item of shown) groups.set(item.group, [...(groups.get(item.group) ?? []), item]);
  const danger = new Set(allPermissions(meta).filter((p) => p.danger).map((p) => p.code));
  // group 可能是分组键，也可能已经是名称
  const groupName = (key: string) => meta?.permissionCatalog.find((g) => g.key === key)?.name ?? key;
  const scopes = query.data?.access.scopes ?? [];

  return (
    <Loadable loading={query.isLoading}>
      <div className="grid gap-4">
        <Segmented
          ariaLabel="权限筛选"
          value={view}
          onChange={setView}
          options={[
            { value: "held", label: `已有 ${held.length}` },
            { value: "missing", label: `没有 ${items.length - held.length}` },
            { value: "all", label: "全部" },
          ]}
        />
        {scopes.length > 0 ? (
          <div className="flex flex-wrap gap-1.5">
            {scopes.map((s, i) => (
              <Badge key={`${s.source}-${i}`} variant="outline" size="sm">
                {s.label}
                <span className="text-muted-foreground tabular-nums">{s.deptIds.length} 个部门</span>
              </Badge>
            ))}
          </div>
        ) : null}
        {shown.length === 0 ? <Panel><EmptyState icon={ShieldQuestion} title="暂无权限" /></Panel> : null}
        {[...groups].map(([group, rows]) => (
          <Panel key={group}>
            <h4 className="border-b px-4 py-2.5 text-xs font-medium text-muted-foreground">{groupName(group)}</h4>
            <ul className="divide-y">
              {rows.map((item) => {
                const has = item.sources.length > 0;
                return (
                  <li key={item.code} className="flex items-start gap-3 px-4 py-2.5">
                    <span
                      aria-label={has ? "已有" : "没有"}
                      role="img"
                      className={cn(
                        "mt-0.5 grid size-4 shrink-0 place-items-center rounded-full",
                        has ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400" : "bg-muted text-muted-foreground",
                      )}
                    >
                      {has ? <Check className="size-3" /> : <Minus className="size-3" />}
                    </span>
                    <div className="grid min-w-0 flex-1 gap-1">
                      <span className={cn("flex items-center gap-1.5 text-sm", !has && "text-muted-foreground")}>
                        {item.name}
                        {danger.has(item.code) ? <Badge variant="danger" size="sm">高危</Badge> : null}
                      </span>
                      {has ? (
                        <span className="flex flex-wrap gap-1">
                          {item.sources.map((s) => <Badge key={s} variant="secondary" size="sm">{s}</Badge>)}
                        </span>
                      ) : null}
                    </div>
                    {has ? <Badge variant={item.wide ? "success" : "info"} size="sm">{item.wide ? "全组织" : "限部门"}</Badge> : null}
                  </li>
                );
              })}
            </ul>
          </Panel>
        ))}
      </div>
    </Loadable>
  );
}
