"use client";

import { useMemo } from "react";

import type { DepartmentNode } from "@/lib/api/organization";
import { cn } from "@/lib/utils";
import { PersonAvatar } from "../org-kit-base";
import { flattenDepts, matchDept, type DeptIndex } from "../org-tree";
import { CanvasToolbar } from "./canvas-toolbar";
import { DeptSheet } from "./dept-tree-view";
import { buildForest } from "./forest";
import { OrgCanvas, type CanvasItem } from "./org-canvas";
import { useStructureParams } from "./structure-params";
import { useCanvasTree } from "./use-canvas-tree";

/** 架构图：点节点开部门详情 */
export function ChartView({ tree, index }: { tree: DepartmentNode[]; index: DeptIndex }) {
  const [params, setParams] = useStructureParams();
  const nodes = useMemo(
    () => buildForest(flattenDepts(tree).map(({ node, parentId }) => ({ id: node.id, parentId, value: node }))),
    [tree],
  );
  const canvas = useCanvasTree(nodes);
  const { visible, collapsed } = canvas;
  const focusId = canvas.focus?.id;
  const items = useMemo<CanvasItem[]>(
    () => visible.map(({ id, parentId, value, descendants }) => ({
      id,
      parentId,
      descendants,
      collapsed: collapsed.has(id),
      highlighted: id === focusId || id === params.dept,
      content: <DeptCard dept={value} />,
    })),
    [visible, collapsed, focusId, params.dept],
  );
  const hits = params.q ? nodes.filter((n) => matchDept(n.value, params.q)).map((n) => n.id) : [];
  const open = (id: string) => void setParams({ dept: id || null });

  return (
    <>
      <OrgCanvas
        label="架构图"
        items={items}
        direction={params.dir}
        onToggle={canvas.onToggle}
        onOpen={open}
        focus={canvas.focus}
        frameToken={canvas.frameToken}
        toolbar={
          <CanvasToolbar
            placeholder="定位部门"
            keyword={params.q}
            onKeyword={(q) => void setParams({ q: q || null })}
            hits={hits}
            onLocate={canvas.locate}
            direction={params.dir}
            onDirection={(dir) => void setParams({ dir })}
            onExpand={canvas.expandAll}
            onCollapse={canvas.collapseAll}
          />
        }
      />
      <DeptSheet dept={index.byId.get(params.dept)} index={index} onSelect={open} />
    </>
  );
}

function DeptCard({ dept }: { dept: DepartmentNode }) {
  return (
    <div className="grid min-w-0 flex-1 gap-1.5">
      <div className="flex min-w-0 items-center gap-2">
        <span className={cn("min-w-0 flex-1 truncate text-sm font-semibold", dept.status === "disabled" && "text-muted-foreground line-through")}>{dept.name}</span>
        <span className="shrink-0 rounded-md bg-muted px-1.5 text-[11px] leading-5 text-muted-foreground tabular-nums">{dept.totalMemberCount}</span>
      </div>
      <div className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
        {dept.leaderId ? (
          <>
            <PersonAvatar name={dept.leaderName || "?"} avatar={dept.leaderAvatar} size="xs" />
            <span className="truncate">{dept.leaderName || `#${dept.leaderId}`}</span>
          </>
        ) : <span>无负责人</span>}
      </div>
    </div>
  );
}
