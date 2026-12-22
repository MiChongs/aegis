"use client";

import { useCallback, useMemo, useState } from "react";
import { ChevronsDownUp, ChevronsUpDown, FolderTree, ListPlus, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { DepartmentNode } from "@/lib/api/organization";
import { useMediaQuery } from "@/lib/use-media-query";
import { EmptyState } from "../org-kit-base";
import { filterDepts, flattenDepts, matchDept, pathOf, type DeptIndex } from "../org-tree";
import { FilterSelect, SearchInput } from "../section-kit";
import { useDeptAction, useDeptGate } from "./dept-actions";
import { DeptDetail } from "./dept-detail";
import { DeptTree } from "./dept-tree";
import { DEPT_FILTERS, useStructureParams } from "./structure-params";

const EMPTY: ReadonlySet<string> = new Set();

/** 有子部门的节点 */
function parentsOf(tree: DepartmentNode[], minDepth = 0) {
  return flattenDepts(tree).filter((r) => r.depth >= minDepth && r.node.children.length > 0).map((r) => r.node.id);
}

export function DeptTreeView({ tree, index }: { tree: DepartmentNode[]; index: DeptIndex }) {
  const [params, setParams] = useStructureParams();
  const run = useDeptAction();
  const root = useDeptGate();
  const wide = useMediaQuery("(min-width: 1280px)");
  const total = index.byId.size;

  // 大树默认只展开第一层
  const initial = useMemo<ReadonlySet<string>>(() => (total > 200 ? new Set(parentsOf(tree, 1)) : EMPTY), [tree, total]);
  const [custom, setCustom] = useState<ReadonlySet<string> | null>(null);
  const collapsed = custom ?? initial;

  // 从地址栏或别处选中部门时把它的上级展开；之后用户仍可以收起
  const [revealed, setRevealed] = useState("");
  if (params.dept !== revealed) {
    setRevealed(params.dept);
    const parents = pathOf(index, params.dept).slice(0, -1).map((n) => n.id);
    if (parents.some((id) => collapsed.has(id))) {
      const next = new Set(collapsed);
      for (const id of parents) next.delete(id);
      setCustom(next);
    }
  }

  const onToggle = useCallback(
    (id: string, open: boolean) =>
      setCustom((prev) => {
        const next = new Set(prev ?? initial);
        if (open) next.delete(id);
        else next.add(id);
        return next;
      }),
    [initial],
  );

  const filter = DEPT_FILTERS.find((f) => f.value === params.filter);
  const filtering = Boolean(params.q.trim() || filter);
  const shown = useMemo(
    () => (filtering ? filterDepts(tree, (d) => matchDept(d, params.q) && (!filter || filter.test(d))) : tree),
    [tree, filtering, params.q, filter],
  );
  const hits = useMemo(
    () => (filtering ? [...index.byId.values()].filter((d) => matchDept(d, params.q) && (!filter || filter.test(d))).length : total),
    [index, filtering, params.q, filter, total],
  );

  const picked = index.byId.get(params.dept);
  // 宽屏右栏不留空：没选时显示第一个部门
  const current = picked ?? (wide ? tree[0] : undefined);
  const select = (id: string) => void setParams({ dept: id || null });

  return (
    <div className="grid items-start gap-4 xl:grid-cols-[23rem_minmax(0,1fr)]">
      <section aria-label="部门树" className="flex h-[calc(100svh-15rem)] min-h-96 flex-col rounded-2xl border bg-card xl:sticky xl:top-28 xl:h-[calc(100svh-8.5rem)]">
        <div className="grid gap-2 border-b p-3">
          <div className="flex items-center gap-2">
            <SearchInput value={params.q} onChange={(q) => void setParams({ q: q || null })} placeholder="名称、代码、负责人" className="min-w-0 flex-1 sm:w-auto" />
            <FilterSelect label="筛选" all="全部" value={params.filter} options={DEPT_FILTERS} onChange={(f) => void setParams({ filter: f || null })} className="min-w-24" />
          </div>
          <div className="flex items-center gap-1 text-xs text-muted-foreground">
            <span className="flex-1 tabular-nums">{filtering ? `${hits} / ${total}` : `${total} 个部门`}</span>
            <IconAction label="全部展开" icon={ChevronsUpDown} disabled={filtering} onClick={() => setCustom(EMPTY)} />
            <IconAction label="全部收起" icon={ChevronsDownUp} disabled={filtering} onClick={() => setCustom(new Set(parentsOf(tree)))} />
            {root.write ? (
              <>
                <IconAction label="批量新建" icon={ListPlus} onClick={() => run({ kind: "batch" })} />
                <IconAction label="新建顶级部门" icon={Plus} onClick={() => run({ kind: "create" })} />
              </>
            ) : null}
          </div>
        </div>
        {shown.length === 0 ? (
          <EmptyState icon={FolderTree} title="暂无匹配的部门" />
        ) : (
          <DeptTree
            tree={shown}
            index={index}
            collapsed={filtering ? EMPTY : collapsed}
            onToggle={onToggle}
            selected={current?.id ?? ""}
            onSelect={select}
            filtering={filtering}
          />
        )}
      </section>

      {wide ? (
        current ? <DeptDetail key={current.id} dept={current} index={index} onSelect={select} /> : null
      ) : (
        <DeptSheet dept={picked} index={index} onSelect={select} />
      )}
    </div>
  );
}

function IconAction({ label, icon: Icon, onClick, disabled }: { label: string; icon: typeof Plus; onClick: () => void; disabled?: boolean }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button size="icon-xs" variant="ghost" aria-label={label} disabled={disabled} onClick={onClick}><Icon className="size-3.5" /></Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

/** 窄屏与画布视图里的部门详情 */
export function DeptSheet({ dept, index, onSelect }: { dept?: DepartmentNode; index: DeptIndex; onSelect: (id: string) => void }) {
  return (
    <Sheet open={Boolean(dept)} onOpenChange={(open) => !open && onSelect("")}>
      <SheetContent aria-describedby={undefined} className="w-[min(640px,100vw)] gap-0 overflow-y-auto bg-background p-4 pt-12">
        <SheetTitle className="sr-only">{dept?.name ?? "部门"}</SheetTitle>
        {dept ? <DeptDetail key={dept.id} dept={dept} index={index} onSelect={onSelect} /> : null}
      </SheetContent>
    </Sheet>
  );
}
