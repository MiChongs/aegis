"use client";

import { useMemo } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Bar, CartesianGrid, Cell, ComposedChart, Label, Line, Pie, PieChart, XAxis, YAxis } from "recharts";
import { toast } from "sonner";
import {
  Activity,
  AlarmClock,
  ArrowRight,
  BellRing,
  CalendarClock,
  ChartColumnBig,
  ClipboardCheck,
  Eye,
  FolderSearch,
  Gauge,
  MessageSquareWarning,
  PieChart as PieIcon,
  Radar,
  Scale,
  Siren
} from "lucide-react";
import { Metric, Meter } from "@/components/apps/detail/app-detail-kit";
import { buildChartConfig } from "@/components/commerce/commerce-charts";
import { CardEmpty, CardLink, OverviewCard, shortDay } from "@/components/overview/overview-kit";
import { Button } from "@/components/ui/button";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import type { GovernanceDashboard } from "@/lib/api/platform-governance";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import { useCreateCaseMutation, useGovernanceDashboardQuery } from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";
import {
  APPEAL_META,
  CreditPill,
  DeadlineTag,
  SIGNAL_LABEL,
  STATE_META,
  STATE_ORDER,
  StateBadge,
  actionLabel,
  errorText,
  formatSeconds,
  isReliefAction
} from "./governance-kit";

const TREND_CONFIG = buildChartConfig([
  { key: "punitive", label: "加重处置", color: { light: "#f43f5e", dark: "#fb7185" } },
  { key: "relief", label: "减轻与解除", color: { light: "#10b981", dark: "#34d399" } },
  { key: "appeals", label: "新申诉", color: { light: "#6366f1", dark: "#818cf8" } }
]);

const STATE_COLORS: Record<string, { light: string; dark: string }> = {
  active: { light: "#10b981", dark: "#34d399" },
  restricted: { light: "#f59e0b", dark: "#fbbf24" },
  frozen: { light: "#0ea5e9", dark: "#38bdf8" },
  suspended: { light: "#8b5cf6", dark: "#a78bfa" },
  banned: { light: "#f43f5e", dark: "#fb7185" },
  archived: { light: "#a1a1aa", dark: "#71717a" }
};

const STATE_CONFIG = buildChartConfig(STATE_ORDER.map((key) => ({ key, label: STATE_META[key].label, color: STATE_COLORS[key] })));

/**
 * 治理总览：一屏回答「现在有多少事要办、哪里在出事、最近做了什么」。
 *
 * 第一行是待办口径（申诉、整改、案件都按「还没办完」数），第二行是趋势与分布，
 * 往下是需要马上处理的清单（异常信号、即将到期、信用偏低、待执行计划），最后是最近动作。
 */
export function GovernanceDashboardPanel() {
  const query = useGovernanceDashboardQuery();
  const data = query.data;
  const loading = query.isLoading;

  return (
    <div className="flex flex-col gap-4">
      <KpiRow data={data} loading={loading} />
      <div className="grid min-w-0 gap-4 xl:grid-cols-3">
        <TrendCard data={data} loading={loading} className="xl:col-span-2" />
        <StateCard data={data} loading={loading} />
      </div>
      <div className="grid min-w-0 gap-4 lg:grid-cols-2 xl:grid-cols-3">
        <SignalsCard data={data} loading={loading} className="lg:col-span-2 xl:col-span-1" />
        <ExpiringCard data={data} loading={loading} />
        <CreditCard data={data} loading={loading} />
      </div>
      <div className="grid min-w-0 gap-4 xl:grid-cols-3">
        <RecentCard data={data} loading={loading} className="xl:col-span-2" />
        <div className="flex min-w-0 flex-col gap-4">
          <AppealStatsCard data={data} loading={loading} />
          <ScheduleCard data={data} loading={loading} />
        </div>
      </div>
    </div>
  );
}

type CardProps = { data?: GovernanceDashboard; loading: boolean; className?: string };

function KpiRow({ data, loading }: CardProps) {
  const summary = data?.summary;
  const appealsOpen = (data?.appeals.pending ?? 0) + (data?.appeals.reviewing ?? 0) + (data?.appeals.needInfo ?? 0);
  const noticesOpen = (data?.notices.open ?? 0) + (data?.notices.submitted ?? 0);
  const casesOpen = (data?.cases.open ?? 0) + (data?.cases.rectifying ?? 0) + (data?.cases.enforced ?? 0);
  return (
    <div className="grid min-w-0 grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
      <Link href="/platform?tab=apps" className="min-w-0">
        <Metric
          label="被治理应用"
          icon={Scale}
          tone="rose"
          loading={loading}
          value={summary ? `${summary.governedApps}/${summary.totalApps}` : "—"}
          hint={summary ? `${summary.expiringSoon} 个 24 小时内到期` : undefined}
          className="h-full transition-colors hover:bg-muted/40"
        >
          <Meter
            segments={STATE_ORDER.map((key) => ({
              value: summary?.stateCounts[key] ?? 0,
              label: STATE_META[key].label,
              className: STATE_BAR[key]
            }))}
          />
        </Metric>
      </Link>
      <Link href="/platform?tab=appeals" className="min-w-0">
        <Metric
          label="进行中的申诉"
          icon={MessageSquareWarning}
          tone="violet"
          loading={loading}
          value={appealsOpen}
          emphasis={(data?.appeals.overdue ?? 0) > 0 ? "danger" : undefined}
          hint={data ? `超时 ${data.appeals.overdue} · 待补充 ${data.appeals.needInfo}` : undefined}
          className="h-full transition-colors hover:bg-muted/40"
        />
      </Link>
      <Link href="/platform?tab=notices" className="min-w-0">
        <Metric
          label="整改中"
          icon={ClipboardCheck}
          tone="amber"
          loading={loading}
          value={noticesOpen}
          emphasis={(data?.notices.overdue ?? 0) > 0 ? "warn" : undefined}
          hint={data ? `待验收 ${data.notices.submitted} · 逾期 ${data.notices.overdue}` : undefined}
          className="h-full transition-colors hover:bg-muted/40"
        />
      </Link>
      <Link href="/platform?tab=cases" className="min-w-0">
        <Metric
          label="未结案件"
          icon={FolderSearch}
          tone="sky"
          loading={loading}
          value={casesOpen}
          hint={data ? `我承办 ${data.cases.mineOpen} · 无人承办 ${data.cases.unassignedOpen}` : undefined}
          className="h-full transition-colors hover:bg-muted/40"
        />
      </Link>
      <a href="#governance-signals" className="min-w-0">
        <Metric
          label="异常信号"
          icon={Radar}
          tone="amber"
          loading={loading}
          value={data?.signals.length ?? 0}
          emphasis={(data?.signals ?? []).some((item) => item.level === "critical") ? "danger" : undefined}
          hint={data ? `${data.signals.filter((item) => !item.caseId).length} 个未立案` : undefined}
          className="h-full transition-colors hover:bg-muted/40"
        />
      </a>
      <Link href="/platform?tab=apps&focus=watched" className="min-w-0">
        <Metric
          label="关注名单"
          icon={Eye}
          tone="primary"
          loading={loading}
          value={data?.watched ?? 0}
          hint={data ? `近 30 天结案 ${data.cases.closedLast30d}` : undefined}
          className="h-full transition-colors hover:bg-muted/40"
        />
      </Link>
    </div>
  );
}

const STATE_BAR: Record<string, string> = {
  active: "bg-emerald-500",
  restricted: "bg-amber-500",
  frozen: "bg-sky-500",
  suspended: "bg-violet-500",
  banned: "bg-rose-500",
  archived: "bg-zinc-400"
};

function TrendCard({ data, loading, className }: CardProps) {
  const rows = useMemo(
    () => (data?.trend ?? []).map((point) => ({ label: shortDay(point.date), punitive: point.punitive, relief: -point.relief, appeals: point.appeals, reliefRaw: point.relief })),
    [data]
  );
  const totals = useMemo(
    () => (data?.trend ?? []).reduce((acc, p) => ({ punitive: acc.punitive + p.punitive, relief: acc.relief + p.relief, appeals: acc.appeals + p.appeals }), { punitive: 0, relief: 0, appeals: 0 }),
    [data]
  );
  const empty = totals.punitive + totals.relief + totals.appeals === 0;
  return (
    <OverviewCard icon={ChartColumnBig} tone="violet" title="近 30 天治理趋势" className={className}>
      <div className="grid grid-cols-3 gap-2">
        {(["punitive", "relief", "appeals"] as const).map((key) => (
          <div key={key} className="relative overflow-hidden rounded-lg border bg-muted/25 px-3 py-2">
            <span aria-hidden className="absolute inset-x-0 top-0 h-0.5" style={{ background: `var(--color-${key})` }} />
            <div className="text-[11px] text-muted-foreground">{TREND_CONFIG[key]?.label as string}</div>
            <div className="text-lg font-semibold tabular-nums">{loading ? "—" : totals[key]}</div>
          </div>
        ))}
      </div>
      <div className="mt-3 min-h-[240px] flex-1">
        {loading ? (
          <Skeleton className="h-[240px] w-full rounded-lg" />
        ) : empty ? (
          <CardEmpty icon={ChartColumnBig} title="近 30 天没有治理动作" />
        ) : (
          <ChartContainer config={TREND_CONFIG} className="aspect-auto h-[240px] w-full">
            <ComposedChart data={rows} stackOffset="sign" margin={{ left: 0, right: 8, top: 8, bottom: 0 }} barCategoryGap="22%">
              <CartesianGrid vertical={false} strokeDasharray="3 3" />
              <XAxis dataKey="label" tickLine={false} axisLine={false} tickMargin={8} minTickGap={24} fontSize={11} />
              <YAxis tickLine={false} axisLine={false} width={28} fontSize={11} allowDecimals={false} tickFormatter={(v: number) => String(Math.abs(v))} />
              <ChartTooltip
                content={
                  <ChartTooltipContent
                    formatter={(value, name) => (
                      <span className="flex w-full items-center justify-between gap-3">
                        <span className="text-muted-foreground">{TREND_CONFIG[String(name)]?.label as string}</span>
                        <span className="font-medium tabular-nums">{Math.abs(Number(value))}</span>
                      </span>
                    )}
                  />
                }
              />
              <Bar dataKey="punitive" stackId="flow" fill="var(--color-punitive)" radius={2} maxBarSize={18} />
              <Bar dataKey="relief" stackId="flow" fill="var(--color-relief)" radius={2} maxBarSize={18} />
              <Line dataKey="appeals" type="monotone" stroke="var(--color-appeals)" strokeWidth={2} dot={false} activeDot={{ r: 3 }} />
            </ComposedChart>
          </ChartContainer>
        )}
      </div>
    </OverviewCard>
  );
}

function StateCard({ data, loading, className }: CardProps) {
  const rows = STATE_ORDER.map((key) => ({ key, label: STATE_META[key].label, count: data?.summary.stateCounts[key] ?? 0 })).filter((row) => row.count > 0);
  const total = rows.reduce((sum, row) => sum + row.count, 0);
  return (
    <OverviewCard icon={PieIcon} tone="sky" title="治理状态分布" className={className}>
      {loading ? (
        <Skeleton className="mx-auto size-[180px] rounded-full" />
      ) : total === 0 ? (
        <CardEmpty icon={PieIcon} title="暂无应用" />
      ) : (
        <div className="flex flex-col items-center gap-3">
          <ChartContainer config={STATE_CONFIG} className="h-[180px] w-[180px]">
            <PieChart>
              <ChartTooltip content={<ChartTooltipContent nameKey="key" hideLabel />} />
              <Pie data={rows} dataKey="count" nameKey="key" innerRadius={52} outerRadius={80} strokeWidth={2} paddingAngle={2}>
                {rows.map((row) => (
                  <Cell key={row.key} fill={`var(--color-${row.key})`} />
                ))}
                <Label
                  content={({ viewBox }) => {
                    if (!viewBox || !("cx" in viewBox)) return null;
                    return (
                      <text x={viewBox.cx} y={viewBox.cy} textAnchor="middle" dominantBaseline="middle">
                        <tspan x={viewBox.cx} y={viewBox.cy} className="fill-foreground text-xl font-bold">
                          {data?.summary.governedApps ?? 0}
                        </tspan>
                        <tspan x={viewBox.cx} y={(viewBox.cy ?? 0) + 18} className="fill-muted-foreground text-[10px]">
                          被治理
                        </tspan>
                      </text>
                    );
                  }}
                />
              </Pie>
            </PieChart>
          </ChartContainer>
          <ul className="grid w-full grid-cols-2 gap-x-4 gap-y-1">
            {STATE_ORDER.map((key) => (
              <li key={key}>
                <Link href={`/platform?tab=apps&state=${key}`} className="flex items-center gap-2 rounded px-1 py-0.5 text-xs hover:bg-muted/50">
                  <span className="size-2 shrink-0 rounded-sm" style={{ background: `var(--color-${key})` }} />
                  <span className="min-w-0 flex-1 truncate text-muted-foreground">{STATE_META[key].label}</span>
                  <span className="tabular-nums">{data?.summary.stateCounts[key] ?? 0}</span>
                </Link>
              </li>
            ))}
          </ul>
        </div>
      )}
    </OverviewCard>
  );
}

function SignalsCard({ data, loading, className }: CardProps) {
  const router = useRouter();
  const create = useCreateCaseMutation();
  const signals = data?.signals ?? [];

  const open = async (appKey: string, kind: string) => {
    try {
      const created = await create.mutateAsync({ appKey, payload: { signal: kind, assignToMe: true } });
      toast.success(`已立案 #${created.id}`);
      router.push(`/platform/cases/${created.id}`);
    } catch (error) {
      toast.error(errorText(error, "立案失败"));
    }
  };

  return (
    <div id="governance-signals" className={cn("min-w-0 scroll-mt-24", className)}>
      <OverviewCard icon={Siren} tone="rose" title="异常信号" description={signals.length ? `${signals.length} 条` : undefined} className="h-full">
        {loading ? (
          <Skeleton className="h-40 w-full rounded-lg" />
        ) : signals.length === 0 ? (
          <CardEmpty icon={Radar} title="暂无异常" />
        ) : (
          <ul className="-mx-1 flex max-h-80 flex-col divide-y overflow-y-auto">
            {signals.map((signal) => (
              <li key={`${signal.appid}-${signal.kind}`} className="flex items-start gap-3 px-1 py-2.5">
                <span className={cn("mt-1 size-2 shrink-0 rounded-full", signal.level === "critical" ? "bg-rose-500" : "bg-amber-500")} />
                <div className="min-w-0 flex-1">
                  <div className="flex min-w-0 items-center gap-2">
                    <Link href={`/platform/apps/${signal.appKey}`} className="truncate text-sm font-medium hover:underline">
                      {signal.appName}
                    </Link>
                    <span className="shrink-0 text-[11px] text-muted-foreground">{SIGNAL_LABEL[signal.kind] ?? signal.kind}</span>
                  </div>
                  <p className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{signal.message}</p>
                </div>
                {signal.caseId ? (
                  <Button asChild size="sm" variant="ghost" className="h-7 shrink-0 text-xs">
                    <Link href={`/platform/cases/${signal.caseId}`}>案件 #{signal.caseId}</Link>
                  </Button>
                ) : (
                  <Button size="sm" variant="outline" className="h-7 shrink-0 text-xs" disabled={create.isPending} onClick={() => open(signal.appKey, signal.kind)}>
                    立案
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </OverviewCard>
    </div>
  );
}

function ExpiringCard({ data, loading, className }: CardProps) {
  const items = data?.expiring ?? [];
  return (
    <OverviewCard
      icon={AlarmClock}
      tone="amber"
      title="7 天内到期"
      className={className}
      action={<CardLink href="/platform?tab=apps&focus=expiring">全部</CardLink>}
    >
      {loading ? (
        <Skeleton className="h-40 w-full rounded-lg" />
      ) : items.length === 0 ? (
        <CardEmpty icon={AlarmClock} title="暂无即将到期的治理" />
      ) : (
        <ul className="-mx-1 flex flex-col divide-y">
          {items.map((item) => (
            <li key={item.appid}>
              <Link href={`/platform/apps/${item.appKey}`} className="flex items-center gap-2 px-1 py-2 hover:bg-muted/30">
                <StateBadge state={item.state} size="sm" />
                <span className="min-w-0 flex-1 truncate text-sm">{item.appName}</span>
                <DeadlineTag value={item.endAt} />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </OverviewCard>
  );
}

function CreditCard({ data, loading, className }: CardProps) {
  const items = data?.lowCredit ?? [];
  return (
    <OverviewCard icon={Gauge} tone="violet" title="信用分偏低" className={className} action={<CardLink href="/platform?tab=apps&focus=credit">全部</CardLink>}>
      {loading ? (
        <Skeleton className="h-40 w-full rounded-lg" />
      ) : items.length === 0 ? (
        <CardEmpty icon={Gauge} title="暂无记分" />
      ) : (
        <ol className="-mx-1 flex flex-col divide-y">
          {items.map((item, index) => (
            <li key={item.appid}>
              <Link href={`/platform/apps/${item.appKey}`} className="flex items-center gap-2 px-1 py-2 hover:bg-muted/30">
                <span className="w-4 shrink-0 text-right text-[11px] text-muted-foreground tabular-nums">{index + 1}</span>
                <span className="min-w-0 flex-1 truncate text-sm">{item.appName}</span>
                {item.state !== "active" ? <StateBadge state={item.state} size="sm" /> : null}
                <CreditPill score={item.score} />
              </Link>
            </li>
          ))}
        </ol>
      )}
    </OverviewCard>
  );
}

function RecentCard({ data, loading, className }: CardProps) {
  const items = data?.recent ?? [];
  return (
    <OverviewCard icon={Activity} tone="primary" title="最近动作" className={className} action={<CardLink href="/platform?tab=actions">治理流水</CardLink>}>
      {loading ? (
        <Skeleton className="h-56 w-full rounded-lg" />
      ) : items.length === 0 ? (
        <CardEmpty icon={Activity} title="暂无治理动作" />
      ) : (
        <ol className="relative ml-2 flex flex-col gap-3 border-l border-border pl-5">
          {items.map((item) => (
            <li key={item.id} className="relative">
              <span
                className={cn(
                  "absolute top-1.5 -left-[25px] size-2.5 rounded-full ring-4 ring-card",
                  isReliefAction(item.action) ? "bg-emerald-500" : item.action === "revoke_sessions" ? "bg-sky-500" : "bg-rose-500"
                )}
              />
              <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                <Link href={`/platform/apps/${item.appKey}`} className="truncate text-sm font-medium hover:underline">
                  {item.appName || `#${item.appid}`}
                </Link>
                <span className="text-xs font-medium">{actionLabel(item.action)}</span>
                {item.fromState !== item.toState ? (
                  <span className="flex items-center gap-1">
                    <StateBadge state={item.fromState} size="sm" />
                    <ArrowRight className="size-3 text-muted-foreground" />
                    <StateBadge state={item.toState} size="sm" />
                  </span>
                ) : null}
                <span className="ml-auto text-[11px] text-muted-foreground" title={formatDateTimeMinute(item.createdAt)}>
                  {formatRelative(item.createdAt)}
                </span>
              </div>
              <p className="mt-0.5 line-clamp-1 text-xs text-muted-foreground">
                {item.operatorName || "系统"}
                {item.reason ? ` · ${item.reason}` : ""}
              </p>
            </li>
          ))}
        </ol>
      )}
    </OverviewCard>
  );
}

function AppealStatsCard({ data, loading, className }: CardProps) {
  const decided = data?.appeals.decidedLast30d ?? {};
  const keys = ["approved", "partial", "rejected", "withdrawn"] as const;
  const total = keys.reduce((sum, key) => sum + (decided[key] ?? 0), 0);
  return (
    <OverviewCard icon={BellRing} tone="violet" title="近 30 天申诉结案" className={className} action={<CardLink href="/platform?tab=appeals">申诉</CardLink>}>
      {loading ? (
        <Skeleton className="h-24 w-full rounded-lg" />
      ) : (
        <div className="flex flex-col gap-3">
          <div className="flex items-baseline justify-between">
            <span className="text-2xl font-semibold tabular-nums">{total}</span>
            <span className="text-[11px] text-muted-foreground">平均 {data?.appeals.avgHandleHours ?? 0} 小时</span>
          </div>
          <Meter
            segments={[
              { value: decided.approved ?? 0, label: "通过", className: "bg-emerald-500" },
              { value: decided.partial ?? 0, label: "部分通过", className: "bg-sky-500" },
              { value: decided.rejected ?? 0, label: "驳回", className: "bg-rose-500" },
              { value: decided.withdrawn ?? 0, label: "撤回", className: "bg-zinc-400" }
            ]}
          />
          <div className="grid grid-cols-4 gap-1 text-center">
            {keys.map((key) => (
              <div key={key}>
                <div className="text-sm font-medium tabular-nums">{decided[key] ?? 0}</div>
                <div className="text-[10px] text-muted-foreground">{APPEAL_META[key].label}</div>
              </div>
            ))}
          </div>
        </div>
      )}
    </OverviewCard>
  );
}

function ScheduleCard({ data, loading, className }: CardProps) {
  const items = data?.schedules ?? [];
  return (
    <OverviewCard icon={CalendarClock} tone="sky" title="待执行计划" className={className} action={<CardLink href="/platform?tab=records">全部</CardLink>}>
      {loading ? (
        <Skeleton className="h-24 w-full rounded-lg" />
      ) : items.length === 0 ? (
        <CardEmpty icon={CalendarClock} title="暂无计划" />
      ) : (
        <ul className="-mx-1 flex flex-col divide-y">
          {items.map((item) => (
            <li key={item.id}>
              <Link href={`/platform/apps/${item.appKey}`} className="flex items-center gap-2 px-1 py-2 hover:bg-muted/30">
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{item.appName}</span>
                  <span className="block text-[11px] text-muted-foreground">
                    {actionLabel(item.input.action)}
                    {item.input.durationSeconds ? ` · ${formatSeconds(item.input.durationSeconds)}` : ""}
                  </span>
                </span>
                <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">{formatDateTimeMinute(item.executeAt)}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </OverviewCard>
  );
}
