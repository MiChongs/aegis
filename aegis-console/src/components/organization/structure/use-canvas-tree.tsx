"use client";

import { useCallback, useMemo, useState } from "react";

import { ancestorsOf, initialCollapsed, visibleNodes, type ForestNode } from "./forest";

/** 画布的收起状态与定位 */
export function useCanvasTree<T>(nodes: ForestNode<T>[]) {
  const initial = useMemo(() => initialCollapsed(nodes), [nodes]);
  const [custom, setCustom] = useState<ReadonlySet<string> | null>(null);
  const [focus, setFocus] = useState<{ id: string; token: number } | null>(null);
  const [frameToken, setFrameToken] = useState(0);
  const collapsed = custom ?? initial;
  const visible = useMemo(() => visibleNodes(nodes, collapsed), [nodes, collapsed]);

  const onToggle = useCallback(
    (id: string) =>
      setCustom((prev) => {
        const next = new Set(prev ?? initial);
        if (!next.delete(id)) next.add(id);
        return next;
      }),
    [initial],
  );
  const locate = (id: string) => {
    const parents = ancestorsOf(nodes, id);
    if (parents.some((p) => collapsed.has(p))) {
      const next = new Set(collapsed);
      for (const p of parents) next.delete(p);
      setCustom(next);
    }
    setFocus((prev) => ({ id, token: (prev?.token ?? 0) + 1 }));
  };
  const collapseTo = (next: ReadonlySet<string>) => {
    setCustom(next);
    setFrameToken((n) => n + 1);
  };
  return {
    visible,
    collapsed,
    focus,
    frameToken,
    locate,
    onToggle,
    expandAll: () => collapseTo(new Set()),
    collapseAll: () => collapseTo(new Set(nodes.filter((n) => n.depth === 0 && n.descendants > 0).map((n) => n.id))),
  };
}
