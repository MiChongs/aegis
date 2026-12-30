"use client";

import { useState } from "react";
import { parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import { Grid3x3, List, Plus, ShieldCheck } from "lucide-react";

import { Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { OrgBuiltinRole, OrgRole } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgRolesQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { EmptyState } from "../org-kit";
import { Loadable, LoadError, Panel, SectionPage, Toolbar, placeholders, useOrgMeta } from "../section-kit";
import { BuiltinRoleDetail } from "./builtin-role-detail";
import { CreateRoleDialog, type RoleSource } from "./create-role-dialog";
import { CustomRoleDetail } from "./custom-role-detail";
import { RoleMatrix } from "./role-matrix";

const PARAMS = {
  /** 内置角色的键或自定义角色的 ID */
  role: parseAsString.withDefault(""),
  view: parseAsStringLiteral(["detail", "matrix"] as const).withDefault("detail"),
};

const PLACEHOLDER_ROLES: OrgRole[] = placeholders(3, (i) => ({
  id: `p-${i}`, orgId: "", roleKey: "", name: "角色名称", description: "", permissions: [], isDefault: false, memberCount: 1, createdAt: "", updatedAt: "",
}));
const PLACEHOLDER_BUILTIN: OrgBuiltinRole[] = placeholders(5, (i) => ({ key: `b-${i}`, name: "内置角色", description: "", level: 0 }));

export function RolesView() {
  return <SectionPage title="角色"><Content /></SectionPage>;
}

function Content() {
  const { orgId, canWide, writable } = useOrg();
  const { meta } = useOrgMeta();
  const [params, setParams] = useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
  const query = useOrgRolesQuery(orgId);
  const [creating, setCreating] = useState<{ source?: RoleSource } | null>(null);
  const canWrite = writable && canWide("org:role:write");
  const loading = query.isLoading || !meta;

  if (query.error && !query.data) return <LoadError error={query.error} onRetry={() => query.refetch()} />;
  const roles = loading ? PLACEHOLDER_ROLES : query.data?.roles ?? [];
  const builtin = loading ? PLACEHOLDER_BUILTIN : meta?.builtinRoles ?? [];
  const counts = query.data?.builtinCounts ?? {};
  const custom = roles.find((r) => r.id === params.role);
  const selectedBuiltin = builtin.find((r) => r.key === params.role) ?? (custom ? undefined : builtin[0]);
  const activeKey = custom?.id ?? selectedBuiltin?.key ?? "";
  const select = (role: string) => setParams({ role });

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        <Segmented
          ariaLabel="视图"
          value={params.view}
          onChange={(view) => setParams({ view })}
          options={[
            { value: "detail", label: <><List className="size-3.5" />角色</> },
            { value: "matrix", label: <><Grid3x3 className="size-3.5" />权限对比</> },
          ]}
        />
        {canWrite ? <Button size="sm" className="ml-auto" onClick={() => setCreating({})}><Plus />新建角色</Button> : null}
      </Toolbar>

      {params.view === "matrix" ? (
        <Loadable loading={loading}>
          <RoleMatrix builtin={builtin} roles={roles} onOpen={(role) => setParams({ role, view: "detail" })} />
        </Loadable>
      ) : (
        <div className="grid items-start gap-4 lg:grid-cols-[17rem_minmax(0,1fr)]">
          {/* 窄屏用下拉换角色，宽屏常驻列表 */}
          <div className="lg:hidden">
            <Select value={activeKey} onValueChange={select}>
              <SelectTrigger className="w-full bg-card" aria-label="角色"><SelectValue /></SelectTrigger>
              <SelectContent>
                {builtin.map((r) => <SelectItem key={r.key} value={r.key}>{r.name}</SelectItem>)}
                {roles.map((r) => <SelectItem key={r.id} value={r.id}>{r.name}</SelectItem>)}
              </SelectContent>
            </Select>
          </div>
          <Loadable loading={loading}>
            <Panel className="sticky top-4 hidden max-h-[calc(100svh-7rem)] overflow-y-auto p-2 lg:block">
              <nav aria-label="角色">
                <GroupTitle>内置角色</GroupTitle>
                {builtin.map((r) => (
                  <RoleRow key={r.key} name={r.name} count={counts[r.key] ?? 0} active={activeKey === r.key} onClick={() => select(r.key)} />
                ))}
                <GroupTitle>自定义角色</GroupTitle>
                {roles.length === 0 ? <p className="px-3 py-2 text-xs text-muted-foreground">暂无自定义角色</p> : null}
                {roles.map((r) => (
                  <RoleRow key={r.id} name={r.name} count={r.memberCount} isDefault={r.isDefault} active={activeKey === r.id} onClick={() => select(r.id)} />
                ))}
              </nav>
            </Panel>
          </Loadable>
          {loading ? <Panel className="min-h-96"><span className="sr-only">加载中</span></Panel>
            : custom ? (
              <CustomRoleDetail
                key={custom.id}
                role={custom}
                onCopy={canWrite ? () => setCreating({ source: { name: `${custom.name} 副本`, description: custom.description, permissions: custom.permissions } }) : undefined}
                onDeleted={() => setParams({ role: null })}
              />
            ) : selectedBuiltin ? (
              <BuiltinRoleDetail
                key={selectedBuiltin.key}
                role={selectedBuiltin}
                count={counts[selectedBuiltin.key] ?? 0}
                onCopy={canWrite ? () => setCreating({
                  source: {
                    name: `${selectedBuiltin.name} 副本`, description: "", permissions: meta?.rolePermissions[selectedBuiltin.key] ?? [],
                  },
                }) : undefined}
              />
            ) : <Panel><EmptyState icon={ShieldCheck} title="暂无角色" /></Panel>}
        </div>
      )}

      <CreateRoleDialog target={creating} roles={query.data?.roles ?? []} onClose={() => setCreating(null)} onCreated={(id) => setParams({ role: id, view: "detail" })} />
    </div>
  );
}

function GroupTitle({ children }: { children: string }) {
  return <h3 className="px-3 pt-3 pb-1.5 text-xs font-medium text-muted-foreground first:pt-1.5">{children}</h3>;
}

function RoleRow({ name, count, isDefault, active, onClick }: {
  name: string;
  count: number;
  isDefault?: boolean;
  active: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-current={active ? "true" : undefined}
      onClick={onClick}
      className={cn(
        "flex h-9 w-full items-center gap-2 rounded-lg px-3 text-left text-sm transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50",
        active && "bg-foreground/[0.07] font-medium",
      )}
    >
      <span className="min-w-0 truncate">{name}</span>
      {isDefault ? <Badge variant="success" size="sm">默认</Badge> : null}
      <span className="ml-auto text-xs text-muted-foreground tabular-nums">{count}</span>
    </button>
  );
}
