"use client";

import { ArrowDownUp, Check } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { OrgMember } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { CodeChip, PersonAvatar, RoleBadge } from "../org-kit";
import { Panel, useOrgMeta } from "../section-kit";

const STATUS_DOT: Record<string, string> = {
  active: "bg-emerald-500",
  suspended: "bg-amber-500",
  left: "bg-muted-foreground/50",
};

export function MemberStatus({ status }: { status: string }) {
  const { label } = useOrgMeta();
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-xs", status !== "active" && "text-muted-foreground")}>
      <span aria-hidden className={cn("size-1.5 rounded-full", STATUS_DOT[status] ?? "bg-muted-foreground/50")} />
      {label("memberStatuses", status)}
    </span>
  );
}

export function MemberTable({ members, stale, sort, onSort, selectable, selectedIds, onSelect, onOpen }: {
  members: OrgMember[];
  stale?: boolean;
  sort: string;
  onSort: (sort: string) => void;
  selectable: (member: OrgMember) => boolean;
  selectedIds: number[];
  onSelect: (ids: number[]) => void;
  onOpen: (adminId: number) => void;
}) {
  const candidates = members.filter(selectable).map((m) => m.adminId);
  const withSelection = candidates.length > 0;
  const all = withSelection && candidates.every((id) => selectedIds.includes(id));
  const toggle = (id: number, on: boolean) => onSelect(on ? [...selectedIds, id] : selectedIds.filter((x) => x !== id));

  return (
    <Panel className={cn("transition-opacity", stale && "opacity-60")}>
      <Table>
        <TableHeader>
          <TableRow className="text-xs hover:bg-transparent">
            {withSelection ? (
              <TableHead className="w-10 pl-4">
                <Checkbox
                  aria-label="全选本页"
                  checked={all ? true : selectedIds.length > 0 ? "indeterminate" : false}
                  onCheckedChange={(on) => onSelect(on === true ? candidates : [])}
                />
              </TableHead>
            ) : null}
            <SortHead label="成员" field="name" sort={sort} onSort={onSort} className={withSelection ? "" : "pl-4"} />
            <Head>角色</Head>
            <Head className="hidden md:table-cell">部门</Head>
            <SortHead label="工号" field="employeeNo" sort={sort} onSort={onSort} className="hidden xl:table-cell" />
            <Head className="hidden lg:table-cell">职务</Head>
            <Head>状态</Head>
            <SortHead label="加入时间" field="joined" sort={sort} onSort={onSort} className="hidden pr-4 lg:table-cell" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {members.map((member) => {
            const checked = selectedIds.includes(member.adminId);
            const canSelect = selectable(member);
            return (
              <TableRow
                key={member.id}
                data-state={checked ? "selected" : undefined}
                className="cursor-pointer"
                onClick={() => onOpen(member.adminId)}
              >
                {withSelection ? (
                  <TableCell className="pl-4" onClick={(e) => e.stopPropagation()}>
                    <Checkbox
                      aria-label={`选择 ${member.displayName || member.account}`}
                      checked={checked}
                      disabled={!canSelect}
                      className={cn(!canSelect && "invisible")}
                      onCheckedChange={(on) => toggle(member.adminId, on === true)}
                    />
                  </TableCell>
                ) : null}
                <TableCell className={cn("max-w-64", !withSelection && "pl-4")}>
                  <button
                    type="button"
                    className="flex w-full min-w-0 items-center gap-2.5 rounded-lg text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                    onClick={(e) => {
                      e.stopPropagation();
                      onOpen(member.adminId);
                    }}
                  >
                    <PersonAvatar name={member.displayName || member.account} avatar={member.avatar} />
                    <span className="grid min-w-0">
                      <span className="truncate text-sm font-medium">{member.displayName || member.account}</span>
                      <span className="truncate text-xs text-muted-foreground">{member.account}</span>
                    </span>
                  </button>
                </TableCell>
                <TableCell>
                  <div className="flex items-center gap-1">
                    <RoleBadge role={member.orgRole} />
                    <CustomRoles roles={member.roles} />
                  </div>
                </TableCell>
                <TableCell className="hidden md:table-cell"><MemberDepts member={member} /></TableCell>
                <TableCell className="hidden xl:table-cell">
                  {member.employeeNo ? <CodeChip code={member.employeeNo} /> : <Dash />}
                </TableCell>
                <TableCell className="hidden max-w-40 truncate text-xs lg:table-cell">{member.title || <Dash />}</TableCell>
                <TableCell><MemberStatus status={member.status} /></TableCell>
                <TableCell className="hidden pr-4 text-xs text-muted-foreground tabular-nums lg:table-cell">{formatDate(member.joinedAt)}</TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Panel>
  );
}

const Dash = () => <span className="text-muted-foreground">—</span>;

function Head({ children, className }: { children: string; className?: string }) {
  return <TableHead className={cn("text-xs text-muted-foreground", className)}>{children}</TableHead>;
}

function SortHead({ label, field, sort, onSort, className }: {
  label: string;
  field: string;
  sort: string;
  onSort: (sort: string) => void;
  className?: string;
}) {
  const active = sort === field;
  const Icon = active ? Check : ArrowDownUp;
  return (
    <TableHead className={cn("text-xs text-muted-foreground", className)} aria-sort={active ? "other" : undefined}>
      <button
        type="button"
        aria-label={`按${label}排序`}
        onClick={() => onSort(active ? "" : field)}
        className={cn(
          "group/sort -ml-1 inline-flex items-center gap-1 rounded px-1 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50",
          active && "text-foreground",
        )}
      >
        {label}
        <Icon className={cn("size-3", !active && "opacity-0 group-hover/sort:opacity-60 group-focus-visible/sort:opacity-60")} />
      </button>
    </TableHead>
  );
}

function CustomRoles({ roles }: { roles: OrgMember["roles"] }) {
  if (!roles?.length) return null;
  const [first, ...rest] = roles;
  return (
    <>
      <Badge variant="outline" size="sm" className="max-w-32"><span className="truncate">{first!.name}</span></Badge>
      {rest.length > 0 ? <More items={rest.map((r) => (r.scopeDept ? `${r.name}（${r.scopeDept.name}）` : r.name))} /> : null}
    </>
  );
}

function MemberDepts({ member }: { member: OrgMember }) {
  // 主部门排第一
  const primary = member.primaryDept?.id;
  const depts = [...member.departments].sort((a, b) => Number(b.id === primary) - Number(a.id === primary));
  if (depts.length === 0) return <Badge variant="warning" size="sm">未分配</Badge>;
  return (
    <div className="flex items-center gap-1 text-xs">
      <span className="max-w-44 truncate" title={depts[0]!.fullName}>{depts[0]!.name}</span>
      {depts[0]!.isLeader ? <Badge variant="info" size="sm">负责人</Badge> : null}
      {depts.length > 1 ? <More items={depts.slice(1).map((d) => d.fullName || d.name)} /> : null}
    </div>
  );
}

function More({ items }: { items: string[] }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant="secondary" size="sm" className="tabular-nums">+{items.length}</Badge>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs">
        {items.map((item) => <div key={item}>{item}</div>)}
      </TooltipContent>
    </Tooltip>
  );
}
