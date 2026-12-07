"use client";

import { useState } from "react";
import { Clock, ThumbsDown, ThumbsUp } from "lucide-react";
import { Meter } from "@/components/apps/detail/app-detail-kit";
import { Badge } from "@/components/ui/badge";
import { formatDateTime, formatDuration } from "@/components/tickets/ticket-shared";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Textarea } from "@/components/ui/textarea";
import type { ProposalPhase, ProposalStats, TicketItem } from "@/lib/api/tickets";
import { cn } from "@/lib/utils";
import { PropertyMenu, type PropertyOption } from "./desk-kit";
import type { DeskActions } from "./use-desk-actions";

// 新功能提议的阶段（后端 docs/feedback-proposals.md）。
//
// 提议不用反馈的七个状态处理，改用五个阶段：投票中、待做、已上线、未通过、已结束。
// 处理人改阶段时工单状态由后端跟着改（已上线即已解决、未通过即不采纳、已结束即关闭），
// 所以详情页对提议隐去状态胶囊、「解决」按钮、操作菜单里的改状态与回复框的「发送并转为」。

export const PROPOSAL_PHASES = ["voting", "planned", "done", "declined", "closed"] as const satisfies readonly ProposalPhase[];

export const PROPOSAL_PHASE_LABEL: Record<ProposalPhase, string> = {
  voting: "投票中",
  planned: "待做",
  done: "已上线",
  declined: "未通过",
  closed: "已结束"
};

export const PROPOSAL_PHASE_BADGE: Record<ProposalPhase, "info" | "warning" | "success" | "secondary" | "outline"> = {
  voting: "info",
  planned: "warning",
  done: "success",
  declined: "secondary",
  closed: "outline"
};

const PHASE_TONE: Record<ProposalPhase, string> = {
  voting: "bg-sky-500",
  planned: "bg-amber-500",
  done: "bg-emerald-500",
  declined: "bg-rose-400",
  closed: "bg-muted-foreground/40"
};

export function PhaseDot({ phase, className }: { phase: ProposalPhase; className?: string }) {
  return <span aria-hidden className={cn("size-2 shrink-0 rounded-full", PHASE_TONE[phase], className)} />;
}

/** 要先确认（并可填说明）的阶段：说明会发给提议人或记在时间线 */
type ConfirmPhase = Extract<ProposalPhase, "done" | "declined" | "closed">;

const CONFIRM: Record<ConfirmPhase, { title: string; description: string; placeholder: string; action: string }> = {
  done: {
    title: "标为已上线？",
    description: "工单改为已解决，用户在新功能提议里看到「已上线」。说明会作为一条回复发给提议人。",
    placeholder: "上线说明，选填，提议人可见",
    action: "标为已上线"
  },
  declined: {
    title: "定为未通过？",
    description: "投票就此结束，工单改为不采纳并通知提议人，之后不再对用户公开。",
    placeholder: "理由，选填，提议人可见",
    action: "定为未通过"
  },
  closed: {
    title: "结束这条提议？",
    description: "工单关闭，不再对用户公开，提议人不能再回复；之后可以改回其他阶段。",
    placeholder: "原因，选填，记在时间线",
    action: "结束提议"
  }
};

function needsConfirm(phase: ProposalPhase): phase is ConfirmPhase {
  return phase === "done" || phase === "declined" || phase === "closed";
}

/**
 * 改阶段的入口：request(phase) 对投票中、待做直接生效，对已上线、未通过、已结束先弹确认框填说明。
 * 页头的按钮与属性胶囊共用这一份，确认框只挂一个。
 */
export function useProposalPhaseRequest(ticket: TicketItem, actions: DeskActions) {
  const [pending, setPending] = useState<ConfirmPhase | null>(null);
  const [note, setNote] = useState("");
  const current = ticket.proposal?.phase;

  const request = (phase: ProposalPhase) => {
    if (phase === current) return;
    if (needsConfirm(phase)) {
      setNote("");
      setPending(phase);
    } else {
      void actions.setProposalPhase(phase);
    }
  };

  const copy = pending ? CONFIRM[pending] : null;
  const dialog = (
    <AlertDialog
      open={pending !== null}
      onOpenChange={(open) => {
        if (!open) setPending(null);
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{copy?.title}</AlertDialogTitle>
          <AlertDialogDescription>{copy?.description}</AlertDialogDescription>
        </AlertDialogHeader>
        <Textarea
          autoFocus
          rows={3}
          value={note}
          onChange={(event) => setNote(event.target.value)}
          placeholder={copy?.placeholder}
          aria-label="说明"
        />
        <AlertDialogFooter>
          <AlertDialogCancel>取消</AlertDialogCancel>
          <AlertDialogAction
            disabled={actions.busy}
            onClick={async () => {
              if (!pending) return;
              const text = note.trim();
              if (await actions.setProposalPhase(pending, text || undefined)) setNote("");
            }}
          >
            {copy?.action}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );

  return { request, dialog, editable: Boolean(ticket.permissions?.changeStatus || ticket.permissions?.reopen) };
}

/** 阶段、截止时刻与票数；提议列表每行右侧与详情页头共用 */
export function VotePanel({ stats, className }: { stats: ProposalStats; className?: string }) {
  const total = stats.wantCount + stats.unwantCount;
  return (
    <div className={cn("flex w-full shrink-0 flex-col gap-2 md:w-64", className)}>
      <div className="flex items-center justify-between gap-2">
        <Badge variant={PROPOSAL_PHASE_BADGE[stats.phase]}>{stats.phaseText || PROPOSAL_PHASE_LABEL[stats.phase]}</Badge>
        <span className="flex items-center gap-1 text-xs text-muted-foreground" title={formatDateTime(stats.votingEndsAt)}>
          <Clock className="size-3.5" />
          {votingText(stats)}
        </span>
      </div>
      <Meter
        segments={[
          { value: stats.wantCount, className: "bg-emerald-500", label: `想要 ${stats.wantCount}` },
          { value: stats.unwantCount, className: "bg-rose-400", label: `不想要 ${stats.unwantCount}` }
        ]}
      />
      <div className="flex items-center gap-3 text-xs tabular-nums">
        <span className="flex items-center gap-1 text-emerald-700 dark:text-emerald-400">
          <ThumbsUp className="size-3.5" />
          想要 {stats.wantCount}
        </span>
        <span className="flex items-center gap-1 text-rose-600 dark:text-rose-400">
          <ThumbsDown className="size-3.5" />
          不想要 {stats.unwantCount}
        </span>
        <span className="ml-auto text-muted-foreground">{total} 人参与</span>
      </div>
    </div>
  );
}

function votingText(stats: ProposalStats) {
  const left = new Date(stats.votingEndsAt).getTime() - Date.now();
  if (stats.phase === "voting" && left > 0) return `还剩 ${formatDuration(left)}`;
  if (stats.decided && stats.phase === "planned") return `${formatDateTime(stats.votingEndsAt)} 结束投票`;
  return `${formatDateTime(stats.votingEndsAt)} 截止`;
}

/** 属性胶囊：当前阶段，点开换阶段（取代反馈的状态胶囊） */
export function ProposalPhaseMenu({
  ticket,
  editable,
  onSelect
}: {
  ticket: TicketItem;
  editable: boolean;
  onSelect: (phase: ProposalPhase) => void;
}) {
  const phase = ticket.proposal?.phase ?? "voting";
  const options: PropertyOption[] = PROPOSAL_PHASES.map((item) => ({
    value: item,
    label: PROPOSAL_PHASE_LABEL[item],
    leading: <PhaseDot phase={item} />
  }));
  return (
    <PropertyMenu label="阶段" value={phase} options={options} editable={editable} onSelect={(value) => onSelect(value as ProposalPhase)}>
      <PhaseDot phase={phase} />
      {ticket.proposal?.phaseText || PROPOSAL_PHASE_LABEL[phase]}
      {ticket.proposal?.decided ? <span className="text-muted-foreground">· 处理人定</span> : null}
    </PropertyMenu>
  );
}
