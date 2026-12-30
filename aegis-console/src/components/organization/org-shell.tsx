"use client";

import { useState, type ReactNode } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Archive, Building2, CalendarClock, ChevronRight, CirclePause, Lock, RotateCcw, SearchX, TriangleAlert } from "lucide-react";

import { AutoSkeleton } from "@/components/ui/auto-skeleton";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/client";
import type { Organization } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { OrgProvider, useOrg } from "@/lib/org-context";
import { useOrganizationQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { expiresWithin, placeholderOrg } from "./directory/directory-params";
import { UsageText } from "./directory/usage-bar";
import { OrgActionHost, type OrgAction } from "./lifecycle/org-dialogs";
import { OrgRowMenu } from "./lifecycle/org-row-menu";
import { CodeChip, EmptyState, OrgLogo, OrgStatusBadge, RoleBadge } from "./org-kit-base";
import { OrgSectionNav } from "./org-section-nav";
import { ORG_SECTIONS, orgHref } from "./org-sections";
import { OrgSwitcher, useOrgSectionKey } from "./org-switcher";
import { Panel, useOrgMeta } from "./section-kit";

/** 组织详情外壳：取详情、提供 OrgProvider，其下是标识、状态条与分区导航 */
export function OrgShell({ orgId, children }: { orgId: string; children: ReactNode }) {
  const query = useOrganizationQuery(orgId);
  const { data, error } = query;

  // 已经打开的组织被删除或自己被移出时，重取会报错；此时不再展示旧内容
  const gone = error instanceof ApiError && (error.status === 403 || error.status === 404);
  if (gone || (error && !data)) {
    const denied = error instanceof ApiError && error.status === 403;
    return (
      <div className="page-stack">
        <Panel>
          <EmptyState
            icon={denied ? Lock : gone ? SearchX : TriangleAlert}
            title={denied ? "无权查看此组织" : gone ? "组织不存在" : error.message || "加载失败"}
            action={
              <>
                {gone ? null : (
                  <Button size="sm" onClick={() => void query.refetch()}>
                    <RotateCcw />
                    重试
                  </Button>
                )}
                <Button asChild size="sm" variant="outline">
                  <Link href="/organization">全部组织</Link>
                </Button>
              </>
            }
          />
        </Panel>
      </div>
    );
  }
  if (!data) return <ShellSkeleton />;

  return (
    <OrgProvider org={data.organization} access={data.access}>
      <div className="page-stack">
        <OrgHeader now={query.dataUpdatedAt} />
        <OrgSectionNav />
        <SectionGate>{children}</SectionGate>
      </div>
    </OrgProvider>
  );
}

function SectionGate({ children }: { children: ReactNode }) {
  const { can } = useOrg();
  const key = useOrgSectionKey();
  const section = ORG_SECTIONS.find((s) => s.key === key);
  if (section?.permission && !can(section.permission)) {
    return (
      <Panel>
        <EmptyState icon={Lock} title={`无权查看${section.title}`} />
      </Panel>
    );
  }
  return children;
}

function OrgHeader({ now }: { now: number }) {
  const { org, can, canPlatform } = useOrg();
  const router = useRouter();
  const [action, setAction] = useState<OrgAction | null>(null);
  // 组织内的权限不含配额；归档后组织侧的写入口全部收起
  const allow = (permission: string) =>
    permission === "org:quota" || org.effectiveStatus === "archived" ? canPlatform(permission) : can(permission);
  return (
    <>
      <Identity
        org={org}
        name={<OrgSwitcher />}
        menu={<OrgRowMenu org={org} can={allow} onAction={setAction} showOpen={false} />}
      />
      <StatusStrip now={now} onAction={setAction} />
      <OrgActionHost
        action={action}
        onClose={() => setAction(null)}
        onDone={(done) => {
          if (done.kind === "delete") router.replace("/organization");
        }}
      />
    </>
  );
}

function Identity({ org, name, menu }: { org: Organization; name: ReactNode; menu?: ReactNode }) {
  const { label } = useOrgMeta();
  return (
    <header className="grid gap-3">
      <nav aria-label="上级组织" className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
        <Link href="/organization" className="inline-flex shrink-0 items-center gap-1 rounded outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50">
          <Building2 className="size-3.5" />
          组织
        </Link>
        {org.parentId ? (
          <>
            <ChevronRight className="size-3 shrink-0" />
            <Link href={orgHref(org.parentId)} className="truncate rounded outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50">
              {org.parentName || "上级组织"}
            </Link>
          </>
        ) : null}
        <ChevronRight className="size-3 shrink-0" />
        <span aria-current="page" className="truncate text-foreground">{org.name}</span>
      </nav>
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-3">
        <div className="flex min-w-0 flex-1 basis-72 items-center gap-3.5">
          <OrgLogo name={org.name} logoURL={org.logoURL} size="lg" className={cn(org.effectiveStatus !== "active" && "opacity-60 grayscale")} />
          <div className="grid min-w-0 gap-1.5">
            <h1 className="flex min-w-0">{name}</h1>
            <div className="flex flex-wrap items-center gap-1.5">
              <OrgStatusBadge status={org.effectiveStatus} />
              {org.viewerRole ? <RoleBadge role={org.viewerRole} /> : null}
              {org.kind ? <span className="text-xs text-muted-foreground">{label("orgKinds", org.kind)}</span> : null}
              <CodeChip code={org.code} />
            </div>
          </div>
        </div>
        <dl className="flex items-center gap-6">
          <Figure label="成员" used={org.stats.memberCount} limit={org.quota.memberLimit} />
          <Figure label="部门" used={org.stats.deptCount} limit={org.quota.deptLimit} />
          <Figure label="应用" used={org.stats.appCount} limit={org.quota.appLimit} />
        </dl>
        {menu}
      </div>
    </header>
  );
}

function Figure({ label, used, limit }: { label: string; used: number; limit: number }) {
  return (
    <div className="grid gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-base font-semibold"><UsageText used={used} limit={limit} /></dd>
    </div>
  );
}

const STRIP = {
  suspended: { icon: CirclePause, text: "组织已停用", tone: "border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200" },
  expired: { icon: CalendarClock, text: "组织已到期", tone: "border-red-500/40 bg-red-500/10 text-red-800 dark:text-red-200" },
  archived: { icon: Archive, text: "组织已归档", tone: "border-border bg-muted text-foreground" },
  expiring: { icon: CalendarClock, text: "即将到期", tone: "border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200" },
};

function StatusStrip({ now, onAction }: { now: number; onAction: (action: OrgAction) => void }) {
  const { org, can, canPlatform } = useOrg();
  const state = org.effectiveStatus !== "active" ? org.effectiveStatus : expiresWithin(org, now) ? "expiring" : null;
  if (!state) return null;
  const { icon: Icon, text, tone } = STRIP[state];
  const expiry = state === "expired" || state === "expiring";
  const detail = expiry ? formatDate(org.expiresAt) : org.statusReason;
  // 归档只有平台侧能恢复，停用由有状态权限的人恢复
  const canRestore = state === "archived" ? canPlatform("org:status:write") : can("org:status:write");
  return (
    <div role="status" className={cn("flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border px-4 py-2 text-sm", tone)}>
      <Icon className="size-4 shrink-0" />
      <span className="font-medium">{text}</span>
      {detail ? <span className="min-w-0 break-words opacity-80">{detail}</span> : null}
      {expiry && canPlatform("org:quota") ? (
        <Button size="xs" variant="outline" className="ml-auto text-foreground" onClick={() => onAction({ kind: "quota", org })}>续期</Button>
      ) : null}
      {!expiry && canRestore ? (
        <Button size="xs" variant="outline" className="ml-auto text-foreground" onClick={() => onAction({ kind: "status", status: "active", orgs: [org] })}>
          恢复
        </Button>
      ) : null}
    </div>
  );
}

function ShellSkeleton() {
  const org = placeholderOrg(0);
  return (
    <AutoSkeleton loading>
      <div className="page-stack">
        <Identity org={org} name={<span className="text-xl font-semibold">{org.name}</span>} />
        <div className="flex gap-6 border-b pb-3 text-sm">
          {ORG_SECTIONS.slice(0, 6).map((s) => <span key={s.key}>{s.title}</span>)}
        </div>
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="grid gap-2 rounded-2xl border bg-card p-4">
              <span className="text-xs">指标</span>
              <span className="text-2xl font-semibold">1,024</span>
            </div>
          ))}
        </div>
        <div className="h-72 rounded-2xl border bg-card p-4 text-sm">近期情况</div>
      </div>
    </AutoSkeleton>
  );
}
