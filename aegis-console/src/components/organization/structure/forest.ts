import type { ReportingLine } from "@/lib/api/organization";

// 画布用的森林：节点只认 id 与上级，部门架构与汇报线共用收起、展开与定位的算法。

export type ForestNode<T> = { id: string; parentId: string | null; depth: number; value: T; descendants: number };

/** 先序排列，父在子前；同时算出层级与下级数 */
export function buildForest<T>(entries: { id: string; parentId: string | null; value: T }[]): ForestNode<T>[] {
  const known = new Set(entries.map((e) => e.id));
  const children = new Map<string | null, typeof entries>();
  for (const entry of entries) {
    const key = entry.parentId && known.has(entry.parentId) ? entry.parentId : null;
    const list = children.get(key);
    if (list) list.push(entry);
    else children.set(key, [entry]);
  }
  const nodes: ForestNode<T>[] = [];
  const walk = (parentId: string | null, depth: number): number => {
    let count = 0;
    for (const entry of children.get(parentId) ?? []) {
      const node: ForestNode<T> = { id: entry.id, parentId, depth, value: entry.value, descendants: 0 };
      nodes.push(node);
      node.descendants = walk(entry.id, depth + 1);
      count += 1 + node.descendants;
    }
    return count;
  };
  walk(null, 0);
  return nodes;
}

/** 去掉被收起的上级藏住的节点；先序保证上级先判定 */
export function visibleNodes<T>(nodes: ForestNode<T>[], collapsed: ReadonlySet<string>) {
  const hidden = new Set<string>();
  return nodes.filter((node) => {
    if (node.parentId && (hidden.has(node.parentId) || collapsed.has(node.parentId))) {
      hidden.add(node.id);
      return false;
    }
    return true;
  });
}

/** 展开到第几层时画面仍不超过 limit 个节点 */
export function initialCollapsed<T>(nodes: ForestNode<T>[], limit = 60): ReadonlySet<string> {
  if (nodes.length <= limit) return new Set();
  let level = 0;
  const maxDepth = nodes.reduce((max, n) => Math.max(max, n.depth), 0);
  while (level < maxDepth && nodes.filter((n) => n.depth <= level + 1).length <= limit) level += 1;
  return new Set(nodes.filter((n) => n.depth >= level && n.descendants > 0).map((n) => n.id));
}

export function ancestorsOf<T>(nodes: ForestNode<T>[], id: string) {
  const parents = new Map(nodes.map((n) => [n.id, n.parentId]));
  const result: string[] = [];
  let current = parents.get(id);
  while (current) {
    result.push(current);
    current = parents.get(current);
  }
  return result;
}

/**
 * 汇报关系 → 森林。节点是「某人在某部门的任职」，上级优先取同部门的任职，
 * 没有再取他的任意一条；数据成环时在回到自己处断开。
 */
export function reportingEntries(lines: ReportingLine[]) {
  const keyOf = (deptId: string, adminId: number) => `${deptId}:${adminId}`;
  const keys = new Set(lines.map((l) => keyOf(l.deptId, l.adminId)));
  const anyOf = new Map<number, string>();
  for (const line of lines) if (!anyOf.has(line.adminId)) anyOf.set(line.adminId, keyOf(line.deptId, line.adminId));

  const parentOf = new Map<string, string | null>();
  for (const line of lines) {
    const id = keyOf(line.deptId, line.adminId);
    let parent: string | null = null;
    if (line.reportingTo) {
      const same = keyOf(line.deptId, line.reportingTo);
      parent = keys.has(same) ? same : (anyOf.get(line.reportingTo) ?? null);
    }
    let cursor = parent;
    while (cursor && cursor !== id) cursor = parentOf.get(cursor) ?? null;
    parentOf.set(id, cursor === id ? null : parent);
  }
  return lines.map((line) => {
    const id = keyOf(line.deptId, line.adminId);
    return { id, parentId: parentOf.get(id) ?? null, value: line };
  });
}
