"use client";

import { useState } from "react";
import Link from "next/link";
import { toast } from "sonner";
import {
  ArrowLeft,
  ArrowRight,
  BarChart3,
  ClipboardList,
  Eye,
  EyeOff,
  FileText,
  FolderCheck,
  FolderOpen,
  Gauge,
  Gavel,
  Link2,
  Loader2,
  Lock,
  MessageSquareWarning,
  Paperclip,
  PenLine,
  Plus,
  Radar,
  ScrollText,
  Send,
  Trash2,
  UserCheck,
  UserMinus,
  type LucideIcon
} from "lucide-react";
import { DetailPanel, Fact, TonalIcon } from "@/components/apps/detail/app-detail-kit";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import type { GovernanceCaseDetail, GovernanceCaseEvent, GovernanceEvidence } from "@/lib/api/platform-governance";
import { useAuthStore } from "@/lib/auth-store";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import { usePermissionChecker } from "@/lib/permissions";
import {
  useAssignCaseMutation,
  useCaseNoteMutation,
  useDeleteEvidenceMutation,
  useEvidenceVisibilityMutation,
  useGovernanceCaseQuery,
  useGovernanceCatalogQuery,
  useReopenCaseMutation
} from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";
import { CaseDialog, CloseCaseDialog, EvidenceDialog, GovernanceActionDialog, NoticeDialog, ReasonDialog, StrikeDialog } from "./governance-dialogs";
import {
  AppealBadge,
  AttachmentList,
  CATEGORY_LABEL,
  CaseBadge,
  OUTCOME_LABEL,
  SeverityBadge,
  StateBadge,
  SubHeading,
  actionLabel,
  errorText,
  isReliefAction
} from "./governance-kit";
import { NoticeCard } from "./governance-notices-panel";
import { ScheduleRow, StrikeRow } from "./governance-records-panel";

const METRIC_LABEL: Record<string, string> = {
  totalUsers: "用户",
  bannedUsers: "封禁或停用",
  newUsersToday: "当日注册",
  newUsersPrev7: "前 7 天注册",
  loginSuccessToday: "当日登录成功",
  loginFailureToday: "当日登录失败",
  paidOrders30d: "30 天已支付订单",
  refundedOrders30d: "30 天退款订单"
};

const EVENT_META: Record<string, { label: string; icon: LucideIcon }> = {
  created: { label: "立案", icon: FolderOpen },
  updated: { label: "修改案件", icon: PenLine },
  note: { label: "备注", icon: ScrollText },
  assigned: { label: "承办", icon: UserCheck },
  evidence: { label: "添加证据", icon: Paperclip },
  evidence_removed: { label: "删除证据", icon: Trash2 },
  notice: { label: "下发整改", icon: ClipboardList },
  notice_update: { label: "整改进展", icon: ClipboardList },
  action: { label: "治理动作", icon: Gavel },
  schedule: { label: "计划治理", icon: Gavel },
  appeal: { label: "申诉", icon: MessageSquareWarning },
  strike: { label: "记分", icon: Gauge },
  closed: { label: "结案", icon: FolderCheck },
  reopened: { label: "重新打开", icon: FolderOpen }
};

/** 案件卷宗：案情、证据、时间线，以及挂在案件下的处置、整改、申诉、记分与计划。 */
export function GovernanceCaseView({ caseId }: { caseId: number }) {
  const query = useGovernanceCaseQuery(caseId);
  if (query.isLoading) {
    return (
      <div className="page-stack">
        <Skeleton className="h-32 w-full rounded-2xl" />
        <Skeleton className="h-96 w-full rounded-2xl" />
      </div>
    );
  }
  if (!query.data) {
    return (
      <div className="page-stack">
        <BackLink />
        <p className="text-sm text-muted-foreground">案件不存在或无权查看</p>
      </div>
    );
  }
  return <CaseBody detail={query.data} />;
}

function BackLink() {
  return (
    <Link href="/platform?tab=cases" className="inline-flex w-fit items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
      <ArrowLeft className="size-3.5" />
      案件
    </Link>
  );
}

type Dialog = "edit" | "action" | "notice" | "strike" | "close" | "reopen" | "evidence" | null;

function CaseBody({ detail }: { detail: GovernanceCaseDetail }) {
  const item = detail.case;
  const check = usePermissionChecker();
  const canGovern = check("platform:app:govern");
  const canDanger = check("platform:app:danger");
  const catalog = useGovernanceCatalogQuery().data;
  const operator = useAuthStore((s) => s.operator);
  const myId = Number(operator?.id ?? 0) || 0;
  const [dialog, setDialog] = useState<Dialog>(null);
  const assign = useAssignCaseMutation();
  const reopen = useReopenCaseMutation();
  const closed = item.status === "closed";
  const mine = item.assigneeAdminId === myId && myId > 0;
  const appKey = item.appKey || String(item.appid);

  const run = async (fn: () => Promise<unknown>, ok: string, fail: string) => {
    try {
      await fn();
      toast.success(ok);
    } catch (error) {
      toast.error(errorText(error, fail));
    }
  };

  return (
    <div className="page-stack">
      <BackLink />

      <section className="rounded-2xl border bg-card p-5" style={{ boxShadow: "var(--shadow-soft)" }}>
        <div className="flex flex-wrap items-start gap-4">
          <TonalIcon icon={item.source === "signal" ? Radar : FolderOpen} tone={closed ? "muted" : "violet"} size="lg" />
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="text-sm text-muted-foreground tabular-nums">#{item.id}</span>
              <h1 className="truncate text-xl font-semibold tracking-tight">{item.title}</h1>
              <CaseBadge status={item.status} outcome={item.outcome} />
            </div>
            <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
              <Link href={`/platform/apps/${appKey}`} className="inline-flex items-center gap-1 font-medium text-foreground hover:underline">
                {item.appName}
                <ArrowRight className="size-3" />
              </Link>
              <span>{CATEGORY_LABEL[item.category] ?? item.category}</span>
              <SeverityBadge severity={item.severity} />
              <span>承办：{item.assigneeName || "无"}</span>
              <span>
                {item.createdByName} 立案于 {formatDateTimeMinute(item.createdAt)}
              </span>
            </div>
          </div>
          {canGovern ? (
            <div className="flex flex-wrap items-center gap-1.5">
              {!closed ? (
                <>
                  <Button size="sm" className="gap-1" onClick={() => setDialog("action")}>
                    <Gavel className="size-3.5" />
                    处置
                  </Button>
                  <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("notice")}>
                    <ClipboardList className="size-3.5" />
                    整改通知
                  </Button>
                  <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("strike")}>
                    <Gauge className="size-3.5" />
                    记分
                  </Button>
                  <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("close")}>
                    <FolderCheck className="size-3.5" />
                    结案
                  </Button>
                  <Button size="sm" variant="ghost" className="gap-1" onClick={() => setDialog("edit")}>
                    <PenLine className="size-3.5" />
                    编辑
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="gap-1"
                    disabled={assign.isPending}
                    onClick={() => run(() => assign.mutateAsync({ caseId: item.id, self: !mine }), mine ? "已取消承办" : "已承办", "操作失败")}
                  >
                    {mine ? <UserMinus className="size-3.5" /> : <UserCheck className="size-3.5" />}
                    {mine ? "取消承办" : "我来承办"}
                  </Button>
                </>
              ) : (
                <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("reopen")}>
                  <FolderOpen className="size-3.5" />
                  重新打开
                </Button>
              )}
            </div>
          ) : null}
        </div>
        {closed ? (
          <div className="mt-4 rounded-xl bg-muted/50 px-4 py-3 text-sm">
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">{OUTCOME_LABEL[item.outcome as "violated"] ?? "已结案"}</span>
              {item.strikePoints > 0 ? <span className="text-rose-500">记 {item.strikePoints} 分</span> : null}
              <span>
                {item.closedByName} · {formatDateTimeMinute(item.closedAt)}
              </span>
            </div>
            {item.closeNote ? <p className="mt-1 whitespace-pre-wrap">{item.closeNote}</p> : null}
          </div>
        ) : null}
      </section>

      <div className="grid min-w-0 gap-4 xl:grid-cols-3">
        <div className="flex min-w-0 flex-col gap-4 xl:col-span-2">
          <DetailPanel icon={ScrollText} tone="primary" title="案情">
            <div className="grid gap-4 md:grid-cols-2">
              <div>
                <SubHeading title="内部案情" />
                <p className="mt-1.5 text-sm whitespace-pre-wrap text-foreground/90">{item.summary || <span className="text-muted-foreground">未填写</span>}</p>
              </div>
              <div>
                <SubHeading title="对外说明" action={<span className="text-[10px] text-muted-foreground">应用侧可见</span>} />
                <p className="mt-1.5 text-sm whitespace-pre-wrap text-foreground/90">{item.publicSummary || <span className="text-muted-foreground">未填写</span>}</p>
              </div>
            </div>
          </DetailPanel>

          <DetailPanel
            icon={Paperclip}
            tone="amber"
            title="证据"
            description={detail.evidence.length ? `${detail.evidence.length} 条` : undefined}
            aside={
              canGovern && !closed ? (
                <Button size="sm" variant="outline" className="h-7 gap-1 text-xs" onClick={() => setDialog("evidence")}>
                  <Plus className="size-3.5" />
                  添加
                </Button>
              ) : null
            }
          >
            {detail.evidence.length === 0 ? (
              <p className="text-xs text-muted-foreground">暂无证据</p>
            ) : (
              <div className="grid gap-3 md:grid-cols-2">
                {detail.evidence.map((evidence) => (
                  <EvidenceCard key={evidence.id} caseId={item.id} evidence={evidence} editable={canGovern && !closed} />
                ))}
              </div>
            )}
          </DetailPanel>

          <EventsPanel caseId={item.id} events={detail.events} canNote={canGovern} />
        </div>

        <div className="flex min-w-0 flex-col gap-4">
          <DetailPanel icon={BarChart3} tone="sky" title="立案时指标">
            {item.metricsSnapshot ? (
              <dl className="grid grid-cols-2 gap-3">
                {Object.entries(METRIC_LABEL).map(([key, label]) =>
                  item.metricsSnapshot?.[key] !== undefined ? <Fact key={key} label={label} value={String(item.metricsSnapshot[key])} /> : null
                )}
              </dl>
            ) : (
              <p className="text-xs text-muted-foreground">无快照</p>
            )}
          </DetailPanel>

          <DetailPanel icon={Gavel} tone="rose" title="处置动作" description={detail.actions.length ? `${detail.actions.length} 次` : undefined}>
            {detail.actions.length === 0 ? (
              <p className="text-xs text-muted-foreground">暂无</p>
            ) : (
              <ol className="flex flex-col gap-2.5">
                {detail.actions.map((record) => (
                  <li key={record.id} className="flex items-start gap-2">
                    <span className={cn("mt-1.5 size-2 shrink-0 rounded-full", isReliefAction(record.action) ? "bg-emerald-500" : "bg-rose-500")} />
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5 text-xs">
                        <span className="font-medium">{actionLabel(record.action)}</span>
                        <StateBadge state={record.toState} size="sm" />
                      </div>
                      <p className="text-[11px] text-muted-foreground">
                        {record.operatorName || "系统"} · {formatRelative(record.createdAt)}
                      </p>
                    </div>
                  </li>
                ))}
              </ol>
            )}
          </DetailPanel>

          {detail.appeals.length > 0 ? (
            <DetailPanel icon={MessageSquareWarning} tone="violet" title="申诉">
              <ul className="flex flex-col gap-2">
                {detail.appeals.map((appeal) => (
                  <li key={appeal.id}>
                    <Link href={`/platform?tab=appeals&appeal=${appeal.id}`} className="flex items-center gap-2 rounded-lg px-1 py-1 hover:bg-muted/40">
                      <span className="text-[11px] text-muted-foreground tabular-nums">#{appeal.id}</span>
                      <span className="min-w-0 flex-1 truncate text-xs">{appeal.content}</span>
                      <AppealBadge status={appeal.status} level={appeal.level} />
                    </Link>
                  </li>
                ))}
              </ul>
            </DetailPanel>
          ) : null}

          {detail.strikes.length > 0 ? (
            <DetailPanel icon={Gauge} tone="rose" title="记分" bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0">
              <ul className="divide-y border-t">
                {detail.strikes.map((strike) => (
                  <StrikeRow key={strike.id} item={strike} canGovern={canGovern} showApp={false} />
                ))}
              </ul>
            </DetailPanel>
          ) : null}

          {detail.schedules.length > 0 ? (
            <DetailPanel icon={Gavel} tone="sky" title="计划治理" bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0">
              <ul className="divide-y border-t">
                {detail.schedules.map((schedule) => (
                  <ScheduleRow key={schedule.id} item={schedule} canGovern={canGovern} showApp={false} />
                ))}
              </ul>
            </DetailPanel>
          ) : null}
        </div>
      </div>

      {detail.notices.length > 0 ? (
        <DetailPanel icon={ClipboardList} tone="amber" title="整改通知">
          <div className="grid gap-3 lg:grid-cols-2">
            {detail.notices.map((notice) => (
              <NoticeCard key={notice.id} notice={notice} canGovern={canGovern} showApp={false} />
            ))}
          </div>
        </DetailPanel>
      ) : null}

      <CaseDialog open={dialog === "edit"} onOpenChange={(open) => !open && setDialog(null)} initial={item} />
      <GovernanceActionDialog
        open={dialog === "action"}
        onOpenChange={(open) => !open && setDialog(null)}
        targets={[{ appid: item.appid, name: item.appName || "", appKey }]}
        catalog={catalog}
        canDanger={canDanger}
        cases={[item]}
        defaultCaseId={item.id}
      />
      <NoticeDialog
        open={dialog === "notice"}
        onOpenChange={(open) => !open && setDialog(null)}
        appKey={appKey}
        cases={[item]}
        defaultCaseId={item.id}
        capabilities={catalog?.capabilities}
      />
      <StrikeDialog open={dialog === "strike"} onOpenChange={(open) => !open && setDialog(null)} appKey={appKey} cases={[item]} />
      <CloseCaseDialog item={dialog === "close" ? item : null} suggestedPoints={detail.suggestedPoints} onOpenChange={(open) => !open && setDialog(null)} />
      <EvidenceDialog caseId={item.id} open={dialog === "evidence"} onOpenChange={(open) => !open && setDialog(null)} />
      <ReasonDialog
        open={dialog === "reopen"}
        title={`重新打开案件 #${item.id}`}
        confirmLabel="重新打开"
        minLength={4}
        pending={reopen.isPending}
        onOpenChange={(open) => !open && setDialog(null)}
        onConfirm={async (reason) => {
          await run(() => reopen.mutateAsync({ caseId: item.id, reason }), "已重新打开", "重新打开失败");
          setDialog(null);
        }}
      />
    </div>
  );
}

const EVIDENCE_ICON: Record<string, LucideIcon> = { text: FileText, link: Link2, file: Paperclip, metrics: BarChart3 };

function EvidenceCard({ caseId, evidence, editable }: { caseId: number; evidence: GovernanceEvidence; editable: boolean }) {
  const visibility = useEvidenceVisibilityMutation();
  const remove = useDeleteEvidenceMutation();
  const [confirming, setConfirming] = useState(false);
  const Icon = EVIDENCE_ICON[evidence.kind] ?? FileText;
  return (
    <article className="flex min-w-0 flex-col gap-2 rounded-xl border border-border/70 bg-background/60 p-3">
      <header className="flex items-start gap-2">
        <Icon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1">
          <h5 className="truncate text-sm font-medium">{evidence.title || evidence.attachment?.name || "证据"}</h5>
          <p className="text-[11px] text-muted-foreground">
            {evidence.createdByName} · {formatRelative(evidence.createdAt)}
          </p>
        </div>
        {editable ? (
          <div className="flex shrink-0 items-center">
            <Button
              size="icon"
              variant="ghost"
              className="size-7"
              aria-label={evidence.visibleToApp ? "设为仅平台可见" : "设为应用侧可见"}
              title={evidence.visibleToApp ? "应用侧可见" : "仅平台可见"}
              disabled={visibility.isPending}
              onClick={() => visibility.mutate({ caseId, evidenceId: evidence.id, visible: !evidence.visibleToApp })}
            >
              {evidence.visibleToApp ? <Eye className="size-3.5 text-primary" /> : <EyeOff className="size-3.5" />}
            </Button>
            <Button size="icon" variant="ghost" className="size-7" aria-label="删除证据" onClick={() => setConfirming(true)}>
              <Trash2 className="size-3.5" />
            </Button>
          </div>
        ) : evidence.visibleToApp ? (
          <Eye className="size-3.5 text-primary" />
        ) : null}
      </header>
      {evidence.url ? (
        <a href={evidence.url} target="_blank" rel="noreferrer" className="truncate text-xs text-primary hover:underline">
          {evidence.url}
        </a>
      ) : null}
      {evidence.content ? <p className="line-clamp-6 text-xs whitespace-pre-wrap text-foreground/85">{evidence.content}</p> : null}
      {evidence.attachment ? <AttachmentList items={[evidence.attachment]} /> : null}
      <ReasonDialog
        open={confirming}
        title="删除这条证据"
        description="时间线会保留删除记录"
        confirmLabel="删除"
        destructive
        pending={remove.isPending}
        onOpenChange={setConfirming}
        onConfirm={async () => {
          try {
            await remove.mutateAsync({ caseId, evidenceId: evidence.id });
            setConfirming(false);
          } catch (error) {
            toast.error(errorText(error, "删除失败"));
          }
        }}
      />
    </article>
  );
}

function EventsPanel({ caseId, events, canNote }: { caseId: number; events: GovernanceCaseEvent[]; canNote: boolean }) {
  const [note, setNote] = useState("");
  const add = useCaseNoteMutation();
  const submit = async () => {
    try {
      await add.mutateAsync({ caseId, content: note });
      setNote("");
    } catch (error) {
      toast.error(errorText(error, "备注失败"));
    }
  };
  return (
    <DetailPanel icon={ScrollText} tone="muted" title="办案时间线" description={`${events.length} 条`}>
      {canNote ? (
        <div className="mb-4 flex items-end gap-2">
          <Textarea rows={2} value={note} placeholder="写一条备注" onChange={(event) => setNote(event.target.value)} />
          <Button size="sm" className="gap-1" disabled={add.isPending || !note.trim()} onClick={submit}>
            {add.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
            记录
          </Button>
        </div>
      ) : null}
      <ol className="relative ml-3 flex flex-col gap-3.5 border-l border-border pl-6">
        {events.map((event) => {
          const meta = EVENT_META[event.kind] ?? { label: event.kind, icon: ScrollText };
          return (
            <li key={event.id} className="relative">
              <span className="absolute top-0 -left-[37px] grid size-6 place-items-center rounded-full border bg-card">
                <meta.icon className="size-3 text-muted-foreground" />
              </span>
              <div className="flex items-start gap-3">
                <div className="min-w-0 flex-1">
                  <p className="text-xs">
                    <span className="font-medium">{meta.label}</span>
                    <span className="ml-1.5 text-muted-foreground">{event.actorName || "系统"}</span>
                  </p>
                  {event.content ? (
                    <p className={cn("mt-0.5 text-xs whitespace-pre-wrap", event.kind === "note" ? "rounded-lg bg-muted/50 px-2.5 py-1.5" : "text-muted-foreground")}>
                      {event.kind === "note" ? <Lock className="mr-1 inline size-3 text-muted-foreground" /> : null}
                      {event.content}
                    </p>
                  ) : null}
                </div>
                <span className="shrink-0 text-[11px] text-muted-foreground" title={formatDateTimeMinute(event.createdAt)}>
                  {formatRelative(event.createdAt)}
                </span>
              </div>
            </li>
          );
        })}
      </ol>
    </DetailPanel>
  );
}
