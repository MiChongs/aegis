"use client";

import { useDraggable } from "@dnd-kit/core";
import { ChevronRight, GripVertical, MoreHorizontal } from "lucide-react";

import { cn } from "@/lib/utils";
import { PersonAvatar } from "../org-kit-base";
import type { FlatDept } from "../org-tree";
import { DeptMenu } from "./dept-actions";
import { INDENT, ROW_HEIGHT, TREE_PAD } from "./drop-target";

export function DeptTreeRow({
  id, row: { node, depth, position }, top, open, selected, focused, dropInside, dragging, draggable, onToggle, onSelect,
}: {
  id: string;
  row: FlatDept;
  top: number;
  open: boolean;
  selected: boolean;
  /** 键盘光标所在行 */
  focused: boolean;
  dropInside: boolean;
  dragging: boolean;
  draggable: boolean;
  onToggle: (id: string, open: boolean) => void;
  onSelect: (id: string) => void;
}) {
  const { setNodeRef, listeners } = useDraggable({ id: node.id, disabled: !draggable });
  const parent = node.children.length > 0;
  return (
    <div
      ref={setNodeRef}
      id={id}
      role="treeitem"
      aria-level={depth + 1}
      aria-posinset={position + 1}
      aria-expanded={parent ? open : undefined}
      aria-selected={selected}
      onClick={() => onSelect(node.id)}
      // 触屏上整行要留给滚动，只有把手能拖
      onPointerDown={(e) => {
        if (e.pointerType === "touch" && !(e.target as Element).closest("[data-grip]")) return;
        listeners?.onPointerDown?.(e);
      }}
      className={cn(
        "group/row absolute inset-x-1 top-0 flex cursor-pointer items-center gap-1 rounded-lg pr-1 text-sm select-none hover:bg-accent",
        selected && "bg-accent font-medium",
        focused && "group-focus-visible/tree:ring-2 group-focus-visible/tree:ring-ring/60 group-focus-visible/tree:ring-inset",
        dropInside && "bg-sky-500/12 ring-2 ring-sky-500 ring-inset",
        dragging && "opacity-40",
      )}
      style={{ height: ROW_HEIGHT - 2, transform: `translateY(${top + 1}px)`, paddingLeft: TREE_PAD + depth * INDENT }}
    >
      {parent ? (
        <button
          type="button"
          tabIndex={-1}
          aria-hidden
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => {
            e.stopPropagation();
            onToggle(node.id, !open);
          }}
          className="grid size-6 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-background hover:text-foreground"
        >
          <ChevronRight className={cn("size-3.5 transition-transform", open && "rotate-90")} />
        </button>
      ) : (
        <span aria-hidden className="grid size-6 shrink-0 place-items-center"><span className="size-1 rounded-full bg-muted-foreground/40" /></span>
      )}
      <span className={cn("min-w-0 flex-1 truncate", node.status === "disabled" && "text-muted-foreground line-through")}>{node.name}</span>
      {node.leaderId ? <PersonAvatar name={node.leaderName || "?"} avatar={node.leaderAvatar} size="xs" /> : null}
      <span className="min-w-6 text-right text-xs font-normal text-muted-foreground tabular-nums">{node.totalMemberCount}</span>
      <span onPointerDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>
        <DeptMenu dept={node}>
          <button
            type="button"
            tabIndex={-1}
            aria-label={`${node.name} 的操作`}
            className="grid size-7 place-items-center rounded-md text-muted-foreground opacity-0 group-hover/row:opacity-100 hover:bg-background hover:text-foreground data-[state=open]:opacity-100 pointer-coarse:opacity-100"
          >
            <MoreHorizontal className="size-4" />
          </button>
        </DeptMenu>
      </span>
      {draggable ? (
        <span data-grip aria-hidden className="hidden h-full w-7 shrink-0 touch-none place-items-center text-muted-foreground pointer-coarse:grid">
          <GripVertical className="size-4" />
        </span>
      ) : null}
    </div>
  );
}
