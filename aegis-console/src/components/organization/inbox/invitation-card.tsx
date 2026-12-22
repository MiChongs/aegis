"use client";

import type { ReactNode } from "react";
import Link from "next/link";
import { ArrowRight, Building2 } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import type { OrgInvitation, OrgInvitationStatus } from "@/lib/api/organization";
import { OrgLogo, PersonAvatar, RoleBadge } from "../org-kit";
import { TimeText, useOrgMeta } from "../section-kit";

const VARIANT: Record<OrgInvitationStatus, "info" | "success" | "danger" | "outline"> = {
  pending: "info", accepted: "success", rejected: "danger", expired: "outline", cancelled: "outline",
};

/** 一条邀请。org：组织内的记录；received / sent：收件箱里我收到与我发出的 */
export function InvitationCard({ invitation: inv, perspective, actions }: {
  invitation: OrgInvitation;
  perspective: "org" | "received" | "sent";
  actions?: ReactNode;
}) {
  const { label } = useOrgMeta();
  const received = perspective === "received";
  const invitee = inv.inviteeName || inv.inviteeAccount;
  return (
    <li className="flex flex-wrap items-start gap-x-4 gap-y-3 px-4 py-3.5">
      {received ? <OrgLogo name={inv.orgName} logoURL="" size="md" /> : <PersonAvatar name={invitee} avatar={inv.inviteeAvatar} size="md" />}
      <div className="grid min-w-0 flex-1 basis-60 gap-1.5">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <span className="truncate text-sm font-medium">{received ? inv.orgName : invitee}</span>
          {perspective === "org" && inv.inviteeAccount !== invitee ? (
            <span className="truncate text-xs text-muted-foreground">{inv.inviteeAccount}</span>
          ) : null}
          <Badge variant={VARIANT[inv.status]} size="sm">{label("invitationStatuses", inv.status)}</Badge>
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          {perspective === "sent" ? (
            <>
              <Link href={`/organization/${inv.orgId}`} className="truncate hover:text-foreground hover:underline">{inv.orgName}</Link>
              <ArrowRight className="size-3" aria-hidden />
            </>
          ) : null}
          <RoleBadge role={inv.orgRole} />
          {inv.deptName ? (
            <span className="inline-flex items-center gap-1"><Building2 className="size-3" aria-hidden />{inv.deptName}</span>
          ) : null}
          {inv.isLeader ? <Badge variant="info" size="sm">负责人</Badge> : null}
        </div>
        {inv.message ? <p className="rounded-lg bg-muted px-3 py-2 text-xs break-words whitespace-pre-wrap">{inv.message}</p> : null}
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
          {perspective !== "sent" ? <span>邀请人 {inv.inviterName || "—"}</span> : null}
          <span>发出 <TimeText value={inv.createdAt} /></span>
          {inv.status === "pending" ? <span>到期 <TimeText value={inv.expiresAt} /></span> : null}
          {inv.respondedAt ? <span>处理 <TimeText value={inv.respondedAt} /></span> : null}
        </div>
      </div>
      {actions ? <div className="flex shrink-0 items-center gap-1.5">{actions}</div> : null}
    </li>
  );
}
