"use client";

import Link from "next/link";
import {
  ArrowRight, Building2, CalendarClock, CircleCheck, FolderTree, Gauge, MailQuestion, Plus, Stamp, UserRoundX, UserSearch, type LucideIcon,
} from "lucide-react";
import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import type { OrgActivityLog, OrgOverview, OrgOverviewStats } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { useOrg } from "@/lib/org-context";
import { useOrgOverviewQuery, useOrgSummaryQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { CreateOrgDialog } from "../directory/create-org-dialog";
import { expiresWithin, placeholderOrg } from "../directory/directory-params";
import { UsageBar } from "../directory/usage-bar";
import { EmptyState, OrgLogo, OrgStatusBadge, PersonAvatar, SectionCard } from "../org-kit-base";
import { orgHref } from "../org-sections";
import { Loadable, LoadError, placeholders, TimeText, useOrgMeta } from "../section-kit";
import { JoinTrend, RoleBreakdown, TopDepartments } from "./overview-charts";

const fmt = (n: number) => n.toLocaleString("zh-CN");

export function OrgOverviewView() {
  const { orgId, can, writable } = useOrg();
  const query = useOrgOverviewQuery(orgId);
  const { data: summary } = useOrgSummaryQuery();
  const [creating, setCreating] = useState(false);
  if (query.isError && !query.data) return <LoadError error={query.error} onRetry={() => void query.refetch()} />;
  const loading = !query.data;
  const data = query.data ?? PLACEHOLDER;
  const canCreateChild = writable && (can("org:suborg:write") || Boolean(summary?.platformPermissions.includes("org:suborg:write")));

  return (
    <>
      <Loadable loading={loading}>
        <div className="flex flex-col gap-4">
          <Metrics stats={data.stats} />
          <div className="grid gap-4 xl:grid-cols-3">
            <TodoCard data={data} now={query.dataUpdatedAt} />
            <SectionCard title="近 12 周加入" className="xl:col-span-2">
              <JoinTrend trend={data.joinTrend} loading={loading} />
            </SectionCard>
          </div>
          <div className="grid gap-4 lg:grid-cols-2">
            <SectionCard title="角色构成">
              <RoleBreakdown breakdown={data.roleBreakdown} />
            </SectionCard>
            <SectionCard title="人数最多的部门">
              <TopDepartments items={data.topDepartments} />
            </SectionCard>
            <SectionCard
              title="下级组织"
              actions={canCreateChild ? (
                <Button size="xs" variant="outline" onClick={() => setCreating(true)}>
                  <Plus />
                  新建
                </Button>
              ) : undefined}
            >
              <ChildOrgs items={data.children} />
            </SectionCard>
            <SectionCard title="最近操作" actions={can("org:activity:read") ? <MoreLink href={orgHref(orgId, "activity")} /> : undefined}>
              <RecentActivity items={data.recentActivity} />
            </SectionCard>
          </div>
        </div>
      </Loadable>
      {creating ? <CreateOrgDialog parentId={orgId} onClose={() => setCreating(false)} /> : null}
    </>
  );
}

function MoreLink({ href }: { href: string }) {
  return (
    <Button asChild size="xs" variant="ghost" className="text-muted-foreground">
      <Link href={href}>
        全部
        <ArrowRight />
      </Link>
    </Button>
  );
}

function Metrics({ stats }: { stats: OrgOverviewStats }) {
  const { org, orgId, can } = useOrg();
  const { quota } = org;
  const link = (section: string, permission: string) => (can(permission) ? orgHref(orgId, section) : undefined);
  return (
    <div className="grid grid-cols-2 gap-px overflow-hidden rounded-2xl border bg-border lg:grid-cols-4">
      <Metric label="成员" value={stats.memberTotal} limit={quota.memberLimit} href={link("members", "org:member:read")}>
        在职 {fmt(stats.memberActive)} · 停用 {fmt(stats.memberSuspended)} · 近 30 天加入 {fmt(stats.memberJoined30d)}
      </Metric>
      <Metric label="部门" value={stats.deptTotal} limit={quota.deptLimit} href={link("structure", "org:dept:read")}>
        {stats.deptMaxDepth} 层
      </Metric>
      <Metric label="应用" value={stats.appTotal} limit={quota.appLimit} href={link("apps", "org:app:read")} />
      <div className="grid grid-cols-3 bg-card">
        <MiniMetric label="岗位" value={stats.positionTotal} href={link("positions", "org:position:read")} />
        <MiniMetric label="角色" value={stats.roleTotal} href={link("roles", "org:role:read")} />
        <MiniMetric label="下级" value={stats.childOrgs} />
      </div>
    </div>
  );
}

const TILE = "flex min-w-0 flex-col bg-card p-4 outline-none";
const TILE_LINK = "transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset";

function Metric({ label, value, limit, href, children }: {
  label: string;
  value: number;
  limit: number;
  href?: string;
  children?: ReactNode;
}) {
  const body = (
    <>
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="mt-1 text-2xl font-semibold tracking-tight tabular-nums">
        {fmt(value)}
        {limit > 0 ? <span className="text-sm font-normal text-muted-foreground"> / {fmt(limit)}</span> : null}
      </span>
      {children ? <span className="mt-1 text-xs text-muted-foreground tabular-nums">{children}</span> : null}
      <UsageBar used={value} limit={limit} className="mt-2.5" />
    </>
  );
  return href ? <Link href={href} className={cn(TILE, TILE_LINK)}>{body}</Link> : <div className={TILE}>{body}</div>;
}

function MiniMetric({ label, value, href }: { label: string; value: number; href?: string }) {
  const body = (
    <>
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="mt-1 text-2xl font-semibold tracking-tight tabular-nums">{fmt(value)}</span>
    </>
  );
  return href ? <Link href={href} className={cn(TILE, TILE_LINK)}>{body}</Link> : <div className={TILE}>{body}</div>;
}

// ── 需要处理 ──

type Todo = { key: string; icon: LucideIcon; label: string; value: string; href?: string; urgent?: boolean };

const QUOTAS = [
  { key: "memberLimit", label: "成员配额", used: (s: OrgOverviewStats) => s.memberTotal },
  { key: "deptLimit", label: "部门配额", used: (s: OrgOverviewStats) => s.deptTotal },
  { key: "appLimit", label: "应用配额", used: (s: OrgOverviewStats) => s.appTotal },
] as const;

function TodoCard({ data, now }: { data: OrgOverview; now: number }) {
  const { org, orgId, can, canPlatform } = useOrg();
  const { stats } = data;
  const link = (permission: string, target: string) => (can(permission) ? orgHref(orgId, target) : undefined);
  const quotaLink = canPlatform("org:quota") ? orgHref(orgId, "settings?section=quota") : undefined;
  const todos: Todo[] = [];
  if (stats.pendingApprovals > 0) {
    todos.push({ key: "approval", icon: Stamp, label: "待审批", value: fmt(stats.pendingApprovals), href: link("org:approval:read", "approvals?tab=records&status=pending"), urgent: true });
  }
  if (org.effectiveStatus === "expired" || expiresWithin(org, now)) {
    todos.push({
      key: "expire", icon: CalendarClock, label: org.effectiveStatus === "expired" ? "已到期" : "即将到期",
      value: formatDate(org.expiresAt), href: quotaLink, urgent: true,
    });
  }
  for (const quota of QUOTAS) {
    const limit = org.quota[quota.key];
    const used = quota.used(stats);
    if (limit > 0 && used >= limit * 0.9) {
      todos.push({ key: quota.key, icon: Gauge, label: `${quota.label}${used >= limit ? "已满" : "将满"}`, value: `${fmt(used)} / ${fmt(limit)}`, href: quotaLink, urgent: used >= limit });
    }
  }
  if (stats.deptNoLeader > 0) {
    todos.push({ key: "leader", icon: UserSearch, label: "无负责人的部门", value: fmt(stats.deptNoLeader), href: link("org:dept:read", "structure?filter=no-leader") });
  }
  if (stats.unassignedMembers > 0) {
    todos.push({ key: "unassigned", icon: UserRoundX, label: "未分配部门的成员", value: fmt(stats.unassignedMembers), href: link("org:member:read", "members?unassigned=true") });
  }
  if (stats.pendingInvites > 0) {
    todos.push({ key: "invite", icon: MailQuestion, label: "待接受的邀请", value: fmt(stats.pendingInvites), href: link("org:member:read", "members?tab=invitations") });
  }
  return (
    <SectionCard title="需要处理">
      {todos.length === 0 ? (
        <EmptyState icon={CircleCheck} title="暂无待处理事项" />
      ) : (
        <ul className="-mx-2 grid gap-0.5">
          {todos.map((todo) => <li key={todo.key}><TodoRow todo={todo} /></li>)}
        </ul>
      )}
    </SectionCard>
  );
}

function TodoRow({ todo: { icon: Icon, label, value, href, urgent } }: { todo: Todo }) {
  const body = (
    <>
      <span className={cn("grid size-8 shrink-0 place-items-center rounded-lg", urgent ? "bg-red-500/10 text-red-600 dark:text-red-400" : "bg-amber-500/12 text-amber-700 dark:text-amber-400")}>
        <Icon className="size-4" />
      </span>
      <span className="min-w-0 flex-1 truncate">{label}</span>
      <span className="font-semibold tabular-nums">{value}</span>
      {href ? <ArrowRight className="size-3.5 text-muted-foreground" /> : null}
    </>
  );
  const className = "flex h-12 items-center gap-3 rounded-xl px-2 text-sm";
  return href ? (
    <Link href={href} className={cn(className, "transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50")}>{body}</Link>
  ) : <div className={className}>{body}</div>;
}

// ── 列表 ──

function ChildOrgs({ items }: { items: OrgOverview["children"] }) {
  const { label } = useOrgMeta();
  if (items.length === 0) return <EmptyState icon={Building2} title="暂无下级组织" />;
  return (
    <ul className="-mx-2 grid max-h-80 gap-0.5 overflow-y-auto">
      {items.map((child) => (
        <li key={child.id}>
          <Link href={orgHref(child.id)} className="flex h-12 items-center gap-3 rounded-xl px-2 text-sm transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset">
            <OrgLogo name={child.name} size="sm" />
            <span className="min-w-0 truncate font-medium">{child.name}</span>
            <span className="shrink-0 text-xs text-muted-foreground">{child.kind ? label("orgKinds", child.kind) : null}</span>
            {child.status !== "active" ? <OrgStatusBadge status={child.status} /> : null}
            <span className="ml-auto shrink-0 text-xs text-muted-foreground tabular-nums">{fmt(child.memberCount)} 人</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

function RecentActivity({ items }: { items: OrgActivityLog[] }) {
  const { label } = useOrgMeta();
  if (items.length === 0) return <EmptyState icon={FolderTree} title="暂无操作" />;
  return (
    <ul className="grid max-h-80 gap-3 overflow-y-auto">
      {items.map((log) => (
        <li key={log.id} className="flex items-start gap-2.5 text-sm">
          <PersonAvatar name={log.actorName || "系统"} avatar={log.actorAvatar} size="sm" />
          <div className="grid min-w-0 flex-1 gap-0.5">
            <span className="break-words">{log.summary || label("activityActions", log.action)}</span>
            <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <span className="truncate">{log.actorName || "系统"}</span>
              <TimeText value={log.createdAt} />
            </span>
          </div>
        </li>
      ))}
    </ul>
  );
}

const PLACEHOLDER: OrgOverview = {
  organization: placeholderOrg(0),
  stats: {
    memberTotal: 128, memberActive: 120, memberSuspended: 8, memberJoined30d: 6, deptTotal: 24, deptMaxDepth: 3, deptNoLeader: 2,
    positionTotal: 9, roleTotal: 3, appTotal: 4, pendingInvites: 1, pendingApprovals: 1, unassignedMembers: 2, childOrgs: 2,
  },
  roleBreakdown: { owner: 1, admin: 4, member: 120 },
  topDepartments: placeholders(5, (i) => ({ id: `d${i}`, name: "部门名称", memberCount: 40 - i * 6 })),
  joinTrend: [],
  children: placeholders(3, (i) => ({ id: `c${i}`, name: "下级组织名称", code: "", kind: "", status: "active", memberCount: 12 })),
  recentActivity: placeholders(4, (i) => ({ id: `a${i}`, orgId: "", action: "", summary: "更新了组织资料占位", actorName: "操作人", createdAt: "2026-01-01T00:00:00Z" })),
};
