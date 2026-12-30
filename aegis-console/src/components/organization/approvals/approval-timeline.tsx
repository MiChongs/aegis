"use client";

import type { ReactNode } from "react";
import { ArrowRightLeft, Check, CircleDashed, Clock, Flag, Send, X, Zap, type LucideIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import type { ApprovalInstance, ApprovalStepResult } from "@/lib/api/organization";
import { cn } from "@/lib/utils";
import { PersonAvatar } from "../org-kit";
import { TimeText, useOrgMeta } from "../section-kit";
import { ExecuteStatus, approverText } from "./approval-kit";

const ACTION: Record<ApprovalStepResult["action"], { label: string; icon: LucideIcon; tone: string }> = {
  approved: { label: "通过", icon: Check, tone: "text-emerald-600 dark:text-emerald-400" },
  rejected: { label: "驳回", icon: X, tone: "text-red-600 dark:text-red-400" },
  auto: { label: "自动通过", icon: Zap, tone: "text-sky-600 dark:text-sky-400" },
  reassigned: { label: "转交", icon: ArrowRightLeft, tone: "text-amber-600 dark:text-amber-400" },
};

type Tone = "done" | "bad" | "now" | "idle";
const DOT: Record<Tone, string> = {
  done: "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400",
  bad: "bg-red-500/15 text-red-600 dark:text-red-400",
  now: "bg-amber-500/15 text-amber-600 dark:text-amber-400",
  idle: "bg-muted text-muted-foreground",
};

/** 步骤时间线。stepsResult 的 step 与 currentStep 都从 0 数起 */
export function ApprovalTimeline({ instance }: { instance: ApprovalInstance }) {
  const { meta } = useOrgMeta();
  const executed = instance.executeStatus !== "";
  return (
    <ol>
      <Row icon={Send} tone="done" title="发起" aside={<TimeText value={instance.createdAt} />}>
        <span className="flex items-center gap-1.5 text-xs">
          <PersonAvatar size="xs" name={instance.requesterName} avatar={instance.requesterAvatar} />
          {instance.requesterName}
        </span>
      </Row>
      {instance.steps.map((step, index) => {
        const results = instance.stepsResult.filter((r) => r.step === index);
        const final = results.filter((r) => r.action !== "reassigned").at(-1);
        const current = instance.status === "pending" && instance.currentStep === index;
        const tone: Tone = final ? (final.action === "rejected" ? "bad" : "done") : current ? "now" : "idle";
        return (
          <Row
            key={index}
            icon={final ? ACTION[final.action]?.icon ?? Check : current ? Clock : CircleDashed}
            tone={tone}
            last={index === instance.steps.length - 1 && !executed}
            title={step.name || `第 ${index + 1} 步`}
            tag={approverText(step, meta)}
          >
            {results.map((r, i) => <Result key={i} result={r} />)}
            {current && instance.pendingApprovers.length > 0 ? (
              <div className="flex flex-wrap gap-1.5">
                {instance.pendingApprovers.map((a) => (
                  <span key={a.adminId} className="inline-flex items-center gap-1.5 rounded-full border bg-card py-0.5 pr-2.5 pl-1 text-xs">
                    <PersonAvatar size="xs" name={a.displayName || a.account} avatar={a.avatar} />
                    {a.displayName || a.account}
                  </span>
                ))}
              </div>
            ) : null}
            {current && instance.pendingApprovers.length === 0 ? <span className="text-xs text-amber-700 dark:text-amber-300">暂无审批人</span> : null}
          </Row>
        );
      })}
      {executed ? (
        <Row
          last
          icon={Flag}
          tone={instance.executeStatus === "failed" ? "bad" : instance.executeStatus === "done" ? "done" : "now"}
          title="执行"
          aside={instance.finishedAt ? <TimeText value={instance.finishedAt} /> : undefined}
        >
          <ExecuteStatus instance={instance} />
          {instance.executeError ? (
            <p className="rounded-lg bg-red-500/8 px-3 py-2 text-xs break-words text-red-700 dark:text-red-300">{instance.executeError}</p>
          ) : null}
        </Row>
      ) : null}
    </ol>
  );
}

function Result({ result }: { result: ApprovalStepResult }) {
  const action = ACTION[result.action];
  return (
    <div className="grid gap-1 text-xs">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="font-medium">{result.action === "auto" ? "系统" : result.approverName || `#${result.approverId}`}</span>
        <span className={action?.tone}>{action?.label ?? result.action}</span>
        <TimeText value={result.at} className="text-muted-foreground" />
      </div>
      {result.comment ? <p className="rounded-lg bg-muted px-3 py-2 break-words whitespace-pre-wrap">{result.comment}</p> : null}
    </div>
  );
}

function Row({ icon: Icon, tone, title, tag, aside, last, children }: {
  icon: LucideIcon;
  tone: Tone;
  title: string;
  tag?: string;
  aside?: ReactNode;
  last?: boolean;
  children?: ReactNode;
}) {
  return (
    <li className="relative flex gap-3 pb-5 last:pb-0">
      {last ? null : <span aria-hidden className="absolute top-8 bottom-1 left-[13px] w-px bg-border" />}
      <span className={cn("grid size-7 shrink-0 place-items-center rounded-full", DOT[tone])}><Icon className="size-3.5" /></span>
      <div className="grid min-w-0 flex-1 justify-items-start gap-2 pt-1">
        <div className="flex w-full min-w-0 items-center gap-2 text-sm">
          <span className="truncate font-medium">{title}</span>
          {tag ? <Badge variant="outline" size="sm" className="max-w-40"><span className="truncate">{tag}</span></Badge> : null}
          {aside ? <span className="ml-auto text-xs text-muted-foreground">{aside}</span> : null}
        </div>
        {children}
      </div>
    </li>
  );
}
