"use client";

import { useMemo, useState } from "react";
import { FolderTree, ListPlus, ListTree, Network, Plus, Route } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { DepartmentNode } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useDepartmentTreeQuery } from "@/lib/org-hooks";
import { EmptyState } from "../org-kit-base";
import { indexDepts } from "../org-tree";
import { LoadError, Panel } from "../section-kit";
import { ChartView } from "./chart-view";
import { DeptActionProvider, useDeptGate, type DeptAction } from "./dept-actions";
import { DeptActionHost } from "./dept-dialogs";
import { DeptTreeView } from "./dept-tree-view";
import { ReportingView } from "./reporting-view";
import { STRUCTURE_VIEWS, useStructureParams } from "./structure-params";

const VIEW_META = {
  tree: { label: "部门树", icon: ListTree },
  chart: { label: "架构图", icon: Network },
  reporting: { label: "汇报线", icon: Route },
};

const NO_TREE: DepartmentNode[] = [];

export function StructureView() {
  const { orgId, can } = useOrg();
  const [params, setParams] = useStructureParams();
  const query = useDepartmentTreeQuery(orgId);
  const root = useDeptGate();
  const [action, setAction] = useState<DeptAction | null>(null);
  const tree = query.data ?? NO_TREE;
  const index = useMemo(() => indexDepts(tree), [tree]);
  // 汇报线是人的数据，看不到成员就没有这个视图
  const views = STRUCTURE_VIEWS.filter((v) => v !== "reporting" || can("org:member:read"));
  const view = views.includes(params.view) ? params.view : "tree";

  return (
    <DeptActionProvider value={setAction}>
      <div className="flex flex-col gap-4">
        {tree.length > 0 || query.isPending ? (
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label="视图"
            className="bg-card"
            value={view}
            // 三个视图的关键字含义不同，切换时清掉
            onValueChange={(v) => v && void setParams({ view: v as (typeof STRUCTURE_VIEWS)[number], q: null, filter: null })}
          >
            {views.map((v) => {
              const { label, icon: Icon } = VIEW_META[v];
              return (
                <ToggleGroupItem key={v} value={v} className="gap-1.5 text-xs">
                  <Icon />
                  {label}
                </ToggleGroupItem>
              );
            })}
          </ToggleGroup>
        ) : null}

        {query.isPending ? (
          <TreeSkeleton />
        ) : query.isError && !query.data ? (
          <LoadError error={query.error} onRetry={() => void query.refetch()} />
        ) : tree.length === 0 ? (
          <Panel>
            <EmptyState
              icon={FolderTree}
              title="暂无部门"
              action={root.write ? (
                <>
                  <Button size="sm" onClick={() => setAction({ kind: "create" })}><Plus />新建部门</Button>
                  <Button size="sm" variant="outline" onClick={() => setAction({ kind: "batch" })}><ListPlus />批量新建</Button>
                </>
              ) : undefined}
            />
          </Panel>
        ) : view === "tree" ? (
          <DeptTreeView tree={tree} index={index} />
        ) : view === "chart" ? (
          <ChartView tree={tree} index={index} />
        ) : (
          <ReportingView index={index} />
        )}
      </div>
      <DeptActionHost action={action} onClose={() => setAction(null)} onSelect={(id) => void setParams({ dept: id || null })} />
    </DeptActionProvider>
  );
}

function TreeSkeleton() {
  return (
    <div className="grid gap-4 xl:grid-cols-[23rem_minmax(0,1fr)]">
      <div className="grid content-start gap-2 rounded-2xl border bg-card p-3">
        <Skeleton className="h-8" />
        {[0, 1, 1, 2, 2, 1, 0, 1].map((depth, i) => (
          <Skeleton key={i} className="h-7" style={{ marginLeft: depth * 18 }} />
        ))}
      </div>
      <Skeleton className="hidden h-96 rounded-2xl xl:block" />
    </div>
  );
}
