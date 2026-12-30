"use client";

import type { ReactNode } from "react";

import type { OrgSummary } from "@/lib/api/organization";
import { cn } from "@/lib/utils";
import type { DirectoryParams, SetDirectoryParams } from "./directory-params";

const fmt = (n: number) => n.toLocaleString("zh-CN");

const ZERO: OrgSummary = {
  allOrganizations: false, canCreateRoot: false, platformPermissions: [], total: 0, active: 0, suspended: 0, archived: 0,
  expired: 0, expiringSoon: 0, members: 0, departments: 0, apps: 0, nearQuota: 0, myPendingApprovals: 0, myPendingInvitations: 0,
};

const STATUS_TILES: { status: string; label: string; key: keyof OrgSummary; dot: string }[] = [
  { status: "active", label: "正常", key: "active", dot: "bg-emerald-500" },
  { status: "suspended", label: "停用", key: "suspended", dot: "bg-amber-500" },
  { status: "expiring", label: "即将到期", key: "expiringSoon", dot: "bg-orange-500" },
  { status: "near_quota", label: "配额将满", key: "nearQuota", dot: "bg-yellow-500" },
  { status: "expired", label: "已到期", key: "expired", dot: "bg-red-500" },
  { status: "archived", label: "归档", key: "archived", dot: "bg-zinc-400" },
];

/** 跨组织统计。左半可点成状态筛选，右半是规模 */
export function DirectorySummary({ summary = ZERO, params, setParams }: {
  summary?: OrgSummary;
  params: DirectoryParams;
  setParams: SetDirectoryParams;
}) {
  const pick = (status: string) => void setParams({ status: params.status === status ? null : status, page: null });
  return (
    <section aria-label="统计" className="grid gap-3 xl:grid-cols-[minmax(0,1fr)_auto]">
      <div className="grid grid-cols-3 overflow-hidden rounded-2xl border bg-card sm:grid-cols-4 lg:grid-cols-7">
        <FilterTile label="全部" value={summary.total} active={!params.status} onClick={() => void setParams({ status: null, page: null })} />
        {STATUS_TILES.map((tile) => (
          <FilterTile
            key={tile.status}
            label={tile.label}
            value={summary[tile.key] as number}
            dot={tile.dot}
            active={params.status === tile.status}
            onClick={() => pick(tile.status)}
          />
        ))}
      </div>
      <dl className="grid grid-cols-3 rounded-2xl border bg-card xl:min-w-[17rem]">
        <Scale label="成员">{fmt(summary.members)}</Scale>
        <Scale label="部门">{fmt(summary.departments)}</Scale>
        <Scale label="应用">{fmt(summary.apps)}</Scale>
      </dl>
    </section>
  );
}

function FilterTile({ label, value, dot, active, onClick }: {
  label: string;
  value: number;
  dot?: string;
  active: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        "relative grid gap-1 px-4 py-3 text-left transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset",
        active && "after:absolute after:inset-x-4 after:bottom-0 after:h-0.5 after:rounded-full after:bg-foreground",
      )}
    >
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
        {dot ? <span aria-hidden className={cn("size-1.5 rounded-full", dot)} /> : null}
        {label}
      </span>
      <span className={cn("text-xl font-semibold tracking-tight tabular-nums", !active && value === 0 && "text-muted-foreground")}>{fmt(value)}</span>
    </button>
  );
}

function Scale({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid content-start gap-1 px-4 py-3">
      <dt className="truncate text-xs text-muted-foreground">{label}</dt>
      <dd className="text-xl font-semibold tracking-tight tabular-nums">{children}</dd>
    </div>
  );
}
