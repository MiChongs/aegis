"use client";

import { useMemo, useState, type ReactNode } from "react";
import NumberFlow, { type Format } from "@number-flow/react";
import { Area, AreaChart, Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { Activity, ArrowDownRight, ArrowRight, ArrowUpRight, Boxes, ChartNoAxesColumn, Globe2, ListChecks, ScanEye, type LucideIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { CountryFlag } from "@/components/ui/country-flag";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { DashboardData, KV, RiskAction } from "@/lib/api/risk";
import { formatClock, formatRelative, formatShortDateTime, formatWith } from "@/lib/datetime";
import { useRiskCaseStats, useRiskDashboard, useRiskPatterns, useRiskRules } from "@/lib/risk-hooks";
import { useRiskScope } from "@/lib/risk-scope";
import type { RiskTab } from "@/lib/risk-tabs";
import { cn } from "@/lib/utils";

import { ErrorState, RANGE_PRESETS, regionName, useRangeFrom, useSceneName, type RangeValue } from "./decisions";
import { latencyText, percent } from "./kit/humanize";
import { ACTION_COLOR, ACTION_LABEL, ACTION_ORDER } from "./kit/labels";
import { Bar as ShareBar, CardEmpty, Panel, Segmented, TabStack } from "./kit/surface";

/**
 * 风控总览：指标条 → 处置与评估趋势（两张图共用时间轴）→ 场景处置 → 规则、来源与告警三张榜。
 * 上一时段用同一接口按前一个等长窗口再取一次，只用于环比。
 */

type Counts = Record<RiskAction, number>;

const HANDLED: RiskAction[] = ["review", "captcha", "block", "ban"];
const ACTION_CONFIG = Object.fromEntries(ACTION_ORDER.map((a) => [a, { label: ACTION_LABEL[a], color: ACTION_COLOR[a] }])) satisfies ChartConfig;
const TOTAL_CONFIG = { total: { label: "评估", color: "var(--muted-foreground)" } } satisfies ChartConfig;

const fmt = (n: number) => n.toLocaleString("zh-CN");

function compact(v: number) {
  if (v >= 100_000_000) return `${(v / 100_000_000).toFixed(1)}亿`;
  if (v >= 10_000) return `${(v / 10_000).toFixed(v >= 100_000 ? 0 : 1)}万`;
  return String(v);
}

const blank = (): Counts => ({ pass: 0, review: 0, captcha: 0, block: 0, ban: 0 });

function actionCounts(data?: DashboardData): Counts {
  const out = blank();
  for (const kv of data?.byAction ?? []) if (kv.key in out) out[kv.key as RiskAction] += kv.count;
  return out;
}

const sumOf = (c: Counts) => ACTION_ORDER.reduce((s, a) => s + c[a], 0);
const change = (cur: number, prev: number | null) => (prev ? (cur - prev) / prev : null);

export function RiskOverview({ app, onNavigate }: { app?: number; onNavigate: (tab: RiskTab, params?: Record<string, string | number>) => void }) {
  const { can } = useRiskScope();
  const [range, setRange] = useState<RangeValue>("24h");
  const preset = RANGE_PRESETS.find((r) => r.value === range) ?? RANGE_PRESETS[1];
  const from = useRangeFrom(range);
  const query = useRiskDashboard({ app, from });
  const prev = useRiskDashboard({ app, from: String(Number(from) - preset.seconds * 1000), to: from });
  const data = query.data;

  const toolbar = (
    <div className="flex justify-end">
      <Segmented value={range} options={RANGE_PRESETS} onChange={setRange} ariaLabel="时间范围" />
    </div>
  );

  if (!data) {
    return (
      <TabStack>
        {toolbar}
        {query.isError ? (
          <div className="rounded-xl border bg-card">
            <ErrorState error={query.error} onRetry={() => query.refetch()} />
          </div>
        ) : (
          <OverviewSkeleton />
        )}
      </TabStack>
    );
  }

  const counts = actionCounts(data);
  const total = sumOf(counts);

  return (
    <TabStack className={cn("transition-opacity", query.isPlaceholderData && "opacity-60")}>
      {toolbar}
      <KpiStrip app={app} data={data} counts={counts} total={total} prev={prev.data && !prev.isPlaceholderData ? actionCounts(prev.data) : null} onNavigate={onNavigate} />
      <div className="grid min-w-0 gap-4 @4xl:grid-cols-[minmax(0,1fr)_280px]">
        <TrendPanel data={data} range={range} onDecisions={can("event.read") ? () => onNavigate("decisions") : undefined} />
        <MixPanel counts={counts} total={total} />
      </div>
      <ScenePanel data={data} />
      <div className="grid min-w-0 gap-4 @4xl:grid-cols-3">
        <RulesPanel rules={data.topRules ?? []} />
        <SourcePanel ips={data.topIPs ?? []} countries={data.topCountries ?? []} />
        <AlertPanel alerts={data.alerts ?? []} />
      </div>
    </TabStack>
  );
}

function OverviewSkeleton() {
  return (
    <>
      <Skeleton className="h-[106px] rounded-xl" />
      <div className="grid min-w-0 gap-4 @4xl:grid-cols-[minmax(0,1fr)_280px]">
        <Skeleton className="h-[388px] rounded-xl" />
        <Skeleton className="h-[388px] rounded-xl" />
      </div>
      <Skeleton className="h-72 rounded-xl" />
    </>
  );
}

/* ── 指标条 ── */

function KpiStrip({ app, data, counts, total, prev, onNavigate }: {
  app?: number; data: DashboardData; counts: Counts; total: number; prev: Counts | null; onNavigate: (tab: RiskTab) => void;
}) {
  const { can } = useRiskScope();
  const canCases = can("case.read");
  const stats = useRiskCaseStats(app, canCases).data;
  const pending = stats?.pending ?? data.pendingCases ?? 0;
  const urgent = (stats?.pendingByLevel.critical ?? 0) + (stats?.pendingByLevel.high ?? 0);
  const rejected = counts.block + counts.ban;
  const challenged = counts.captcha + counts.review;
  const prevTotal = prev ? sumOf(prev) : null;
  const rate = total ? rejected / total : 0;
  const prevRate = prev && prevTotal ? (prev.block + prev.ban) / prevTotal : null;
  const lat = total ? data.latency : undefined;

  return (
    <dl className="grid min-w-0 grid-cols-2 gap-px overflow-hidden rounded-xl border bg-border @3xl:grid-cols-5">
      <Kpi label="评估" value={total} delta={change(total, prevTotal)} note={prevTotal !== null ? `上一时段 ${fmt(prevTotal)}` : undefined} />
      <Kpi label="拦截率" value={rate} format={{ style: "percent", maximumFractionDigits: rate >= 0.1 ? 1 : 2 }} delta={change(rate, prevRate)} badWhenUp note={`拦截 ${fmt(rejected)}`} />
      <Kpi label="加验与复核" value={challenged} delta={change(challenged, prev ? prev.captcha + prev.review : null)} note={`占 ${percent(challenged, total)}`} />
      <Kpi
        label="待复核"
        value={pending}
        note={urgent ? `高风险 ${fmt(urgent)}` : pending && stats?.oldestPendingAt ? `最早 ${formatRelative(stats.oldestPendingAt)}` : undefined}
        onClick={canCases ? () => onNavigate("cases") : undefined}
      />
      <Kpi label="P99 耗时" display={lat ? latencyText(lat.p99) : "暂无"} note={lat ? `中位 ${latencyText(lat.p50)}` : undefined} className="col-span-2 @3xl:col-span-1" />
    </dl>
  );
}

function Kpi({ label, value, display, format, delta, badWhenUp, note, onClick, className }: {
  label: string; value?: number; display?: ReactNode; format?: Format; delta?: number | null; badWhenUp?: boolean; note?: string; onClick?: () => void; className?: string;
}) {
  const up = (delta ?? 0) > 0;
  const pct = Math.abs((delta ?? 0) * 100);
  const body = (
    <>
      <dt className="flex items-center gap-1 text-xs text-muted-foreground">
        {label}
        {onClick ? <ArrowRight className="size-3 opacity-0 transition-opacity group-hover:opacity-100" /> : null}
      </dt>
      <dd className="flex min-w-0 items-baseline gap-2">
        <span className="text-2xl leading-8 font-semibold tracking-tight">
          {display ?? <NumberFlow value={value ?? 0} locales="zh-CN" format={format ?? { notation: "compact", maximumFractionDigits: 1 }} />}
        </span>
        {pct >= 1 ? (
          <span className={cn("inline-flex items-center text-xs font-medium tabular-nums", badWhenUp ? (up ? "text-red-600 dark:text-red-400" : "text-emerald-600 dark:text-emerald-400") : "text-muted-foreground")}>
            {up ? <ArrowUpRight className="size-3.5" /> : <ArrowDownRight className="size-3.5" />}
            {pct >= 100 ? Math.round(pct) : pct.toFixed(1)}%
          </span>
        ) : null}
      </dd>
      <dd className="min-h-4 truncate text-[11px] leading-4 text-muted-foreground tabular-nums">{note}</dd>
    </>
  );
  const cls = cn("group flex min-w-0 flex-col gap-1 bg-card px-4 py-3.5 text-left", className);
  return onClick ? (
    <div className={cn(cls, "relative transition-colors hover:bg-accent/50")}>
      {body}
      <button type="button" aria-label={`查看${label}`} onClick={onClick} className="absolute inset-0 outline-none focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset" />
    </div>
  ) : (
    <div className={cls}>{body}</div>
  );
}

/* ── 趋势 ── */

const RANGE_MS: Record<RangeValue, number> = Object.fromEntries(RANGE_PRESETS.map((r) => [r.value, r.seconds * 1000])) as Record<RangeValue, number>;

function bucketLabel(t: string, range: RangeValue) {
  if (range === "1h" || range === "24h") return formatClock(t);
  if (range === "7d") return formatShortDateTime(t);
  return formatWith(t, { month: "2-digit", day: "2-digit" });
}

type TrendRow = Counts & { t: string; label: string; total: number };

function TrendPanel({ data, range, onDecisions }: { data: DashboardData; range: RangeValue; onDecisions?: () => void }) {
  const rows = useMemo(() => {
    // 后端只返回有数据的桶（≤6 小时 5 分钟一桶，≤7 天 1 小时，更长 1 天）；空桶补 0，走势才连得起来
    const span = RANGE_MS[range];
    const step = span <= 6 * 3600_000 ? 300_000 : span <= 7 * 86400_000 ? 3600_000 : 86400_000;
    const to = data.to ? Date.parse(data.to) : 0;
    const from = data.from ? Date.parse(data.from) : to;
    const map = new Map<number, TrendRow>();
    const at = (ms: number) => {
      let row = map.get(ms);
      if (!row) {
        const t = new Date(ms).toISOString();
        row = { ...blank(), t, label: bucketLabel(t, range), total: 0 };
        map.set(ms, row);
      }
      return row;
    };
    for (let ms = Math.floor(from / step) * step; ms < to; ms += step) at(ms);
    for (const p of data.series ?? []) {
      const row = at(Date.parse(p.t));
      row[p.action] += p.count;
      row.total += p.count;
    }
    return [...map.entries()].sort(([a], [b]) => a - b).map(([, r]) => r);
  }, [data.series, data.from, data.to, range]);
  const hasData = rows.some((r) => r.total > 0);

  return (
    <Panel
      icon={ChartNoAxesColumn}
      title="趋势"
      aside={
        onDecisions ? (
          <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={onDecisions}>
            决策流水
            <ArrowRight />
          </Button>
        ) : null
      }
    >
      {!hasData ? (
        <div className="grid h-[320px] place-items-center">
          <CardEmpty icon={Activity} title="暂无评估" />
        </div>
      ) : (
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
            {HANDLED.map((a) => (
              <Legend key={a} action={a} />
            ))}
          </div>
          <ChartContainer config={ACTION_CONFIG} className="aspect-auto h-[200px] w-full">
            <BarChart data={rows} syncId="risk-trend" margin={{ top: 6, right: 4, bottom: 0, left: 0 }} barCategoryGap="20%">
              <CartesianGrid vertical={false} />
              <XAxis dataKey="t" hide />
              <YAxis tickLine={false} axisLine={false} width={40} allowDecimals={false} tickFormatter={compact} />
              <ChartTooltip content={<ChartTooltipContent indicator="dot" labelFormatter={(_, items) => (items?.[0]?.payload as TrendRow | undefined)?.label ?? ""} />} />
              {HANDLED.map((a) => (
                <Bar key={a} dataKey={a} stackId="handled" fill={`var(--color-${a})`} stroke="var(--card)" strokeWidth={1} maxBarSize={18} radius={2} isAnimationActive={false} />
              ))}
            </BarChart>
          </ChartContainer>
          <p className="mt-1 text-xs text-muted-foreground">评估量</p>
          <ChartContainer config={TOTAL_CONFIG} className="aspect-auto h-[96px] w-full">
            <AreaChart data={rows} syncId="risk-trend" margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
              <XAxis dataKey="t" tickLine={false} axisLine={false} tickMargin={6} minTickGap={48} tickFormatter={(t: string) => bucketLabel(t, range)} />
              <YAxis tickLine={false} axisLine={false} width={40} allowDecimals={false} tickCount={3} tickFormatter={compact} />
              <ChartTooltip content={<ChartTooltipContent indicator="line" labelFormatter={(_, items) => (items?.[0]?.payload as TrendRow | undefined)?.label ?? ""} />} />
              <Area dataKey="total" type="monotone" stroke="var(--color-total)" fill="var(--color-total)" fillOpacity={0.12} strokeWidth={2} isAnimationActive={false} />
            </AreaChart>
          </ChartContainer>
        </div>
      )}
    </Panel>
  );
}

function Legend({ action }: { action: RiskAction }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden className="size-2 rounded-[3px]" style={{ background: ACTION_COLOR[action] }} />
      {ACTION_LABEL[action]}
    </span>
  );
}

/* ── 处置构成 ── */

function MixPanel({ counts, total }: { counts: Counts; total: number }) {
  const handled = total - counts.pass;
  return (
    <Panel icon={ScanEye} title="处置构成">
      <div className="flex min-w-0 flex-col gap-5">
        <div>
          <p className="text-3xl leading-9 font-semibold tracking-tight">{percent(handled, total)}</p>
          <p className="text-xs text-muted-foreground">未直接放行</p>
        </div>
        <SplitBar counts={counts} actions={HANDLED} className="h-3" />
        <ul className="flex flex-col divide-y">
          {ACTION_ORDER.map((a) => (
            <li key={a} className="flex min-w-0 items-center gap-2 py-2 text-xs">
              <span aria-hidden className="size-2.5 shrink-0 rounded-[3px]" style={{ background: ACTION_COLOR[a] }} />
              <span className="min-w-0 flex-1 truncate">{ACTION_LABEL[a]}</span>
              <span className="font-medium tabular-nums">{fmt(counts[a])}</span>
              <span className="w-12 text-right text-muted-foreground tabular-nums">{percent(counts[a], total)}</span>
            </li>
          ))}
        </ul>
      </div>
    </Panel>
  );
}

/** 按处置分段的占比条，段间留 2px */
function SplitBar({ counts, actions, className }: { counts: Counts; actions: RiskAction[]; className?: string }) {
  const parts = actions.filter((a) => counts[a] > 0);
  return (
    <div aria-hidden className={cn("flex w-full gap-0.5 overflow-hidden rounded-full", !parts.length && "bg-muted", className)}>
      {parts.map((a) => (
        <span key={a} className="h-full min-w-1" style={{ flexGrow: counts[a], flexBasis: 0, background: ACTION_COLOR[a] }} />
      ))}
    </div>
  );
}

/* ── 场景 ── */

const SCENE_ROWS = 8;

function ScenePanel({ data }: { data: DashboardData }) {
  const sceneName = useSceneName();
  const [all, setAll] = useState(false);
  const rows = useMemo(() => {
    const map = new Map<string, Counts & { scene: string; total: number }>();
    for (const r of data.byScene ?? []) {
      const row = map.get(r.scene) ?? { ...blank(), scene: r.scene, total: 0 };
      if (r.action in row) row[r.action] += r.count;
      row.total += r.count;
      map.set(r.scene, row);
    }
    return [...map.values()].sort((a, b) => b.total - b.pass - (a.total - a.pass) || b.total - a.total);
  }, [data.byScene]);
  const shown = all ? rows : rows.slice(0, SCENE_ROWS);

  return (
    <Panel
      icon={Activity}
      title="场景"
      bodyClassName="px-0 pb-0"
      aside={
        rows.length > SCENE_ROWS ? (
          <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={() => setAll((v) => !v)}>
            {all ? "收起" : `全部 ${rows.length}`}
          </Button>
        ) : null
      }
    >
      {rows.length === 0 ? (
        <CardEmpty icon={Activity} title="暂无场景数据" />
      ) : (
        <div className="overflow-x-auto border-t">
          <table className="w-full min-w-[720px] text-xs">
            <thead>
              <tr className="border-b text-muted-foreground">
                <th className="py-2.5 pl-4 text-left font-normal">场景</th>
                <th className="w-24 py-2.5 text-right font-normal">评估</th>
                <th className="w-[26%] px-6 py-2.5 text-left font-normal">处置</th>
                {HANDLED.map((a) => (
                  <th key={a} className="w-20 py-2.5 text-right font-normal">{ACTION_LABEL[a]}</th>
                ))}
                <th className="w-24 py-2.5 pr-4 text-right font-normal">拦截率</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {shown.map((r) => (
                <tr key={r.scene} className="transition-colors hover:bg-accent/40">
                  <td className="max-w-48 truncate py-2.5 pl-4 text-sm font-medium">{sceneName(r.scene)}</td>
                  <td className="py-2.5 text-right tabular-nums">{fmt(r.total)}</td>
                  <td className="px-6 py-2.5">
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <div className="py-1">
                          <SplitBar counts={r} actions={HANDLED} className="h-2" />
                        </div>
                      </TooltipTrigger>
                      <TooltipContent>未直接放行 {percent(r.total - r.pass, r.total)}</TooltipContent>
                    </Tooltip>
                  </td>
                  {HANDLED.map((a) => (
                    <td key={a} className={cn("py-2.5 text-right tabular-nums", !r[a] && "text-muted-foreground/60")}>{fmt(r[a])}</td>
                  ))}
                  <td className="py-2.5 pr-4 text-right font-medium tabular-nums">{percent(r.block + r.ban, r.total)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

/* ── 三张榜 ── */

function RankPanel({ icon, title, aside, empty, rows, render }: {
  icon: LucideIcon; title: string; aside?: ReactNode; empty: string; rows: KV[]; render: (key: string) => ReactNode;
}) {
  const max = rows[0]?.count || 1;
  return (
    <Panel icon={icon} title={title} aside={aside}>
      {rows.length === 0 ? (
        <CardEmpty icon={icon} title={empty} />
      ) : (
        <ol className="flex min-w-0 flex-col gap-3">
          {rows.slice(0, 8).map((kv, i) => (
            <li key={kv.key || i} className="flex min-w-0 flex-col gap-1.5">
              <div className="flex min-w-0 items-center gap-2 text-sm">
                <span className="flex min-w-0 flex-1 items-center gap-2 truncate">{render(kv.key)}</span>
                <span className="shrink-0 text-xs font-medium tabular-nums">{fmt(kv.count)}</span>
              </div>
              <ShareBar ratio={kv.count / max} className="bg-foreground/60" trackClassName="h-1" />
            </li>
          ))}
        </ol>
      )}
    </Panel>
  );
}

function RulesPanel({ rules }: { rules: KV[] }) {
  const list = useRiskRules();
  const names = useMemo(() => new Map((list.data ?? []).map((r) => [r.key, r.name])), [list.data]);
  return <RankPanel icon={ListChecks} title="规则命中" empty="暂无规则命中" rows={rules} render={(key) => <span className="truncate">{names.get(key) ?? (list.data ? "已删除的规则" : key)}</span>} />;
}

function SourcePanel({ ips, countries }: { ips: KV[]; countries: KV[] }) {
  const [view, setView] = useState<"ip" | "country">("ip");
  return (
    <RankPanel
      icon={Globe2}
      title="风险来源"
      empty="暂无风险来源"
      rows={view === "ip" ? ips : countries}
      aside={<Segmented value={view} options={[{ value: "ip", label: "IP" }, { value: "country", label: "地区" }]} onChange={setView} ariaLabel="来源维度" />}
      render={(key) =>
        view === "ip" ? (
          <span className="truncate font-mono text-xs">{key}</span>
        ) : (
          <>
            {key ? <CountryFlag code={key} size={14} /> : null}
            <span className="truncate">{key ? regionName(key) : "未知地区"}</span>
          </>
        )
      }
    />
  );
}

const SEVERITY: Record<string, { label: string; cls: string }> = {
  critical: { label: "严重", cls: "bg-red-500/12 text-red-700 dark:text-red-300" },
  high: { label: "高", cls: "bg-amber-500/12 text-amber-700 dark:text-amber-300" },
  medium: { label: "中", cls: "bg-sky-500/12 text-sky-700 dark:text-sky-300" },
  low: { label: "低", cls: "bg-muted text-muted-foreground" },
};

function AlertPanel({ alerts }: { alerts: KV[] }) {
  const patterns = useRiskPatterns();
  const byKey = useMemo(() => new Map((patterns.data ?? []).map((p) => [p.key, p])), [patterns.data]);
  return (
    <RankPanel
      icon={Boxes}
      title="行为告警"
      empty="暂无告警"
      rows={alerts}
      render={(key) => {
        const p = byKey.get(key);
        const sev = p ? SEVERITY[p.severity] : undefined;
        return (
          <>
            {sev ? <span className={cn("shrink-0 rounded px-1.5 text-[11px] leading-[18px]", sev.cls)}>{sev.label}</span> : null}
            <span className="truncate">{p?.name ?? (patterns.data ? "已删除的模式" : key)}</span>
          </>
        );
      }}
    />
  );
}
