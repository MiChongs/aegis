"use client";

import { useMemo, useState } from "react";
import { Route } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import type { ReportingLine } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useReportingLinesQuery } from "@/lib/org-hooks";
import { EmptyState, PersonAvatar } from "../org-kit-base";
import { DeptPicker } from "../org-pickers";
import { subtreeIds, type DeptIndex } from "../org-tree";
import { LoadError, Panel } from "../section-kit";
import { CanvasToolbar } from "./canvas-toolbar";
import { DeptSheet } from "./dept-tree-view";
import { buildForest, reportingEntries } from "./forest";
import { OrgCanvas, type CanvasItem } from "./org-canvas";
import { useStructureParams } from "./structure-params";
import { useCanvasTree } from "./use-canvas-tree";

const nameOf = (line: ReportingLine) => line.displayName || line.account;

/** 汇报线：谁向谁汇报。点人打开他所在的部门，在那里改汇报对象 */
export function ReportingView({ index }: { index: DeptIndex }) {
  const { orgId } = useOrg();
  const query = useReportingLinesQuery(orgId);
  if (query.isPending) return <Skeleton className="h-[calc(100svh-20rem)] min-h-[26rem] rounded-2xl" />;
  if (query.isError) return <LoadError error={query.error} onRetry={() => void query.refetch()} />;
  return <ReportingCanvas lines={query.data} index={index} />;
}

function ReportingCanvas({ lines, index }: { lines: ReportingLine[]; index: DeptIndex }) {
  const [params, setParams] = useStructureParams();
  const [scope, setScope] = useState<string[]>([]);
  const scopeId = scope[0];

  const { nodes, loose } = useMemo(() => {
    const root = scopeId ? index.byId.get(scopeId) : undefined;
    const within = root ? new Set(subtreeIds(root)) : null;
    const forest = buildForest(reportingEntries(within ? lines.filter((l) => within.has(l.deptId)) : lines));
    return {
      nodes: forest.filter((n) => n.parentId || n.descendants > 0),
      // 既不汇报给谁、也没人向他汇报的，画出来只是一堆孤点
      loose: forest.filter((n) => !n.parentId && n.descendants === 0).map((n) => n.value),
    };
  }, [lines, index, scopeId]);

  const canvas = useCanvasTree(nodes);
  const { visible, collapsed } = canvas;
  const focusId = canvas.focus?.id;
  const items = useMemo<CanvasItem[]>(
    () => visible.map(({ id, parentId, value, descendants }) => ({
      id,
      parentId,
      descendants,
      collapsed: collapsed.has(id),
      highlighted: id === focusId,
      content: <PersonCard line={value} deptName={index.byId.get(value.deptId)?.name ?? ""} />,
    })),
    [visible, collapsed, focusId, index],
  );
  const text = params.q.toLowerCase();
  const hits = text
    ? nodes.filter(({ value: v }) => [v.displayName, v.account, v.jobTitle, v.positionName].some((s) => s?.toLowerCase().includes(text))).map((n) => n.id)
    : [];
  const openDept = (deptId: string) => void setParams({ dept: deptId || null });

  const toolbar = (
    <CanvasToolbar
      placeholder="定位成员"
      keyword={params.q}
      onKeyword={(q) => void setParams({ q: q || null })}
      hits={hits}
      onLocate={canvas.locate}
      direction={params.dir}
      onDirection={(dir) => void setParams({ dir })}
      onExpand={canvas.expandAll}
      onCollapse={canvas.collapseAll}
    >
      <div className="w-48 rounded-md bg-card">
        <DeptPicker value={scope} onChange={setScope} placeholder="全部部门" />
      </div>
      {loose.length > 0 ? <LoosePeople lines={loose} index={index} onOpen={openDept} /> : null}
    </CanvasToolbar>
  );

  return (
    <>
      {items.length > 0 ? (
        <OrgCanvas
          key={scopeId ?? "all"}
          label="汇报线"
          items={items}
          direction={params.dir}
          onToggle={canvas.onToggle}
          onOpen={(id) => openDept(id.slice(0, id.lastIndexOf(":")))}
          focus={canvas.focus}
          frameToken={canvas.frameToken}
          toolbar={toolbar}
        />
      ) : (
        <Panel>
          <div className="flex flex-wrap items-center gap-2 border-b p-3">{toolbar}</div>
          <EmptyState icon={Route} title="暂无汇报关系" />
        </Panel>
      )}
      <DeptSheet dept={index.byId.get(params.dept)} index={index} onSelect={openDept} />
    </>
  );
}

function PersonCard({ line, deptName }: { line: ReportingLine; deptName: string }) {
  return (
    <div className="flex min-w-0 flex-1 items-center gap-2.5">
      <PersonAvatar name={nameOf(line)} avatar={line.avatar} size="md" />
      <div className="grid min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-sm font-semibold">{nameOf(line)}</span>
          {line.isLeader ? <Badge variant="info" size="sm">负责人</Badge> : null}
        </span>
        <span className="truncate text-xs text-muted-foreground">{line.jobTitle || line.positionName || line.account}</span>
        <span className="truncate text-[11px] text-muted-foreground">{deptName}</span>
      </div>
    </div>
  );
}

function LoosePeople({ lines, index, onOpen }: { lines: ReportingLine[]; index: DeptIndex; onOpen: (deptId: string) => void }) {
  const [limit, setLimit] = useState(50);
  return (
    <Popover onOpenChange={() => setLimit(50)}>
      <PopoverTrigger asChild>
        <Button size="sm" variant="outline" className="bg-card text-xs">
          无汇报关系
          <span className="text-muted-foreground tabular-nums">{lines.length}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-1">
        <ul className="max-h-80 overflow-y-auto overscroll-contain">
          {lines.slice(0, limit).map((line) => (
            <li key={`${line.deptId}:${line.adminId}`}>
              <button
                type="button"
                onClick={() => onOpen(line.deptId)}
                className="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent"
              >
                <PersonAvatar name={nameOf(line)} avatar={line.avatar} size="sm" />
                <span className="grid min-w-0">
                  <span className="truncate">{nameOf(line)}</span>
                  <span className="truncate text-xs text-muted-foreground">{index.byId.get(line.deptId)?.name}</span>
                </span>
              </button>
            </li>
          ))}
          {lines.length > limit ? (
            <li className="p-1"><Button size="sm" variant="ghost" className="w-full" onClick={() => setLimit(limit + 50)}>更多</Button></li>
          ) : null}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
