"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { toast } from "sonner";
import {
  ArrowRight,
  Download,
  Hand,
  Inbox,
  Loader2,
  Lock,
  MessageSquareText,
  Send,
  ShieldQuestion,
  Undo2
} from "lucide-react";
import { Fact } from "@/components/apps/detail/app-detail-kit";
import { ListPagination, ListState, RefreshButton, SearchBox } from "@/components/payment/payment-list-parts";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { useAdminToken } from "@/lib/admin-hooks";
import { useAuthStore } from "@/lib/auth-store";
import type {
  GovernanceAppealDetail,
  GovernanceAppealMessage,
  GovernanceAppealParams,
  GovernanceAttachment,
  GovernanceRestrictions,
  GovernanceState
} from "@/lib/api/platform-governance";
import { exportGovernanceCsv } from "@/lib/api/platform-governance";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import {
  useClaimAppealMutation,
  useGovernanceAppealQuery,
  useGovernanceAppealsQuery,
  usePlatformAppealMessageMutation,
  useReleaseAppealMutation,
  useReviewGovernanceAppealMutation
} from "@/lib/platform-governance-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { cn } from "@/lib/utils";
import {
  AppealBadge,
  AttachmentList,
  AttachmentPicker,
  CAPABILITIES,
  CreditDial,
  DeadlineTag,
  RestrictionChips,
  STATE_META,
  StateBadge,
  SubHeading,
  errorText,
  formatSeconds,
  isAppealOpen
} from "./governance-kit";

type Queue = "open" | "mine" | "overdue" | "need_info" | "closed" | "all";

const QUEUES: { value: Queue; label: string }[] = [
  { value: "open", label: "待办" },
  { value: "mine", label: "我受理" },
  { value: "overdue", label: "超时" },
  { value: "need_info", label: "待补充" },
  { value: "closed", label: "已结案" },
  { value: "all", label: "全部" }
];

/**
 * 申诉审理台：左边队列、中间对话、右边案情与裁决。
 *
 * 对话里平台一方的回复、要求补充材料、内部备注都在同一个输入框里切换；
 * 内部备注以琥珀色标出，申诉方看不到。裁决区只在当前管理员能裁决时出现，
 * 复审不能由初审裁决人处理，原因直接写在原处。
 */
export function GovernanceAppealsDesk({ selectedId, onSelect }: { selectedId: number | null; onSelect: (id: number | null) => void }) {
  const operator = useAuthStore((s) => s.operator);
  const myId = Number(operator?.id ?? 0) || 0;
  const token = useAdminToken();
  const [queue, setQueue] = useState<Queue>("open");
  const [keyword, setKeyword] = useState("");
  const [page, setPage] = useState(1);
  const debounced = useDebouncedValue(keyword.trim());

  const params: GovernanceAppealParams = useMemo(() => {
    const base: GovernanceAppealParams = { keyword: debounced || undefined, page, limit: 20 };
    switch (queue) {
      case "open":
        return { ...base, open: true };
      case "mine":
        return { ...base, open: true, assigneeId: myId || undefined };
      case "overdue":
        return { ...base, overdue: true };
      case "need_info":
        return { ...base, status: "need_info" };
      case "closed":
        return { ...base, closed: true };
      default:
        return base;
    }
  }, [queue, debounced, page, myId]);

  const listQuery = useGovernanceAppealsQuery(params);
  const items = useMemo(() => listQuery.data?.items ?? [], [listQuery.data]);

  const exportCsv = async () => {
    try {
      await exportGovernanceCsv(token as string, "appeals", { ...params, page: undefined, limit: undefined });
    } catch (error) {
      toast.error(errorText(error, "导出失败"));
    }
  };

  return (
    <div className="grid min-h-[640px] min-w-0 gap-4 lg:grid-cols-[19rem_minmax(0,1fr)]">
      <aside className="flex min-w-0 flex-col overflow-hidden rounded-xl border bg-card">
        <div className="flex flex-col gap-2 border-b p-3">
          <Segmented value={queue} onChange={(value) => { setQueue(value); setPage(1); }} options={QUEUES} />
          <div className="flex items-center gap-1">
            <SearchBox value={keyword} onChange={(value) => { setKeyword(value); setPage(1); }} placeholder="应用、内容或提交人" className="flex-1" />
            <RefreshButton fetching={listQuery.isFetching} onClick={() => void listQuery.refetch()} />
            <Button size="icon" variant="ghost" className="size-9 shrink-0" aria-label="导出" onClick={exportCsv}>
              <Download className="size-4" />
            </Button>
          </div>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto">
          {listQuery.isLoading ? (
            <div className="space-y-2 p-3">
              {Array.from({ length: 5 }).map((_, i) => (
                <Skeleton key={i} className="h-16 w-full rounded-lg" />
              ))}
            </div>
          ) : items.length === 0 ? (
            <ListState icon={<Inbox className="size-5" />} title="暂无申诉" />
          ) : (
            <ul className="divide-y">
              {items.map((item) => (
                <li key={item.id}>
                  <button
                    type="button"
                    onClick={() => onSelect(item.id)}
                    className={cn(
                      "flex w-full flex-col gap-1 px-3 py-2.5 text-left transition-colors",
                      selectedId === item.id ? "bg-muted/70" : "hover:bg-muted/40"
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <span className="min-w-0 flex-1 truncate text-sm font-medium">{item.appName || `应用 #${item.appid}`}</span>
                      <span className="shrink-0 text-[11px] text-muted-foreground">{formatRelative(item.lastMessageAt || item.createdAt)}</span>
                    </span>
                    <span className="line-clamp-2 text-xs text-muted-foreground">{item.content}</span>
                    <span className="flex flex-wrap items-center gap-1.5">
                      <AppealBadge status={item.status} level={item.level} overdue={item.overdue} />
                      {isAppealOpen(item.status) && item.dueAt ? <DeadlineTag value={item.dueAt} /> : null}
                      {item.assigneeName ? <span className="text-[11px] text-muted-foreground">· {item.assigneeName}</span> : null}
                      <span className="ml-auto inline-flex items-center gap-0.5 text-[11px] text-muted-foreground tabular-nums">
                        <MessageSquareText className="size-3" />
                        {item.messageCount}
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
        {listQuery.data && listQuery.data.totalPages > 1 ? (
          <ListPagination page={listQuery.data.page} totalPages={listQuery.data.totalPages} total={listQuery.data.total} unit="份" onPage={setPage} />
        ) : null}
      </aside>

      {selectedId ? (
        <AppealWorkspace key={selectedId} appealId={selectedId} myId={myId} />
      ) : (
        <div className="hidden min-w-0 place-items-center rounded-xl border border-dashed bg-card/50 lg:grid">
          <ListState icon={<ShieldQuestion className="size-5" />} title="选择一份申诉" />
        </div>
      )}
    </div>
  );
}

function AppealWorkspace({ appealId, myId }: { appealId: number; myId: number }) {
  const query = useGovernanceAppealQuery(appealId);
  const detail = query.data;
  if (query.isLoading || !detail) {
    return (
      <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1fr)_21rem]">
        <Skeleton className="h-[600px] w-full rounded-xl" />
        <Skeleton className="hidden h-[600px] w-full rounded-xl xl:block" />
      </div>
    );
  }
  return (
    <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1fr)_21rem]">
      <Thread detail={detail} myId={myId} />
      <ContextPanel detail={detail} />
    </div>
  );
}

/* ── 对话 ── */

function Thread({ detail, myId }: { detail: GovernanceAppealDetail; myId: number }) {
  const { appeal, messages } = detail;
  const open = isAppealOpen(appeal.status);
  const claim = useClaimAppealMutation();
  const release = useReleaseAppealMutation();
  const mine = appeal.assigneeAdminId === myId && myId > 0;

  const run = async (fn: () => Promise<unknown>, ok: string, fail: string) => {
    try {
      await fn();
      toast.success(ok);
    } catch (error) {
      toast.error(errorText(error, fail));
    }
  };

  return (
    <section className="flex min-h-[600px] min-w-0 flex-col overflow-hidden rounded-xl border bg-card">
      <header className="flex flex-wrap items-center gap-2 border-b px-4 py-3">
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-2">
            <Link href={`/platform/apps/${appeal.appKey}`} className="truncate text-sm font-semibold hover:underline">
              {appeal.appName}
            </Link>
            <AppealBadge status={appeal.status} level={appeal.level} overdue={appeal.overdue} />
          </div>
          <p className="text-[11px] text-muted-foreground">
            #{appeal.id} · {appeal.submittedByName || "应用管理员"} · {formatDateTimeMinute(appeal.createdAt)}
          </p>
        </div>
        {open ? (
          appeal.assigneeAdminId ? (
            mine ? (
              <Button size="sm" variant="ghost" className="h-7 gap-1 text-xs" disabled={release.isPending} onClick={() => run(() => release.mutateAsync(appeal.id), "已放回待受理", "放回失败")}>
                <Undo2 className="size-3.5" />
                放回队列
              </Button>
            ) : (
              <span className="text-[11px] text-muted-foreground">受理人：{appeal.assigneeName}</span>
            )
          ) : (
            <Button size="sm" className="h-7 gap-1 text-xs" disabled={claim.isPending} onClick={() => run(() => claim.mutateAsync(appeal.id), "已受理", "受理失败")}>
              <Hand className="size-3.5" />
              受理
            </Button>
          )
        ) : null}
      </header>

      <ol className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto bg-muted/20 px-4 py-4">
        {messages.map((message) => (
          <MessageBubble key={message.id} message={message} />
        ))}
      </ol>

      <Composer appealId={appeal.id} open={open} />
    </section>
  );
}

function MessageBubble({ message }: { message: GovernanceAppealMessage }) {
  if (message.side === "system" || message.kind === "status") {
    return (
      <li className="flex justify-center">
        <span className="rounded-full bg-muted px-3 py-0.5 text-[11px] text-muted-foreground">
          {message.content} · {formatRelative(message.createdAt)}
        </span>
      </li>
    );
  }
  const fromApp = message.side === "app";
  return (
    <li className={cn("flex", fromApp ? "justify-start" : "justify-end")}>
      <div className={cn("flex max-w-[85%] flex-col gap-1", fromApp ? "items-start" : "items-end")}>
        <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          {message.internal ? <Lock className="size-3 text-amber-500" /> : null}
          {message.authorName || (fromApp ? "应用" : "平台")}
          {message.kind === "request_info" ? <Badge variant="warning" size="sm">要求补充</Badge> : null}
          {message.kind === "decision" ? <Badge variant="info" size="sm">裁决</Badge> : null}
          <span title={formatDateTimeMinute(message.createdAt)}>{formatRelative(message.createdAt)}</span>
        </span>
        {message.content || message.attachments.length ? (
          <div
            className={cn(
              "rounded-2xl px-3.5 py-2.5 text-sm",
              message.internal
                ? "border border-dashed border-amber-500/50 bg-amber-500/10"
                : fromApp
                  ? "rounded-tl-sm border bg-card"
                  : "rounded-tr-sm bg-primary text-primary-foreground"
            )}
          >
            {message.content ? <p className="break-words whitespace-pre-wrap">{message.content}</p> : null}
            <AttachmentList items={message.attachments} className={message.content ? "mt-2" : undefined} />
          </div>
        ) : null}
      </div>
    </li>
  );
}

type ComposeMode = "reply" | "request" | "internal";

function Composer({ appealId, open }: { appealId: number; open: boolean }) {
  const [mode, setMode] = useState<ComposeMode>(open ? "reply" : "internal");
  const [content, setContent] = useState("");
  const [files, setFiles] = useState<GovernanceAttachment[]>([]);
  const send = usePlatformAppealMessageMutation();

  const submit = async () => {
    try {
      await send.mutateAsync({
        appealId,
        payload: { content, attachments: files, internal: mode === "internal", requestInfo: mode === "request" }
      });
      setContent("");
      setFiles([]);
      toast.success(mode === "internal" ? "备注已保存" : mode === "request" ? "已要求补充材料" : "已回复");
    } catch (error) {
      toast.error(errorText(error, "发送失败"));
    }
  };

  return (
    <div className={cn("flex flex-col gap-2 border-t p-3", mode === "internal" && "bg-amber-500/5")}>
      <Segmented
        value={mode}
        onChange={setMode}
        options={[
          ...(open
            ? [
                { value: "reply" as const, label: "回复" },
                { value: "request" as const, label: "要求补充" }
              ]
            : []),
          { value: "internal" as const, label: "内部备注" }
        ]}
      />
      <Textarea
        rows={3}
        value={content}
        placeholder={mode === "internal" ? "仅平台可见" : mode === "request" ? "需要申诉方补充什么" : "回复申诉方"}
        onChange={(event) => setContent(event.target.value)}
        onKeyDown={(event) => {
          if ((event.metaKey || event.ctrlKey) && event.key === "Enter" && content.trim()) void submit();
        }}
      />
      <div className="flex items-start justify-between gap-2">
        <AttachmentPicker value={files} onChange={setFiles} scope={{ kind: "platform" }} />
        <Button size="sm" className="gap-1" disabled={send.isPending || (!content.trim() && files.length === 0)} onClick={submit}>
          {send.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
          发送
        </Button>
      </div>
    </div>
  );
}

/* ── 案情与裁决 ── */

function ContextPanel({ detail }: { detail: GovernanceAppealDetail }) {
  const { appeal, governance, credit } = detail;
  return (
    <aside className="flex min-w-0 flex-col gap-4">
      <section className="flex flex-col gap-3 rounded-xl border bg-card p-4">
        <div className="flex items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col gap-1.5">
            <StateBadge state={governance.state} />
            {governance.state !== "active" ? (
              governance.endAt ? (
                <DeadlineTag value={governance.endAt} />
              ) : (
                <span className="text-[11px] text-muted-foreground">无限期</span>
              )
            ) : null}
          </div>
          <CreditDial credit={credit} size={60} />
        </div>
        {governance.reason ? <p className="text-xs text-muted-foreground">{governance.reason}</p> : null}
        <RestrictionChips restrictions={governance.restrictions} />
        <dl className="grid grid-cols-2 gap-3 border-t pt-3">
          <Fact label="申诉时状态" value={STATE_META[(appeal.stateSnapshot as GovernanceState) ?? "active"]?.label ?? "—"} />
          <Fact label="层级" value={appeal.level >= 2 ? "复审" : "初审"} />
          <Fact label="处理时限" value={appeal.dueAt ? formatDateTimeMinute(appeal.dueAt) : isAppealOpen(appeal.status) ? "暂停计时" : "—"} />
          <Fact label="受理人" value={appeal.assigneeName || "—"} />
        </dl>
        {detail.case ? (
          <Link href={`/platform/cases/${detail.case.id}`} className="flex items-center gap-2 rounded-lg border px-3 py-2 text-xs hover:bg-muted/40">
            <span className="min-w-0 flex-1 truncate">
              案件 #{detail.case.id} {detail.case.title}
            </span>
            <ArrowRight className="size-3.5" />
          </Link>
        ) : null}
      </section>

      {detail.parent ? (
        <section className="flex flex-col gap-2 rounded-xl border bg-card p-4">
          <SubHeading title="初审" action={<AppealBadge status={detail.parent.status} />} />
          <p className="line-clamp-3 text-xs text-muted-foreground">{detail.parent.content}</p>
          {detail.parent.reviewNote ? (
            <p className="rounded-lg bg-muted/50 px-2.5 py-1.5 text-xs">
              {detail.parent.reviewAdminName}：{detail.parent.reviewNote}
            </p>
          ) : null}
        </section>
      ) : null}

      {isAppealOpen(appeal.status) ? (
        detail.canReview ? (
          <DecisionPanel detail={detail} />
        ) : (
          <section className="rounded-xl border border-dashed bg-card p-4 text-xs text-muted-foreground">{detail.reviewBlockedReason || "无权裁决"}</section>
        )
      ) : (
        <section className="flex flex-col gap-2 rounded-xl border bg-card p-4">
          <SubHeading title="裁决" action={<AppealBadge status={appeal.status} />} />
          {appeal.reviewNote ? <p className="text-xs whitespace-pre-wrap">{appeal.reviewNote}</p> : null}
          {appeal.decision ? (
            <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
              减轻为 <StateBadge state={appeal.decision.state} size="sm" />
              {appeal.decision.endAt ? `至 ${formatDateTimeMinute(appeal.decision.endAt)}` : "无限期"}
            </div>
          ) : null}
          {appeal.internalNote ? <p className="rounded-lg bg-amber-500/10 px-2.5 py-1.5 text-xs">内部：{appeal.internalNote}</p> : null}
          <p className="text-[11px] text-muted-foreground">
            {appeal.reviewAdminName} · {formatDateTimeMinute(appeal.reviewedAt)}
          </p>
        </section>
      )}

      {detail.history.length > 0 ? (
        <section className="flex flex-col gap-2 rounded-xl border bg-card p-4">
          <SubHeading title="该应用的其它申诉" count={detail.history.length} />
          <ul className="flex flex-col divide-y">
            {detail.history.slice(0, 8).map((item) => (
              <li key={item.id} className="flex items-center gap-2 py-1.5 text-xs">
                <span className="text-muted-foreground tabular-nums">#{item.id}</span>
                <span className="min-w-0 flex-1 truncate">{item.content}</span>
                <AppealBadge status={item.status} level={item.level} />
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </aside>
  );
}

const PARTIAL_STATES: GovernanceState[] = ["restricted", "frozen", "suspended"];
const SEVERITY_RANK: Record<string, number> = { active: 0, restricted: 1, frozen: 2, suspended: 3, banned: 4, archived: 4 };

function DecisionPanel({ detail }: { detail: GovernanceAppealDetail }) {
  const { appeal, governance } = detail;
  const [decision, setDecision] = useState<"approved" | "partial" | "rejected">("approved");
  const [note, setNote] = useState("");
  const [internalNote, setInternalNote] = useState("");
  const [restore, setRestore] = useState(true);
  const allowed = PARTIAL_STATES.filter((state) => SEVERITY_RANK[state] <= SEVERITY_RANK[governance.state]);
  const [target, setTarget] = useState<GovernanceState>(allowed[0] ?? "restricted");
  const [restrictions, setRestrictions] = useState<GovernanceRestrictions>(governance.restrictions);
  const [duration, setDuration] = useState("86400");
  const review = useReviewGovernanceAppealMutation();

  const submit = async () => {
    try {
      await review.mutateAsync({
        appealId: appeal.id,
        payload: {
          decision,
          note,
          internalNote: internalNote || undefined,
          restore: decision === "approved" ? restore : undefined,
          partial:
            decision === "partial"
              ? {
                  state: target,
                  restrictions: target === "restricted" ? restrictions : undefined,
                  durationSeconds: Number(duration) || undefined
                }
              : undefined
        }
      });
      toast.success(decision === "approved" ? "申诉已通过" : decision === "partial" ? "已部分通过" : "申诉已驳回");
    } catch (error) {
      toast.error(errorText(error, "裁决失败"));
    }
  };

  return (
    <section className="flex flex-col gap-3 rounded-xl border border-primary/30 bg-card p-4">
      <SubHeading title="裁决" />
      <Segmented
        value={decision}
        onChange={setDecision}
        options={[
          { value: "approved", label: "通过" },
          { value: "partial", label: "部分通过" },
          { value: "rejected", label: "驳回" }
        ]}
      />
      {decision === "approved" ? (
        <label className="flex items-center gap-2 text-xs">
          <Switch checked={restore} onCheckedChange={setRestore} />
          同时解除治理
        </label>
      ) : null}
      {decision === "partial" ? (
        <div className="flex flex-col gap-2 rounded-lg bg-muted/40 p-3">
          <Label className="text-[11px]">减轻为</Label>
          <Segmented value={target} onChange={setTarget} options={allowed.map((state) => ({ value: state, label: STATE_META[state].label }))} />
          {target === "restricted" ? (
            <div className="grid grid-cols-2 gap-1">
              {CAPABILITIES.filter((c) => governance.restrictions[c.field]).map((c) => (
                <label key={c.field} className="flex items-center gap-1.5 text-[11px]">
                  <Checkbox checked={restrictions[c.field]} onCheckedChange={(checked) => setRestrictions((prev) => ({ ...prev, [c.field]: checked === true }))} />
                  {c.label}
                </label>
              ))}
            </div>
          ) : null}
          <Label className="text-[11px]">期限</Label>
          <Segmented
            value={duration}
            onChange={setDuration}
            options={[3600 * 6, 86400, 3 * 86400, 7 * 86400, ...(governance.endAt ? [] : [0])].map((s) => ({ value: String(s), label: formatSeconds(s) }))}
          />
        </div>
      ) : null}
      <div className="flex flex-col gap-1.5">
        <Label className="text-[11px]">
          答复申诉方{decision !== "approved" ? <span className="text-rose-500">*</span> : null}
        </Label>
        <Textarea rows={3} value={note} onChange={(event) => setNote(event.target.value)} />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label className="text-[11px]">内部备注</Label>
        <Textarea rows={2} value={internalNote} onChange={(event) => setInternalNote(event.target.value)} />
      </div>
      <Button
        variant={decision === "rejected" ? "destructive" : "default"}
        disabled={review.isPending || (decision !== "approved" && note.trim().length < 4)}
        onClick={submit}
      >
        {review.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
        {decision === "approved" ? "通过" : decision === "partial" ? "部分通过" : "驳回"}
      </Button>
    </section>
  );
}
