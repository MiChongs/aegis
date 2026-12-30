"use client";

import Link from "next/link";
import { BarChart3, FolderTree, UsersRound } from "lucide-react";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";

import { colorShares, SERIES_COLORS, SWATCH, swatchStyle } from "@/components/storage/storage-kit";
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart";
import { Skeleton } from "@/components/ui/skeleton";
import type { DeptRef, OrgOverview } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { cn } from "@/lib/utils";
import { EmptyState } from "../org-kit-base";
import { orgHref } from "../org-sections";
import { useOrgMeta } from "../section-kit";

const TREND_CONFIG = { count: { label: "加入", theme: SERIES_COLORS[0] } } satisfies ChartConfig;

/** 周标签只留月日；后端给的可能是日期，也可能是 ISO 周号，认不出就原样显示 */
function weekLabel(week: string) {
  const matched = /^\d{4}-(\d{2})-(\d{2})/.exec(week);
  return matched ? `${Number(matched[1])}/${Number(matched[2])}` : week;
}

export function JoinTrend({ trend, loading }: { trend: OrgOverview["joinTrend"]; loading: boolean }) {
  if (loading) return <Skeleton className="h-56 rounded-xl" />;
  const total = trend.reduce((sum, t) => sum + t.count, 0);
  if (total === 0) return <EmptyState icon={BarChart3} title="暂无加入记录" />;
  return (
    <ChartContainer config={TREND_CONFIG} className="aspect-auto h-56 w-full">
      <BarChart accessibilityLayer data={trend.map((t) => ({ ...t, label: weekLabel(t.week) }))} margin={{ left: 0, right: 4, top: 8 }}>
        <CartesianGrid vertical={false} strokeDasharray="3 3" />
        <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={11} minTickGap={12} />
        <YAxis allowDecimals={false} tickLine={false} axisLine={false} fontSize={11} width={32} />
        <ChartTooltip cursor={{ fill: "var(--muted)" }} content={<ChartTooltipContent />} />
        <Bar dataKey="count" fill="var(--color-count)" radius={[4, 4, 0, 0]} maxBarSize={36} />
      </BarChart>
    </ChartContainer>
  );
}

export function RoleBreakdown({ breakdown }: { breakdown: Record<string, number> }) {
  const { orgId, can } = useOrg();
  const { meta, roleName } = useOrgMeta();
  // 按元数据里的角色级别排，未知的放最后
  const order = new Map(meta?.builtinRoles.map((r, i) => [r.key, i]));
  const rows = Object.entries(breakdown).sort(([a], [b]) => (order.get(a) ?? 99) - (order.get(b) ?? 99));
  const total = rows.reduce((sum, [, n]) => sum + n, 0);
  if (total === 0) return <EmptyState icon={UsersRound} title="暂无成员" />;
  const shares = new Map(colorShares(rows.map(([, n], id) => ({ id, name: "", size: n, count: n }))).map((s) => [s.id, s.color]));
  return (
    <div className="grid gap-4">
      <div className="flex h-3 gap-0.5 overflow-hidden rounded-full" aria-hidden>
        {rows.map(([key, n], id) =>
          n > 0 ? <span key={key} className={cn("min-w-1", SWATCH)} style={{ ...swatchStyle(shares.get(id) ?? OTHER), flexGrow: n }} /> : null,
        )}
      </div>
      <ul className="-mx-2 grid gap-0.5">
        {rows.map(([key, n], id) => {
          const body = (
            <>
              <span aria-hidden className={cn("size-2.5 shrink-0 rounded-[3px]", SWATCH)} style={swatchStyle(shares.get(id) ?? OTHER)} />
              <span className="min-w-0 flex-1 truncate">{roleName(key)}</span>
              <span className="font-medium tabular-nums">{n.toLocaleString("zh-CN")}</span>
              <span className="w-12 text-right text-xs text-muted-foreground tabular-nums">{((n / total) * 100).toFixed(1)}%</span>
            </>
          );
          return (
            <li key={key}>
              {can("org:member:read") ? (
                <Link href={orgHref(orgId, `members?orgRole=${encodeURIComponent(key)}`)} className="flex h-9 items-center gap-2.5 rounded-lg px-2 text-sm outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50">
                  {body}
                </Link>
              ) : <div className="flex h-9 items-center gap-2.5 px-2 text-sm">{body}</div>}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

const OTHER = { light: "#a1a1aa", dark: "#71717a" };

export function TopDepartments({ items }: { items: DeptRef[] }) {
  const { orgId, can } = useOrg();
  if (items.length === 0) return <EmptyState icon={FolderTree} title="暂无部门" />;
  const max = Math.max(1, ...items.map((d) => d.memberCount ?? 0));
  return (
    <ul className="-mx-2 grid gap-0.5">
      {items.map((dept) => {
        const count = dept.memberCount ?? 0;
        const body = (
          <>
            <span className="flex items-baseline justify-between gap-3 text-sm">
              <span className="truncate" title={dept.fullName || dept.name}>{dept.name}</span>
              <span className="font-medium tabular-nums">{count.toLocaleString("zh-CN")}</span>
            </span>
            <span className="h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
              <span className={cn("block h-full rounded-full", SWATCH)} style={{ ...swatchStyle(SERIES_COLORS[0]), width: `${(count / max) * 100}%` }} />
            </span>
          </>
        );
        return (
          <li key={dept.id}>
            {can("org:dept:read") ? (
              <Link href={orgHref(orgId, `structure?dept=${dept.id}`)} className="grid gap-1.5 rounded-lg px-2 py-1.5 outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50">
                {body}
              </Link>
            ) : <div className="grid gap-1.5 px-2 py-1.5">{body}</div>}
          </li>
        );
      })}
    </ul>
  );
}
