"use client";

import type { ReactNode } from "react";
import { ChevronRight, FolderTree, MoreHorizontal, Pencil, Plus } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { DepartmentNode } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { useOrg } from "@/lib/org-context";
import { cn } from "@/lib/utils";
import { UsageBar, UsageText } from "../directory/usage-bar";
import { CodeChip, PersonAvatar, SectionCard } from "../org-kit-base";
import { pathOf, type DeptIndex } from "../org-tree";
import { useOrgMeta } from "../section-kit";
import { DeptMenu, useDeptAction, useDeptGate } from "./dept-actions";
import { DeptMembers } from "./dept-members";

/** 部门详情：树视图的右栏，架构图与汇报线里放进抽屉 */
export function DeptDetail({ dept, index, onSelect }: { dept: DepartmentNode; index: DeptIndex; onSelect: (id: string) => void }) {
  const { org, canInDept } = useOrg();
  const { label } = useOrgMeta();
  const run = useDeptAction();
  const gate = useDeptGate(dept.id);
  const parents = pathOf(index, dept.id).slice(0, -1);

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <section className="rounded-2xl border bg-card p-4 sm:p-5">
        <nav aria-label="上级部门" className="mb-2 flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
          <span className="truncate">{org.name}</span>
          {parents.map((p) => (
            <span key={p.id} className="flex min-w-0 items-center gap-1">
              <ChevronRight className="size-3 shrink-0" />
              <button type="button" onClick={() => onSelect(p.id)} className="truncate rounded outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50">
                {p.name}
              </button>
            </span>
          ))}
        </nav>
        <div className="flex flex-wrap items-start gap-x-3 gap-y-2">
          <div className="grid min-w-0 flex-1 gap-1.5">
            <h2 className="text-lg leading-tight font-semibold tracking-tight break-words">{dept.name}</h2>
            <div className="flex flex-wrap items-center gap-1.5">
              {dept.kind ? <Badge variant="secondary" size="sm">{label("deptKinds", dept.kind)}</Badge> : null}
              {dept.status !== "active" ? <Badge variant="warning" size="sm">{label("deptStatuses", dept.status)}</Badge> : null}
              <CodeChip code={dept.code} />
            </div>
          </div>
          <div className="flex items-center gap-2">
            {gate.write ? (
              <Button size="sm" variant="outline" onClick={() => run({ kind: "edit", dept })}>
                <Pencil />
                编辑
              </Button>
            ) : null}
            <DeptMenu dept={dept}>
              <Button size="icon-sm" variant="outline" aria-label="更多操作"><MoreHorizontal /></Button>
            </DeptMenu>
          </div>
        </div>
        {dept.description ? <p className="mt-3 text-sm break-words whitespace-pre-line text-muted-foreground">{dept.description}</p> : null}
        <dl className="mt-4 grid gap-x-6 gap-y-4 border-t pt-4 sm:grid-cols-2 lg:grid-cols-4">
          <Fact label="负责人">
            {dept.leaderId ? (
              <span className="flex min-w-0 items-center gap-1.5">
                <PersonAvatar name={dept.leaderName || "?"} avatar={dept.leaderAvatar} size="xs" />
                <span className="truncate">{dept.leaderName || `#${dept.leaderId}`}</span>
              </span>
            ) : gate.write ? (
              <Button size="xs" variant="outline" onClick={() => run({ kind: "edit", dept })}>设置</Button>
            ) : <span className="text-muted-foreground">无</span>}
          </Fact>
          <Fact label="本部门人数">
            <span className="grid gap-1.5">
              <UsageText used={dept.memberCount} limit={dept.memberLimit} />
              <UsageBar used={dept.memberCount} limit={dept.memberLimit} />
            </span>
          </Fact>
          <Fact label="含下级人数"><span className="tabular-nums">{dept.totalMemberCount.toLocaleString("zh-CN")}</span></Fact>
          <Fact label="创建"><span className="tabular-nums">{formatDate(dept.createdAt)}</span></Fact>
        </dl>
      </section>

      {dept.children.length > 0 || gate.write ? (
        <SectionCard
          title={<>子部门 <span className="font-normal text-muted-foreground tabular-nums">{dept.children.length}</span></>}
          actions={gate.write ? (
            <Button size="xs" variant="outline" onClick={() => run({ kind: "create", parentId: dept.id })}>
              <Plus />
              新建
            </Button>
          ) : undefined}
        >
          {dept.children.length > 0 ? (
            <ul className="grid max-h-64 gap-2 overflow-y-auto sm:grid-cols-2 2xl:grid-cols-3">
              {dept.children.map((child) => (
                <li key={child.id} className="min-w-0">
                  <button
                    type="button"
                    onClick={() => onSelect(child.id)}
                    className="flex h-11 w-full items-center gap-2 rounded-xl border px-3 text-left text-sm transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset"
                  >
                    <FolderTree className="size-4 shrink-0 text-muted-foreground" />
                    <span className={cn("min-w-0 flex-1 truncate", child.status === "disabled" && "text-muted-foreground line-through")}>{child.name}</span>
                    <span className="text-xs text-muted-foreground tabular-nums">{child.totalMemberCount}</span>
                  </button>
                </li>
              ))}
            </ul>
          ) : <p className="py-3 text-center text-xs text-muted-foreground">暂无子部门</p>}
        </SectionCard>
      ) : null}

      {canInDept("org:member:read", dept.id) ? <DeptMembers dept={dept} /> : null}
    </div>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-w-0 content-start gap-1.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-sm font-medium">{children}</dd>
    </div>
  );
}
