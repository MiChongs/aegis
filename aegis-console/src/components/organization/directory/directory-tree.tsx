"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { ChevronRight, ChevronsDownUp, ChevronsUpDown } from "lucide-react";

import { Button } from "@/components/ui/button";
import { VirtualList } from "@/components/ui/virtual-list";
import type { OrganizationNode } from "@/lib/api/organization";
import { cn } from "@/lib/utils";
import { flattenOrgs } from "../lifecycle/org-picker";
import { OrgRowMenu } from "../lifecycle/org-row-menu";
import { OrgLogo, OrgStatusBadge, RoleBadge } from "../org-kit-base";
import { orgHref } from "../org-sections";
import { Panel, useOrgMeta } from "../section-kit";
import type { DirectoryViewProps } from "./directory-cards";
import { UsageText } from "./usage-bar";

const ROW = 52;

export function DirectoryTree({ tree, hits, searching, canOn, onAction }: Omit<DirectoryViewProps, "items" | "now"> & {
  tree: OrganizationNode[];
  hits: number;
  /** 有筛选时忽略折叠，命中项才不会藏在收起的上级里 */
  searching: boolean;
}) {
  const { label } = useOrgMeta();
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const all = useMemo(() => flattenOrgs(tree), [tree]);
  const rows = useMemo(() => (searching ? all : flattenOrgs(tree, collapsed)), [all, tree, collapsed, searching]);
  const parents = all.filter((r) => r.node.children.length > 0).map((r) => r.node.id);
  const toggle = (id: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  return (
    <Panel>
      <div className="flex h-11 items-center justify-between border-b px-4 text-xs text-muted-foreground">
        <span className="tabular-nums">共 {hits}</span>
        {parents.length > 0 && !searching ? (
          <span className="flex gap-1">
            <Button size="xs" variant="ghost" onClick={() => setCollapsed(new Set())}>
              <ChevronsUpDown />
              展开
            </Button>
            <Button size="xs" variant="ghost" onClick={() => setCollapsed(new Set(parents))}>
              <ChevronsDownUp />
              收起
            </Button>
          </span>
        ) : null}
      </div>
      <VirtualList
        items={rows}
        estimateSize={ROW}
        height={Math.min(rows.length * ROW, 640)}
        className="rounded-none"
        ariaLabel="组织层级"
        getItemKey={(i) => rows[i]!.node.id}
        renderItem={({ node, depth }) => {
          const open = searching || !collapsed.has(node.id);
          return (
            <div className="flex h-13 items-center gap-2 border-b px-3 hover:bg-accent/60" style={{ paddingLeft: 12 + Math.min(depth, 10) * 22 }}>
              {node.children.length > 0 ? (
                <button
                  type="button"
                  aria-expanded={open}
                  aria-label={`${open ? "收起" : "展开"} ${node.name}`}
                  disabled={searching}
                  onClick={() => toggle(node.id)}
                  className="grid size-6 shrink-0 place-items-center rounded-md text-muted-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50"
                >
                  <ChevronRight className={cn("size-4 transition-transform", open && "rotate-90")} />
                </button>
              ) : <span className="size-6 shrink-0" />}
              <OrgLogo name={node.name} logoURL={node.logoURL} size="sm" />
              <Link href={orgHref(node.id)} className="min-w-0 truncate text-sm font-medium outline-none hover:underline focus-visible:underline">
                {node.name}
              </Link>
              <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">{node.kind ? label("orgKinds", node.kind) : null}</span>
              {node.effectiveStatus !== "active" ? <OrgStatusBadge status={node.effectiveStatus} /> : null}
              {node.viewerRole ? <RoleBadge role={node.viewerRole} /> : null}
              <span className="ml-auto flex shrink-0 items-center gap-4 text-xs">
                <span className="hidden sm:inline">成员 <UsageText used={node.stats.memberCount} limit={node.quota.memberLimit} /></span>
                <span className="hidden tabular-nums md:inline">部门 {node.stats.deptCount}</span>
                <OrgRowMenu org={node} can={(p) => canOn(node, p)} onAction={onAction} />
              </span>
            </div>
          );
        }}
      />
    </Panel>
  );
}
