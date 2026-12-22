"use client";

import { useMemo } from "react";
import {
  Background,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  type Edge,
  type Node,
  type NodeProps
} from "@xyflow/react";
import { Layers, Star, Upload } from "lucide-react";
import type { StorageMemberState, StorageOverview, StorageProviderMeta } from "@/lib/api/storage-center";
import { cn } from "@/lib/utils";
import { MODE_META, STATE_META, STRATEGY_META, StorageBrandBadge, formatSize, providerMeta } from "./storage-shared";

/**
 * 写入路径图：上传 → 存储池或默认存储源 → 存储源，读取转向用虚线。
 *
 * 列固定、列内按顺序排，不跑自动布局：同一批存储每次打开都在同一个位置。
 */

const NODE_WIDTH = 208;
const NODE_HEIGHT = 60;
const COLUMN_GAP = 88;
const ROW_GAP = 18;

type EntryData = { label: string };
type PoolData = { name: string; hint: string; isDefault: boolean; enabled: boolean };
type SourceData = {
  name: string;
  provider: string;
  meta?: StorageProviderMeta;
  hint: string;
  state?: StorageMemberState;
  isDefault: boolean;
};

const HANDLE = "!size-1.5 !min-h-0 !min-w-0 !border-0 !bg-muted-foreground/40";

function EntryNode({ data }: NodeProps<Node<EntryData>>) {
  return (
    <div className="flex h-9 items-center gap-2 rounded-full border bg-foreground px-3.5 text-xs font-medium text-background">
      <Upload className="size-3.5" />
      {data.label}
      <Handle type="source" position={Position.Right} className={HANDLE} />
    </div>
  );
}

function PoolNode({ data }: NodeProps<Node<PoolData>>) {
  return (
    <div
      className={cn("flex items-center gap-2.5 rounded-xl border bg-card px-3", !data.enabled && "opacity-50")}
      style={{ width: NODE_WIDTH, height: NODE_HEIGHT }}
    >
      <Handle type="target" position={Position.Left} className={HANDLE} />
      <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-violet-500/12 text-violet-600 dark:text-violet-400">
        <Layers className="size-3.5" />
      </span>
      <NodeText name={data.name} hint={data.hint} isDefault={data.isDefault} />
      <Handle type="source" position={Position.Right} className={HANDLE} />
    </div>
  );
}

function SourceNode({ data }: NodeProps<Node<SourceData>>) {
  return (
    <div
      className={cn(
        "flex items-center gap-2.5 rounded-xl border bg-card px-3",
        data.state === "disabled" && "opacity-50",
        data.state === "backoff" && "border-red-500/50"
      )}
      style={{ width: NODE_WIDTH, height: NODE_HEIGHT }}
    >
      <Handle type="target" position={Position.Left} className={HANDLE} />
      <StorageBrandBadge meta={data.meta} provider={data.provider} size="sm" />
      <NodeText name={data.name} hint={data.hint} isDefault={data.isDefault} />
      {data.state ? (
        <span title={STATE_META[data.state].label} className={cn("size-2 shrink-0 rounded-full", STATE_META[data.state].dot)} />
      ) : null}
      {/* 读取转向从右侧出、从右侧进，不和写入的线交叉 */}
      <Handle id="redirect-out" type="source" position={Position.Right} style={{ top: "35%" }} className="!size-1 !min-h-0 !min-w-0 !border-0 !bg-transparent" />
      <Handle id="redirect-in" type="target" position={Position.Right} style={{ top: "65%" }} className="!size-1 !min-h-0 !min-w-0 !border-0 !bg-transparent" />
    </div>
  );
}

function NodeText({ name, hint, isDefault }: { name: string; hint: string; isDefault: boolean }) {
  return (
    <div className="min-w-0 flex-1 text-left">
      <div className="flex items-center gap-1 text-xs font-semibold">
        <span className="truncate">{name}</span>
        {isDefault ? <Star aria-label="默认" className="size-3 shrink-0 fill-amber-400 text-amber-400" /> : null}
      </div>
      <div className="truncate text-[11px] text-muted-foreground tabular-nums">{hint}</div>
    </div>
  );
}

const NODE_TYPES = { entry: EntryNode, pool: PoolNode, source: SourceNode };

function column(count: number, height: number) {
  const total = count * NODE_HEIGHT + Math.max(0, count - 1) * ROW_GAP;
  return (index: number) => (height - total) / 2 + index * (NODE_HEIGHT + ROW_GAP);
}

function buildGraph(overview: StorageOverview, providers: StorageProviderMeta[] | undefined, isPlatform: boolean) {
  const pools = [
    ...(overview.pools ?? []).map((pool) => ({
      id: pool.id,
      name: pool.name,
      hint: `${STRATEGY_META[pool.strategy].label}，${pool.members.length} 个成员`,
      enabled: pool.enabled,
      isDefault: pool.isDefault,
      members: pool.members
    })),
    ...(overview.shared ?? [])
      .filter((item) => item.poolId)
      .map((item) => ({
        id: item.poolId as number,
        name: item.configName,
        hint: "平台存储池",
        enabled: item.enabled,
        isDefault: item.isDefault,
        members: []
      }))
  ];
  const sources = [
    ...overview.configs.map((item) => ({
      id: item.config.id,
      name: item.config.config_name,
      provider: item.config.provider,
      hint: item.usage ? `${formatSize(item.usage.usedBytes)}，${item.usage.objects.toLocaleString()} 个文件` : "暂无用量",
      state: (item.config.enabled ? item.state : "disabled") as StorageMemberState,
      isDefault: item.config.is_default,
      redirect: item.config.redirect_config_id
    })),
    ...(overview.shared ?? [])
      .filter((item) => item.configId > 0)
      .map((item) => ({
        id: item.configId,
        name: item.configName,
        provider: item.provider,
        hint: "平台存储源",
        state: (item.enabled ? undefined : "disabled") as StorageMemberState | undefined,
        isDefault: item.isDefault,
        redirect: undefined
      }))
  ];

  const rows = Math.max(1, pools.length, sources.length);
  const height = rows * NODE_HEIGHT + (rows - 1) * ROW_GAP;
  const entryX = 0;
  const poolX = 150;
  const sourceX = pools.length > 0 ? poolX + NODE_WIDTH + COLUMN_GAP : poolX;
  const poolY = column(pools.length, height);
  const sourceY = column(sources.length, height);
  const target = overview.writeTarget;

  const nodes: Node[] = [
    { id: "entry", type: "entry", position: { x: entryX, y: height / 2 - 18 }, data: { label: isPlatform ? "上传" : "应用上传" } },
    ...pools.map((pool, index) => ({
      id: `pool-${pool.id}`,
      type: "pool",
      position: { x: poolX, y: poolY(index) },
      data: { name: pool.name, hint: pool.hint, isDefault: pool.isDefault, enabled: pool.enabled }
    })),
    ...sources.map((source, index) => ({
      id: `source-${source.id}`,
      type: "source",
      position: { x: sourceX, y: sourceY(index) },
      data: {
        name: source.name,
        provider: source.provider,
        meta: providerMeta(providers, source.provider),
        hint: source.hint,
        state: source.state,
        isDefault: source.isDefault
      }
    }))
  ];
  const known = new Set(nodes.map((node) => node.id));

  const edges: Edge[] = [];
  const targetId = target ? (target.kind === "pool" ? `pool-${target.poolId}` : `source-${target.configId}`) : null;
  if (targetId && known.has(targetId)) {
    edges.push({
      id: "write",
      source: "entry",
      target: targetId,
      animated: true,
      style: { stroke: "var(--color-emerald-500)", strokeWidth: 2 },
      markerEnd: { type: MarkerType.ArrowClosed, color: "var(--color-emerald-500)" }
    });
  }
  for (const pool of pools) {
    for (const member of pool.members) {
      const id = `source-${member.configId}`;
      if (!known.has(id)) continue;
      const writable = pool.enabled && member.mode !== "readonly" && !["disabled", "full", "backoff"].includes(member.state ?? "");
      edges.push({
        id: `member-${pool.id}-${member.configId}`,
        source: `pool-${pool.id}`,
        target: id,
        label: member.mode === "active" ? undefined : MODE_META[member.mode].label,
        style: { strokeWidth: 1.5, opacity: writable ? 1 : 0.4 }
      });
    }
  }
  for (const source of sources) {
    if (!source.redirect || !known.has(`source-${source.redirect}`)) continue;
    edges.push({
      id: `redirect-${source.id}`,
      source: `source-${source.id}`,
      sourceHandle: "redirect-out",
      target: `source-${source.redirect}`,
      targetHandle: "redirect-in",
      type: "smoothstep",
      label: "读取转向",
      style: { stroke: "var(--color-amber-500)", strokeDasharray: "4 4" },
      markerEnd: { type: MarkerType.ArrowClosed, color: "var(--color-amber-500)" }
    });
  }
  return { nodes, edges, height };
}

export function StorageTopology({
  overview,
  providers,
  isPlatform,
  onSource,
  onPool
}: {
  overview: StorageOverview;
  providers?: StorageProviderMeta[];
  isPlatform: boolean;
  onSource?: () => void;
  onPool?: () => void;
}) {
  const { nodes, edges, height } = useMemo(() => buildGraph(overview, providers, isPlatform), [overview, providers, isPlatform]);
  return (
    <div style={{ height: Math.min(460, Math.max(220, height + 64)) }}>
      <ReactFlow
        // 节点增减后重新适配视野
        key={nodes.map((node) => node.id).join()}
        nodes={nodes}
        edges={edges}
        nodeTypes={NODE_TYPES}
        fitView
        fitViewOptions={{ padding: "6%", maxZoom: 1 }}
        minZoom={0.3}
        maxZoom={1.4}
        proOptions={{ hideAttribution: true }}
        nodesDraggable={false}
        nodesConnectable={false}
        elementsSelectable={false}
        // 页面滚动优先：滚轮不缩放画布
        zoomOnScroll={false}
        preventScrolling={false}
        onNodeClick={(_, node) => {
          if (node.type === "pool") onPool?.();
          if (node.type === "source") onSource?.();
        }}
      >
        <Background gap={18} size={1} />
      </ReactFlow>
    </div>
  );
}
