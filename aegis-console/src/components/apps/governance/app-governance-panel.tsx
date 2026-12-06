"use client";

import { useState } from "react";
import { toast } from "sonner";
import {
  CalendarClock,
  ClipboardList,
  FileWarning,
  Gauge,
  History,
  Loader2,
  MessageSquareWarning,
  Scale,
  Send,
  ShieldCheck,
  Undo2
} from "lucide-react";
import { DetailPanel } from "@/components/apps/detail/app-detail-kit";
import {
  AppealBadge,
  AttachmentList,
  AttachmentPicker,
  CAPABILITIES,
  CATEGORY_LABEL,
  CaseBadge,
  CapabilityRow,
  CreditDial,
  DeadlineTag,
  NOTICE_ITEM_META,
  NoticeBadge,
  SeverityBadge,
  StateBadge,
  SubHeading,
  actionLabel,
  errorText,
  formatSeconds,
  isAppealOpen,
  isReliefAction,
  stateMeta
} from "@/components/governance/governance-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import type {
  AppGovernanceCenter,
  GovernanceAppeal,
  GovernanceAppealMessage,
  GovernanceAttachment,
  GovernanceNotice
} from "@/lib/api/platform-governance";
import { formatDate, formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import {
  useAppAppealMessageMutation,
  useAppGovernanceAppealQuery,
  useAppGovernanceQuery,
  useEscalateGovernanceAppealMutation,
  useRespondNoticeMutation,
  useSubmitGovernanceAppealMutation,
  useWithdrawGovernanceAppealMutation
} from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";

/**
 * 应用侧治理中心（/apps/{appKey}?tab=governance）。
 *
 * 被治理应用的管理员在这里看到「被怎么了、为什么、到什么时候、能做什么」：
 * 现行限制逐项列出；整改通知逐条答复；申诉可以补充材料、撤回、被驳回后申请复审；
 * 记分与信用分、平台公开的案件说明、平台已通知的计划与全部治理记录。
 * 这里的写操作都不受「管理端只读」限制（停运时仍能申诉与答复整改）。
 */
export function AppGovernancePanel({ appKey }: { appKey: string }) {
  const query = useAppGovernanceQuery(appKey);
  const data = query.data;
  if (query.isLoading || !data) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-44 w-full rounded-2xl" />
        <Skeleton className="h-64 w-full rounded-2xl" />
      </div>
    );
  }
  const openNotices = data.notices.filter((item) => item.status === "open" || item.status === "submitted" || item.status === "overdue");
  const closedNotices = data.notices.filter((item) => !openNotices.includes(item));

  return (
    <div className="flex flex-col gap-4">
      <StatusHero data={data} />

      {data.schedules.length > 0 ? (
        <div className="flex flex-col gap-2 rounded-2xl border border-amber-500/40 bg-amber-500/5 p-4">
          {data.schedules.map((item) => (
            <div key={item.id} className="flex flex-wrap items-center gap-2 text-sm">
              <CalendarClock className="size-4 text-amber-600" />
              <span>
                平台将于 <strong className="tabular-nums">{formatDateTimeMinute(item.executeAt)}</strong> {actionLabel(item.input.action)}
                {item.input.durationSeconds ? `（${formatSeconds(item.input.durationSeconds)}）` : ""}
              </span>
              {item.input.reason ? <span className="text-xs text-muted-foreground">{item.input.reason}</span> : null}
            </div>
          ))}
        </div>
      ) : null}

      {openNotices.length > 0 ? (
        <DetailPanel icon={ClipboardList} tone="amber" title="整改通知" description={`${openNotices.length} 份待处理`}>
          <div className="flex flex-col gap-4">
            {openNotices.map((notice) => (
              <NoticeResponder key={notice.id} appKey={appKey} notice={notice} />
            ))}
          </div>
        </DetailPanel>
      ) : null}

      <AppealCenter appKey={appKey} data={data} />

      <div className="grid min-w-0 gap-4 xl:grid-cols-2">
        <StrikesPanel data={data} />
        <CasesPanel data={data} />
      </div>

      {closedNotices.length > 0 ? (
        <DetailPanel icon={ClipboardList} tone="muted" title="已结束的整改">
          <ul className="flex flex-col divide-y">
            {closedNotices.map((notice) => (
              <li key={notice.id} className="flex items-center gap-2 py-2 text-sm">
                <span className="min-w-0 flex-1 truncate">{notice.title}</span>
                <NoticeBadge status={notice.status} />
                <span className="text-[11px] text-muted-foreground">{formatDate(notice.resolvedAt || notice.updatedAt)}</span>
              </li>
            ))}
          </ul>
        </DetailPanel>
      ) : null}

      <HistoryPanel data={data} />
    </div>
  );
}

/* ── 现状 ── */

function StatusHero({ data }: { data: AppGovernanceCenter }) {
  const gov = data.governance;
  const meta = stateMeta(gov.state);
  const active = gov.state === "active";
  return (
    <section className="overflow-hidden rounded-2xl border bg-card" style={{ boxShadow: "var(--shadow-soft)" }}>
      <div className="grid gap-5 p-5 md:grid-cols-[minmax(0,1fr)_auto]">
        <div className="flex min-w-0 flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            {active ? <ShieldCheck className="size-5 text-emerald-500" /> : <meta.icon className="size-5" />}
            <h3 className="text-base font-semibold">{active ? "平台未对本应用采取限制" : `本应用已被平台${meta.label}`}</h3>
            <StateBadge state={gov.state} />
          </div>
          {!active ? (
            <>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span>{formatDateTimeMinute(gov.startAt)} 起</span>
                {gov.endAt ? <DeadlineTag value={gov.endAt} /> : <span>需平台解除</span>}
              </div>
              {gov.reason ? <p className={cn("rounded-lg px-3 py-2 text-sm", meta.chip)}>{gov.reason}</p> : null}
              <div className="-mx-2 grid gap-x-4 sm:grid-cols-2">
                {CAPABILITIES.map((capability) => (
                  <CapabilityRow key={capability.field} label={capability.label} blocked={gov.restrictions[capability.field]} />
                ))}
              </div>
            </>
          ) : null}
        </div>
        <div className="flex items-center gap-4 md:flex-col md:items-end">
          <CreditDial credit={data.credit} size={88} />
          {data.credit.activePoints > 0 ? (
            <span className="text-[11px] text-muted-foreground">
              有效记分 {data.credit.activePoints}
              {data.credit.restoreAt ? ` · ${formatDate(data.credit.restoreAt)} 全部到期` : ""}
            </span>
          ) : null}
        </div>
      </div>
    </section>
  );
}

/* ── 整改答复 ── */

function NoticeResponder({ appKey, notice }: { appKey: string; notice: GovernanceNotice }) {
  const editable = notice.items.filter((item) => item.status === "pending" || item.status === "rejected" || item.status === "submitted");
  const [drafts, setDrafts] = useState<Record<number, { response: string; attachments: GovernanceAttachment[] }>>(() =>
    Object.fromEntries(editable.map((item) => [item.id, { response: item.status === "submitted" ? item.response ?? "" : "", attachments: item.status === "submitted" ? item.attachments : [] }]))
  );
  const respond = useRespondNoticeMutation();
  const filled = editable.filter((item) => {
    const d = drafts[item.id];
    return d && (d.response.trim().length >= 2 || d.attachments.length > 0);
  });

  const submit = async () => {
    try {
      await respond.mutateAsync({
        appKey,
        noticeId: notice.id,
        items: filled.map((item) => ({ id: item.id, response: drafts[item.id].response, attachments: drafts[item.id].attachments }))
      });
      toast.success("整改答复已提交");
    } catch (error) {
      toast.error(errorText(error, "提交失败"));
    }
  };

  return (
    <article className="flex flex-col gap-3 rounded-xl border border-border/80 p-4">
      <header className="flex flex-wrap items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <h4 className="text-sm font-semibold">{notice.title}</h4>
            <NoticeBadge status={notice.status} />
          </div>
          {notice.content ? <p className="mt-1 text-xs whitespace-pre-wrap text-muted-foreground">{notice.content}</p> : null}
        </div>
        <DeadlineTag value={notice.deadlineAt} />
      </header>
      {notice.escalation ? (
        <p className="flex items-center gap-1.5 rounded-lg bg-rose-500/5 px-3 py-1.5 text-xs text-rose-700 dark:text-rose-300">
          <FileWarning className="size-3.5" />
          逾期未完成将被{actionLabel(notice.escalation.action)}
          {notice.escalation.durationSeconds ? ` ${formatSeconds(notice.escalation.durationSeconds)}` : ""}
        </p>
      ) : null}
      <ol className="flex flex-col gap-3">
        {notice.items.map((item) => {
          const draft = drafts[item.id];
          return (
            <li key={item.id} className="flex flex-col gap-2 rounded-lg bg-muted/30 p-3">
              <div className="flex items-start justify-between gap-3">
                <p className="text-sm">
                  <span className="mr-1.5 text-muted-foreground tabular-nums">{item.seq}.</span>
                  {item.requirement}
                </p>
                <Badge variant={NOTICE_ITEM_META[item.status].variant} size="sm">
                  {NOTICE_ITEM_META[item.status].label}
                </Badge>
              </div>
              {item.status === "rejected" && item.reviewNote ? (
                <p className="rounded-md bg-rose-500/10 px-2.5 py-1.5 text-xs text-rose-700 dark:text-rose-300">退回原因：{item.reviewNote}</p>
              ) : null}
              {item.status === "accepted" ? (
                <>
                  {item.response ? <p className="text-xs text-muted-foreground">{item.response}</p> : null}
                  <AttachmentList items={item.attachments} />
                </>
              ) : draft ? (
                <>
                  <Textarea
                    rows={2}
                    value={draft.response}
                    placeholder="整改情况"
                    onChange={(event) => setDrafts((prev) => ({ ...prev, [item.id]: { ...prev[item.id], response: event.target.value } }))}
                  />
                  <AttachmentPicker
                    value={draft.attachments}
                    onChange={(attachments) => setDrafts((prev) => ({ ...prev, [item.id]: { ...prev[item.id], attachments } }))}
                    scope={{ kind: "app", appKey }}
                  />
                </>
              ) : null}
            </li>
          );
        })}
      </ol>
      {editable.length > 0 ? (
        <div className="flex justify-end">
          <Button size="sm" className="gap-1" disabled={respond.isPending || filled.length === 0} onClick={submit}>
            {respond.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
            提交答复{filled.length ? `（${filled.length} 条）` : ""}
          </Button>
        </div>
      ) : null}
    </article>
  );
}

/* ── 申诉 ── */

function AppealCenter({ appKey, data }: { appKey: string; data: AppGovernanceCenter }) {
  const e = data.eligibility;
  const open = data.appeals.find((item) => isAppealOpen(item.status));
  const past = data.appeals.filter((item) => !isAppealOpen(item.status));
  const [viewing, setViewing] = useState<number | null>(null);
  if (data.governance.state === "active" && data.appeals.length === 0) return null;

  return (
    <DetailPanel
      icon={MessageSquareWarning}
      tone="violet"
      title="申诉"
      description={data.governance.state !== "active" ? `本次治理已申诉 ${e.used}/${e.maxPerEpisode} 次` : undefined}
    >
      <div className="flex flex-col gap-4">
        {open ? (
          <AppealThread appKey={appKey} appealId={open.id} />
        ) : e.canSubmit ? (
          <AppealComposer appKey={appKey} minLength={e.minLength} maxLength={e.maxLength} slaHours={e.slaHours} />
        ) : e.canEscalate && e.escalateAppealId ? (
          <AppealComposer
            appKey={appKey}
            minLength={e.minLength}
            maxLength={e.maxLength}
            slaHours={e.slaHours}
            escalateFrom={e.escalateAppealId}
            escalateDeadline={e.escalateDeadline}
          />
        ) : data.governance.state !== "active" ? (
          <p className="rounded-lg bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
            {e.message}
            {e.nextAllowedAt ? `（${formatDateTimeMinute(e.nextAllowedAt)} 后可再次提交）` : ""}
          </p>
        ) : null}

        {e.canSubmit && e.canEscalate && e.escalateAppealId ? (
          <AppealComposer
            appKey={appKey}
            minLength={e.minLength}
            maxLength={e.maxLength}
            slaHours={e.slaHours}
            escalateFrom={e.escalateAppealId}
            escalateDeadline={e.escalateDeadline}
            collapsed
          />
        ) : null}

        {past.length > 0 ? (
          <div className="flex flex-col gap-2">
            <SubHeading title="历次申诉" count={past.length} />
            <ul className="flex flex-col divide-y rounded-xl border">
              {past.map((item) => (
                <li key={item.id}>
                  <button
                    type="button"
                    className="flex w-full items-center gap-3 px-3 py-2.5 text-left hover:bg-muted/30"
                    onClick={() => setViewing((prev) => (prev === item.id ? null : item.id))}
                  >
                    <span className="text-[11px] text-muted-foreground tabular-nums">#{item.id}</span>
                    <span className="min-w-0 flex-1 truncate text-sm">{item.content}</span>
                    <AppealBadge status={item.status} level={item.level} />
                    <span className="text-[11px] text-muted-foreground">{formatDate(item.createdAt)}</span>
                  </button>
                  {viewing === item.id ? (
                    <div className="border-t bg-muted/20 p-3">
                      <AppealThread appKey={appKey} appealId={item.id} />
                    </div>
                  ) : null}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>
    </DetailPanel>
  );
}

function AppealComposer({
  appKey,
  minLength,
  maxLength,
  slaHours,
  escalateFrom,
  escalateDeadline,
  collapsed
}: {
  appKey: string;
  minLength: number;
  maxLength: number;
  slaHours: number;
  escalateFrom?: number;
  escalateDeadline?: string;
  collapsed?: boolean;
}) {
  const [expanded, setExpanded] = useState(!collapsed);
  const [content, setContent] = useState("");
  const [files, setFiles] = useState<GovernanceAttachment[]>([]);
  const submit = useSubmitGovernanceAppealMutation();
  const escalate = useEscalateGovernanceAppealMutation();
  const pending = submit.isPending || escalate.isPending;
  const length = content.trim().length;

  const send = async () => {
    try {
      if (escalateFrom) {
        await escalate.mutateAsync({ appKey, appealId: escalateFrom, content, attachments: files });
        toast.success("复审申请已提交");
      } else {
        await submit.mutateAsync({ appKey, content, attachments: files });
        toast.success("申诉已提交");
      }
      setContent("");
      setFiles([]);
    } catch (error) {
      toast.error(errorText(error, "提交失败"));
    }
  };

  if (!expanded) {
    return (
      <Button size="sm" variant="outline" className="w-fit gap-1" onClick={() => setExpanded(true)}>
        <Scale className="size-3.5" />
        申请复审
      </Button>
    );
  }

  return (
    <div className="flex flex-col gap-2 rounded-xl border border-violet-500/30 bg-violet-500/5 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-semibold">{escalateFrom ? `申请复审（初审 #${escalateFrom}）` : "提交申诉"}</h4>
        <span className="text-[11px] text-muted-foreground">
          {escalateFrom && escalateDeadline ? `${formatDateTimeMinute(escalateDeadline)} 前可申请 · ` : ""}平台 {slaHours} 小时内处理
        </span>
      </div>
      <Textarea rows={5} value={content} maxLength={maxLength} onChange={(event) => setContent(event.target.value)} />
      <div className="flex flex-wrap items-start justify-between gap-2">
        <AttachmentPicker value={files} onChange={setFiles} scope={{ kind: "app", appKey }} />
        <div className="flex items-center gap-2">
          <span className={cn("text-[11px] tabular-nums", length < minLength ? "text-muted-foreground" : "text-emerald-600")}>
            {length}/{maxLength}
          </span>
          <Button size="sm" className="gap-1" disabled={pending || length < minLength} onClick={send}>
            {pending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
            {escalateFrom ? "提交复审" : "提交申诉"}
          </Button>
        </div>
      </div>
    </div>
  );
}

function AppealThread({ appKey, appealId }: { appKey: string; appealId: number }) {
  const query = useAppGovernanceAppealQuery(appKey, appealId);
  const send = useAppAppealMessageMutation();
  const withdraw = useWithdrawGovernanceAppealMutation();
  const [content, setContent] = useState("");
  const [files, setFiles] = useState<GovernanceAttachment[]>([]);
  const detail = query.data;
  if (!detail) return <Skeleton className="h-40 w-full rounded-xl" />;
  const appeal: GovernanceAppeal = detail.appeal;
  const open = isAppealOpen(appeal.status);

  const submit = async () => {
    try {
      await send.mutateAsync({ appKey, appealId, content, attachments: files });
      setContent("");
      setFiles([]);
      toast.success("已发送");
    } catch (error) {
      toast.error(errorText(error, "发送失败"));
    }
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <AppealBadge status={appeal.status} level={appeal.level} />
        <span className="text-[11px] text-muted-foreground">
          #{appeal.id} · {appeal.submittedByName} · {formatDateTimeMinute(appeal.createdAt)}
        </span>
        {open && appeal.dueAt ? <span className="text-[11px] text-muted-foreground">预计 {formatDateTimeMinute(appeal.dueAt)} 前处理</span> : null}
        {open ? (
          <Button
            size="sm"
            variant="ghost"
            className="ml-auto h-7 gap-1 text-xs"
            disabled={withdraw.isPending}
            onClick={async () => {
              try {
                await withdraw.mutateAsync({ appKey, appealId });
                toast.success("申诉已撤回");
              } catch (error) {
                toast.error(errorText(error, "撤回失败"));
              }
            }}
          >
            <Undo2 className="size-3.5" />
            撤回
          </Button>
        ) : null}
      </div>
      {appeal.status === "need_info" ? (
        <p className="rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">平台需要你补充材料，补充后重新计时处理</p>
      ) : null}
      <ol className="flex flex-col gap-2.5">
        {detail.messages.map((message) => (
          <Bubble key={message.id} message={message} />
        ))}
      </ol>
      {!open && appeal.decision ? (
        <p className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          限制已减轻为 <StateBadge state={appeal.decision.state} size="sm" />
          {appeal.decision.endAt ? `，${formatDateTimeMinute(appeal.decision.endAt)} 到期` : ""}
        </p>
      ) : null}
      {open ? (
        <div className="flex flex-col gap-2 rounded-xl border p-3">
          <Textarea rows={2} value={content} placeholder="补充说明" onChange={(event) => setContent(event.target.value)} />
          <div className="flex items-start justify-between gap-2">
            <AttachmentPicker value={files} onChange={setFiles} scope={{ kind: "app", appKey }} />
            <Button size="sm" className="gap-1" disabled={send.isPending || (!content.trim() && files.length === 0)} onClick={submit}>
              {send.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
              发送
            </Button>
          </div>
        </div>
      ) : null}
    </div>
  );
}

function Bubble({ message }: { message: GovernanceAppealMessage }) {
  if (message.side === "system" || message.kind === "status") {
    return (
      <li className="flex justify-center">
        <span className="rounded-full bg-muted px-3 py-0.5 text-[11px] text-muted-foreground">
          {message.content} · {formatRelative(message.createdAt)}
        </span>
      </li>
    );
  }
  const mine = message.side === "app";
  return (
    <li className={cn("flex", mine ? "justify-end" : "justify-start")}>
      <div className={cn("flex max-w-[85%] flex-col gap-1", mine ? "items-end" : "items-start")}>
        <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          {message.authorName}
          {message.kind === "request_info" ? <Badge variant="warning" size="sm">要求补充</Badge> : null}
          {message.kind === "decision" ? <Badge variant="info" size="sm">裁决</Badge> : null}
          {formatRelative(message.createdAt)}
        </span>
        {message.content || message.attachments.length ? (
          <div className={cn("rounded-2xl px-3.5 py-2.5 text-sm", mine ? "rounded-tr-sm bg-primary text-primary-foreground" : "rounded-tl-sm border bg-card")}>
            {message.content ? <p className="break-words whitespace-pre-wrap">{message.content}</p> : null}
            <AttachmentList items={message.attachments} className={message.content ? "mt-2" : undefined} />
          </div>
        ) : null}
      </div>
    </li>
  );
}

/* ── 记分、案件、记录 ── */

function StrikesPanel({ data }: { data: AppGovernanceCenter }) {
  return (
    <DetailPanel icon={Gauge} tone="rose" title="违规记分" description={`信用分 ${data.credit.score}`}>
      {data.strikes.length === 0 ? (
        <p className="text-xs text-muted-foreground">暂无记分</p>
      ) : (
        <ul className="flex flex-col divide-y">
          {data.strikes.map((item) => (
            <li key={item.id} className={cn("flex items-start gap-3 py-2.5", !item.active && "opacity-55")}>
              <span className={cn("text-sm font-semibold tabular-nums", item.active ? "text-rose-600 dark:text-rose-400" : "line-through")}>−{item.points}</span>
              <div className="min-w-0 flex-1">
                <p className="text-xs">{item.reason}</p>
                <p className="text-[11px] text-muted-foreground">
                  {CATEGORY_LABEL[item.category] ?? item.category} ·{" "}
                  {item.revokedAt ? "已撤销" : item.active ? `${formatDate(item.expiresAt)} 到期` : "已到期"}
                </p>
              </div>
              <SeverityBadge severity={item.severity} />
            </li>
          ))}
        </ul>
      )}
    </DetailPanel>
  );
}

function CasesPanel({ data }: { data: AppGovernanceCenter }) {
  return (
    <DetailPanel icon={FileWarning} tone="violet" title="平台案件">
      {data.cases.length === 0 ? (
        <p className="text-xs text-muted-foreground">暂无</p>
      ) : (
        <ul className="flex flex-col gap-3">
          {data.cases.map((item) => (
            <li key={item.id} className="rounded-xl border border-border/70 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-medium">{item.title}</span>
                <CaseBadge status={item.status} outcome={item.outcome} />
                <SeverityBadge severity={item.severity} />
              </div>
              <p className="mt-0.5 text-[11px] text-muted-foreground">
                {CATEGORY_LABEL[item.category] ?? item.category} · {formatDate(item.createdAt)}
                {item.strikePoints > 0 ? ` · 记 ${item.strikePoints} 分` : ""}
              </p>
              {item.publicSummary ? <p className="mt-2 text-xs whitespace-pre-wrap">{item.publicSummary}</p> : null}
              {item.evidence.length > 0 ? (
                <div className="mt-2 flex flex-col gap-2 border-t pt-2">
                  {item.evidence.map((evidence) => (
                    <div key={evidence.id} className="text-xs">
                      <p className="font-medium">{evidence.title}</p>
                      {evidence.content ? <p className="whitespace-pre-wrap text-muted-foreground">{evidence.content}</p> : null}
                      {evidence.url ? (
                        <a href={evidence.url} target="_blank" rel="noreferrer" className="text-primary hover:underline">
                          {evidence.url}
                        </a>
                      ) : null}
                      {evidence.attachment ? <AttachmentList items={[evidence.attachment]} className="mt-1" /> : null}
                    </div>
                  ))}
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </DetailPanel>
  );
}

function HistoryPanel({ data }: { data: AppGovernanceCenter }) {
  if (data.history.length === 0) return null;
  return (
    <DetailPanel icon={History} tone="muted" title="治理记录">
      <ol className="relative ml-2 flex flex-col gap-3 border-l border-border pl-5">
        {data.history.map((item) => (
          <li key={item.id} className="relative">
            <span className={cn("absolute top-1.5 -left-[25px] size-2.5 rounded-full ring-4 ring-card", isReliefAction(item.action) ? "bg-emerald-500" : "bg-rose-500")} />
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium">{actionLabel(item.action)}</span>
              {item.fromState !== item.toState ? <StateBadge state={item.toState} size="sm" /> : null}
              {item.endAt ? <span className="text-[11px] text-muted-foreground">至 {formatDateTimeMinute(item.endAt)}</span> : null}
              <span className="ml-auto text-[11px] text-muted-foreground">{formatDateTimeMinute(item.createdAt)}</span>
            </div>
            {item.reason ? <p className="mt-0.5 text-xs text-muted-foreground">{item.reason}</p> : null}
          </li>
        ))}
      </ol>
    </DetailPanel>
  );
}
