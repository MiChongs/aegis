import type { Department, DepartmentNode, DeptOutline } from "@/lib/api/organization";

// 部门树的纯函数：展平、索引、搜索、乐观移动与大纲解析。

export type DeptIndex = {
  byId: Map<string, DepartmentNode>;
  parentOf: Map<string, string | null>;
  /** 同级顺序 */
  roots: DepartmentNode[];
};

export function indexDepts(roots: DepartmentNode[]): DeptIndex {
  const byId = new Map<string, DepartmentNode>();
  const parentOf = new Map<string, string | null>();
  const walk = (nodes: DepartmentNode[], parent: string | null) => {
    for (const node of nodes) {
      byId.set(node.id, node);
      parentOf.set(node.id, parent);
      walk(node.children, node.id);
    }
  };
  walk(roots, null);
  return { byId, parentOf, roots };
}

/** 从根到自己的路径 */
export function pathOf(index: DeptIndex, id: string): DepartmentNode[] {
  const path: DepartmentNode[] = [];
  let current: string | null | undefined = id;
  while (current) {
    const node = index.byId.get(current);
    if (!node) break;
    path.unshift(node);
    current = index.parentOf.get(current);
  }
  return path;
}

export const pathText = (index: DeptIndex, id: string) => pathOf(index, id).map((n) => n.name).join(" / ");

/** 自己与全部下级 */
export function subtreeIds(node: DepartmentNode): string[] {
  const ids: string[] = [];
  const stack = [node];
  while (stack.length > 0) {
    const current = stack.pop()!;
    ids.push(current.id);
    stack.push(...current.children);
  }
  return ids;
}

export type FlatDept = { node: DepartmentNode; depth: number; parentId: string | null; position: number };

/** 展平成可虚拟化的一维列表；collapsed 里的节点不往下走 */
export function flattenDepts(roots: DepartmentNode[], collapsed?: ReadonlySet<string>): FlatDept[] {
  const rows: FlatDept[] = [];
  const walk = (nodes: DepartmentNode[], depth: number, parentId: string | null) => {
    nodes.forEach((node, position) => {
      rows.push({ node, depth, parentId, position });
      if (!collapsed?.has(node.id)) walk(node.children, depth + 1, node.id);
    });
  };
  walk(roots, 0, null);
  return rows;
}

export function matchDept(node: Department, keyword: string) {
  const text = keyword.trim().toLowerCase();
  if (!text) return true;
  return (
    node.name.toLowerCase().includes(text) ||
    node.code.toLowerCase().includes(text) ||
    Boolean(node.leaderName?.toLowerCase().includes(text))
  );
}

/** 只保留命中的节点与它们的上级 */
export function filterDepts(roots: DepartmentNode[], keep: (node: DepartmentNode) => boolean): DepartmentNode[] {
  return roots.flatMap((node) => {
    const children = filterDepts(node.children, keep);
    return keep(node) || children.length > 0 ? [{ ...node, children }] : [];
  });
}

/** position 是移动后在新同级中的下标（与接口同义），缺省排到末尾 */
export function moveInTree(roots: DepartmentNode[], id: string, parentId: string, position?: number): DepartmentNode[] {
  let moved: DepartmentNode | undefined;
  const detach = (nodes: DepartmentNode[]): DepartmentNode[] =>
    nodes.flatMap((node) => {
      if (node.id === id) {
        moved = node;
        return [];
      }
      return [{ ...node, children: detach(node.children) }];
    });
  const rest = detach(roots);
  if (!moved) return roots;
  const insert = (siblings: DepartmentNode[]) => {
    const next = [...siblings];
    next.splice(position ?? next.length, 0, { ...moved!, parentId: parentId || undefined });
    return next;
  };
  if (!parentId) return insert(rest);
  const attach = (nodes: DepartmentNode[]): DepartmentNode[] =>
    nodes.map((node) =>
      node.id === parentId ? { ...node, children: insert(node.children) } : { ...node, children: attach(node.children) },
    );
  return attach(rest);
}

// ── 大纲 ──

/**
 * 缩进文本 → 部门大纲。一行一个部门，缩进更深即下级；Tab 按 4 个空格算，
 * 行首的列表符号（- * •）去掉，方便直接从文档里粘贴。
 */
export function parseOutline(text: string): DeptOutline[] {
  const roots: DeptOutline[] = [];
  const stack: { indent: number; node: DeptOutline }[] = [];
  for (const raw of text.split(/\r?\n/)) {
    if (!raw.trim()) continue;
    const lead = /^[\s\u3000]*/.exec(raw)![0];
    let indent = 0;
    for (const ch of lead) indent += ch === "\t" ? 4 : ch === "\u3000" ? 2 : 1;
    const name = raw.trim().replace(/^[-*•·]\s+/, "").trim();
    if (!name) continue;
    const node: DeptOutline = { name };
    while (stack.length > 0 && stack[stack.length - 1]!.indent >= indent) stack.pop();
    const parent = stack[stack.length - 1]?.node;
    if (parent) (parent.children ??= []).push(node);
    else roots.push(node);
    stack.push({ indent, node });
  }
  return roots;
}

export function countOutline(items: DeptOutline[]): number {
  return items.reduce((sum, item) => sum + 1 + countOutline(item.children ?? []), 0);
}

/** 同一上级下的重名：服务端会拒绝，提交前先指出来 */
export function outlineDuplicates(items: DeptOutline[]): string[] {
  const seen = new Set<string>();
  const dup = new Set<string>();
  for (const item of items) {
    if (seen.has(item.name)) dup.add(item.name);
    seen.add(item.name);
    for (const name of outlineDuplicates(item.children ?? [])) dup.add(name);
  }
  return [...dup];
}
