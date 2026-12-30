import type { DeptIndex, FlatDept } from "../org-tree";

// 拖拽落点。行高固定，按指针坐标直接换算，不给每一行挂放置区：
// 列表是虚拟化的，视口外的行没有 DOM，挂放置区也量不到。

export const ROW_HEIGHT = 38;
export const INDENT = 18;
export const TREE_PAD = 8;

export type DropTarget = {
  /** 空串 = 组织根 */
  parentId: string;
  /** 移动后在同级中的下标；缺省 = 末尾 */
  position?: number;
  mode: "inside" | "line";
  /** inside：高亮的行；line：插入线画在这一行之前 */
  row: number;
  depth: number;
};

export function resolveDrop({ rows, index, collapsed, dragId, blocked, x, y, allowed }: {
  rows: FlatDept[];
  index: DeptIndex;
  collapsed: ReadonlySet<string>;
  dragId: string;
  /** 被拖节点自己与全部下级 */
  blocked: ReadonlySet<string>;
  /** 相对列表内容左上角 */
  x: number;
  y: number;
  allowed: (parentId: string) => boolean;
}): DropTarget | null {
  const siblingsOf = (parentId: string) =>
    (parentId ? (index.byId.get(parentId)?.children ?? []) : index.roots).map((n) => n.id).filter((id) => id !== dragId);
  const target = pick();
  if (!target || !allowed(target.parentId)) return null;

  // 落回原位不算移动
  const from = index.parentOf.get(dragId) ?? "";
  if (from === target.parentId) {
    const all = (from ? (index.byId.get(from)?.children ?? []) : index.roots).map((n) => n.id);
    if ((target.position ?? all.length - 1) === all.indexOf(dragId)) return null;
  }
  return target;

  function pick(): DropTarget | null {
    const at = Math.max(0, Math.floor(y / ROW_HEIGHT));
    const row = rows[at];
    if (!row) return { parentId: "", position: siblingsOf("").length, mode: "line", row: rows.length, depth: 0 };
    if (blocked.has(row.node.id)) return null;
    const ratio = y / ROW_HEIGHT - at;
    const parentId = row.parentId ?? "";

    if (ratio < 0.28) {
      return { parentId, position: siblingsOf(parentId).indexOf(row.node.id), mode: "line", row: at, depth: row.depth };
    }
    if (ratio <= 0.72) return { parentId: row.node.id, mode: "inside", row: at, depth: row.depth };
    if (row.node.children.length > 0 && !collapsed.has(row.node.id)) {
      return { parentId: row.node.id, position: 0, mode: "line", row: at + 1, depth: row.depth + 1 };
    }
    // 在一组末尾的下沿往左拖，逐级跳出到上一层
    const wanted = Math.max(0, Math.floor((x - TREE_PAD) / INDENT));
    let id = row.node.id;
    let depth = row.depth;
    while (depth > wanted) {
      const parent = index.parentOf.get(id);
      if (!parent || siblingsOf(parent).at(-1) !== id) break;
      id = parent;
      depth -= 1;
    }
    const parent = index.parentOf.get(id) ?? "";
    return { parentId: parent, position: siblingsOf(parent).indexOf(id) + 1, mode: "line", row: at + 1, depth };
  }
}
