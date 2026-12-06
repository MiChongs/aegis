"use client";

/**
 * 风控关系图画布（sigma 4 + graphology，WebGL）。
 *
 * - 点：按类型上色（IP 点按网络类型），白色图标，已封禁描红边、中心点描前景色边、弱关系的 IP 变小变淡；
 *   颜色全部来自 globals.css 的 --risk-graph-* 令牌，主题切换时重读。
 * - 边：「用过」实线，弱关系的 IP 虚线，登录失败红色虚线。
 * - 交互：悬停高亮直接相连的点并淡化其余、单击选中（同样高亮邻居）、双击以它为中心展开、
 *   单击「N 个 IP」展开 IP 历史、拖动点调整位置；页面里滚轮交给页面，按住 Ctrl / ⌘ 滚轮缩放（全屏时直接缩放）。
 * - 叠层：工具栏、图例筛选、悬停卡都是 React 元素，放在画布容器的兄弟节点里（sigma 销毁时会清空自己的容器）。
 *
 * sigma 在模块求值时就要用浏览器 API，所以在 effect 里动态加载（官方的 Next.js 接法）。
 */
import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType } from "react";
import { createRoot } from "react-dom/client";
import { flushSync } from "react-dom";
import { useTheme } from "next-themes";
import Graph from "graphology";
import {
  AppWindow, AtSign, BadgeCheck, Download, Globe, KeyRound, Layers, Mail, Maximize2, Minimize2, Network, Phone, RefreshCcw, ScanSearch,
  Smartphone, User, Wallet, ZoomIn, ZoomOut, type LucideProps,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import type { GraphNode, Subgraph } from "@/lib/api/risk";
import { cn } from "@/lib/utils";

import {
  KIND_COLOR, KIND_LABEL, KIND_ORDER, KIND_TOKEN, NET_COLOR, NET_LABEL, NET_ORDER, NET_TOKEN, buildView, describe, failedDegree, ipNet,
  isFailedLogin, peopleDegree, type IpNet, type ViewEdge, type ViewKind, type ViewNode,
} from "./graph-model";
import { layoutGraph, type LayoutEdgeAttrs, type LayoutNodeAttrs } from "./graph-layout";

const ICONS: Record<ViewKind, ComponentType<LucideProps>> = {
  user: User, account: AtSign, device: Smartphone, ip: Globe, subnet: Network, phone: Phone, email: Mail,
  identity: BadgeCheck, payer: Wallet, passkey: KeyRound, client: AppWindow, ip_group: Layers,
};

/** lucide 图标转成 SVG 图片（节点里的图标层按 iconColor 着色，图片本身的颜色不重要）；只在浏览器里生成一次 */
let iconCache: Record<ViewKind, string> | null = null;
function lucideIcons(): Record<ViewKind, string> {
  if (iconCache) return iconCache;
  const host = document.createElement("div");
  const root = createRoot(host);
  flushSync(() => {
    root.render(
      <div>
        {KIND_ORDER.map((k) => {
          const Icon = ICONS[k];
          return <Icon key={k} data-kind={k} color="#ffffff" size={64} strokeWidth={2.25} />;
        })}
      </div>,
    );
  });
  const out = {} as Record<ViewKind, string>;
  host.querySelectorAll("svg").forEach((svg) => {
    const k = svg.getAttribute("data-kind") as ViewKind;
    svg.setAttribute("xmlns", "http://www.w3.org/2000/svg");
    out[k] = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg.outerHTML)}`;
  });
  root.unmount();
  iconCache = out;
  return out;
}

/** 画布用到的颜色与字体：读 globals.css 令牌的计算值（WebGL 只认具体的颜色值） */
interface Palette {
  kind: Record<ViewKind, string>;
  net: Record<IpNet, string>;
  edge: string;
  weak: string;
  failed: string;
  danger: string;
  dim: string;
  icon: string;
  fg: string;
  muted: string;
  card: string;
  font: string;
}

function readPalette(el: HTMLElement): Palette {
  const cs = getComputedStyle(el);
  const v = (name: string) => cs.getPropertyValue(name).trim();
  return {
    kind: Object.fromEntries(Object.entries(KIND_TOKEN).map(([k, t]) => [k, v(t)])) as Record<ViewKind, string>,
    net: Object.fromEntries(Object.entries(NET_TOKEN).map(([k, t]) => [k, v(t)])) as Record<IpNet, string>,
    edge: v("--risk-graph-edge"),
    weak: v("--risk-graph-weak"),
    failed: v("--risk-graph-failed"),
    danger: v("--risk-graph-danger"),
    dim: v("--risk-graph-dim"),
    icon: v("--risk-graph-icon"),
    fg: v("--foreground"),
    muted: v("--muted-foreground"),
    card: v("--card"),
    font: v("--font-sans"),
  };
}

const TRANSPARENT = "rgba(0, 0, 0, 0)";

/** 点的大小（屏幕像素，itemSizesReference: "screen"） */
function sizeOf(v: ViewNode) {
  if (v.center) return 15;
  if (v.weak) return 5.5;
  switch (v.kind) {
    case "user":
      return 10;
    case "device":
    case "ip_group":
      return 9;
    case "ip":
      return 7.5;
    default:
      return 8;
  }
}

type NodeAttrs = LayoutNodeAttrs & {
  label: string;
  color: string;
  image: string;
  iconColor: string;
  borderSize: number;
  borderColor: string;
  forceLabel: boolean;
};

type EdgeAttrs = LayoutEdgeAttrs & {
  size: number;
  color: string;
  bodyColor: string;
  dashColor: string;
  dashSize: number;
  gapSize: number;
};

/** 整理好的点与边 → graphology 图（位置稍后由布局写入） */
function toGraphology(nodes: ViewNode[], edges: ViewEdge[], p: Palette): Graph<NodeAttrs, EdgeAttrs> {
  const icons = lucideIcons();
  const g = new Graph<NodeAttrs, EdgeAttrs>({ multi: true, type: "directed" });
  for (const v of nodes) {
    const color = v.net ? p.net[v.net] : v.weak ? p.weak : p.kind[v.kind];
    g.addNode(v.id, {
      x: 0, y: 0, depth: v.depth, kind: v.kind,
      size: sizeOf(v), label: v.label, color, image: icons[v.kind], iconColor: p.icon,
      borderSize: v.banned ? 2.5 : v.center ? 2.5 : 0,
      borderColor: v.banned ? p.danger : v.center ? p.fg : TRANSPARENT,
      forceLabel: v.center || v.kind === "user" || v.kind === "ip_group",
    });
  }
  for (const e of edges) {
    if (!g.hasNode(e.source) || !g.hasNode(e.target)) continue;
    const failed = isFailedLogin(e);
    const dashed = failed || e.weak;
    const color = failed ? p.failed : e.weak ? p.weak : p.edge;
    g.addDirectedEdgeWithKey(e.id, e.source, e.target, {
      weight: e.weak || failed ? 0.25 : 1,
      size: failed ? 1.2 : e.weak ? 0.8 : Math.min(3, 1 + Math.log10(Math.max(1, e.count)) * 0.8),
      color,
      bodyColor: dashed ? TRANSPARENT : color,
      dashColor: color,
      dashSize: dashed ? 4 : 0,
      gapSize: dashed ? 3 : 0,
    });
  }
  return g;
}

/** sigma 与图层包（动态加载，见文件头） */
interface SigmaModules {
  Sigma: typeof import("sigma").default;
  rendering: typeof import("sigma/rendering");
  layerImage: typeof import("@sigma/node-image").layerImage;
  layerBorder: typeof import("@sigma/node-border").layerBorder;
}

async function loadSigma(): Promise<SigmaModules> {
  const [{ default: Sigma }, rendering, { layerImage }, { layerBorder }] = await Promise.all([
    import("sigma"), import("sigma/rendering"), import("@sigma/node-image"), import("@sigma/node-border"),
  ]);
  return { Sigma, rendering, layerImage, layerBorder };
}

/**
 * 建 sigma 实例：图元（圆形、填色 + 图标 + 描边；边是实线层 + 虚线层）与样式规则。
 * 自定义状态 isActive / hasActive 驱动高亮：有焦点时焦点与它的邻居照常显示，其余淡化。
 */
function createRenderer(m: SigmaModules, stage: HTMLElement, p: Palette) {
  const { layerFill, layerPlain, layerDashed, pathLine, sdfCircle } = m.rendering;
  return new m.Sigma(new Graph<NodeAttrs, EdgeAttrs>({ multi: true, type: "directed" }), stage, {
    customNodeState: { isActive: false },
    customEdgeState: { isActive: false },
    customGraphState: { hasActive: false },
    primitives: {
      depthLayers: ["edges", "nodes", "topEdges", "topNodes"],
      nodes: {
        shapes: [sdfCircle()],
        variables: {
          image: { type: "string", default: "" },
          iconColor: { type: "color", default: p.icon },
          borderSize: { type: "number", default: 0 },
          borderColor: { type: "color", default: TRANSPARENT },
        },
        layers: [
          layerFill(),
          m.layerImage({ drawingMode: "color", colorAttribute: "iconColor", padding: 0.24 }),
          m.layerBorder({
            borders: [
              { size: { attribute: "borderSize" }, color: { attribute: "borderColor" }, mode: "pixels" },
              { size: 0, color: TRANSPARENT, fill: true },
            ],
          }),
        ],
      },
      edges: {
        paths: [pathLine()],
        variables: {
          bodyColor: { type: "color", default: p.edge },
          dashColor: { type: "color", default: p.edge },
          dashSize: { type: "number", default: 0 },
          gapSize: { type: "number", default: 0 },
        },
        layers: [
          layerPlain({ color: { attribute: "bodyColor" } }),
          layerDashed({ dashColor: { attribute: "dashColor" }, dashSize: { attribute: "dashSize" }, gapSize: { attribute: "gapSize" } }),
        ],
      },
    },
    styles: {
      nodes: [
        {
          x: { attribute: "x" },
          y: { attribute: "y" },
          size: { attribute: "size" },
          color: { attribute: "color" },
          label: { attribute: "label" },
          image: { attribute: "image" },
          iconColor: { attribute: "iconColor" },
          borderSize: { attribute: "borderSize" },
          borderColor: { attribute: "borderColor" },
          labelColor: p.fg,
          labelSize: 12,
          labelFont: p.font,
          labelPosition: "below",
          labelVisibility: "auto",
          visibility: { whenState: "isHidden", then: "hidden", else: "visible" },
          backdropVisibility: "hidden",
          depth: "nodes",
          cursor: "pointer",
        },
        { whenData: "forceLabel", then: { labelVisibility: "visible" } },
        {
          when: (_a, state, gs) => gs.hasActive && !state.isActive,
          then: { color: p.dim, iconColor: p.card, borderColor: TRANSPARENT, labelVisibility: "hidden" },
        },
        { whenState: "isActive", then: { depth: "topNodes", labelVisibility: "visible" } },
        { whenState: "isHovered", then: { depth: "topNodes", labelVisibility: "visible" } },
        { whenState: "isDragged", then: { cursor: "grabbing", labelVisibility: "visible" } },
      ],
      edges: [
        {
          size: { attribute: "size" },
          color: { attribute: "color" },
          bodyColor: { attribute: "bodyColor" },
          dashColor: { attribute: "dashColor" },
          dashSize: { attribute: "dashSize" },
          gapSize: { attribute: "gapSize" },
          visibility: { whenState: "isHidden", then: "hidden", else: "visible" },
          depth: "edges",
        },
        {
          when: (_a, state, gs) => gs.hasActive && !state.isActive,
          then: { bodyColor: (a) => (a.dashSize ? TRANSPARENT : p.dim), dashColor: p.dim },
        },
        { whenState: "isActive", then: { depth: "topEdges" } },
      ],
      stage: [{ whenState: "isDragging", then: { cursor: "grabbing" } }],
    },
    settings: {
      itemSizesReference: "screen",
      autoRescale: true,
      enableNodeDrag: true,
      stagePadding: 40,
      labelRenderedSizeThreshold: 5,
      labelDensity: 0.6,
      minCameraRatio: 0.08,
      maxCameraRatio: 6,
      gestureTarget: "shared",
      sharedGestureWheelMessage: "按住 Ctrl 再滚动缩放",
      sharedGestureAppleWheelMessage: "按住 ⌘ 再滚动缩放",
      sharedGestureTouchMessage: "用两根手指移动画布",
      hideEdgesOnMove: false,
    },
  });
}

type Renderer = ReturnType<typeof createRenderer>;

interface Hover {
  id: string;
  x: number;
  y: number;
  /** 画布宽度（事件发生时量的，悬停卡靠右时往左收） */
  w: number;
}

export interface RiskGraphProps {
  graph: Subgraph;
  height?: number;
  selectedId?: string | null;
  /** 单击：选中节点（空白处单击传 null） */
  onSelect?: (node: GraphNode | null) => void;
  /** 双击：以它为中心展开 */
  onExpand?: (node: GraphNode) => void;
  className?: string;
}

export function RiskGraph({ graph, height = 560, selectedId, onSelect, onExpand, className }: RiskGraphProps) {
  const { resolvedTheme } = useTheme();
  const wrapRef = useRef<HTMLDivElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const [renderer, setRenderer] = useState<Renderer | null>(null);
  const [palette, setPalette] = useState<Palette | null>(null);
  const [hidden, setHidden] = useState<Set<ViewKind>>(() => new Set());
  const [hiddenNets, setHiddenNets] = useState<Set<IpNet>>(() => new Set());
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const [hover, setHover] = useState<Hover | null>(null);
  const [full, setFull] = useState(false);
  const [layoutRun, setLayoutRun] = useState(0);
  // 已经排好的位置：结构变化（展开 IP 历史、以别的点为中心）时保留，只给新出现的点找位置
  const positions = useRef(new Map<string, { x: number; y: number }>());

  // 结构：不受图例筛选影响（筛选只改点的显隐，不重排）
  const view = useMemo(() => buildView(graph, new Set(), expanded, new Set()), [graph, expanded]);
  const degree = useMemo(() => peopleDegree(graph), [graph]);
  const failed = useMemo(() => failedDegree(graph), [graph]);
  const byId = useMemo(() => new Map(graph.nodes.map((n) => [n.id, n])), [graph]);
  const viewById = useMemo(() => new Map(view.nodes.map((n) => [n.id, n])), [view]);
  const counts = useMemo(() => {
    const m = new Map<ViewKind, number>();
    for (const n of view.nodes) m.set(n.kind, (m.get(n.kind) ?? 0) + 1);
    return m;
  }, [view]);
  const netCounts = useMemo(() => {
    const m = new Map<IpNet, number>();
    for (const n of graph.nodes) {
      const net = ipNet(n);
      if (net && n.id !== graph.center) m.set(net, (m.get(net) ?? 0) + 1);
    }
    return m;
  }, [graph]);
  const hasFailed = useMemo(() => view.edges.some(isFailedLogin), [view]);

  // 事件回调放进 ref：sigma 实例只建一次，事件里读最新值
  const live = useRef({ onSelect, onExpand, byId, viewById });
  useEffect(() => {
    live.current = { onSelect, onExpand, byId, viewById };
  }, [onSelect, onExpand, byId, viewById]);

  // 建 sigma（主题变化时重建：样式规则里的颜色在创建时定下）
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    let disposed = false;
    let instance: Renderer | null = null;
    let observer: ResizeObserver | null = null;
    (async () => {
      const mods = await loadSigma();
      if (disposed) return;
      const p = readPalette(stage);
      const sigma = createRenderer(mods, stage, p);
      instance = sigma;

      sigma.on("enterNode", ({ node, event }) => setHover({ id: node, x: event.x, y: event.y, w: stage.clientWidth }));
      sigma.on("leaveNode", () => setHover(null));
      sigma.on("clickNode", ({ node }) => {
        const v = live.current.viewById.get(node);
        if (v?.kind === "ip_group") {
          setExpanded((prev) => new Set(prev).add(node.slice("grp:".length)));
          return;
        }
        live.current.onSelect?.(live.current.byId.get(node) ?? null);
      });
      sigma.on("doubleClickNode", (e) => {
        e.preventSigmaDefault();
        const n = live.current.byId.get(e.node);
        if (n) live.current.onExpand?.(n);
      });
      sigma.on("clickStage", () => live.current.onSelect?.(null));
      // 拖动点以后记住新位置：之后展开、筛选都不把它拉回去
      sigma.on("upNode", ({ node }) => {
        const g = sigma.getGraph();
        if (g.hasNode(node)) positions.current.set(node, { x: g.getNodeAttribute(node, "x"), y: g.getNodeAttribute(node, "y") });
      });

      observer = new ResizeObserver(() => sigma.resize(true));
      observer.observe(stage);
      setPalette(p);
      setRenderer(sigma);
    })();
    return () => {
      disposed = true;
      observer?.disconnect();
      instance?.kill();
      setRenderer(null);
    };
  }, [resolvedTheme]);

  // 结构或主题变化：重建 graphology 图，沿用已有位置
  useEffect(() => {
    if (!renderer || !palette) return;
    const g = toGraphology(view.nodes, view.edges, palette);
    layoutGraph(g as unknown as Graph<LayoutNodeAttrs, LayoutEdgeAttrs>, graph.center, positions.current);
    const next = new Map<string, { x: number; y: number }>();
    g.forEachNode((id, a) => next.set(id, { x: a.x, y: a.y }));
    positions.current = next;
    renderer.setGraph(g);
  }, [renderer, palette, view, graph.center, layoutRun]);

  // 图例筛选：只改显隐
  useEffect(() => {
    if (!renderer) return;
    const g = renderer.getGraph();
    const hiddenNodes = new Set<string>();
    g.forEachNode((id) => {
      const v = viewById.get(id);
      if (!v || v.center) return;
      if (hidden.has(v.kind) || (v.kind === "ip_group" && hidden.has("ip")) || (v.net && hiddenNets.has(v.net))) hiddenNodes.add(id);
    });
    g.forEachNode((id) => renderer.setNodeState(id, { isHidden: hiddenNodes.has(id) }));
    g.forEachEdge((id, _a, s, t) => renderer.setEdgeState(id, { isHidden: hiddenNodes.has(s) || hiddenNodes.has(t) }));
  }, [renderer, viewById, hidden, hiddenNets, view]);

  // 高亮：悬停的点优先，其次是选中的点；都没有时全部正常显示
  useEffect(() => {
    if (!renderer) return;
    const g = renderer.getGraph();
    const focus = hover?.id ?? (selectedId && g.hasNode(selectedId) ? selectedId : null);
    const active = new Set<string>();
    if (focus && g.hasNode(focus)) {
      active.add(focus);
      for (const n of g.neighbors(focus)) active.add(n);
    }
    g.forEachNode((id) => renderer.setNodeState(id, { isActive: active.has(id) }));
    g.forEachEdge((id, _a, s, t) => renderer.setEdgeState(id, { isActive: active.has(s) && active.has(t) && (s === focus || t === focus) }));
    renderer.setGraphState({ hasActive: active.size > 0 });
  }, [renderer, hover, selectedId, view]);

  // 全屏：全屏时滚轮直接缩放，退出后滚轮还给页面
  useEffect(() => {
    const onChange = () => setFull(document.fullscreenElement === wrapRef.current);
    document.addEventListener("fullscreenchange", onChange);
    return () => document.removeEventListener("fullscreenchange", onChange);
  }, []);
  useEffect(() => {
    renderer?.setSetting("gestureTarget", full ? "graph" : "shared");
  }, [renderer, full]);

  const toggle = useCallback(<T,>(set: (fn: (prev: Set<T>) => Set<T>) => void, k: T) => {
    set((prev) => {
      const next = new Set(prev);
      if (next.has(k)) next.delete(k);
      else next.add(k);
      return next;
    });
  }, []);

  const exportPng = async () => {
    if (!renderer || !palette) return;
    const { downloadAsPNG } = await import("@sigma/export-image");
    // 导出包的参数是不带泛型的 Sigma，自定义状态与图元的类型对不上，运行时只用到公开方法
    await downloadAsPNG(renderer as unknown as Parameters<typeof downloadAsPNG>[0], { fileName: "关系图", backgroundColor: palette.card });
  };

  const relayout = () => {
    positions.current = new Map();
    setLayoutRun((n) => n + 1);
    void renderer?.getCamera().reset({ duration: 300 });
  };

  const legend = KIND_ORDER.filter((k) => counts.has(k) && k !== "subnet");
  const hoverNode = hover ? byId.get(hover.id) : undefined;
  const hoverView = hover ? viewById.get(hover.id) : undefined;
  const hoverInfo = hoverNode ? describe(hoverNode, degree.get(hoverNode.id) ?? 0, failed.get(hoverNode.id) ?? 0) : null;

  return (
    <div
      ref={wrapRef}
      className={cn("relative overflow-hidden rounded-xl bg-card", full && "rounded-none", className)}
      style={{ height: full ? "100vh" : height }}
    >
      <div ref={stageRef} className="absolute inset-0" />

      {/* 工具栏 */}
      <TooltipProvider delayDuration={300}>
        <div className="absolute top-3 right-3 flex flex-col gap-1 rounded-lg border bg-card p-1">
          <ToolButton label="适应窗口" onClick={() => void renderer?.getCamera().reset({ duration: 300 })}><ScanSearch /></ToolButton>
          <ToolButton label="放大" onClick={() => void renderer?.getCamera().zoomIn({ duration: 200 })}><ZoomIn /></ToolButton>
          <ToolButton label="缩小" onClick={() => void renderer?.getCamera().zoomOut({ duration: 200 })}><ZoomOut /></ToolButton>
          <ToolButton label="重新布局" onClick={relayout}><RefreshCcw /></ToolButton>
          <ToolButton label="导出图片" onClick={() => void exportPng()}><Download /></ToolButton>
          <ToolButton
            label={full ? "退出全屏" : "全屏"}
            onClick={() => (full ? void document.exitFullscreen() : void wrapRef.current?.requestFullscreen())}
          >
            {full ? <Minimize2 /> : <Maximize2 />}
          </ToolButton>
        </div>
      </TooltipProvider>

      {/* 图例：点一下隐藏 / 显示这一类；第二行按网络类型筛 IP */}
      <div className="absolute bottom-3 left-3 flex max-w-[calc(100%-5rem)] flex-col gap-1.5 rounded-lg border bg-card p-2">
        <div className="flex flex-wrap gap-1">
          {legend.map((k) => (
            <LegendChip key={k} color={KIND_COLOR[k]} off={hidden.has(k)} onClick={() => toggle(setHidden, k)}>
              {KIND_LABEL[k]}
              <span className="text-muted-foreground tabular-nums">{counts.get(k)}</span>
            </LegendChip>
          ))}
          {hasFailed ? (
            <span className="inline-flex items-center gap-1.5 px-1.5 text-xs text-muted-foreground">
              <span className="w-4 border-t-2 border-dashed" style={{ borderColor: "var(--risk-graph-failed)" }} />
              登录失败
            </span>
          ) : null}
        </div>
        {!hidden.has("ip") && netCounts.size ? (
          <div className="flex flex-wrap gap-1 border-t pt-1.5">
            {NET_ORDER.filter((k) => netCounts.has(k)).map((k) => (
              <LegendChip key={k} color={NET_COLOR[k]} square off={hiddenNets.has(k)} onClick={() => toggle(setHiddenNets, k)}>
                {NET_LABEL[k]}
                <span className="text-muted-foreground tabular-nums">{netCounts.get(k)}</span>
              </LegendChip>
            ))}
          </div>
        ) : null}
      </div>

      {/* 悬停卡 */}
      {hover && hoverInfo ? (
        <div
          className="pointer-events-none absolute z-10 w-64 rounded-lg border bg-popover p-3 text-popover-foreground"
          style={{
            left: Math.max(8, Math.min(hover.x + 14, hover.w - 270)),
            top: Math.max(8, hover.y - 12),
          }}
        >
          <div className="truncate text-sm font-medium">{hoverInfo.title}</div>
          <div className="truncate text-xs text-muted-foreground">{hoverInfo.subtitle}</div>
          {hoverInfo.facts.length ? (
            <dl className="mt-2 space-y-1 text-xs">
              {hoverInfo.facts.slice(0, 4).map((f) => (
                <div key={f.label} className="grid grid-cols-[64px_minmax(0,1fr)] gap-2">
                  <dt className="text-muted-foreground">{f.label}</dt>
                  <dd className="truncate">{f.value}</dd>
                </div>
              ))}
            </dl>
          ) : null}
        </div>
      ) : hover && hoverView?.kind === "ip_group" ? (
        <div
          className="pointer-events-none absolute z-10 rounded-lg border bg-popover px-3 py-2 text-xs text-popover-foreground"
          style={{ left: hover.x + 14, top: Math.max(8, hover.y - 12) }}
        >
          {hoverView.label}，单击展开
        </div>
      ) : null}
    </div>
  );
}

function ToolButton({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button size="icon" variant="ghost" className="size-8 [&_svg]:size-4" onClick={onClick} aria-label={label}>
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent side="left">{label}</TooltipContent>
    </Tooltip>
  );
}

function LegendChip({ color, off, square, onClick, children }: {
  color: string; off: boolean; square?: boolean; onClick: () => void; children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={!off}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-xs transition-colors hover:bg-muted",
        off && "text-muted-foreground line-through opacity-55",
      )}
    >
      <span className={cn("size-2.5", square ? "rounded-sm" : "rounded-full")} style={{ background: color }} />
      {children}
    </button>
  );
}
