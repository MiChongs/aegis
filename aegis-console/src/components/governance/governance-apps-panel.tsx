"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { CalendarClock, ClipboardCheck, FolderSearch, Gavel, LayoutGrid, MessageSquareWarning, Star, X } from "lucide-react";
import { ListPagination, ListState, RefreshButton, SearchBox } from "@/components/payment/payment-list-parts";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { GovernanceCatalog, PlatformAppOverviewItem } from "@/lib/api/platform-governance";
import { formatCount } from "@/components/overview/overview-kit";
import { useGovernanceTagsQuery, usePlatformAppsQuery } from "@/lib/platform-governance-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { cn } from "@/lib/utils";
import { GovernanceActionDialog, type GovernanceTargetApp } from "./governance-dialogs";
import { AppealBadge, CreditPill, DeadlineTag, STATE_META, STATE_ORDER, StateBadge, isAppealOpen } from "./governance-kit";

const FOCUS = [
  { value: "all", label: "全部" },
  { value: "appeal", label: "有申诉" },
  { value: "case", label: "有未结案件" },
  { value: "notice", label: "整改中" },
  { value: "schedule", label: "有计划" },
  { value: "expiring", label: "7 天内到期" },
  { value: "watched", label: "关注名单" },
  { value: "credit", label: "信用偏低" }
] as const;

const SORTS = [
  { value: "severity:desc", label: "治理轻重" },
  { value: "credit:asc", label: "信用分低到高" },
  { value: "updatedAt:desc", label: "最近变动" },
  { value: "users:desc", label: "用户最多" },
  { value: "newUsers:desc", label: "今日新增最多" },
  { value: "createdAt:desc", label: "最新创建" },
  { value: "name:asc", label: "名称" }
] as const;

/**
 * 应用页签：全站应用 × 治理档案。
 *
 * 一行同时给出「现在被怎么了、信用怎样、手上有几件没办完的事、规模多大、什么时候到期」，
 * 批量治理从勾选开始。点应用名进入单应用工作台。
 */
export function GovernanceAppsPanel({
  catalog,
  canGovern,
  canDanger,
  initialState,
  initialFocus
}: {
  catalog?: GovernanceCatalog;
  canGovern: boolean;
  canDanger: boolean;
  initialState?: string;
  initialFocus?: string;
}) {
  const [keyword, setKeyword] = useState("");
  const [state, setState] = useState(initialState && STATE_ORDER.includes(initialState as never) ? initialState : "all");
  const [focus, setFocus] = useState(FOCUS.some((item) => item.value === initialFocus) ? (initialFocus as string) : "all");
  const [tag, setTag] = useState("all");
  const [sort, setSort] = useState<string>("severity:desc");
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<Map<number, GovernanceTargetApp>>(new Map());
  const [target, setTarget] = useState<GovernanceTargetApp[] | null>(null);

  const debounced = useDebouncedValue(keyword.trim());
  const [sortBy, sortOrder] = sort.split(":") as [string, "asc" | "desc"];
  const query = usePlatformAppsQuery({
    keyword: debounced || undefined,
    state: state === "all" ? undefined : state,
    focus: focus === "all" ? undefined : focus,
    tag: tag === "all" ? undefined : tag,
    sortBy,
    sortOrder,
    page,
    limit: 20
  });
  const tagsQuery = useGovernanceTagsQuery();
  const items = useMemo(() => query.data?.items ?? [], [query.data]);
  const counts = query.data?.summary.stateCounts ?? {};
  const allOnPage = items.length > 0 && items.every((item) => selected.has(item.appid));

  const reset = (fn: () => void) => {
    fn();
    setPage(1);
  };

  const toggle = (item: PlatformAppOverviewItem) =>
    setSelected((prev) => {
      const next = new Map(prev);
      if (next.has(item.appid)) next.delete(item.appid);
      else next.set(item.appid, { appid: item.appid, name: item.name, appKey: item.appKey, state: item.state });
      return next;
    });

  const togglePage = () =>
    setSelected((prev) => {
      const next = new Map(prev);
      if (allOnPage) items.forEach((item) => next.delete(item.appid));
      else items.forEach((item) => next.set(item.appid, { appid: item.appid, name: item.name, appKey: item.appKey, state: item.state }));
      return next;
    });

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-1.5">
        <StateChip label="全部" count={query.data?.summary.totalApps} active={state === "all"} onClick={() => reset(() => setState("all"))} />
        {STATE_ORDER.map((key) => (
          <StateChip
            key={key}
            label={STATE_META[key].label}
            count={counts[key] ?? 0}
            dot={STATE_DOT[key]}
            active={state === key}
            onClick={() => reset(() => setState(key))}
          />
        ))}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <SearchBox value={keyword} onChange={(value) => reset(() => setKeyword(value))} placeholder="应用名称、AppKey 或 ID" className="w-full sm:w-64" />
        <Select value={focus} onValueChange={(value) => reset(() => setFocus(value))}>
          <SelectTrigger className="h-9 w-36 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {FOCUS.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={tag} onValueChange={(value) => reset(() => setTag(value))}>
          <SelectTrigger className="h-9 w-32 text-xs">
            <SelectValue placeholder="标签" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部标签</SelectItem>
            {(tagsQuery.data ?? []).map((item) => (
              <SelectItem key={item.tag} value={item.tag}>
                {item.tag}
                <span className="ml-1 text-muted-foreground">{item.count}</span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={sort} onValueChange={(value) => reset(() => setSort(value))}>
          <SelectTrigger className="h-9 w-36 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SORTS.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <RefreshButton fetching={query.isFetching} onClick={() => void query.refetch()} />
      </div>

      {selected.size > 0 ? (
        <div className="sticky top-14 z-10 flex flex-wrap items-center gap-2 rounded-xl border border-primary/30 bg-card px-3 py-2 shadow-sm">
          <span className="text-xs font-medium">已选 {selected.size} 个应用</span>
          <div className="flex min-w-0 flex-1 flex-wrap gap-1">
            {[...selected.values()].slice(0, 6).map((item) => (
              <span key={item.appid} className="inline-flex items-center gap-1 rounded-md bg-muted px-1.5 text-[11px] leading-5">
                {item.name}
                <button type="button" aria-label={`移除 ${item.name}`} onClick={() => setSelected((prev) => { const next = new Map(prev); next.delete(item.appid); return next; })}>
                  <X className="size-3" />
                </button>
              </span>
            ))}
            {selected.size > 6 ? <span className="text-[11px] text-muted-foreground">等 {selected.size} 个</span> : null}
          </div>
          <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={() => setSelected(new Map())}>
            清空
          </Button>
          {canGovern ? (
            <Button size="sm" className="h-7 gap-1 text-xs" onClick={() => setTarget([...selected.values()])}>
              <Gavel className="size-3.5" />
              批量治理
            </Button>
          ) : null}
        </div>
      ) : null}

      <div className="overflow-hidden rounded-xl border bg-card">
        {query.isLoading ? (
          <div className="space-y-2 p-4">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-12 w-full rounded-lg" />
            ))}
          </div>
        ) : items.length === 0 ? (
          <ListState icon={<LayoutGrid className="size-5" />} title="暂无匹配应用" />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="bg-muted/30">
                <TableHead className="w-10">
                  <Checkbox checked={allOnPage} onCheckedChange={togglePage} aria-label="选择本页" />
                </TableHead>
                <TableHead>应用</TableHead>
                <TableHead>治理状态</TableHead>
                <TableHead>信用分</TableHead>
                <TableHead>待办</TableHead>
                <TableHead className="text-right">用户</TableHead>
                <TableHead className="text-right">今日登录</TableHead>
                <TableHead>到期</TableHead>
                <TableHead className="w-24 text-right" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((item) => (
                <TableRow key={item.appid} data-state={selected.has(item.appid) ? "selected" : undefined}>
                  <TableCell>
                    <Checkbox checked={selected.has(item.appid)} onCheckedChange={() => toggle(item)} aria-label={`选择 ${item.name}`} />
                  </TableCell>
                  <TableCell className="max-w-64">
                    <Link href={`/platform/apps/${item.appKey || item.appid}`} className="group flex min-w-0 flex-col">
                      <span className="flex min-w-0 items-center gap-1.5">
                        {item.watched ? <Star className="size-3.5 shrink-0 fill-amber-400 text-amber-400" /> : null}
                        <span className="truncate font-medium group-hover:underline">{item.name}</span>
                      </span>
                      <span className="flex min-w-0 items-center gap-1 text-[11px] text-muted-foreground">
                        <span className="shrink-0 tabular-nums">#{item.appid}</span>
                        {item.tags.slice(0, 3).map((t) => (
                          <span key={t} className="truncate rounded bg-muted px-1 leading-4">
                            {t}
                          </span>
                        ))}
                      </span>
                    </Link>
                  </TableCell>
                  <TableCell className="max-w-60">
                    <div className="flex flex-col items-start gap-1">
                      <span className="flex flex-wrap items-center gap-1">
                        <StateBadge state={item.state} size="sm" />
                        {isAppealOpen(item.appealStatus) ? <AppealBadge status={item.appealStatus} /> : null}
                      </span>
                      {item.reason ? <span className="line-clamp-1 text-[11px] text-muted-foreground">{item.reason}</span> : null}
                    </div>
                  </TableCell>
                  <TableCell>
                    <CreditPill score={item.creditScore} />
                  </TableCell>
                  <TableCell>
                    <span className="flex items-center gap-2 text-[11px] text-muted-foreground">
                      <Todo icon={FolderSearch} value={item.openCases} title="未结案件" />
                      <Todo icon={ClipboardCheck} value={item.openNotices} title="整改中" />
                      <Todo icon={CalendarClock} value={item.pendingSchedules} title="待执行计划" />
                      <Todo icon={MessageSquareWarning} value={isAppealOpen(item.appealStatus) ? 1 : 0} title="进行中的申诉" />
                    </span>
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {formatCount(item.totalUsers)}
                    {item.newUsersToday > 0 ? <span className="ml-1 text-[11px] text-emerald-600 dark:text-emerald-400">+{item.newUsersToday}</span> : null}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {item.loginSuccessToday}
                    {item.loginFailureToday > 0 ? <span className="ml-1 text-[11px] text-rose-500">/{item.loginFailureToday}</span> : null}
                  </TableCell>
                  <TableCell>
                    {item.state === "active" ? (
                      <span className="text-xs text-muted-foreground">—</span>
                    ) : item.endAt ? (
                      <DeadlineTag value={item.endAt} />
                    ) : (
                      <Badge variant="outline" size="sm">
                        无限期
                      </Badge>
                    )}
                  </TableCell>
                  <TableCell className="text-right">
                    {canGovern ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-7 gap-1 text-xs"
                        onClick={() => setTarget([{ appid: item.appid, name: item.name, appKey: item.appKey, state: item.state }])}
                      >
                        <Gavel className="size-3.5" />
                        治理
                      </Button>
                    ) : null}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {query.data && query.data.total > 0 ? (
          <ListPagination page={query.data.page} totalPages={Math.max(1, query.data.totalPages)} total={query.data.total} unit="个应用" onPage={setPage} />
        ) : null}
      </div>

      <GovernanceActionDialog
        open={Boolean(target)}
        onOpenChange={(open) => {
          if (!open) {
            if (target && target.length > 1) setSelected(new Map());
            setTarget(null);
          }
        }}
        targets={target ?? []}
        catalog={catalog}
        canDanger={canDanger}
      />
    </div>
  );
}

const STATE_DOT: Record<string, string> = {
  active: "bg-emerald-500",
  restricted: "bg-amber-500",
  frozen: "bg-sky-500",
  suspended: "bg-violet-500",
  banned: "bg-rose-500",
  archived: "bg-zinc-400"
};

function StateChip({ label, count, dot, active, onClick }: { label: string; count?: number; dot?: string; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs transition-colors",
        active ? "border-foreground/20 bg-foreground text-background" : "border-border bg-card hover:bg-muted/50"
      )}
    >
      {dot ? <span className={cn("size-1.5 rounded-full", dot)} /> : null}
      {label}
      {typeof count === "number" ? <span className={cn("tabular-nums", active ? "text-background/70" : "text-muted-foreground")}>{count}</span> : null}
    </button>
  );
}

function Todo({ icon: Icon, value, title }: { icon: typeof Gavel; value: number; title: string }) {
  return (
    <span title={title} className={cn("inline-flex items-center gap-0.5 tabular-nums", value > 0 ? "text-foreground" : "opacity-35")}>
      <Icon className="size-3.5" />
      {value}
    </span>
  );
}
