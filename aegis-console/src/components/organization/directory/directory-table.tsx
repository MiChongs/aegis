"use client";

import type { ReactNode } from "react";
import Link from "next/link";
import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react";

import { Checkbox } from "@/components/ui/checkbox";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { Organization } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { OrgRowMenu } from "../lifecycle/org-row-menu";
import { CodeChip, OrgLogo, OrgStatusBadge, PersonAvatar, RoleBadge } from "../org-kit-base";
import { orgHref } from "../org-sections";
import { Panel, useOrgMeta } from "../section-kit";
import type { DirectoryViewProps } from "./directory-cards";
import { expiresWithin } from "./directory-params";
import { UsageBar, UsageText } from "./usage-bar";

export function DirectoryTable({ items, now, canOn, onAction, sort, onSort, selected, onSelect }: DirectoryViewProps & {
  sort: string;
  onSort: (sort: string) => void;
  selected: ReadonlyMap<string, Organization>;
  onSelect: (orgs: Organization[], on: boolean) => void;
}) {
  const { label } = useOrgMeta();
  // 只有能改状态的行可以勾选，批量操作不会带上没权限的
  const selectable = items.filter((org) => canOn(org, "org:status:write"));
  const picked = selectable.filter((org) => selected.has(org.id)).length;
  return (
    <Panel>
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            {selectable.length > 0 ? (
              <TableHead className="w-10 pl-4">
                <Checkbox
                  aria-label="选择本页"
                  checked={picked === selectable.length ? true : picked > 0 ? "indeterminate" : false}
                  onCheckedChange={() => onSelect(selectable, picked !== selectable.length)}
                />
              </TableHead>
            ) : null}
            <SortHead label="组织" value="name" sort={sort} onSort={onSort} />
            <TableHead>状态</TableHead>
            <TableHead>我的角色</TableHead>
            <TableHead>所有者</TableHead>
            <SortHead label="成员" value="members" sort={sort} onSort={onSort} desc />
            <TableHead className="text-right">部门</TableHead>
            <TableHead className="text-right">应用</TableHead>
            <SortHead label="有效期" value="expires" sort={sort} onSort={onSort} />
            <SortHead label="创建" value="created" sort={sort} onSort={onSort} desc />
            <TableHead className="w-12" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((org) => {
            const canSelect = canOn(org, "org:status:write");
            const owner = org.ownerName || org.ownerAccount;
            return (
              <TableRow key={org.id} data-state={selected.has(org.id) ? "selected" : undefined}>
                {selectable.length > 0 ? (
                  <TableCell className="pl-4">
                    {canSelect ? (
                      <Checkbox
                        aria-label={`选择 ${org.name}`}
                        checked={selected.has(org.id)}
                        onCheckedChange={(on) => onSelect([org], on === true)}
                      />
                    ) : null}
                  </TableCell>
                ) : null}
                <TableCell>
                  <div className="flex min-w-56 items-center gap-3">
                    <OrgLogo name={org.name} logoURL={org.logoURL} size="sm" className="size-8" />
                    <div className="grid min-w-0 gap-0.5">
                      <Link href={orgHref(org.id)} className="max-w-64 truncate font-medium outline-none hover:underline focus-visible:underline">
                        {org.name}
                      </Link>
                      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
                        {org.kind ? label("orgKinds", org.kind) : null}
                        <CodeChip code={org.code} />
                        {org.parentName ? <span className="max-w-32 truncate">{org.parentName}</span> : null}
                      </span>
                    </div>
                  </div>
                </TableCell>
                <TableCell><OrgStatusBadge status={org.effectiveStatus} /></TableCell>
                <TableCell>{org.viewerRole ? <RoleBadge role={org.viewerRole} /> : <Dash />}</TableCell>
                <TableCell>
                  {owner ? (
                    <span className="flex items-center gap-1.5">
                      <PersonAvatar name={owner} avatar={org.ownerAvatar} size="xs" />
                      <span className="max-w-32 truncate">{owner}</span>
                    </span>
                  ) : <Dash />}
                </TableCell>
                <TableCell>
                  <div className="grid w-24 gap-1">
                    <UsageText used={org.stats.memberCount} limit={org.quota.memberLimit} />
                    <UsageBar used={org.stats.memberCount} limit={org.quota.memberLimit} />
                  </div>
                </TableCell>
                <TableCell className="text-right tabular-nums">{org.stats.deptCount}</TableCell>
                <TableCell className="text-right tabular-nums">{org.stats.appCount}</TableCell>
                <TableCell
                  className={cn(
                    "tabular-nums",
                    org.effectiveStatus === "expired" && "text-red-600 dark:text-red-400",
                    expiresWithin(org, now) && "text-amber-600 dark:text-amber-400",
                  )}
                >
                  {org.expiresAt ? formatDate(org.expiresAt) : <span className="text-muted-foreground">长期</span>}
                </TableCell>
                <TableCell className="text-muted-foreground tabular-nums">{formatDate(org.createdAt)}</TableCell>
                <TableCell className="pr-3">
                  <OrgRowMenu org={org} can={(p) => canOn(org, p)} onAction={onAction} />
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Panel>
  );
}

const Dash = () => <span className="text-muted-foreground">—</span>;

/** 服务端每个排序键只有一个方向，再点一次回到默认的层级顺序 */
function SortHead({ label, value, sort, onSort, desc }: {
  label: ReactNode;
  value: string;
  sort: string;
  onSort: (sort: string) => void;
  desc?: boolean;
}) {
  const active = sort === value;
  const Icon = active ? (desc ? ArrowDown : ArrowUp) : ArrowUpDown;
  return (
    <TableHead aria-sort={active ? (desc ? "descending" : "ascending") : undefined}>
      <button
        type="button"
        onClick={() => onSort(active ? "" : value)}
        className={cn("inline-flex items-center gap-1 rounded outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50", active && "text-foreground")}
      >
        {label}
        <Icon className={cn("size-3", !active && "opacity-40")} />
      </button>
    </TableHead>
  );
}
