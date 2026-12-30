"use client";

import { Fragment, type ReactNode } from "react";
import {
  AppWindow, BadgeCheck, Building2, ChevronRight, CircleCheck, Crown, FolderMinus, FolderPlus, Send, ShieldCheck, Stamp, UserCog, UserMinus,
  UserPlus, UserRound, type LucideIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import type { ApprovalInstance, ApprovalStep, ApprovalTrigger, OrgMetadata } from "@/lib/api/organization";
import { useOrgMemberQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { useOrgMeta } from "../section-kit";

// 审批的共用小件。收件箱也用，不读组织上下文。

export const TRIGGER_ICON: Record<ApprovalTrigger, LucideIcon> = {
  member_join: UserPlus,
  member_leave: UserMinus,
  dept_create: FolderPlus,
  dept_delete: FolderMinus,
  role_change: UserCog,
  app_bind: AppWindow,
};

const APPROVER_ICON: Record<ApprovalStep["approverType"], LucideIcon> = {
  leader: Building2,
  org_role: ShieldCheck,
  position: BadgeCheck,
  admin: UserRound,
};

/** 一步由谁审批 */
export function approverText(step: ApprovalStep, meta?: OrgMetadata): string {
  const type = meta?.approverTypes.find((t) => t.value === step.approverType)?.label ?? step.approverType;
  switch (step.approverType) {
    case "org_role":
      return meta?.builtinRoles.find((r) => r.key === step.approverRole)?.name ?? step.approverRole ?? type;
    case "position":
      return step.positionName || type;
    case "admin":
      return step.approverName || (step.approverId ? `#${step.approverId}` : type);
    default:
      return type;
  }
}

export function TriggerTag({ trigger }: { trigger: ApprovalTrigger }) {
  const { label } = useOrgMeta();
  const Icon = TRIGGER_ICON[trigger] ?? Stamp;
  return (
    <Badge variant="outline" size="sm">
      <Icon />
      {label("approvalTriggers", trigger)}
    </Badge>
  );
}

const STATUS_VARIANT: Record<ApprovalInstance["status"], "warning" | "success" | "danger" | "outline"> = {
  pending: "warning", approved: "success", rejected: "danger", cancelled: "outline",
};

export function ApprovalStatus({ instance }: { instance: ApprovalInstance }) {
  const { label } = useOrgMeta();
  return (
    <>
      <Badge variant={STATUS_VARIANT[instance.status]} size="sm">
        {label("approvalStatuses", instance.status)}
        {instance.status === "pending" && instance.totalSteps > 1 ? (
          <span className="tabular-nums">{Math.min(instance.currentStep + 1, instance.totalSteps)}/{instance.totalSteps}</span>
        ) : null}
      </Badge>
      <ExecuteStatus instance={instance} />
    </>
  );
}

const EXECUTE: Record<string, { label: string; variant: "info" | "success" | "danger" }> = {
  pending: { label: "待执行", variant: "info" },
  running: { label: "执行中", variant: "info" },
  done: { label: "已执行", variant: "success" },
  failed: { label: "执行失败", variant: "danger" },
};

export function ExecuteStatus({ instance }: { instance: ApprovalInstance }) {
  const state = EXECUTE[instance.executeStatus];
  return state ? <Badge variant={state.variant} size="sm">{state.label}</Badge> : null;
}

/** 流程条：发起 → 各步审批人 → 生效 */
export function FlowStrip({ steps, muted, orgId }: {
  steps: ApprovalStep[];
  muted?: boolean;
  /** 编辑中的步骤只有审批人 ID，给出组织后按 ID 取名字 */
  orgId?: string;
}) {
  const { meta } = useOrgMeta();
  return (
    <ol className={cn("flex flex-wrap items-center gap-y-2", muted && "opacity-55")}>
      <Node icon={Send}>发起</Node>
      {steps.map((step, i) => (
        <Fragment key={i}>
          <Arrow />
          <Node icon={step.approverRole === "owner" && step.approverType === "org_role" ? Crown : APPROVER_ICON[step.approverType] ?? UserRound} strong caption={step.name}>
            {orgId && step.approverType === "admin" && step.approverId && !step.approverName
              ? <ApproverName orgId={orgId} adminId={step.approverId} />
              : approverText(step, meta)}
          </Node>
        </Fragment>
      ))}
      <Arrow />
      <Node icon={CircleCheck}>生效</Node>
    </ol>
  );
}

function ApproverName({ orgId, adminId }: { orgId: string; adminId: number }) {
  const { data } = useOrgMemberQuery(orgId, adminId);
  return data ? data.displayName || data.account : `#${adminId}`;
}

function Arrow() {
  return <li aria-hidden className="px-1 text-muted-foreground/60"><ChevronRight className="size-3.5" /></li>;
}

function Node({ icon: Icon, children, strong, caption }: { icon: LucideIcon; children: ReactNode; strong?: boolean; caption?: string }) {
  return (
    <li
      title={caption}
      className={cn(
        "inline-flex h-8 max-w-44 items-center gap-1.5 rounded-lg border px-2.5 text-xs",
        strong ? "bg-foreground/[0.05] font-medium" : "border-dashed text-muted-foreground",
      )}
    >
      <Icon className="size-3.5 shrink-0" />
      <span className="truncate">{children}</span>
    </li>
  );
}
