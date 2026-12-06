"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { toast } from "sonner";
import {
  ArrowLeft,
  ArrowRight,
  CalendarClock,
  ClipboardList,
  ExternalLink,
  FolderPlus,
  FolderSearch,
  Gauge,
  Gavel,
  History,
  Loader2,
  LogOut,
  MessageSquareWarning,
  NotebookPen,
  Radar,
  ShieldHalf,
  Star,
  Users
} from "lucide-react";
import { DetailPanel, Metric } from "@/components/apps/detail/app-detail-kit";
import { formatCount } from "@/components/overview/overview-kit";
import { ChipInput, Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import type {
  GovernanceActionRecord,
  GovernanceAppeal,
  GovernanceCase,
  GovernanceNotice,
  GovernanceSchedule,
  GovernanceStrike,
  GovernanceWorkspace
} from "@/lib/api/platform-governance";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import {
  useCreateCaseMutation,
  useGovernanceCatalogQuery,
  useGovernancePolicyQuery,
  usePlatformAppGovernanceQuery,
  useRevokeAppSessionsMutation,
  useUpdateGovernanceProfileMutation
} from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";
import { CaseDialog, GovernanceActionDialog, NoticeDialog, ReasonDialog, StrikeDialog } from "./governance-dialogs";
import {
  APPEAL_META,
  AppealBadge,
  CapabilityRow,
  CaseBadge,
  CreditDial,
  DeadlineTag,
  NOTICE_META,
  SIGNAL_LABEL,
  SeverityBadge,
  StateBadge,
  SubHeading,
  actionLabel,
  errorText,
  formatSeconds,
  isAppealOpen,
  isReliefAction,
  stateMeta
} from "./governance-kit";
import { NoticeCard } from "./governance-notices-panel";
import { ScheduleRow, StrikeRow } from "./governance-records-panel";

/**
 * 单应用治理工作台。
 *
 * 页头回答「现在被怎么了、信用怎样」，并放齐全部动作（治理 / 预约、立案、整改、记分、强制下线）；
 * 主区左侧是这个应用的完整时间线（治理动作、申诉、整改、记分、计划、案件按时间合在一条线上），
 * 右侧是现行限制的逐项判定、异常信号、关注与内部备注；往下是案件、整改、申诉、记分、计划的明细。
 */
export function GovernanceWorkspaceView({ appKey, highlightNotice }: { appKey: string; highlightNotice?: number | null }) {
  const query = usePlatformAppGovernanceQuery(appKey);
  const catalog = useGovernanceCatalogQuery().data;
  const policy = useGovernancePolicyQuery().data;
  const data = query.data;

  if (query.isLoading) {
    return (
      <div className="page-stack">
        <Skeleton className="h-40 w-full rounded-2xl" />
        <div className="grid gap-4 xl:grid-cols-3">
          <Skeleton className="h-96 w-full rounded-2xl xl:col-span-2" />
          <Skeleton className="h-96 w-full rounded-2xl" />
        </div>
      </div>
    );
  }
  if (!data) {
    return (
      <div className="page-stack">
        <BackLink />
        <p className="text-sm text-muted-foreground">应用不存在或无权查看</p>
      </div>
    );
  }
  return <WorkspaceBody data={data} catalog={catalog} thresholds={policy?.strike} highlightNotice={highlightNotice} />;
}

function BackLink() {
  return (
    <Link href="/platform?tab=apps" className="inline-flex w-fit items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
      <ArrowLeft className="size-3.5" />
      治理台
    </Link>
  );
}

type Dialogs = "action" | "case" | "notice" | "strike" | "revoke" | null;

function WorkspaceBody({
  data,
  catalog,
  thresholds,
  highlightNotice
}: {
  data: GovernanceWorkspace;
  catalog?: ReturnType<typeof useGovernanceCatalogQuery>["data"];
  thresholds?: { points: Record<string, number> };
  highlightNotice?: number | null;
}) {
  const router = useRouter();
  const { governance: gov, app, credit } = data;
  const appKey = gov.appKey || String(gov.appid);
  const [dialog, setDialog] = useState<Dialogs>(null);
  const revoke = useRevokeAppSessionsMutation();
  const meta = stateMeta(gov.state);
  const openCases = data.cases.filter((item) => item.status !== "closed");

  return (
    <div className="page-stack">
      <BackLink />

      <section className="relative overflow-hidden rounded-2xl border bg-card" style={{ boxShadow: "var(--shadow-soft)" }}>
        <div className={cn("absolute inset-x-0 top-0 h-1", HERO_BAR[gov.state])} />
        <div className="grid gap-5 p-5 lg:grid-cols-[minmax(0,1fr)_auto]">
          <div className="flex min-w-0 flex-col gap-3">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <WatchStar data={data} />
              <h1 className="truncate text-xl font-semibold tracking-tight">{gov.appName}</h1>
              <span className="text-xs text-muted-foreground tabular-nums">#{gov.appid}</span>
              <StateBadge state={gov.state} />
              {data.profile.tags.map((tag) => (
                <Badge key={tag} variant="outline" size="sm">
                  {tag}
                </Badge>
              ))}
            </div>
            {gov.state !== "active" ? (
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span>
                  {formatDateTimeMinute(gov.startAt)} 起 · {gov.operatorName || "系统"} · {actionLabel(gov.lastAction)}
                </span>
                {gov.endAt ? <DeadlineTag value={gov.endAt} /> : <span>无限期</span>}
                {gov.caseId ? (
                  <Link href={`/platform/cases/${gov.caseId}`} className="text-primary hover:underline">
                    依据案件 #{gov.caseId}
                  </Link>
                ) : null}
              </div>
            ) : null}
            {gov.reason ? <p className={cn("max-w-3xl rounded-lg px-3 py-2 text-sm", meta.chip)}>{gov.reason}</p> : null}
            <div className="flex flex-wrap items-center gap-2 pt-1">
              {data.canGovern ? (
                <>
                  <Button size="sm" className="gap-1" onClick={() => setDialog("action")}>
                    <Gavel className="size-3.5" />
                    治理
                  </Button>
                  <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("case")}>
                    <FolderPlus className="size-3.5" />
                    立案
                  </Button>
                  <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("notice")}>
                    <ClipboardList className="size-3.5" />
                    整改通知
                  </Button>
                  <Button size="sm" variant="outline" className="gap-1" onClick={() => setDialog("strike")}>
                    <Gauge className="size-3.5" />
                    记分
                  </Button>
                </>
              ) : null}
              {data.canDanger ? (
                <Button size="sm" variant="ghost" className="gap-1 text-rose-600 hover:text-rose-600" onClick={() => setDialog("revoke")}>
                  <LogOut className="size-3.5" />
                  强制下线
                </Button>
              ) : null}
              <Button asChild size="sm" variant="ghost" className="gap-1">
                <Link href={`/apps/${appKey}`}>
                  <ExternalLink className="size-3.5" />
                  应用配置
                </Link>
              </Button>
            </div>
          </div>
          <div className="flex items-center gap-5 lg:flex-col lg:items-end">
            <CreditDial credit={credit} size={96} />
            {credit.recommendation && credit.recommendation !== gov.state ? (
              <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
                建议 <StateBadge state={credit.recommendation} size="sm" />
              </span>
            ) : null}
          </div>
        </div>
      </section>

      {app ? (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-7">
          <Metric label="用户" icon={Users} tone="sky" value={formatCount(app.totalUsers)} hint={`封禁或停用 ${app.bannedUsers + app.disabledUsers}`} />
          <Metric label="今日新增" value={app.newUsersToday} />
          <Metric label="今日登录" value={app.loginSuccessToday} hint={`失败 ${app.loginFailureToday}`} emphasis={app.loginFailureToday > app.loginSuccessToday ? "warn" : undefined} />
          <Metric label="应用管理员" value={app.adminCount} />
          <Metric label="未结案件" icon={FolderSearch} tone="violet" value={openCases.length} />
          <Metric label="整改中" icon={ClipboardList} tone="amber" value={app.openNotices} />
          <Metric label="有效记分" icon={Gauge} tone="rose" value={credit.activePoints} hint={credit.nextExpiryAt ? `最近 ${formatRelative(credit.nextExpiryAt)} 到期` : undefined} />
        </div>
      ) : null}

      <div className="grid min-w-0 gap-4 xl:grid-cols-3">
        <Timeline data={data} className="xl:col-span-2" />
        <div className="flex min-w-0 flex-col gap-4">
          <DetailPanel icon={ShieldHalf} tone={meta.tone} title="现行判定">
            <div className="-mx-2 flex flex-col">
              {(catalog?.capabilities ?? []).map((capability) => (
                <CapabilityRow
                  key={capability.key}
                  label={capability.name}
                  blocked={Boolean(gov.restrictions[capability.field])}
                  enforcement={capability.enforcement}
                />
              ))}
            </div>
          </DetailPanel>
          <SignalsPanel data={data} />
          <ProfilePanel data={data} />
          <EligibilityPanel data={data} />
        </div>
      </div>

      <div className="grid min-w-0 gap-4 xl:grid-cols-2">
        <CasesPanel cases={data.cases} />
        <AppealsPanel appeals={data.appeals} />
      </div>

      <DetailPanel icon={ClipboardList} tone="amber" title="整改通知" description={data.notices.length ? `${data.notices.length} 份` : undefined}>
        {data.notices.length === 0 ? (
          <p className="text-xs text-muted-foreground">暂无整改通知</p>
        ) : (
          <div className="grid gap-3 lg:grid-cols-2">
            {data.notices.map((notice) => (
              <NoticeCard
                key={notice.id}
                notice={notice}
                canGovern={data.canGovern}
                showApp={false}
                className={highlightNotice === notice.id ? "ring-2 ring-primary/40" : undefined}
              />
            ))}
          </div>
        )}
      </DetailPanel>

      <div className="grid min-w-0 gap-4 xl:grid-cols-2">
        <DetailPanel icon={Gauge} tone="rose" title="违规记分" bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0">
          {data.strikes.length === 0 ? (
            <p className="px-5 pb-5 text-xs text-muted-foreground">暂无记分</p>
          ) : (
            <ul className="divide-y border-t">
              {data.strikes.map((item) => (
                <StrikeRow key={item.id} item={item} canGovern={data.canGovern} showApp={false} />
              ))}
            </ul>
          )}
        </DetailPanel>
        <DetailPanel icon={CalendarClock} tone="sky" title="计划治理" bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0">
          {data.schedules.length === 0 ? (
            <p className="px-5 pb-5 text-xs text-muted-foreground">暂无计划</p>
          ) : (
            <ul className="divide-y border-t">
              {data.schedules.map((item) => (
                <ScheduleRow key={item.id} item={item} canGovern={data.canGovern} showApp={false} />
              ))}
            </ul>
          )}
        </DetailPanel>
      </div>

      <GovernanceActionDialog
        open={dialog === "action"}
        onOpenChange={(open) => !open && setDialog(null)}
        targets={[{ appid: gov.appid, name: gov.appName || "", appKey, state: gov.state }]}
        catalog={catalog}
        canDanger={data.canDanger}
        credit={credit}
        cases={data.cases}
        defaultCaseId={gov.caseId ?? openCases[0]?.id}
      />
      <CaseDialog open={dialog === "case"} onOpenChange={(open) => !open && setDialog(null)} appKey={appKey} onCreated={(created) => router.push(`/platform/cases/${created.id}`)} />
      <NoticeDialog
        open={dialog === "notice"}
        onOpenChange={(open) => !open && setDialog(null)}
        appKey={appKey}
        cases={data.cases}
        defaultCaseId={openCases[0]?.id}
        capabilities={catalog?.capabilities}
      />
      <StrikeDialog
        open={dialog === "strike"}
        onOpenChange={(open) => !open && setDialog(null)}
        appKey={appKey}
        cases={data.cases}
        points={thresholds?.points as Record<"low" | "medium" | "high" | "critical", number> | undefined}
      />
      <ReasonDialog
        open={dialog === "revoke"}
        title={`强制下线「${gov.appName}」的全部在线用户`}
        description="治理状态不变，所有会话立即失效"
        confirmLabel="强制下线"
        destructive
        pending={revoke.isPending}
        onOpenChange={(open) => !open && setDialog(null)}
        onConfirm={async (reason) => {
          try {
            const record = await revoke.mutateAsync({ appKey, reason: reason || "平台强制下线" });
            toast.success(`已下线 ${record.revokedSessions} 个会话`);
            setDialog(null);
          } catch (error) {
            toast.error(errorText(error, "强制下线失败"));
          }
        }}
      />
    </div>
  );
}

const HERO_BAR: Record<string, string> = {
  active: "bg-emerald-500",
  restricted: "bg-amber-500",
  frozen: "bg-sky-500",
  suspended: "bg-violet-500",
  banned: "bg-rose-500",
  archived: "bg-zinc-400"
};

function WatchStar({ data }: { data: GovernanceWorkspace }) {
  const update = useUpdateGovernanceProfileMutation();
  const profile = data.profile;
  const toggle = async () => {
    try {
      await update.mutateAsync({
        appKey: data.governance.appKey || data.governance.appid,
        payload: { watched: !profile.watched, watchReason: profile.watchReason, tags: profile.tags, note: profile.note }
      });
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
    }
  };
  return (
    <button
      type="button"
      aria-label={profile.watched ? "移出关注" : "加入关注"}
      disabled={!data.canGovern || update.isPending}
      onClick={toggle}
      className="grid size-7 place-items-center rounded-md transition-colors hover:bg-muted disabled:opacity-60"
    >
      <Star className={cn("size-4", profile.watched ? "fill-amber-400 text-amber-400" : "text-muted-foreground")} />
    </button>
  );
}

/* ── 时间线 ── */

type TimelineKind = "action" | "appeal" | "notice" | "strike" | "schedule" | "case";
type TimelineEntry = { key: string; kind: TimelineKind; at: string; render: () => React.ReactNode; dot: string };

function buildTimeline(data: GovernanceWorkspace): TimelineEntry[] {
  const out: TimelineEntry[] = [];
  data.actions.forEach((item: GovernanceActionRecord) =>
    out.push({
      key: `a${item.id}`,
      kind: "action",
      at: item.createdAt,
      dot: isReliefAction(item.action) ? "bg-emerald-500" : item.action === "revoke_sessions" ? "bg-sky-500" : "bg-rose-500",
      render: () => (
        <>
          <Line>
            <strong className="font-medium">{actionLabel(item.action)}</strong>
            {item.fromState !== item.toState ? (
              <span className="flex items-center gap-1">
                <StateBadge state={item.fromState} size="sm" />
                <ArrowRight className="size-3 text-muted-foreground" />
                <StateBadge state={item.toState} size="sm" />
              </span>
            ) : null}
            {item.endAt ? <span className="text-[11px] text-muted-foreground">至 {formatDateTimeMinute(item.endAt)}</span> : null}
          </Line>
          <Sub>
            {item.operatorName || "系统"}
            {item.revokedSessions > 0 ? ` · 下线 ${item.revokedSessions} 个会话` : ""}
            {item.reason ? ` · ${item.reason}` : ""}
          </Sub>
          {item.note ? <Sub className="text-amber-600 dark:text-amber-400">内部：{item.note}</Sub> : null}
        </>
      )
    })
  );
  data.appeals.forEach((item: GovernanceAppeal) => {
    out.push({
      key: `p${item.id}`,
      kind: "appeal",
      at: item.createdAt,
      dot: "bg-violet-500",
      render: () => (
        <>
          <Line>
            <strong className="font-medium">{item.level >= 2 ? "申请复审" : "提交申诉"}</strong>
            <AppealBadge status={item.status} overdue={item.overdue} />
            <Link href={`/platform?tab=appeals&appeal=${item.id}`} className="text-[11px] text-primary hover:underline">
              #{item.id}
            </Link>
          </Line>
          <Sub>
            {item.submittedByName} · {item.content}
          </Sub>
        </>
      )
    });
    if (item.reviewedAt && !isAppealOpen(item.status)) {
      out.push({
        key: `pr${item.id}`,
        kind: "appeal",
        at: item.reviewedAt,
        dot: item.status === "rejected" ? "bg-rose-500" : "bg-violet-500",
        render: () => (
          <>
            <Line>
              <strong className="font-medium">申诉{APPEAL_META[item.status].label}</strong>
              <span className="text-[11px] text-muted-foreground">#{item.id}</span>
            </Line>
            <Sub>
              {item.reviewAdminName}
              {item.reviewNote ? ` · ${item.reviewNote}` : ""}
            </Sub>
          </>
        )
      });
    }
  });
  data.notices.forEach((item: GovernanceNotice) =>
    out.push({
      key: `n${item.id}`,
      kind: "notice",
      at: item.createdAt,
      dot: "bg-amber-500",
      render: () => (
        <>
          <Line>
            <strong className="font-medium">整改通知</strong>
            <span className="truncate">{item.title}</span>
            <span className="text-[11px] text-muted-foreground">{NOTICE_META[item.status].label}</span>
          </Line>
          <Sub>
            {item.issuedByName} · {item.items.length} 条要求 · 截止 {formatDateTimeMinute(item.deadlineAt)}
          </Sub>
        </>
      )
    })
  );
  data.strikes.forEach((item: GovernanceStrike) =>
    out.push({
      key: `s${item.id}`,
      kind: "strike",
      at: item.createdAt,
      dot: "bg-rose-400",
      render: () => (
        <>
          <Line>
            <strong className="font-medium">记分 −{item.points}</strong>
            <SeverityBadge severity={item.severity} />
            {item.revokedAt ? <span className="text-[11px] text-muted-foreground">已撤销</span> : null}
          </Line>
          <Sub>
            {item.createdByName} · {item.reason}
          </Sub>
        </>
      )
    })
  );
  data.schedules.forEach((item: GovernanceSchedule) =>
    out.push({
      key: `c${item.id}`,
      kind: "schedule",
      at: item.createdAt,
      dot: "bg-sky-500",
      render: () => (
        <>
          <Line>
            <strong className="font-medium">预约{actionLabel(item.input.action)}</strong>
            <span className="text-[11px] text-muted-foreground">
              {formatDateTimeMinute(item.executeAt)} 执行{item.input.durationSeconds ? ` · ${formatSeconds(item.input.durationSeconds)}` : ""}
            </span>
          </Line>
          <Sub>
            {item.createdByName} · {item.input.reason}
          </Sub>
        </>
      )
    })
  );
  data.cases.forEach((item: GovernanceCase) =>
    out.push({
      key: `k${item.id}`,
      kind: "case",
      at: item.createdAt,
      dot: "bg-zinc-500",
      render: () => (
        <>
          <Line>
            <strong className="font-medium">立案</strong>
            <Link href={`/platform/cases/${item.id}`} className="truncate hover:underline">
              #{item.id} {item.title}
            </Link>
            <CaseBadge status={item.status} outcome={item.outcome} />
          </Line>
          <Sub>{item.createdByName}</Sub>
        </>
      )
    })
  );
  return out.sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime());
}

function Line({ children }: { children: React.ReactNode }) {
  return <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">{children}</div>;
}

function Sub({ children, className }: { children: React.ReactNode; className?: string }) {
  return <p className={cn("mt-0.5 line-clamp-2 text-xs text-muted-foreground", className)}>{children}</p>;
}

function Timeline({ data, className }: { data: GovernanceWorkspace; className?: string }) {
  const [filter, setFilter] = useState<"all" | TimelineKind>("all");
  const entries = useMemo(() => buildTimeline(data), [data]);
  const shown = filter === "all" ? entries : entries.filter((item) => item.kind === filter);
  return (
    <DetailPanel
      icon={History}
      tone="primary"
      title="治理时间线"
      className={className}
      aside={
        <Segmented
          value={filter}
          onChange={setFilter}
          options={[
            { value: "all", label: "全部" },
            { value: "action", label: "处置" },
            { value: "appeal", label: "申诉" },
            { value: "notice", label: "整改" },
            { value: "strike", label: "记分" },
            { value: "schedule", label: "计划" }
          ]}
        />
      }
    >
      {shown.length === 0 ? (
        <p className="py-6 text-center text-xs text-muted-foreground">暂无记录</p>
      ) : (
        <ol className="relative ml-2 flex max-h-[560px] flex-col gap-4 overflow-y-auto border-l border-border pr-1 pl-5">
          {shown.map((entry) => (
            <li key={entry.key} className="relative">
              <span className={cn("absolute top-1.5 -left-[25px] size-2.5 rounded-full ring-4 ring-card", entry.dot)} />
              <div className="flex items-start gap-3">
                <div className="min-w-0 flex-1">{entry.render()}</div>
                <span className="shrink-0 text-[11px] text-muted-foreground" title={formatDateTimeMinute(entry.at)}>
                  {formatRelative(entry.at)}
                </span>
              </div>
            </li>
          ))}
        </ol>
      )}
    </DetailPanel>
  );
}

/* ── 侧栏 ── */

function SignalsPanel({ data }: { data: GovernanceWorkspace }) {
  const router = useRouter();
  const create = useCreateCaseMutation();
  if (data.signals.length === 0) return null;
  return (
    <DetailPanel icon={Radar} tone="rose" title="异常信号">
      <ul className="flex flex-col gap-2">
        {data.signals.map((signal) => (
          <li key={signal.kind} className="rounded-lg border border-border/70 p-2.5">
            <div className="flex items-center gap-2">
              <span className={cn("size-2 rounded-full", signal.level === "critical" ? "bg-rose-500" : "bg-amber-500")} />
              <span className="flex-1 text-xs font-medium">{SIGNAL_LABEL[signal.kind]}</span>
              {signal.caseId ? (
                <Link href={`/platform/cases/${signal.caseId}`} className="text-[11px] text-primary hover:underline">
                  案件 #{signal.caseId}
                </Link>
              ) : data.canGovern ? (
                <Button
                  size="sm"
                  variant="outline"
                  className="h-6 text-[11px]"
                  disabled={create.isPending}
                  onClick={async () => {
                    try {
                      const created = await create.mutateAsync({ appKey: signal.appKey, payload: { signal: signal.kind, assignToMe: true } });
                      router.push(`/platform/cases/${created.id}`);
                    } catch (error) {
                      toast.error(errorText(error, "立案失败"));
                    }
                  }}
                >
                  立案
                </Button>
              ) : null}
            </div>
            <p className="mt-1 text-[11px] text-muted-foreground">{signal.message}</p>
          </li>
        ))}
      </ul>
    </DetailPanel>
  );
}

function ProfilePanel({ data }: { data: GovernanceWorkspace }) {
  const profile = data.profile;
  return <ProfileForm key={profile.updatedAt ?? "new"} data={data} />;
}

function ProfileForm({ data }: { data: GovernanceWorkspace }) {
  const profile = data.profile;
  const [watched, setWatched] = useState(profile.watched);
  const [tags, setTags] = useState<string[]>(profile.tags);
  const [note, setNote] = useState(profile.note ?? "");
  const update = useUpdateGovernanceProfileMutation();
  const dirty = watched !== profile.watched || note !== (profile.note ?? "") || tags.join("|") !== profile.tags.join("|");

  const save = async () => {
    try {
      await update.mutateAsync({
        appKey: data.governance.appKey || data.governance.appid,
        payload: { watched, watchReason: profile.watchReason, tags, note }
      });
      toast.success("已保存");
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
    }
  };

  return (
    <DetailPanel
      icon={NotebookPen}
      tone="muted"
      title="关注与备注"
      description={profile.updatedByName ? `${profile.updatedByName} · ${formatRelative(profile.updatedAt)}` : undefined}
    >
      <div className="flex flex-col gap-3">
        <label className="flex items-center justify-between text-xs">
          关注名单
          <Switch checked={watched} disabled={!data.canGovern} onCheckedChange={setWatched} />
        </label>
        <ChipInput value={tags} onChange={setTags} mono={false} placeholder="标签，回车添加" ariaLabel="标签" />
        <Textarea rows={3} value={note} disabled={!data.canGovern} placeholder="内部备注" onChange={(event) => setNote(event.target.value)} />
        {data.canGovern ? (
          <Button size="sm" className="self-end" disabled={!dirty || update.isPending} onClick={save}>
            {update.isPending ? <Loader2 className="size-3.5 animate-spin" /> : null}
            保存
          </Button>
        ) : null}
      </div>
    </DetailPanel>
  );
}

function EligibilityPanel({ data }: { data: GovernanceWorkspace }) {
  const e = data.eligibility;
  if (data.governance.state === "active") return null;
  return (
    <DetailPanel icon={MessageSquareWarning} tone="violet" title="申诉资格">
      <dl className="grid grid-cols-2 gap-3 text-xs">
        <div>
          <dt className="text-[11px] text-muted-foreground">本段已用</dt>
          <dd className="mt-0.5 font-medium tabular-nums">
            {e.used}/{e.maxPerEpisode}
          </dd>
        </div>
        <div>
          <dt className="text-[11px] text-muted-foreground">现在能否申诉</dt>
          <dd className={cn("mt-0.5 font-medium", e.canSubmit ? "text-emerald-600" : "text-muted-foreground")}>{e.canSubmit ? "可以" : e.message}</dd>
        </div>
        {e.canEscalate ? (
          <div className="col-span-2">
            <dt className="text-[11px] text-muted-foreground">可申请复审</dt>
            <dd className="mt-0.5">截止 {formatDateTimeMinute(e.escalateDeadline)}</dd>
          </div>
        ) : null}
      </dl>
    </DetailPanel>
  );
}

function CasesPanel({ cases }: { cases: GovernanceCase[] }) {
  return (
    <DetailPanel icon={FolderSearch} tone="violet" title="案件" description={cases.length ? `${cases.length} 件` : undefined} bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0">
      {cases.length === 0 ? (
        <p className="px-5 pb-5 text-xs text-muted-foreground">暂无案件</p>
      ) : (
        <ul className="divide-y border-t">
          {cases.map((item) => (
            <li key={item.id}>
              <Link href={`/platform/cases/${item.id}`} className="flex items-center gap-3 px-4 py-2.5 hover:bg-muted/30">
                <span className="text-xs text-muted-foreground tabular-nums">#{item.id}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{item.title}</span>
                  <span className="flex items-center gap-2 text-[11px] text-muted-foreground">
                    <SeverityBadge severity={item.severity} />
                    {item.assigneeName || "无人承办"}
                  </span>
                </span>
                <CaseBadge status={item.status} outcome={item.outcome} />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </DetailPanel>
  );
}

function AppealsPanel({ appeals }: { appeals: GovernanceAppeal[] }) {
  return (
    <DetailPanel icon={MessageSquareWarning} tone="violet" title="申诉" description={appeals.length ? `${appeals.length} 份` : undefined} bodyClassName="px-0 pb-0 sm:px-0 sm:pb-0">
      {appeals.length === 0 ? (
        <p className="px-5 pb-5 text-xs text-muted-foreground">暂无申诉</p>
      ) : (
        <ul className="divide-y border-t">
          {appeals.map((item) => (
            <li key={item.id}>
              <Link href={`/platform?tab=appeals&appeal=${item.id}`} className="flex items-center gap-3 px-4 py-2.5 hover:bg-muted/30">
                <span className="text-xs text-muted-foreground tabular-nums">#{item.id}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{item.content}</span>
                  <span className="text-[11px] text-muted-foreground">
                    {item.submittedByName} · {formatRelative(item.createdAt)}
                  </span>
                </span>
                <AppealBadge status={item.status} level={item.level} overdue={item.overdue} />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </DetailPanel>
  );
}
