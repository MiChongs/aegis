/**
 * 关系图布局：放射状初排 + ForceAtlas2 收敛 + noverlap 去重叠。
 *
 * - 初排：中心点在原点；一跳的点按类型排成一圈（同类挨着），之后每一跳排在离中心更远的一圈，
 *   角度取它在上一圈的邻居的平均角度。这样力导向从一个已经可读的形状出发，几十步就稳定，
 *   每次打开同一张图得到的形状也一样（没有随机数）。
 * - 已经有位置的点（展开 IP 历史、以某个点为中心展开之后仍在图里的点）在收敛时固定不动，
 *   只有新出现的点去找位置：管理员看过的形状不会因为展开一下就整个重排。
 */
import type Graph from "graphology";
import forceAtlas2 from "graphology-layout-forceatlas2";
import noverlap from "graphology-layout-noverlap";

export interface LayoutNodeAttrs {
  x: number;
  y: number;
  size: number;
  depth: number;
  kind: string;
  fixed?: boolean;
}

export interface LayoutEdgeAttrs {
  weight: number;
}

const RING = 100;

/** 字符串的稳定哈希，给同一圈上角度相同的点一点确定的错开 */
function hash(s: string) {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0) / 4294967295;
}

/**
 * 给图里每个点算位置（写回 x / y）。known：已有位置的点，保持不动。
 */
export function layoutGraph(g: Graph<LayoutNodeAttrs, LayoutEdgeAttrs>, center: string, known: ReadonlyMap<string, { x: number; y: number }>) {
  const fresh: string[] = [];
  g.forEachNode((id) => {
    const p = known.get(id);
    if (p) g.mergeNodeAttributes(id, { x: p.x, y: p.y, fixed: true });
    else fresh.push(id);
  });
  if (!fresh.length) return;

  const byDepth = new Map<number, string[]>();
  for (const id of fresh) {
    const d = id === center ? 0 : Math.max(1, g.getNodeAttribute(id, "depth"));
    byDepth.set(d, [...(byDepth.get(d) ?? []), id]);
  }
  const angle = new Map<string, number>();
  g.forEachNode((id, a) => {
    if (known.has(id)) angle.set(id, Math.atan2(a.y, a.x));
  });
  if (g.hasNode(center) && !known.has(center)) g.mergeNodeAttributes(center, { x: 0, y: 0 });

  for (const depth of [...byDepth.keys()].sort((a, b) => a - b)) {
    if (depth === 0) continue;
    const ids = byDepth.get(depth)!;
    // 有上一圈邻居的按邻居的平均角度排，没有的（一跳，或孤立的点）按类型均分一圈
    const anchored: Array<{ id: string; at: number }> = [];
    const loose: string[] = [];
    for (const id of ids) {
      const parents = g.neighbors(id).filter((n) => angle.has(n));
      if (depth > 1 && parents.length) {
        const sx = parents.reduce((s, n) => s + Math.cos(angle.get(n)!), 0);
        const sy = parents.reduce((s, n) => s + Math.sin(angle.get(n)!), 0);
        anchored.push({ id, at: Math.atan2(sy, sx) });
      } else {
        loose.push(id);
      }
    }
    loose.sort((a, b) => {
      const ka = g.getNodeAttribute(a, "kind");
      const kb = g.getNodeAttribute(b, "kind");
      return ka === kb ? a.localeCompare(b) : ka.localeCompare(kb);
    });
    loose.forEach((id, i) => anchored.push({ id, at: (2 * Math.PI * i) / Math.max(1, loose.length) }));
    for (const { id, at } of anchored) {
      const jitter = (hash(id) - 0.5) * 0.5;
      const r = RING * depth * (1 + (hash(`${id}#r`) - 0.5) * 0.3);
      const a = at + jitter / depth;
      angle.set(id, a);
      g.mergeNodeAttributes(id, { x: Math.cos(a) * r, y: Math.sin(a) * r });
    }
  }
  if (g.hasNode(center)) g.setNodeAttribute(center, "fixed", true);

  const n = g.order;
  forceAtlas2.assign(g, {
    iterations: n > 400 ? 120 : n > 150 ? 200 : 320,
    getEdgeWeight: "weight",
    settings: {
      ...forceAtlas2.inferSettings(n),
      gravity: 0.6,
      scalingRatio: 12,
      strongGravityMode: false,
      barnesHutOptimize: n > 300,
      adjustSizes: false,
    },
  });
  // noverlap 不认 fixed：只在整张图重新布局时去重叠，增量布局时已有的点一个像素都不动
  if (!known.size) noverlap.assign(g, { maxIterations: 120, settings: { margin: 6, ratio: 1.15 } });
  g.forEachNode((id) => g.setNodeAttribute(id, "fixed", false));
}
