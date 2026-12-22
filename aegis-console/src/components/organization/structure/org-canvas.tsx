"use client";

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, type ReactNode } from "react";
import {
  Background, Controls, Handle, MiniMap, Panel as FlowPanel, Position as Side, ReactFlow, ReactFlowProvider, useReactFlow, type Edge,
  type Node, type NodeProps,
} from "@xyflow/react";
import { Minus, Plus } from "lucide-react";

import { cn } from "@/lib/utils";

export type CanvasItem = {
  id: string;
  parentId: string | null;
  /** 收起时下面藏了多少个；0 = 没有下级 */
  descendants: number;
  collapsed: boolean;
  highlighted?: boolean;
  content: ReactNode;
};
export type CanvasDirection = "TB" | "LR";

type CardData = Omit<CanvasItem, "id" | "parentId"> & { direction: CanvasDirection; onToggle: (id: string) => void };
type CardNode = Node<CardData, "card">;

const WIDTH = 216;
const HEIGHT = 72;
type Point = { x: number; y: number };

/**
 * 严格的树不需要通用图布局：叶子依次排开，上级居中于首尾两个下级。线性耗时，
 * 且同级顺序与部门树一致（dagre 两样都做不到）。items 是先序，倒着走时下级已就位。
 */
function layout(items: CanvasItem[], direction: CanvasDirection) {
  const vertical = direction === "TB";
  const [leafStep, depthStep, groupGap] = vertical ? [WIDTH + 18, HEIGHT + 60, 14] : [HEIGHT + 12, WIDTH + 64, 12];
  const children = new Map<string, string[]>();
  const depth = new Map<string, number>();
  for (const { id, parentId } of items) {
    const siblings = parentId ? children.get(parentId) : undefined;
    if (siblings) siblings.push(id);
    children.set(id, []);
    depth.set(id, siblings ? depth.get(parentId!)! + 1 : 0);
  }
  const along = new Map<string, number>();
  let cursor = 0;
  let previous: string | null | undefined;
  for (const { id, parentId } of items) {
    if (children.get(id)!.length > 0) continue;
    // 换了上级就多留一点空，分得出哪几个是一组
    if (previous !== undefined && previous !== parentId) cursor += groupGap;
    previous = parentId;
    along.set(id, cursor);
    cursor += leafStep;
  }
  for (const { id } of [...items].reverse()) {
    const kids = children.get(id)!;
    if (kids.length > 0) along.set(id, (along.get(kids[0]!)! + along.get(kids.at(-1)!)!) / 2);
  }
  return new Map<string, Point>(items.map(({ id }) => {
    const main = along.get(id)!;
    const cross = depth.get(id)! * depthStep;
    return [id, vertical ? { x: main, y: cross } : { x: cross, y: main }];
  }));
}

/** 初始视野：放得下就整图居中，放不下就保持能看清字的比例、从第一个根看起 */
function frame(positions: Map<string, Point>, direction: CanvasDirection, box: { width: number; height: number; top: number }) {
  const pad = 28;
  let right = 0;
  let bottom = 0;
  for (const { x, y } of positions.values()) {
    right = Math.max(right, x + WIDTH);
    bottom = Math.max(bottom, y + HEIGHT);
  }
  const width = box.width - pad * 2;
  const height = box.height - box.top - pad * 2;
  const zoom = Math.min(1, Math.max(0.65, Math.min(width / right, height / bottom)));
  const root: Point = positions.values().next().value ?? { x: 0, y: 0 };
  const start = (size: number, room: number, focus: number) => (size * zoom <= room ? (room - size * zoom) / 2 : room / 2 - focus * zoom);
  return {
    zoom,
    x: pad + (direction === "LR" && right * zoom > width ? 0 : start(right, width, root.x + WIDTH / 2)),
    y: box.top + pad + (direction === "TB" ? 0 : start(bottom, height, root.y + HEIGHT / 2)),
  };
}

function CardNodeView({ id, data }: NodeProps<CardNode>) {
  const vertical = data.direction === "TB";
  return (
    <div
      className={cn(
        "relative flex items-center rounded-xl border bg-card px-3 text-card-foreground transition-colors hover:border-foreground/40",
        data.highlighted && "border-sky-500 ring-2 ring-sky-500/40",
      )}
      style={{ width: WIDTH, height: HEIGHT }}
    >
      <Handle type="target" position={vertical ? Side.Top : Side.Left} isConnectable={false} className="!size-1 !border-0 !bg-transparent" />
      {data.content}
      {data.descendants > 0 ? (
        <button
          type="button"
          aria-label={data.collapsed ? `展开 ${data.descendants} 个下级` : "收起下级"}
          aria-expanded={!data.collapsed}
          onClick={(e) => {
            e.stopPropagation();
            data.onToggle(id);
          }}
          className={cn(
            "nodrag nopan absolute z-10 flex h-5 min-w-5 items-center justify-center gap-0.5 rounded-full border bg-card px-1 text-[10px] font-medium text-muted-foreground tabular-nums outline-none hover:border-foreground/40 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50",
            vertical ? "-bottom-2.5 left-1/2 -translate-x-1/2" : "top-1/2 -right-2.5 -translate-y-1/2",
          )}
        >
          {data.collapsed ? <><Plus className="size-2.5" />{data.descendants}</> : <Minus className="size-2.5" />}
        </button>
      ) : null}
      <Handle type="source" position={vertical ? Side.Bottom : Side.Right} isConnectable={false} className="!size-1 !border-0 !bg-transparent" />
    </div>
  );
}

/** 连接点位置写死：不给的话 xyflow 会把每个节点先挂载一次去测量，几千个节点要卡几秒 */
const HANDLES: Record<CanvasDirection, NonNullable<CardNode["handles"]>> = {
  TB: [
    { type: "target", position: Side.Top, x: WIDTH / 2, y: 0, width: 1, height: 1 },
    { type: "source", position: Side.Bottom, x: WIDTH / 2, y: HEIGHT, width: 1, height: 1 },
  ],
  LR: [
    { type: "target", position: Side.Left, x: 0, y: HEIGHT / 2, width: 1, height: 1 },
    { type: "source", position: Side.Right, x: WIDTH, y: HEIGHT / 2, width: 1, height: 1 },
  ],
};

const NODE_TYPES = { card: CardNodeView };

type Props = {
  items: CanvasItem[];
  direction: CanvasDirection;
  onToggle: (id: string) => void;
  onOpen: (id: string) => void;
  /** 变化时把这个节点移到视野中央；token 让同一个节点能再次定位 */
  focus?: { id: string; token: number } | null;
  /** 变化时重新取景（全部展开、全部收起） */
  frameToken: number;
  toolbar: ReactNode;
  label: string;
};

/** 树形画布，只渲染视野内的节点 */
export function OrgCanvas(props: Props) {
  return (
    <ReactFlowProvider>
      <CanvasBody {...props} />
    </ReactFlowProvider>
  );
}

function CanvasBody({ items, direction, onToggle, onOpen, focus, frameToken, toolbar, label }: Props) {
  const flow = useReactFlow();
  const positions = useMemo(() => layout(items, direction), [items, direction]);

  // 收起或展开会整图重排：平移视野，让刚点的节点停在屏幕原处
  const anchor = useRef<{ id: string; x: number; y: number } | null>(null);
  const toggle = (id: string) => {
    const at = positions.get(id);
    if (at) anchor.current = { id, ...at };
    onToggle(id);
  };
  useLayoutEffect(() => {
    const from = anchor.current;
    anchor.current = null;
    const to = from && positions.get(from.id);
    if (!from || !to) return;
    const { x, y, zoom } = flow.getViewport();
    void flow.setViewport({ x: x - (to.x - from.x) * zoom, y: y - (to.y - from.y) * zoom, zoom });
  }, [flow, positions]);

  const nodes: CardNode[] = items.map(({ id, parentId: _parent, ...data }) => ({
    id,
    type: "card",
    position: positions.get(id)!,
    width: WIDTH,
    height: HEIGHT,
    handles: HANDLES[direction],
    data: { ...data, direction, onToggle: toggle },
  }));
  const edges: Edge[] = items.flatMap((item) =>
    item.parentId && positions.has(item.parentId)
      ? [{ id: `${item.parentId}>${item.id}`, source: item.parentId, target: item.id, type: "smoothstep", style: { strokeWidth: 1.25, stroke: "color-mix(in oklab, var(--muted-foreground) 55%, transparent)" } }]
      : [],
  );

  const target = focus ? positions.get(focus.id) : undefined;
  const token = focus?.token;
  const x = target?.x;
  const y = target?.y;
  const located = useRef(0);
  useEffect(() => {
    if (token === undefined || x === undefined || y === undefined || located.current === token) return;
    located.current = token;
    void flow.setCenter(x + WIDTH / 2, y + HEIGHT / 2, { zoom: 1, duration: 300 });
  }, [flow, token, x, y]);

  const boxRef = useRef<HTMLDivElement>(null);
  const toolbarRef = useRef<HTMLDivElement>(null);
  const reframe = useCallback(() => {
    const box = boxRef.current;
    if (!box) return;
    void flow.setViewport(frame(positions, direction, { width: box.clientWidth, height: box.clientHeight, top: toolbarRef.current?.offsetHeight ?? 0 }));
  }, [flow, positions, direction]);
  const frameKey = `${direction}:${frameToken}`;
  const framed = useRef(frameKey);
  useEffect(() => {
    if (framed.current === frameKey) return;
    framed.current = frameKey;
    reframe();
  }, [frameKey, reframe]);

  return (
    <div ref={boxRef} role="region" aria-label={label} className="relative h-[calc(100svh-20rem)] min-h-[26rem] overflow-hidden rounded-2xl border bg-background">
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={NODE_TYPES}
        onInit={reframe}
        minZoom={0.05}
        maxZoom={1.6}
        onlyRenderVisibleElements
        nodesDraggable={false}
        nodesConnectable={false}
        nodesFocusable
        elementsSelectable
        proOptions={{ hideAttribution: true }}
        onNodeClick={(_, node) => onOpen(node.id)}
        onKeyDown={(e) => {
          if (e.key !== "Enter") return;
          const id = (e.target as HTMLElement).closest<HTMLElement>(".react-flow__node")?.dataset.id;
          if (id && e.target === (e.target as HTMLElement).closest(".react-flow__node")) onOpen(id);
        }}
      >
        <Background gap={20} size={1} />
        <Controls showInteractive={false} position="bottom-left" />
        {items.length > 15 ? <MiniMap pannable zoomable className="!hidden md:!block" nodeColor="var(--muted-foreground)" bgColor="var(--card)" maskColor="color-mix(in srgb, var(--muted) 70%, transparent)" /> : null}
        <FlowPanel position="top-left" className="!m-3 max-w-[calc(100%-1.5rem)]">
          <div ref={toolbarRef} className="flex flex-wrap items-center gap-2">{toolbar}</div>
        </FlowPanel>
      </ReactFlow>
    </div>
  );
}
