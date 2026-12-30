"use client";

import { createContext, useContext, type ReactNode } from "react";
import { CirclePause, CirclePlay, FolderInput, GitMerge, ListPlus, Pencil, Plus, Trash2 } from "lucide-react";

import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { Department } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";

export type DeptAction =
  | { kind: "create" | "batch"; parentId?: string }
  | { kind: "edit" | "move" | "merge" | "delete" | "status"; dept: Department };

const DeptActionContext = createContext<(action: DeptAction) => void>(() => {});
export const DeptActionProvider = DeptActionContext.Provider;
export const useDeptAction = () => useContext(DeptActionContext);

export function useDeptGate(deptId?: string) {
  const { writable, canWide, canInDept } = useOrg();
  const reach = (permission: string) => writable && (deptId ? canInDept(permission, deptId) : canWide(permission));
  return { write: reach("org:dept:write"), remove: reach("org:dept:delete"), member: reach("org:member:write") };
}

/** 部门的操作菜单：树的行尾与详情头部共用 */
export function DeptMenu({ dept, children }: { dept: Department; children: ReactNode }) {
  const run = useDeptAction();
  const gate = useDeptGate(dept.id);
  if (!gate.write && !gate.remove) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>{children}</DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-40" onClick={(e) => e.stopPropagation()}>
        {gate.write ? (
          <>
            <DropdownMenuItem onSelect={() => run({ kind: "create", parentId: dept.id })}><Plus />新建子部门</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => run({ kind: "batch", parentId: dept.id })}><ListPlus />批量新建</DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => run({ kind: "edit", dept })}><Pencil />编辑</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => run({ kind: "move", dept })}><FolderInput />移动到…</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => run({ kind: "merge", dept })}><GitMerge />合并到…</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => run({ kind: "status", dept })}>
              {dept.status === "active" ? <CirclePause /> : <CirclePlay />}
              {dept.status === "active" ? "停用" : "启用"}
            </DropdownMenuItem>
          </>
        ) : null}
        {gate.remove ? (
          <>
            {gate.write ? <DropdownMenuSeparator /> : null}
            <DropdownMenuItem variant="destructive" onSelect={() => run({ kind: "delete", dept })}><Trash2 />删除</DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
