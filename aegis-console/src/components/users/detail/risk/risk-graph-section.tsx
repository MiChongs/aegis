"use client";

/**
 * 关系网络：左边大画布，右边是选中点的说明与「关联的人」。
 * 双击某个点以它为中心重新取图；跳数改变也重新取图；「回到本人」恢复画像自带的那张图。
 */
import { useMemo, useState } from "react";
import { Network, RotateCcw } from "lucide-react";

import { analyze, failedDegree, peopleDegree, type Relation } from "@/components/risk/graph/graph-model";
import { NodeDetail } from "@/components/risk/graph/node-detail";
import { RelationList } from "@/components/risk/graph/relation-summary";
import { RiskGraph } from "@/components/risk/graph/risk-graph";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import type { GraphNode, Subgraph } from "@/lib/api/risk";
import { useRiskGraph } from "@/lib/risk-hooks";

import { Empty } from "./risk-kit";

export function RiskGraphSection({ appKey, appId, graph, days, loading, error }: {
  appKey: string; appId: number; graph?: Subgraph; days: number; loading: boolean; error?: string;
}) {
  const [center, setCenter] = useState<string | null>(null);
  const [selected, setSelected] = useState<GraphNode | null>(null);
  const [depth, setDepth] = useState(2);
  const recentered = useRiskGraph(center || depth !== 2 ? { type: "vid", value: center ?? graph?.center ?? "", depth, fanout: 40, max: 300, days } : null);
  const shown = (center || depth !== 2) && recentered.data ? recentered.data : graph;

  const stats = useMemo(() => (shown ? analyze(shown) : null), [shown]);
  const degree = useMemo(() => (shown ? peopleDegree(shown) : new Map<string, number>()), [shown]);
  const failed = useMemo(() => (shown ? failedDegree(shown) : new Map<string, number>()), [shown]);
  const expand = (n: GraphNode) => {
    setSelected(null);
    setCenter(n.id === graph?.center ? null : n.id);
  };

  return (
    <Card className="gap-0 overflow-hidden py-0">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3 sm:px-5">
        <div className="flex items-center gap-2 text-sm font-semibold">
          <Network className="size-4 text-muted-foreground" />
          关系网络
          {recentered.isFetching ? <span className="text-xs font-normal text-muted-foreground">加载中</span> : null}
          {shown?.truncated ? <span className="text-xs font-normal text-amber-600 dark:text-amber-400">仅显示最近部分</span> : null}
        </div>
        <div className="flex items-center gap-2">
          {center ? (
            <Button size="sm" variant="outline" onClick={() => { setCenter(null); setSelected(null); }}>
              <RotateCcw className="size-3.5" />
              回到本人
            </Button>
          ) : null}
          <Select value={String(depth)} onValueChange={(v) => setDepth(Number(v))}>
            <SelectTrigger size="sm" className="h-8 w-20"><SelectValue /></SelectTrigger>
            <SelectContent>
              {[1, 2, 3].map((d) => <SelectItem key={d} value={String(d)}>{d} 跳</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
      </div>
      {loading ? (
        <div className="grid gap-0 xl:grid-cols-[minmax(0,1fr)_340px]">
          <Skeleton className="m-4 h-[560px] rounded-xl" />
          <div className="space-y-3 border-l p-4">{Array.from({ length: 5 }).map((_, i) => <Skeleton key={i} className="h-12 rounded-lg" />)}</div>
        </div>
      ) : !shown || !shown.nodes.length || !stats ? (
        <Empty text={error ? "关系网络暂不可用" : "暂无关系数据"} />
      ) : (
        <div className="grid xl:grid-cols-[minmax(0,1fr)_340px]">
          <RiskGraph graph={shown} height={620} selectedId={selected?.id} onSelect={setSelected} onExpand={expand} className="rounded-none" />
          <aside className="flex min-w-0 flex-col gap-4 border-t p-4 xl:max-h-[620px] xl:overflow-y-auto xl:border-t-0 xl:border-l">
            {selected ? (
              <NodeDetail
                node={selected}
                degree={degree.get(selected.id) ?? 0}
                failed={failed.get(selected.id) ?? 0}
                appKey={appKey}
                appId={appId}
                onClose={() => setSelected(null)}
                onExpand={selected.id === shown.center ? undefined : expand}
              />
            ) : null}
            <RelatedPeople relations={stats.relations} appKey={appKey} appId={appId} focusId={selected?.id} onFocus={setSelected} />
          </aside>
        </div>
      )}
    </Card>
  );
}

function RelatedPeople({ relations, appKey, appId, focusId, onFocus }: {
  relations: Relation[]; appKey: string; appId: number; focusId?: string; onFocus: (n: GraphNode) => void;
}) {
  return (
    <section className="min-w-0">
      <div className="mb-1.5 flex items-baseline justify-between px-1">
        <span className="text-sm font-medium">关联的人</span>
        <span className="text-xs text-muted-foreground tabular-nums">{relations.length}</span>
      </div>
      <RelationList relations={relations} appKey={appKey} appId={appId} focusId={focusId} onFocus={onFocus} />
    </section>
  );
}
