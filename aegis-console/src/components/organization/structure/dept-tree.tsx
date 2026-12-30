"use client";

import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { DndContext, DragOverlay, PointerSensor, useSensor, useSensors } from "@dnd-kit/core";
import { defaultRangeExtractor, useVirtualizer } from "@tanstack/react-virtual";

import type { DepartmentNode } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { flattenDepts, subtreeIds, type DeptIndex } from "../org-tree";
import { DeptTreeRow } from "./dept-tree-row";
import { INDENT, resolveDrop, ROW_HEIGHT, TREE_PAD, type DropTarget } from "./drop-target";
import { useMoveDepartment } from "./use-move-department";

/** 读屏播报：dnd-kit 默认是英文 */
const A11Y = {
  announcements: {
    onDragStart: () => "已拿起部门",
    onDragOver: () => undefined,
    onDragEnd: () => "已放下部门",
    onDragCancel: () => "已取消移动",
  },
  screenReaderInstructions: { draggable: "键盘操作请使用菜单中的移动到" },
};

const sameDrop = (a: DropTarget | null, b: DropTarget | null) =>
  a === b || Boolean(a && b && a.mode === b.mode && a.row === b.row && a.depth === b.depth && a.parentId === b.parentId);

/**
 * 部门树：虚拟化列表 + 指针拖拽。
 * 拖到行中间成为子部门，拖到行间调整顺序；在一组末尾往左拖可以跳出到上一层。
 */
export function DeptTree({ tree, index, collapsed, onToggle, selected, onSelect, filtering }: {
  tree: DepartmentNode[];
  /** 完整的树（未筛选），落点换算要用全部同级 */
  index: DeptIndex;
  collapsed: ReadonlySet<string>;
  onToggle: (id: string, open: boolean) => void;
  selected: string;
  onSelect: (id: string) => void;
  /** 有筛选时同级不完整，不能拖 */
  filtering: boolean;
}) {
  "use no memo";
  const treeId = useId();
  const { orgId, writable, canWide, canInDept } = useOrg();
  const { move } = useMoveDepartment(orgId);
  const scrollRef = useRef<HTMLDivElement>(null);
  const rows = useMemo(() => flattenDepts(tree, collapsed), [tree, collapsed]);

  const [cursor, setCursor] = useState("");
  const cursorId = rows.some((r) => r.node.id === cursor) ? cursor : selected;
  const cursorIndex = rows.findIndex((r) => r.node.id === cursorId);

  const [dragId, setDragId] = useState("");
  const [drop, setDrop] = useState<DropTarget | null>(null);
  const dragIndex = dragId ? rows.findIndex((r) => r.node.id === dragId) : -1;

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (i) => rows[i]!.node.id,
    overscan: 10,
    // 被拖的行滚出视口也要留在 DOM 里，否则拖拽会中断
    rangeExtractor: (range) => {
      const visible = defaultRangeExtractor(range);
      return dragIndex < 0 || visible.includes(dragIndex) ? visible : [...visible, dragIndex].sort((a, b) => a - b);
    },
  });

  // 深链或新建后把选中的部门滚进可见区
  const selectedIndex = rows.findIndex((r) => r.node.id === selected);
  const reveal = useRef("");
  useEffect(() => {
    if (selectedIndex < 0 || reveal.current === selected) return;
    reveal.current = selected;
    virtualizer.scrollToIndex(selectedIndex, { align: "auto" });
  }, [selected, selectedIndex, virtualizer]);

  // 拖动期间自己跟指针：列表滚动时指针不动，落点也要跟着变
  useEffect(() => {
    if (!dragId) return;
    const node = index.byId.get(dragId);
    if (!node) return;
    const blocked = new Set(subtreeIds(node));
    const pointer = { x: 0, y: 0, seen: false };
    const update = () => {
      const el = scrollRef.current;
      if (!el || !pointer.seen) return;
      const box = el.getBoundingClientRect();
      const inside = pointer.x >= box.left && pointer.x <= box.right && pointer.y >= box.top && pointer.y <= box.bottom;
      const next = inside
        ? resolveDrop({
            rows, index, collapsed, dragId, blocked,
            x: pointer.x - box.left + el.scrollLeft,
            y: pointer.y - box.top + el.scrollTop,
            allowed: (parentId) => (parentId ? canInDept("org:dept:write", parentId) : canWide("org:dept:write")),
          })
        : null;
      setDrop((prev) => (sameDrop(prev, next) ? prev : next));
    };
    const onMove = (e: PointerEvent) => {
      pointer.x = e.clientX;
      pointer.y = e.clientY;
      pointer.seen = true;
      update();
    };
    const el = scrollRef.current;
    window.addEventListener("pointermove", onMove);
    el?.addEventListener("scroll", update, { passive: true });
    return () => {
      window.removeEventListener("pointermove", onMove);
      el?.removeEventListener("scroll", update);
    };
  }, [dragId, rows, index, collapsed, canInDept, canWide]);

  // 停在收起的部门上片刻自动展开
  const hoverId = drop?.mode === "inside" && collapsed.has(drop.parentId) ? drop.parentId : "";
  useEffect(() => {
    if (!hoverId) return;
    const timer = setTimeout(() => onToggle(hoverId, true), 600);
    return () => clearTimeout(timer);
  }, [hoverId, onToggle]);

  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }));
  const endDrag = () => {
    setDragId("");
    setDrop(null);
  };

  const focusRow = (i: number) => {
    const row = rows[Math.max(0, Math.min(rows.length - 1, i))];
    if (!row) return;
    setCursor(row.node.id);
    virtualizer.scrollToIndex(rows.indexOf(row));
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.target !== e.currentTarget) return;
    const row = rows[cursorIndex];
    const open = row && row.node.children.length > 0 && !collapsed.has(row.node.id);
    switch (e.key) {
      case "ArrowDown": focusRow(cursorIndex + 1); break;
      case "ArrowUp": focusRow(cursorIndex - 1); break;
      case "Home": focusRow(0); break;
      case "End": focusRow(rows.length - 1); break;
      case "ArrowRight":
        if (row && row.node.children.length > 0) {
          if (open) focusRow(cursorIndex + 1);
          else onToggle(row.node.id, true);
        }
        break;
      case "ArrowLeft":
        if (open) onToggle(row.node.id, false);
        else if (row?.parentId) focusRow(rows.findIndex((r) => r.node.id === row.parentId));
        break;
      case "Enter":
      case " ":
        if (row) onSelect(row.node.id);
        break;
      default: return;
    }
    e.preventDefault();
  };

  const dragged = dragId ? index.byId.get(dragId) : undefined;
  const dropParent = drop?.parentId ? index.byId.get(drop.parentId)?.name : "顶级";

  return (
    <DndContext
      sensors={sensors}
      accessibility={A11Y}
      onDragStart={({ active }) => setDragId(String(active.id))}
      onDragCancel={endDrag}
      onDragEnd={() => {
        const target = drop;
        const id = dragId;
        endDrag();
        if (target && id) void move(id, target.parentId, target.position);
      }}
    >
      <div
        ref={scrollRef}
        role="tree"
        aria-label="部门"
        tabIndex={0}
        aria-activedescendant={cursorIndex >= 0 ? `${treeId}-${cursorId}` : undefined}
        onKeyDown={onKeyDown}
        className="group/tree min-h-0 flex-1 overflow-auto overscroll-contain rounded-b-2xl outline-none focus-visible:outline-none"
      >
        <div role="presentation" className="relative" style={{ height: virtualizer.getTotalSize() + 24 }}>
          {virtualizer.getVirtualItems().map((item) => {
            const row = rows[item.index]!;
            return (
              <DeptTreeRow
                key={row.node.id}
                id={`${treeId}-${row.node.id}`}
                row={row}
                top={item.start}
                open={!collapsed.has(row.node.id)}
                selected={row.node.id === selected}
                focused={row.node.id === cursorId}
                dropInside={drop?.mode === "inside" && drop.row === item.index}
                dragging={row.node.id === dragId}
                draggable={!filtering && writable && canInDept("org:dept:write", row.node.id)}
                onToggle={onToggle}
                onSelect={(id) => {
                  setCursor(id);
                  onSelect(id);
                }}
              />
            );
          })}
          {drop?.mode === "line" ? (
            <div
              aria-hidden
              className="pointer-events-none absolute right-2 z-10 h-0.5 rounded-full bg-sky-500 before:absolute before:-top-[3px] before:-left-1 before:size-2 before:rounded-full before:border-2 before:border-sky-500 before:bg-card"
              style={{ top: drop.row * ROW_HEIGHT - 1, left: TREE_PAD + drop.depth * INDENT + 6 }}
            />
          ) : null}
        </div>
      </div>
      <DragOverlay dropAnimation={null}>
        {dragged ? (
          <div className="grid w-max max-w-64 gap-0.5 rounded-lg border bg-popover px-3 py-2 text-sm shadow-lg">
            <span className="truncate font-medium">{dragged.name}</span>
            <span className="truncate text-xs text-muted-foreground">
              {drop ? `${dropParent}${drop.position === undefined ? " · 末尾" : ` · 第 ${drop.position + 1} 位`}` : "不移动"}
            </span>
          </div>
        ) : null}
      </DragOverlay>
    </DndContext>
  );
}
