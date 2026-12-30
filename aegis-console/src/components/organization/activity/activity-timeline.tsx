"use client";

import { useState } from "react";
import {
  Activity, AppWindow, ArrowDownUp, BadgeCheck, Building2, ChevronDown, Handshake, Landmark, MailPlus, ShieldCheck, Stamp, UserRound, type LucideIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import type { OrgActivityLog } from "@/lib/api/organization";
import { formatClock, formatDate, formatDateTime } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { PersonAvatar } from "../org-kit";
import { useOrgMeta } from "../section-kit";

/** 按动作代码的第一段取图标与底色 */
const DOMAIN: Record<string, { icon: LucideIcon; tone: string }> = {
  org: { icon: Landmark, tone: "bg-violet-500/12 text-violet-700 dark:text-violet-300" },
  dept: { icon: Building2, tone: "bg-sky-500/12 text-sky-700 dark:text-sky-300" },
  member: { icon: UserRound, tone: "bg-emerald-500/12 text-emerald-700 dark:text-emerald-300" },
  invite: { icon: MailPlus, tone: "bg-emerald-500/12 text-emerald-700 dark:text-emerald-300" },
  position: { icon: BadgeCheck, tone: "bg-amber-500/14 text-amber-700 dark:text-amber-300" },
  role: { icon: ShieldCheck, tone: "bg-rose-500/12 text-rose-700 dark:text-rose-300" },
  app: { icon: AppWindow, tone: "bg-sky-500/12 text-sky-700 dark:text-sky-300" },
  collab: { icon: Handshake, tone: "bg-teal-500/12 text-teal-700 dark:text-teal-300" },
  approval: { icon: Stamp, tone: "bg-amber-500/14 text-amber-700 dark:text-amber-300" },
  data: { icon: ArrowDownUp, tone: "bg-muted text-muted-foreground" },
};

export function ActivityTimeline({ items }: { items: OrgActivityLog[] }) {
  const days = new Map<string, OrgActivityLog[]>();
  for (const item of items) {
    const day = formatDate(item.createdAt);
    days.set(day, [...(days.get(day) ?? []), item]);
  }
  return (
    <div className="grid gap-6 p-5">
      {[...days].map(([day, rows]) => (
        <section key={day}>
          <h3 className="mb-3 text-xs font-medium text-muted-foreground tabular-nums">{day}</h3>
          <ol>{rows.map((row, i) => <Row key={row.id} log={row} last={i === rows.length - 1} />)}</ol>
        </section>
      ))}
    </div>
  );
}

function Row({ log, last }: { log: OrgActivityLog; last: boolean }) {
  const { label } = useOrgMeta();
  const [open, setOpen] = useState(false);
  const { icon: Icon, tone } = DOMAIN[log.action.split(".")[0] ?? ""] ?? { icon: Activity, tone: "bg-muted text-muted-foreground" };
  const detail = Object.entries(log.detail ?? {}).filter(([, value]) => value !== null && value !== undefined && value !== "");
  const detailId = `activity-${log.id}`;
  return (
    <li className="relative flex gap-3 pb-5 last:pb-0">
      {last ? null : <span aria-hidden className="absolute top-8 bottom-1 left-[13px] w-px bg-border" />}
      <span className={cn("grid size-7 shrink-0 place-items-center rounded-full", tone)}><Icon className="size-3.5" /></span>
      <div className="grid min-w-0 flex-1 gap-1.5 pt-1">
        <div className="flex items-start gap-3">
          <p className="min-w-0 flex-1 text-sm break-words">{log.summary || label("activityActions", log.action)}</p>
          <time dateTime={log.createdAt} title={formatDateTime(log.createdAt)} className="shrink-0 text-xs leading-5 text-muted-foreground tabular-nums">
            {formatClock(log.createdAt)}
          </time>
        </div>
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            {log.actorId ? <PersonAvatar size="xs" name={log.actorName || String(log.actorId)} avatar={log.actorAvatar} /> : null}
            {log.actorId ? log.actorName || `#${log.actorId}` : "系统"}
          </span>
          <Badge variant="outline" size="sm">{label("activityActions", log.action)}</Badge>
          {detail.length > 0 ? (
            <button
              type="button"
              aria-expanded={open}
              aria-controls={detailId}
              onClick={() => setOpen(!open)}
              className="inline-flex items-center gap-0.5 rounded px-1 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
            >
              详情
              <ChevronDown className={cn("size-3 transition-transform motion-reduce:transition-none", open && "rotate-180")} />
            </button>
          ) : null}
        </div>
        {open ? (
          <dl id={detailId} className="grid gap-x-4 gap-y-1.5 rounded-xl bg-muted px-3 py-2.5 text-xs sm:grid-cols-[auto_minmax(0,1fr)]">
            {detail.map(([key, value]) => (
              <div key={key} className="grid sm:col-span-2 sm:grid-cols-subgrid">
                <dt className="font-mono text-muted-foreground">{key}</dt>
                <dd className="font-mono break-all whitespace-pre-wrap">{typeof value === "object" ? JSON.stringify(value, null, 2) : String(value)}</dd>
              </div>
            ))}
          </dl>
        ) : null}
      </div>
    </li>
  );
}
