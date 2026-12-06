"use client";

/**
 * 「规则与特征」子页：触达的场景（拦截 / 复核或验证码 / 放行堆叠条）、命中最多的规则、最近一次评估时的特征快照。
 */
import { useMemo, useState } from "react";
import { Bar, BarChart, XAxis, YAxis } from "recharts";

import { DIM_LABEL, EVENT_LABEL, GRAPH_TEMPLATE_LABEL, formatWindow } from "@/components/risk/kit/labels";
import { Segmented } from "@/components/traffic/traffic-kit";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import type { Feature, KV, RiskAction, RiskEntity, Rule, SceneUse, UserRiskProfile } from "@/lib/api/risk";
import { useRiskFeatures } from "@/lib/risk-hooks";
import { cn } from "@/lib/utils";

import { Panel } from "../user-detail-shared";
import { ACTION_TONE, Empty, Pill, TONE_TEXT, useFallbackMeta, useFallbackModels, useFallbackRules, type Tone } from "./risk-kit";

export function RiskRules({ scenes, rules, names, ruleMeta, features, total, sceneName, loading, errors }: {
  scenes: SceneUse[]; rules: KV[]; names?: UserRiskProfile["names"]; ruleMeta?: UserRiskProfile["ruleMeta"];
  features: NonNullable<UserRiskProfile["features"]>; total: number; sceneName: (k: string) => string; loading: boolean;
  errors: Record<string, string>;
}) {
  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 xl:grid-cols-2">
        <Scenes rows={scenes} sceneName={sceneName} loading={loading} error={errors.scenes} />
        <Rules rows={rules} names={names?.rules} meta={ruleMeta} total={total} loading={loading} error={errors.rules} />
      </div>
      <Features snaps={features} names={names} sceneName={sceneName} loading={loading} error={errors.features} />
    </div>
  );
}

const sceneConfig: ChartConfig = {
  blocked: { label: "拦截", theme: { light: "#e11d48", dark: "#fb7185" } },
  held: { label: "复核或验证码", theme: { light: "#d97706", dark: "#fbbf24" } },
  passed: { label: "放行", theme: { light: "#a1a1aa", dark: "#52525b" } },
};

function barHeight(n: number) {
  return Math.max(120, n * 34 + 24);
}

function Scenes({ rows, sceneName, loading, error }: { rows: SceneUse[]; sceneName: (k: string) => string; loading: boolean; error?: string }) {
  const data = useMemo(
    () =>
      rows.slice(0, 10).map((r) => {
        const blocked = Math.min(r.blocked ?? 0, r.count);
        const flagged = Math.min(Math.max(r.flagged ?? 0, blocked), r.count);
        return { name: sceneName(r.key), blocked, held: flagged - blocked, passed: r.count - flagged };
      }),
    [rows, sceneName],
  );
  return (
    <Panel title="场景">
      {loading ? (
        <Skeleton className="h-[200px] rounded-xl" />
      ) : error ? (
        <Empty text="场景分布暂不可用" />
      ) : !data.length ? (
        <Empty text="暂无场景" />
      ) : (
        <ChartContainer config={sceneConfig} className="aspect-auto w-full" style={{ height: barHeight(data.length) }}>
          <BarChart data={data} layout="vertical" margin={{ left: 0, right: 12, top: 0, bottom: 0 }} barCategoryGap={8}>
            <XAxis type="number" hide allowDecimals={false} />
            <YAxis type="category" dataKey="name" tickLine={false} axisLine={false} width={96} fontSize={12} />
            <ChartTooltip cursor={{ fill: "var(--muted)", opacity: 0.5 }} content={<ChartTooltipContent />} />
            <Bar dataKey="blocked" stackId="s" fill="var(--color-blocked)" />
            <Bar dataKey="held" stackId="s" fill="var(--color-held)" />
            <Bar dataKey="passed" stackId="s" fill="var(--color-passed)" radius={[0, 3, 3, 0]} />
          </BarChart>
        </ChartContainer>
      )}
    </Panel>
  );
}

const RULE_DECISION: Record<RiskAction, string> = { pass: "放行", review: "复核", captcha: "验证码", block: "拦截", ban: "封禁" };

const ruleConfig: ChartConfig = {
  count: { label: "命中", theme: { light: "#e11d48", dark: "#fb7185" } },
};

function Rules({ rows, names, meta, total, loading, error }: {
  rows: KV[]; names?: Record<string, string>; meta?: UserRiskProfile["ruleMeta"]; total: number; loading: boolean; error?: string;
}) {
  // 画像带了规则信息（ruleMeta / names）就不再请求规则配置；老版本接口才去查
  const fallback = useFallbackRules(!meta && !names && rows.length > 0);
  const byKey = useMemo(() => {
    const m = new Map<string, Rule>();
    for (const r of fallback.data ?? []) if (!m.has(r.key) || r.scene === "*") m.set(r.key, r);
    return m;
  }, [fallback.data]);
  const items = rows.slice(0, 10).map((r) => {
    const m = meta?.[r.key];
    const rule = byKey.get(r.key);
    return {
      key: r.key,
      count: r.count,
      name: m?.name || names?.[r.key] || rule?.name || "已删除的规则",
      dimension: m?.dimension ?? rule?.dimension,
      observe: (m?.mode ?? rule?.mode) === "observe",
      decision: (m?.decision ?? rule?.decision) as RiskAction | undefined,
      score: m?.score ?? rule?.score,
    };
  });
  return (
    <Panel title="命中规则" action={rows.length ? <span className="text-xs text-muted-foreground tabular-nums">{rows.length}</span> : undefined}>
      {loading ? (
        <Skeleton className="h-[200px] rounded-xl" />
      ) : error ? (
        <Empty text="命中规则暂不可用" />
      ) : !items.length ? (
        <Empty text="暂无命中" />
      ) : (
        <div className="space-y-3">
          <ChartContainer config={ruleConfig} className="aspect-auto w-full" style={{ height: barHeight(items.length) }}>
            <BarChart data={items} layout="vertical" margin={{ left: 0, right: 12, top: 0, bottom: 0 }} barCategoryGap={8}>
              <XAxis type="number" hide allowDecimals={false} />
              <YAxis type="category" dataKey="name" tickLine={false} axisLine={false} width={120} fontSize={12} />
              <ChartTooltip cursor={{ fill: "var(--muted)", opacity: 0.5 }} content={<ChartTooltipContent />} />
              <Bar dataKey="count" fill="var(--color-count)" radius={[0, 3, 3, 0]} />
            </BarChart>
          </ChartContainer>
          <ul className="flex flex-wrap gap-1.5">
            {items.map((r) => (
              <li key={r.key} className="inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-xs">
                <span className="max-w-[10rem] truncate">{r.name}</span>
                {r.dimension ? <span className="text-muted-foreground">{DIM_LABEL[r.dimension] ?? "其他"}</span> : null}
                {r.observe ? <Pill tone="info">观察</Pill> : r.decision ? <Pill tone={ACTION_TONE[r.decision]}>{RULE_DECISION[r.decision]}</Pill> : r.score ? <Pill tone="muted">+{r.score}</Pill> : null}
                <span className="text-muted-foreground tabular-nums">{total ? `${Math.round((r.count / total) * 100)}%` : r.count}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Panel>
  );
}

// ── 特征快照 ──

type FeatureGroup = "velocity" | "stream" | "graph" | "vector" | "derived" | "request" | "other";

const GROUP_TITLE: Record<FeatureGroup, string> = {
  velocity: "近期频次", stream: "业务累计", graph: "关联关系", vector: "相似设备", derived: "综合指标", request: "请求信息", other: "其他",
};
const GROUP_ORDER: FeatureGroup[] = ["velocity", "stream", "graph", "vector", "derived", "request", "other"];
const ENTITY_UNIT: Partial<Record<RiskEntity, string>> = { device: "台", user: "位", ip: "个", account: "个", phone: "个", email_domain: "个", ip_subnet: "个", app: "个" };
const GRAPH_UNIT: Record<string, string> = { invite_children: "人", invite_tree: "人" };

function featureUnit(f?: Feature): string {
  switch (f?.kind) {
    case "velocity":
      return f.velocity?.agg === "distinct" ? (ENTITY_UNIT[f.velocity.distinctOf as RiskEntity] ?? "个") : "次";
    case "stream":
      return f.stream?.agg === "count" ? "次" : f.stream?.agg === "distinct" ? "个" : "";
    case "graph":
      return GRAPH_UNIT[f.graph?.template ?? ""] ?? "个";
    case "vector":
      return f.vector?.output === "max_score" ? "" : "台";
  }
  return "";
}

function featureHint(f?: Feature): string {
  switch (f?.kind) {
    case "velocity":
      return f.velocity ? `${formatWindow(f.velocity.windowSeconds)}${f.velocity.allScenes ? " · 全场景" : ""}` : "";
    case "stream":
      return f.stream ? `${formatWindow(f.stream.windowSeconds)} · ${f.stream.events.map((e) => EVENT_LABEL[e] ?? "业务事件").slice(0, 2).join("、")}` : "";
    case "graph":
      return f.graph ? `${GRAPH_TEMPLATE_LABEL[f.graph.template] ?? "关系查询"}${f.graph.withinDays ? ` · ${f.graph.withinDays} 天` : ""}` : "";
    case "vector":
      return f.vector ? `≥ ${Math.round(f.vector.minScore * 100)}%` : "";
  }
  return "";
}

function featureValue(v: number, f?: Feature): string {
  if (f?.kind === "vector" && f.vector?.output === "max_score") return `${Math.round(v * 100)}%`;
  return v.toLocaleString("zh-CN", { maximumFractionDigits: 2 });
}

function Features({ snaps, names, sceneName, loading, error }: {
  snaps: NonNullable<UserRiskProfile["features"]>; names?: UserRiskProfile["names"]; sceneName: (k: string) => string; loading: boolean; error?: string;
}) {
  const defs = useRiskFeatures();
  const meta = useFallbackMeta(!names?.features && snaps.length > 0);
  const models = useFallbackModels(!names?.models && snaps.some((x) => Object.keys(x.models ?? {}).length > 0));
  const [scene, setScene] = useState<string | null>(null);
  const [mode, setMode] = useState<"set" | "all">("set");
  const cur = snaps.find((s) => s.scene === scene) ?? snaps[0];

  const featureMap = useMemo(() => new Map((defs.data ?? []).map((f) => [f.key, f])), [defs.data]);
  const varMap = useMemo(() => new Map((meta.data?.variables ?? []).map((v) => [v.name, v.label])), [meta.data]);
  const modelMap = useMemo(() => new Map((models.data ?? []).map((m) => [m.key, m.name])), [models.data]);

  const groups = useMemo(() => {
    const out = new Map<FeatureGroup, Array<{ key: string; name: string; value: string; unit: string; hint: string; zero: boolean }>>();
    for (const [k, v] of Object.entries(cur?.features ?? {})) {
      if (mode === "set" && !v) continue;
      const f = featureMap.get(k);
      const group: FeatureGroup = f ? f.kind : varMap.has(k) ? "request" : "other";
      const name = names?.features?.[k] || f?.name || varMap.get(k) || "未登记的指标";
      out.set(group, [...(out.get(group) ?? []), { key: k, name, value: featureValue(v, f), unit: featureUnit(f), hint: featureHint(f), zero: !v }]);
    }
    for (const list of out.values()) list.sort((a, b) => Number(a.zero) - Number(b.zero) || a.name.localeCompare(b.name, "zh-CN"));
    return GROUP_ORDER.filter((g) => out.get(g)?.length).map((g) => ({ g, items: out.get(g)! }));
  }, [cur, featureMap, varMap, mode, names?.features]);
  const modelRows = Object.entries(cur?.models ?? {});

  return (
    <Panel
      title="特征快照"
      action={
        cur ? (
          <>
            <Segmented value={mode} onChange={setMode} options={[{ value: "set", label: "有值" }, { value: "all", label: "全部" }]} ariaLabel="显示范围" />
            {snaps.length > 1 ? (
              <Select value={cur.scene} onValueChange={setScene}>
                <SelectTrigger size="sm" className="h-8 w-32"><SelectValue /></SelectTrigger>
                <SelectContent>{snaps.map((s) => <SelectItem key={s.scene} value={s.scene}>{sceneName(s.scene)}</SelectItem>)}</SelectContent>
              </Select>
            ) : (
              <span className="text-xs text-muted-foreground">{sceneName(cur.scene)}</span>
            )}
          </>
        ) : undefined
      }
    >
      {loading ? (
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">{Array.from({ length: 8 }).map((_, i) => <Skeleton key={i} className="h-16 rounded-xl" />)}</div>
      ) : error ? (
        <Empty text="特征快照暂不可用" />
      ) : !cur ? (
        <Empty text="暂无特征快照" />
      ) : (
        <div className="space-y-5">
          {modelRows.length ? (
            <section>
              <h4 className="mb-2 text-xs font-medium text-muted-foreground">模型评分</h4>
              <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                {modelRows.map(([k, v]) => {
                  const tone: Tone = v <= 1 ? (v >= 0.8 ? "danger" : v >= 0.5 ? "warning" : "success") : "muted";
                  return (
                    <li key={k} className="rounded-xl border px-3 py-2">
                      <div className="truncate text-xs text-muted-foreground">{names?.models?.[k] || modelMap.get(k) || "未登记的模型"}</div>
                      <div className={cn("text-lg leading-7 font-semibold tabular-nums", TONE_TEXT[tone])}>{v <= 1 ? `${(v * 100).toFixed(1)}%` : v.toFixed(2)}</div>
                    </li>
                  );
                })}
              </ul>
            </section>
          ) : null}
          {groups.length ? (
            groups.map(({ g, items }) => (
              <section key={g}>
                <h4 className="mb-2 text-xs font-medium text-muted-foreground">{GROUP_TITLE[g]}</h4>
                <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                  {items.map((it) => (
                    <li key={it.key} className={cn("min-w-0 rounded-xl border px-3 py-2", it.zero && "border-dashed")}>
                      <div className="truncate text-xs text-muted-foreground" title={it.name}>{it.name}</div>
                      <div className={cn("flex items-baseline gap-1 text-lg leading-7 font-semibold tabular-nums", it.zero && "text-muted-foreground")}>
                        {it.value}
                        {it.unit ? <span className="text-xs font-normal text-muted-foreground">{it.unit}</span> : null}
                      </div>
                      {it.hint ? <div className="truncate text-[11px] text-muted-foreground" title={it.hint}>{it.hint}</div> : null}
                    </li>
                  ))}
                </ul>
              </section>
            ))
          ) : (
            <Empty text="暂无非零指标" />
          )}
        </div>
      )}
    </Panel>
  );
}
