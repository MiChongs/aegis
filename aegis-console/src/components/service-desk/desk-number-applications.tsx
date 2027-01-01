"use client";

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryState } from "nuqs";
import {
  AppWindow,
  Ban,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock,
  Hash,
  MonitorSmartphone,
  Quote,
  RefreshCw,
  Search,
  Settings2,
  TriangleAlert,
  X
} from "lucide-react";
import { toast } from "sonner";
import { TonalIcon } from "@/components/apps/detail/app-detail-kit";
import { NumberChip, NumberTierBadge } from "@/components/apps/user-number/number-shared";
import { PersonAvatar, formatDateTime, formatDuration, formatRelativeTime } from "@/components/tickets/ticket-shared";
import { useAppScope } from "./desk-state";
import { ConfirmActionDialog } from "@/components/users/detail/records/records-shared";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api-client";
import { numberApplicationApps, selectedNumberApp, type NumberApplicationApp } from "@/lib/number-application-apps";
import { NUMBER_GRANT, NUMBER_READ, type NumberApplication, type NumberApplicationStatus } from "@/lib/api/user-number";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppAccessFilter, useAppPermissionChecker, usePermission } from "@/lib/permissions";
import { useTicketAppsQuery } from "@/lib/ticket-hooks";
import {
  useApproveNumberApplicationMutation,
  useBatchNumberApplicationsMutation,
  useNumberApplicationsQuery,
  useRejectNumberApplicationMutation
} from "@/lib/user-number-hooks";
import { cn } from "@/lib/utils";

// 短号申请（后端 docs/user-number.md「短号申请」）：用户在号码页提交短号与理由，号码立即锁定给他；
// 这里逐条发放（换上号，不扣权益、不看冷却，旧号冻结给本人）或不发放（原因必填，写进站内信）。
//
// 地址栏：?tab=numbers&app=10000&nstatus=pending&nq=520&npage=2；应用范围 ?app= 与统计分析、提议共用。
// 接口按应用分开（/api/admin/apps/:app/numbers/applications），这一页总是落在一个具体应用上：没选时取应用列表的第一个。
// 每行的会员档位、申请与发放次数、封禁、同设备待审核都由列表接口直接带出，不逐行请求。

const STATUSES = ["pending", "approved", "rejected", "withdrawn", "expired"] as const satisfies readonly NumberApplicationStatus[];
const STATUS_LABEL: Record<NumberApplicationStatus, string> = {
  pending: "待审核",
  approved: "已发放",
  rejected: "未发放",
  withdrawn: "已撤回",
  expired: "已过期"
};
const STATUS_BADGE: Record<NumberApplicationStatus, "warning" | "success" | "secondary" | "outline"> = {
  pending: "warning",
  approved: "success",
  rejected: "secondary",
  withdrawn: "outline",
  expired: "outline"
};
const STATUS_FILTERS = [...STATUSES, "all"] as const;
type StatusFilter = (typeof STATUS_FILTERS)[number];

/** 不发放的常用原因，点一下填进原因框 */
const REJECT_REASONS = ["号码保留自用", "申请过于频繁", "账号存在异常", "号码不适合发放"];

const PAGE_SIZE = 20;
const URL_OPTIONS = { history: "replace", clearOnDefault: true } as const;

export function DeskNumberApplications() {
  const [scopeApp, setScopeApp] = useAppScope();
  const appsQuery = useTicketAppsQuery("feedback", undefined, "numbers");
  const { allowed: canListApps, loading: permissionsLoading } = usePermission("app:info:read");
  const adminApps = useAdminAppsQuery(canListApps);
  const canRead = useAppAccessFilter(NUMBER_READ);
  const loading = permissionsLoading || appsQuery.isLoading || (canListApps && adminApps.isLoading);
  const apps = useMemo(() => numberApplicationApps(appsQuery.data ?? [], canListApps ? adminApps.data ?? [] : [], canRead),
    [appsQuery.data, adminApps.data, canListApps, canRead]);
  const current = loading ? undefined : selectedNumberApp(apps, scopeApp);
  const appId = current?.appid;

  const [status, setStatus] = useQueryState("nstatus", parseAsStringLiteral(STATUS_FILTERS).withDefault("pending").withOptions(URL_OPTIONS));
  const [keyword, setKeyword] = useQueryState("nq", parseAsString.withDefault("").withOptions(URL_OPTIONS));
  const [page, setPage] = useQueryState("npage", parseAsInteger.withDefault(1).withOptions(URL_OPTIONS));
  const [typed, setTyped] = useState(keyword);

  // 搜索框防抖 300ms 再写进地址栏
  useEffect(() => {
    if (typed === keyword) return;
    const timer = window.setTimeout(() => void Promise.all([setKeyword(typed.trim() || null), setPage(null)]), 300);
    return () => window.clearTimeout(timer);
  }, [typed, keyword, setKeyword, setPage]);

  const appKey = appId ? String(appId) : null;
  const linkKey = current?.appKey || null;
  const query = useNumberApplicationsQuery(appKey, {
    status: status === "all" ? "" : status,
    q: keyword || undefined,
    page,
    limit: PAGE_SIZE
  });
  const can = useAppPermissionChecker(appId ?? null);
  const canGrant = can(NUMBER_GRANT);

  // 勾选跟着「应用 + 筛选 + 页码」走：换了任何一个，之前的勾选不再算数
  const scope = `${appId}|${status}|${keyword}|${page}`;
  const [selection, setSelection] = useState<{ scope: string; ids: number[] }>({ scope, ids: [] });
  const selected = selection.scope === scope ? selection.ids : [];
  const setSelected = (update: number[] | ((prev: number[]) => number[])) =>
    setSelection((prev) => {
      const base = prev.scope === scope ? prev.ids : [];
      return { scope, ids: typeof update === "function" ? update(base) : update };
    });
  const items = useMemo(() => query.data?.items ?? [], [query.data?.items]);
  const pendingIds = useMemo(() => items.filter((item) => item.status === "pending").map((item) => item.id), [items]);
  // 锁定剩余时间按分钟刷新
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => window.clearInterval(timer);
  }, []);

  const counts = query.data?.counts ?? {};
  const all = STATUSES.reduce((sum, key) => sum + (counts[key] ?? 0), 0);
  const totalPages = query.data ? Math.max(1, Math.ceil(query.data.total / PAGE_SIZE)) : 1;
  const policy = query.data?.policy;

  const pickStatus = (next: StatusFilter) => void Promise.all([setStatus(next === "pending" ? null : next), setPage(null)]);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <AppPicker apps={apps} loading={loading} value={appId} onChange={(next) => {
          setSelected([]);
          setScopeApp(next);
        }} />
        <nav aria-label="申请状态" className="flex flex-wrap items-center gap-0.5 rounded-xl bg-muted/70 p-1">
          {STATUSES.map((key) => (
            <StatusTab key={key} active={status === key} label={STATUS_LABEL[key]} count={counts[key] ?? 0} onClick={() => pickStatus(key)} />
          ))}
          <StatusTab active={status === "all"} label="全部" count={all} onClick={() => pickStatus("all")} />
        </nav>
        <div className="relative ml-auto w-full sm:w-64">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={typed}
            onChange={(event) => setTyped(event.target.value)}
            placeholder="号码、账号、昵称"
            aria-label="搜索短号申请"
            className="h-9 pl-8"
          />
        </div>
      </div>

      {policy && !policy.enabled ? (
        <Alert>
          <Settings2 />
          <AlertTitle>这个应用还没开放短号申请</AlertTitle>
          <AlertDescription>
            <span>
              用户的号码页不显示「短号」页签。在{" "}
              {linkKey ? (
                <Link className="font-medium text-foreground underline underline-offset-4" href={`/apps/${encodeURIComponent(linkKey)}?tab=numbers`}>
                  应用配置 › 用户号码
                </Link>
              ) : (
                "应用配置 › 用户号码"
              )}{" "}
              的设置里打开「开放短号申请」。
            </span>
          </AlertDescription>
        </Alert>
      ) : null}

      {canGrant && selected.length > 0 && appKey ? (
        <BatchBar appKey={appKey} ids={selected} onDone={() => setSelected([])} onClear={() => setSelected([])} />
      ) : null}

      {!loading && !appKey && ((canListApps && adminApps.isError) || appsQuery.isError) ? (
        <ErrorBlock onRetry={() => {
          if (canListApps) void adminApps.refetch();
          void appsQuery.refetch();
        }} />
      ) : !loading && !appKey ? (
        <Empty><EmptyHeader><EmptyTitle>暂无可查看短号申请的应用</EmptyTitle></EmptyHeader></Empty>
      ) : query.isError ? (
        <ErrorBlock onRetry={() => void query.refetch()} />
      ) : query.isLoading || !appKey ? (
        <div className="flex flex-col gap-2">
          {Array.from({ length: 4 }, (_, index) => (
            <Skeleton key={index} className="h-28 rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <Empty className="rounded-xl border border-dashed py-14">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Hash />
            </EmptyMedia>
            <EmptyTitle>{keyword ? "没有找到匹配的申请" : status === "all" ? "还没有短号申请" : `没有${STATUS_LABEL[status]}的申请`}</EmptyTitle>
            <EmptyDescription>用户在「我的号码 › 短号」里提交的申请会出现在这里，提交后号码就锁定给申请人。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <>
          {canGrant && pendingIds.length > 0 ? (
            <label className="flex w-fit items-center gap-2 px-1 text-xs text-muted-foreground">
              <Checkbox
                checked={selected.length > 0 && selected.length === pendingIds.length ? true : selected.length > 0 ? "indeterminate" : false}
                onCheckedChange={(checked) => setSelected(checked === true ? pendingIds : [])}
              />
              选择本页待审核的 {pendingIds.length} 条
            </label>
          ) : null}
          <ul className={cn("flex flex-col gap-2 transition-opacity", query.isPlaceholderData && "opacity-60")}>
            {items.map((item) => (
              <ApplicationRow
                key={item.id}
                appKey={appKey}
                linkKey={linkKey}
                item={item}
                now={now}
                canGrant={canGrant}
                selected={selected.includes(item.id)}
                onSelect={(checked) => setSelected((prev) => (checked ? [...prev, item.id] : prev.filter((id) => id !== item.id)))}
              />
            ))}
          </ul>
        </>
      )}

      {totalPages > 1 ? (
        <div className="flex items-center justify-end gap-2 text-sm text-muted-foreground">
          <span className="tabular-nums">
            第 {page} / {totalPages} 页 · 共 {query.data?.total ?? 0} 条
          </span>
          <Button size="icon-sm" variant="outline" aria-label="上一页" disabled={page <= 1} onClick={() => void setPage(page - 1)}>
            <ChevronLeft />
          </Button>
          <Button size="icon-sm" variant="outline" aria-label="下一页" disabled={page >= totalPages} onClick={() => void setPage(page + 1)}>
            <ChevronRight />
          </Button>
        </div>
      ) : null}
    </div>
  );
}

/** 应用选择：只列具体应用（接口按应用分开），我创建的在前 */
function AppPicker({
  apps,
  loading,
  value,
  onChange
}: {
  apps: NumberApplicationApp[];
  loading: boolean;
  value: number | undefined;
  onChange: (next: number) => void;
}) {
  const owned = apps.filter((app) => app.owned);
  const others = apps.filter((app) => !app.owned);
  const renderItem = (app: NumberApplicationApp) => (
    <SelectItem key={app.appid} value={String(app.appid)}>
      {app.appName || `应用 #${app.appid}`}
    </SelectItem>
  );
  return (
    <Select value={value === undefined ? "" : String(value)} onValueChange={(next) => onChange(Number(next))}>
      <SelectTrigger className="h-9 w-56" aria-label="应用">
        <AppWindow className="size-4 text-muted-foreground" />
        <SelectValue placeholder={loading ? "加载应用…" : "选择应用"} />
      </SelectTrigger>
      <SelectContent className="max-h-80">
        {owned.length > 0 ? (
          <SelectGroup>
            <SelectLabel>我创建的应用</SelectLabel>
            {owned.map(renderItem)}
          </SelectGroup>
        ) : null}
        {owned.length > 0 && others.length > 0 ? <SelectSeparator /> : null}
        {others.length > 0 ? (
          <SelectGroup>
            <SelectLabel>{owned.length > 0 ? "其他应用" : "应用"}</SelectLabel>
            {others.map(renderItem)}
          </SelectGroup>
        ) : null}
      </SelectContent>
    </Select>
  );
}

function StatusTab({ active, label, count, onClick }: { active: boolean; label: string; count: number; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? "page" : undefined}
      className={cn(
        "flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/40",
        active ? "bg-background font-medium text-foreground shadow-sm ring-1 ring-border/60" : "text-muted-foreground hover:text-foreground"
      )}
    >
      {label}
      <span className="text-[11px] tabular-nums text-muted-foreground">{count}</span>
    </button>
  );
}

/** 一条申请：左边申请人、中间申请的号码与理由、右边发放 / 不发放（或处理结果） */
function ApplicationRow({
  appKey,
  linkKey,
  item,
  now,
  canGrant,
  selected,
  onSelect
}: {
  appKey: string;
  linkKey: string | null;
  item: NumberApplication;
  now: number;
  canGrant: boolean;
  selected: boolean;
  onSelect: (checked: boolean) => void;
}) {
  const pending = item.status === "pending";
  const name = item.nickname || item.account || (item.userId ? `用户 #${item.userId}` : "已注销的用户");
  const left = new Date(item.expiresAt).getTime() - now;
  const tiers = item.tiers ?? [];

  return (
    <li
      className={cn(
        "flex flex-col gap-4 rounded-xl border bg-card p-4 transition-colors lg:flex-row lg:items-center",
        selected && "border-primary/50 bg-primary/[0.03]"
      )}
    >
      <div className="flex min-w-0 items-start gap-3 lg:w-80 lg:shrink-0">
        {canGrant && pending ? (
          <Checkbox className="mt-3" checked={selected} onCheckedChange={(checked) => onSelect(checked === true)} aria-label={`选择 ${name} 的申请`} />
        ) : null}
        <PersonAvatar name={name} src={item.avatar} />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex min-w-0 items-center gap-1.5">
            {item.userId && linkKey ? (
              <Link href={`/app-users/${encodeURIComponent(linkKey)}/${item.userId}`} className="truncate font-medium text-foreground hover:underline">
                {name}
              </Link>
            ) : (
              <span className="truncate font-medium text-muted-foreground">{name}</span>
            )}
            {item.lifetime ? <Badge variant="warning" size="sm">永久会员</Badge> : null}
            {tiers.map((tier) => (
              <Badge key={tier.key} variant="info" size="sm">
                {tier.label}
              </Badge>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
            {item.account && item.account !== name ? <span className="truncate">{item.account}</span> : null}
            <span className="flex items-center gap-1">
              当前号码 <NumberChip number={item.currentNumber || item.fromNumber} tier={item.currentTier} />
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
            {item.registeredAt ? <span title={formatDateTime(item.registeredAt)}>{formatRelativeTime(item.registeredAt)}注册</span> : null}
            {item.level > 0 ? <span>Lv.{item.level}</span> : null}
            <span>
              申请 {item.applied} 次 · 发放 {item.approved} 次
            </span>
          </div>
          <RiskFlags item={item} />
        </div>
      </div>

      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div className="flex items-center gap-2">
          <span className="font-mono text-2xl font-semibold tracking-wider tabular-nums">{item.number}</span>
          <NumberTierBadge tier={item.tier} />
          <span className="text-xs text-muted-foreground">{item.number.length} 位</span>
        </div>
        {item.reason ? (
          <p className="flex gap-1.5 text-sm text-foreground/90">
            <Quote className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
            <span className="line-clamp-3 break-words">{item.reason}</span>
          </p>
        ) : (
          <p className="text-xs text-muted-foreground">没有填写理由</p>
        )}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span title={formatDateTime(item.createdAt)}>{formatRelativeTime(item.createdAt)}提交</span>
          {pending ? (
            <span className={cn("flex items-center gap-1", left < 24 * 3600_000 && "text-amber-700 dark:text-amber-400")} title={formatDateTime(item.expiresAt)}>
              <Clock className="size-3.5" />
              {left > 0 ? `锁定还剩 ${formatDuration(left)}` : "已到期"}
            </span>
          ) : null}
        </div>
      </div>

      <div className="flex shrink-0 flex-col items-stretch gap-2 lg:w-56 lg:items-end">
        {pending ? (
          canGrant ? (
            <DecisionButtons appKey={appKey} item={item} name={name} />
          ) : (
            <Badge variant={STATUS_BADGE.pending}>{STATUS_LABEL.pending}</Badge>
          )
        ) : (
          <DecisionSummary item={item} />
        )}
      </div>
    </li>
  );
}

/** 申请人的风险提示：封禁、同设备的其他待审核申请 */
function RiskFlags({ item }: { item: NumberApplication }) {
  const flags: Array<{ key: string; icon: typeof Ban; text: string; tone: string }> = [];
  if (item.activeBan) flags.push({ key: "ban", icon: Ban, text: "封禁中", tone: "text-red-700 dark:text-red-400" });
  else if (item.bans > 0) flags.push({ key: "ban", icon: Ban, text: `封禁记录 ${item.bans} 条`, tone: "text-amber-700 dark:text-amber-400" });
  if (item.sameDevicePending > 0) {
    flags.push({ key: "device", icon: MonitorSmartphone, text: `同设备 ${item.sameDevicePending} 个申请`, tone: "text-amber-700 dark:text-amber-400" });
  }
  if (item.rejected > 0) flags.push({ key: "rejected", icon: X, text: `未发放 ${item.rejected} 次`, tone: "text-muted-foreground" });
  if (flags.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11px]">
      {flags.map((flag) => (
        <span key={flag.key} className={cn("flex items-center gap-1", flag.tone)}>
          <flag.icon className="size-3" />
          {flag.text}
        </span>
      ))}
    </div>
  );
}

function DecisionSummary({ item }: { item: NumberApplication }) {
  return (
    <div className="flex flex-col items-start gap-1 text-xs text-muted-foreground lg:items-end">
      <Badge variant={STATUS_BADGE[item.status]}>{item.statusText || STATUS_LABEL[item.status]}</Badge>
      {item.decidedAt ? (
        <span title={formatDateTime(item.decidedAt)}>
          {item.decidedBy ? `${item.decidedBy} · ` : ""}
          {formatRelativeTime(item.decidedAt)}
        </span>
      ) : null}
      {item.decisionNote ? <span className="line-clamp-2 lg:text-right">{item.decisionNote}</span> : null}
    </div>
  );
}

function errorText(err: unknown, fallback: string) {
  return err instanceof ApiError ? err.message : fallback;
}

function DecisionButtons({ appKey, item, name }: { appKey: string; item: NumberApplication; name: string }) {
  const approve = useApproveNumberApplicationMutation(appKey);
  const reject = useRejectNumberApplicationMutation(appKey);
  const [approveOpen, setApproveOpen] = useState(false);
  const [rejectOpen, setRejectOpen] = useState(false);
  const [reason, setReason] = useState("");

  const doApprove = async () => {
    try {
      await approve.mutateAsync({ id: item.id });
      toast.success(`已把 ${item.number} 发放给 ${name}`);
      setApproveOpen(false);
    } catch (err) {
      toast.error(errorText(err, "发放失败"));
    }
  };
  const doReject = async () => {
    try {
      await reject.mutateAsync({ id: item.id, note: reason.trim() });
      toast.success("已设为不发放，并通知了申请人");
      setRejectOpen(false);
      setReason("");
    } catch (err) {
      toast.error(errorText(err, "操作失败"));
    }
  };

  return (
    <>
      <div className="flex gap-2">
        <Button size="sm" className="flex-1 lg:flex-none" onClick={() => setApproveOpen(true)}>
          <Check />
          发放
        </Button>
        <Button size="sm" variant="outline" className="flex-1 lg:flex-none" onClick={() => setRejectOpen(true)}>
          <X />
          不发放
        </Button>
      </div>
      <ConfirmActionDialog
        open={approveOpen}
        onOpenChange={setApproveOpen}
        title={`把 ${item.number} 发放给 ${name}？`}
        description={`发放后对方立即换上 ${item.number}，当前号码 ${item.currentNumber || item.fromNumber} 按号码设置冻结给本人，期间可以免费换回。不扣权益、不计换号冷却。`}
        confirmLabel="发放"
        pending={approve.isPending}
        onConfirm={() => void doApprove()}
      />
      <ConfirmActionDialog
        open={rejectOpen}
        onOpenChange={(open) => {
          setRejectOpen(open);
          if (!open) setReason("");
        }}
        title={`不发放 ${item.number}`}
        description="号码会放出给其他人申请，原因写进给申请人的站内信。"
        confirmLabel="不发放"
        destructive
        pending={reject.isPending}
        note={{ value: reason, onChange: setReason, placeholder: "不发放的原因", max: 200, required: true }}
        onConfirm={() => void doReject()}
      >
        <ReasonChips onPick={setReason} />
      </ConfirmActionDialog>
    </>
  );
}

function ReasonChips({ onPick }: { onPick: (reason: string) => void }) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {REJECT_REASONS.map((reason) => (
        <Button key={reason} type="button" size="xs" variant="outline" className="rounded-full" onClick={() => onPick(reason)}>
          {reason}
        </Button>
      ))}
    </div>
  );
}

/** 勾选之后的批量条：一起发放或一起不发放（逐条处理，失败的写明原因） */
function BatchBar({ appKey, ids, onDone, onClear }: { appKey: string; ids: number[]; onDone: () => void; onClear: () => void }) {
  const batch = useBatchNumberApplicationsMutation(appKey);
  const [action, setAction] = useState<"approve" | "reject" | null>(null);
  const [reason, setReason] = useState("");

  const run = async () => {
    if (!action) return;
    try {
      const result = await batch.mutateAsync({ ids, action, note: action === "reject" ? reason.trim() : undefined });
      const done = result.done?.length ?? 0;
      const failed = result.failed ?? [];
      if (failed.length === 0) toast.success(`已处理 ${done} 条`);
      else toast.warning(`处理了 ${done} 条，${failed.length} 条没有成功：${failed[0].message}`);
      setAction(null);
      setReason("");
      onDone();
    } catch (err) {
      toast.error(errorText(err, "批量处理失败"));
    }
  };

  return (
    <div className="flex flex-wrap items-center gap-2 rounded-xl border bg-muted/40 px-3 py-2 text-sm">
      <span className="font-medium tabular-nums">已选 {ids.length} 条</span>
      <Button size="sm" className="ml-auto" onClick={() => setAction("approve")}>
        <Check />
        全部发放
      </Button>
      <Button size="sm" variant="outline" onClick={() => setAction("reject")}>
        <X />
        全部不发放
      </Button>
      <Button size="sm" variant="ghost" onClick={onClear}>
        取消选择
      </Button>
      <ConfirmActionDialog
        open={action !== null}
        onOpenChange={(open) => {
          if (!open) {
            setAction(null);
            setReason("");
          }
        }}
        title={action === "approve" ? `发放选中的 ${ids.length} 条申请？` : `不发放选中的 ${ids.length} 条申请？`}
        description={
          action === "approve"
            ? "每位申请人换上各自申请的号码，旧号冻结给本人。已被处理或号码已被保留的会跳过并提示。"
            : "号码全部放出，同一个原因写进每位申请人的站内信。"
        }
        confirmLabel={action === "approve" ? "全部发放" : "全部不发放"}
        destructive={action === "reject"}
        pending={batch.isPending}
        note={action === "reject" ? { value: reason, onChange: setReason, placeholder: "不发放的原因", max: 200, required: true } : undefined}
        onConfirm={() => void run()}
      >
        {action === "reject" ? <ReasonChips onPick={setReason} /> : null}
      </ConfirmActionDialog>
    </div>
  );
}

function ErrorBlock({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed py-12 text-center">
      <TonalIcon icon={TriangleAlert} tone="rose" />
      <p className="text-sm text-muted-foreground">短号申请加载失败</p>
      <Button size="sm" variant="outline" onClick={onRetry}>
        <RefreshCw />
        重试
      </Button>
    </div>
  );
}
