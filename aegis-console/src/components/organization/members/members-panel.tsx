"use client";

import { useState, type ReactNode } from "react";
import { UserPlus, Users } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import type { OrgMember } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgMembersQuery, useOrgRolesQuery, usePositionsQuery } from "@/lib/org-hooks";
import { DeptPicker, EmptyState } from "../org-kit";
import {
  ClearFilters, FilterSelect, Loadable, LoadError, Pager, Panel, SearchInput, Toolbar, placeholders, useMemberGate, useOrgMeta,
} from "../section-kit";
import { AddMembersDialog } from "./add-members-dialog";
import { MemberBulkBar } from "./member-bulk-bar";
import { EMPTY_FILTERS, MEMBER_LIMITS, type MemberParams, type SetMemberParams } from "./member-params";
import { MemberSheet } from "./member-sheet";
import { MemberTable } from "./member-table";

const PLACEHOLDER: OrgMember[] = placeholders(8, (i) => ({
  id: `p-${i}`, orgId: "", adminId: -i - 1, account: "account-name", displayName: "成员姓名", email: "", avatar: "", orgRole: "member",
  departments: [{ id: "d", name: "所在部门名称" }], roles: [], employeeNo: "EMP-0001", title: "职务名称", status: "active",
  joinedAt: "2026-01-01T00:00:00Z",
}));

const SORTS = [
  { value: "name", label: "按姓名" },
  { value: "employeeNo", label: "按工号" },
  { value: "joined", label: "按加入时间" },
];

export function MembersPanel({ tabs, params, setParams }: { tabs: ReactNode; params: MemberParams; setParams: SetMemberParams }) {
  const { orgId, can, writable } = useOrg();
  const { meta, options } = useOrgMeta();
  const gate = useMemberGate();
  const [adding, setAdding] = useState(false);
  const roles = useOrgRolesQuery(orgId, { enabled: can("org:role:read") });
  const positions = usePositionsQuery(orgId, { enabled: can("org:position:read") });

  const query = useOrgMembersQuery(orgId, {
    keyword: params.q || undefined,
    orgRole: params.orgRole || undefined,
    roleId: params.roleId || undefined,
    positionId: params.positionId || undefined,
    status: params.status || undefined,
    deptId: params.deptId || undefined,
    includeSubDepts: params.deptId ? params.sub : undefined,
    unassigned: params.unassigned || undefined,
    sort: params.sort || undefined,
    page: Math.max(params.page, 1),
    limit: MEMBER_LIMITS.includes(params.limit) ? params.limit : MEMBER_LIMITS[0],
  });
  const loading = query.isLoading;
  const members = query.data?.items ?? [];

  // 选择绑定在当前筛选与页码上：条件一变，看不见的人不再处于选中状态
  const { member: openId, ...filters } = params;
  const scope = JSON.stringify(filters);
  const [selection, setSelection] = useState<{ scope: string; ids: number[] }>({ scope, ids: [] });
  const selectedIds = selection.scope === scope ? selection.ids : [];
  const setSelected = (ids: number[]) => setSelection({ scope, ids });
  const selectable = (m: OrgMember) =>
    gate.manage(m, "org:member:write") || gate.manage(m, "org:member:role") || gate.manage(m, "org:member:remove");
  const selected = members.filter((m) => selectedIds.includes(m.adminId) && selectable(m));

  const filtered = Boolean(
    params.q || params.orgRole || params.roleId || params.positionId || params.status || params.deptId || params.unassigned,
  );
  const patch = (next: Parameters<SetMemberParams>[0]) => setParams({ page: null, ...(next as object) });

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        {tabs}
        <SearchInput value={params.q} onChange={(q) => patch({ q })} placeholder="姓名、账号、工号" className="sm:w-56" />
        <div className="ml-auto">
          {writable && can("org:member:write") ? (
            <Button size="sm" onClick={() => setAdding(true)}>
              <UserPlus />
              添加成员
            </Button>
          ) : null}
        </div>
      </Toolbar>

      <Toolbar>
        <FilterSelect
          label="角色" all="全部角色" value={params.orgRole} onChange={(orgRole) => patch({ orgRole })}
          options={(meta?.builtinRoles ?? []).map((r) => ({ value: r.key, label: r.name }))}
        />
        {roles.data?.roles.length ? (
          <FilterSelect
            label="自定义角色" all="全部自定义角色" value={params.roleId} onChange={(roleId) => patch({ roleId })}
            options={roles.data.roles.map((r) => ({ value: r.id, label: r.name }))}
          />
        ) : null}
        {positions.data?.length ? (
          <FilterSelect
            label="岗位" all="全部岗位" value={params.positionId} onChange={(positionId) => patch({ positionId })}
            options={positions.data.map((p) => ({ value: p.id, label: p.name }))}
          />
        ) : null}
        <FilterSelect
          label="状态" all="全部状态" value={params.status} onChange={(status) => patch({ status })} options={options("memberStatuses")}
        />
        {can("org:dept:read") ? (
          <div className="w-full sm:w-56">
            <DeptPicker
              value={params.deptId ? [params.deptId] : []}
              onChange={([deptId]) => patch({ deptId: deptId ?? null, unassigned: null })}
              placeholder="全部部门"
            />
          </div>
        ) : null}
        {params.deptId ? (
          <Label className="flex h-8 cursor-pointer items-center gap-2 text-xs font-normal">
            <Checkbox checked={params.sub} onCheckedChange={(sub) => patch({ sub: sub === true })} />
            含子部门
          </Label>
        ) : (
          <Label className="flex h-8 cursor-pointer items-center gap-2 text-xs font-normal">
            <Checkbox checked={params.unassigned} onCheckedChange={(on) => patch({ unassigned: on === true })} />
            未分配部门
          </Label>
        )}
        <ClearFilters show={filtered} onClear={() => setParams(EMPTY_FILTERS)} />
        <FilterSelect
          label="排序" all="默认排序" value={params.sort} onChange={(sort) => patch({ sort })} options={SORTS} className="sm:ml-auto"
        />
      </Toolbar>

      {query.error && !query.data ? (
        <LoadError error={query.error} onRetry={() => query.refetch()} />
      ) : !loading && members.length === 0 ? (
        <Panel>
          <EmptyState
            icon={Users}
            title="暂无成员"
            action={params.page > 1 ? <Button size="sm" variant="outline" onClick={() => setParams({ page: null })}>回到第一页</Button> : undefined}
          />
        </Panel>
      ) : (
        <Loadable loading={loading}>
          <MemberTable
            members={loading ? PLACEHOLDER : members}
            stale={query.isPlaceholderData}
            sort={params.sort}
            onSort={(sort) => patch({ sort })}
            selectable={selectable}
            selectedIds={selected.map((m) => m.adminId)}
            onSelect={setSelected}
            onOpen={(member) => setParams({ member })}
          />
        </Loadable>
      )}
      <Pager page={query.data} onPage={(page) => setParams({ page })} onLimit={(limit) => patch({ limit })} />

      <MemberBulkBar selected={selected} onClear={() => setSelected([])} />
      <AddMembersDialog open={adding} onOpenChange={setAdding} defaultDeptId={params.deptId} />
      <MemberSheet adminId={openId} onClose={() => setParams({ member: null })} />
    </div>
  );
}
