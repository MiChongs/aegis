"use client";

import Link from "next/link";
import { AppWindow, Building, CalendarClock, CornerDownRight, Network, UsersRound, type LucideIcon } from "lucide-react";

import type { Organization } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import type { OrgAction } from "../lifecycle/org-dialogs";
import { OrgRowMenu } from "../lifecycle/org-row-menu";
import { CodeChip, OrgLogo, OrgStatusBadge, PersonAvatar, RoleBadge } from "../org-kit-base";
import { orgHref } from "../org-sections";
import { useOrgMeta } from "../section-kit";
import { expiresWithin } from "./directory-params";
import { UsageBar, UsageText } from "./usage-bar";

export type DirectoryViewProps = {
  items: Organization[];
  now: number;
  canOn: (org: Organization, permission: string) => boolean;
  onAction: (action: OrgAction) => void;
};

export function DirectoryCards({ items, now, canOn, onAction }: DirectoryViewProps) {
  return (
    <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
      {items.map((org) => (
        <li key={org.id} className="min-w-0">
          <OrgCard org={org} now={now} can={(p) => canOn(org, p)} onAction={onAction} />
        </li>
      ))}
    </ul>
  );
}

function OrgCard({ org, now, can, onAction }: {
  org: Organization;
  now: number;
  can: (permission: string) => boolean;
  onAction: (action: OrgAction) => void;
}) {
  const { label } = useOrgMeta();
  const inactive = org.effectiveStatus !== "active";
  const owner = org.ownerName || org.ownerAccount;
  return (
    <article className="relative flex h-full min-w-0 flex-col rounded-2xl border bg-card transition-colors has-[a.card-link:hover]:border-foreground/25 has-[a.card-link:focus-visible]:ring-2 has-[a.card-link:focus-visible]:ring-ring/50">
      <div className="flex items-start gap-3 p-4 pb-3">
        <OrgLogo name={org.name} logoURL={org.logoURL} className={cn(inactive && "opacity-50 grayscale")} />
        <div className="grid min-w-0 flex-1 gap-1">
          <Link href={orgHref(org.id)} className="card-link truncate text-sm font-semibold outline-none after:absolute after:inset-0 after:rounded-2xl">
            {org.name}
          </Link>
          <div className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
            {org.kind ? <span className="shrink-0">{label("orgKinds", org.kind)}</span> : null}
            <span className="relative z-10 min-w-0"><CodeChip code={org.code} /></span>
          </div>
        </div>
        <OrgRowMenu org={org} can={can} onAction={onAction} className="relative z-10 -mt-1 -mr-1.5" />
      </div>

      <div className="flex min-h-6 flex-wrap items-center gap-1.5 px-4">
        {inactive ? <OrgStatusBadge status={org.effectiveStatus} /> : null}
        {org.viewerRole ? <RoleBadge role={org.viewerRole} /> : null}
        {org.parentName ? (
          <span className="inline-flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
            <CornerDownRight className="size-3 shrink-0" />
            <span className="truncate">{org.parentName}</span>
          </span>
        ) : null}
      </div>

      <div className="mt-3 grid gap-2 px-4">
        <div className="flex items-baseline justify-between text-xs">
          <span className="inline-flex items-center gap-1.5 text-muted-foreground">
            <UsersRound className="size-3.5" />
            成员
          </span>
          <span className="text-sm font-medium"><UsageText used={org.stats.memberCount} limit={org.quota.memberLimit} /></span>
        </div>
        <UsageBar used={org.stats.memberCount} limit={org.quota.memberLimit} />
        <div className="flex items-center gap-4 text-xs text-muted-foreground">
          <Count icon={Network} label="部门" value={org.stats.deptCount} />
          <Count icon={AppWindow} label="应用" value={org.stats.appCount} />
          {org.stats.childCount > 0 ? <Count icon={Building} label="下级" value={org.stats.childCount} /> : null}
        </div>
      </div>

      <footer className="mt-auto flex items-center gap-2 px-4 pt-4 pb-3.5 text-xs">
        {owner ? (
          <span className="flex min-w-0 items-center gap-1.5">
            <PersonAvatar name={owner} avatar={org.ownerAvatar} size="xs" />
            <span className="truncate">{owner}</span>
          </span>
        ) : (
          <span className="text-muted-foreground">无所有者</span>
        )}
        {org.expiresAt ? (
          <span
            className={cn(
              "ml-auto inline-flex shrink-0 items-center gap-1 tabular-nums",
              org.effectiveStatus === "expired"
                ? "text-red-600 dark:text-red-400"
                : expiresWithin(org, now) ? "text-amber-600 dark:text-amber-400" : "text-muted-foreground",
            )}
          >
            <CalendarClock className="size-3.5" />
            {formatDate(org.expiresAt)}
          </span>
        ) : null}
      </footer>
    </article>
  );
}

function Count({ icon: Icon, label, value }: { icon: LucideIcon; label: string; value: number }) {
  return (
    <span className="inline-flex items-center gap-1">
      <Icon className="size-3.5" />
      {label}
      <span className="font-medium text-foreground tabular-nums">{value}</span>
    </span>
  );
}
