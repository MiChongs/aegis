import { parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";

import type { DepartmentNode } from "@/lib/api/organization";

export const STRUCTURE_VIEWS = ["tree", "chart", "reporting"] as const;

const PARAMS = {
  view: parseAsStringLiteral(STRUCTURE_VIEWS).withDefault("tree"),
  /** 打开的部门 */
  dept: parseAsString.withDefault(""),
  q: parseAsString.withDefault(""),
  filter: parseAsString.withDefault(""),
  /** 架构图与汇报线的方向 */
  dir: parseAsStringLiteral(["TB", "LR"] as const).withDefault("TB"),
};

export function useStructureParams() {
  return useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
}

/** 部门树筛选。「无负责人」与概览的计数同口径：只看启用中的 */
export const DEPT_FILTERS: { value: string; label: string; test: (dept: DepartmentNode) => boolean }[] = [
  { value: "no-leader", label: "无负责人", test: (d) => d.status === "active" && !d.leaderId },
  { value: "empty", label: "无成员", test: (d) => d.memberCount === 0 },
  { value: "full", label: "人数已满", test: (d) => d.memberLimit > 0 && d.memberCount >= d.memberLimit },
  { value: "disabled", label: "已停用", test: (d) => d.status === "disabled" },
];
