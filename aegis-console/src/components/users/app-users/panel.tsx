"use client";

import { useCallback, useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import type { ColumnVisibilityState, RowSelectionState } from "@tanstack/react-table";
import { SearchX, UsersRound } from "lucide-react";
import { toast } from "sonner";
import { TonalIcon } from "@/components/apps/detail/app-detail-kit";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ApiError } from "@/lib/api-client";
import { useAdminAppUserSummaryQuery, useAdminAppUsersQuery, useAdminAppsQuery } from "@/lib/admin-hooks";
import { useExportAppUsersMutation } from "@/lib/app-user-hooks";
import type { AdminAppUserItem } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { AppSwitcher } from "./app-switcher";
import { BulkActionBar } from "./bulk-actions";
import { FilterPanel } from "./filter-panel";
import { OverviewStrip } from "./overview-strip";
import { Pagination } from "./pagination";
import { ResultsToolbar } from "./results-toolbar";
import { UserSearchBar } from "./search-bar";
import { AUDIENCES, activeAudience, activeFilters, clearAllFilters, formatCount, parseQuery, serializeQuery, toListParams, type UserQueryState } from "./shared";
import { AppUsersTable, type Density, type ResultView } from "./table";
import { UserPreviewSheet } from "./user-preview";

/**
 * 应用用户（/app-users）。
 *
 * 版面自上而下：应用与概况 → 搜索 → 人群分段 → 左侧筛选栏 + 右侧结果。
 * 整页只有一个查询状态对象（`UserQueryState`），地址栏是它唯一的持久化形式，
 * 分享链接、前进后退、保存的视图都还原到同一份条件。
 *
 * 选中态与预览不进地址栏：它们是「我现在要看谁、要对谁动手」的临时意图。
 * 换应用、换筛选、翻页时清空选中，避免批量操作打到已经不在屏幕上的账号。
 */
export function AppUsersPanel() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const appsQuery = useAdminAppsQuery();
  const apps = useMemo(() => appsQuery.data ?? [], [appsQuery.data]);

  const urlQuery = useMemo(() => parseQuery(searchParams), [searchParams]);
  const appKey = urlQuery.appKey || apps[0]?.appKey || null;
  const query: UserQueryState = useMemo(() => ({ ...urlQuery, appKey }), [urlQuery, appKey]);

  const [selection, setSelection] = useState<RowSelectionState>({});
  const [view, setView] = useState<ResultView>("table");
  const [density, setDensity] = useState<Density>("default");
  const [visibility, setVisibility] = useState<ColumnVisibilityState>({});
  const [preview, setPreview] = useState<AdminAppUserItem | null>(null);

  const summaryQuery = useAdminAppUserSummaryQuery(appKey);
  const usersQuery = useAdminAppUsersQuery(appKey, toListParams(query));
  const exportMutation = useExportAppUsersMutation(appKey);

  const items = useMemo(() => usersQuery.data?.items ?? [], [usersQuery.data]);
  const total = usersQuery.data?.total ?? 0;
  const totalPages = usersQuery.data?.totalPages ?? 0;

  const applyQuery = useCallback(
    (next: UserQueryState) => {
      setSelection({});
      router.replace(serializeQuery(next), { scroll: false });
    },
    [router]
  );

  const backHref = useMemo(() => serializeQuery(query), [query]);
  const detailHref = useCallback(
    (user: AdminAppUserItem) => `/app-users/${encodeURIComponent(appKey ?? "")}/${user.id}?${new URLSearchParams({ from: backHref }).toString()}`,
    [appKey, backHref]
  );

  const selectedIds = useMemo(
    () =>
      Object.entries(selection)
        .filter(([, selected]) => selected)
        .map(([id]) => Number(id))
        .filter((id) => Number.isFinite(id)),
    [selection]
  );

  // 预览可以来自搜索联想（不一定在当前页），上一位 / 下一位只在当前页里走
  const previewIndex = preview ? items.findIndex((item) => item.id === preview.id) : -1;
  const previewUser = previewIndex >= 0 ? items[previewIndex] : preview;
  const stepPreview = (delta: -1 | 1) => {
    const next = items[previewIndex + delta];
    if (next) setPreview(next);
  };

  async function handleExport() {
    try {
      const { page: _page, limit: _limit, ...rest } = toListParams(query);
      await exportMutation.mutateAsync(rest);
      toast.success("导出已开始下载");
    } catch (error) {
      toast.error(error instanceof ApiError ? error.message : "导出失败");
    }
  }

  if (appsQuery.isLoading) {
    return (
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <Skeleton className="h-10 w-48 rounded-xl" />
          <Skeleton className="h-10 w-64 rounded-xl" />
        </div>
        <Skeleton className="h-32 w-full rounded-2xl" />
        <Skeleton className="h-11 w-full rounded-xl" />
        <Skeleton className="h-96 w-full rounded-2xl" />
      </div>
    );
  }

  if (!apps.length) {
    return (
      <div className="space-y-6">
        <PageTitle />
        <Empty className="rounded-2xl border">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <UsersRound />
            </EmptyMedia>
            <EmptyTitle>暂无应用</EmptyTitle>
          </EmptyHeader>
        </Empty>
      </div>
    );
  }

  const filtered = activeFilters(query).length > 0;
  const filterPanel = (
    <FilterPanel state={query} summary={summaryQuery.data} summaryLoading={summaryQuery.isLoading} onChange={applyQuery} />
  );

  const empty = (
    <Empty className="py-14">
      <EmptyHeader>
        <EmptyMedia variant="icon">{filtered ? <SearchX /> : <UsersRound />}</EmptyMedia>
        <EmptyTitle className="text-sm">{filtered ? "没有符合条件的用户" : "暂无用户"}</EmptyTitle>
      </EmptyHeader>
      {filtered ? (
        <EmptyContent>
          <Button size="sm" variant="outline" className="h-8 text-xs" onClick={() => applyQuery(clearAllFilters(query))}>
            清除全部条件
          </Button>
        </EmptyContent>
      ) : null}
    </Empty>
  );

  return (
    <TooltipProvider delayDuration={200}>
      <div className="@container/users space-y-4">
        <header className="flex flex-wrap items-center justify-between gap-3">
          <PageTitle />
          <AppSwitcher apps={apps} value={appKey} onChange={(next) => applyQuery({ ...clearAllFilters(query), appKey: next, page: 1 })} />
        </header>

        <OverviewStrip appKey={appKey} summary={summaryQuery.data} summaryLoading={summaryQuery.isLoading} />

        <div className="space-y-3">
          <UserSearchBar appKey={appKey} state={query} onApply={applyQuery} onPreviewUser={setPreview} />
          <AudienceTabs state={query} counts={summaryQuery.data} onChange={applyQuery} />
        </div>

        <div className="grid items-start gap-4 @5xl/users:grid-cols-[252px_minmax(0,1fr)]">
          <aside className="sticky top-[4.5rem] hidden max-h-[calc(100svh-5.5rem)] overflow-y-auto rounded-2xl border bg-card @5xl/users:block">
            {filterPanel}
          </aside>

          <section className="@container/results min-w-0 overflow-hidden rounded-2xl border bg-card text-card-foreground">
            <ResultsToolbar
              state={query}
              onChange={applyQuery}
              total={total}
              loading={usersQuery.isLoading}
              fetching={usersQuery.isFetching}
              view={view}
              onViewChange={setView}
              density={density}
              onDensityChange={setDensity}
              visibility={visibility}
              onVisibilityChange={setVisibility}
              onExport={() => void handleExport()}
              exporting={exportMutation.isPending}
              filterPanel={filterPanel}
            />
            <AppUsersTable
              data={items}
              loading={usersQuery.isLoading}
              view={view}
              density={density}
              visibility={visibility}
              query={query}
              onSort={(field) =>
                applyQuery({ ...query, sort: field, order: query.sort === field && query.order === "desc" ? "asc" : "desc", page: 1 })
              }
              selection={selection}
              onSelectionChange={setSelection}
              activeUserId={previewUser?.id ?? null}
              onPreview={setPreview}
              detailHref={detailHref}
              empty={empty}
            />
            {total > 0 ? (
              <div className="border-t px-4 py-2.5">
                <Pagination
                  page={query.page}
                  limit={query.limit}
                  total={total}
                  totalPages={totalPages}
                  onPageChange={(page) => applyQuery({ ...query, page })}
                  onLimitChange={(limit) => applyQuery({ ...query, limit, page: 1 })}
                />
              </div>
            ) : null}
          </section>
        </div>

        <BulkActionBar appKey={appKey} selectedIds={selectedIds} onClear={() => setSelection({})} />

        <UserPreviewSheet
          user={previewUser}
          detailHref={previewUser ? detailHref(previewUser) : null}
          onClose={() => setPreview(null)}
          onOpenDetail={() => previewUser && router.push(detailHref(previewUser))}
          onStep={stepPreview}
          canPrev={previewIndex > 0}
          canNext={previewIndex >= 0 && previewIndex < items.length - 1}
        />
      </div>
    </TooltipProvider>
  );
}

function PageTitle() {
  return (
    <div className="flex min-w-0 items-center gap-3">
      <TonalIcon icon={UsersRound} tone="primary" size="lg" />
      <div className="min-w-0">
        <h1 className="text-xl leading-7 font-semibold tracking-tight">应用用户</h1>
        <p className="text-xs text-muted-foreground">用户与权限</p>
      </div>
    </div>
  );
}

/** 人群分段：一次点击同时设定账号状态与会员状态，每段带人数 */
function AudienceTabs({
  state,
  counts,
  onChange
}: {
  state: UserQueryState;
  counts?: Record<string, number>;
  onChange: (next: UserQueryState) => void;
}) {
  const current = activeAudience(state);
  return (
    <div className="-mx-1 flex gap-1 overflow-x-auto px-1 pb-0.5" role="tablist" aria-label="人群">
      {AUDIENCES.map((audience) => {
        const active = current === audience.key;
        const count = counts?.[audience.countKey];
        return (
          <button
            key={audience.key}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange({ ...state, status: audience.status, vip: audience.vip, page: 1 })}
            className={cn(
              "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full border px-3 text-xs transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none",
              active
                ? "border-foreground bg-foreground text-background"
                : "border-border bg-card text-muted-foreground hover:border-foreground/30 hover:text-foreground"
            )}
          >
            {audience.label}
            {count !== undefined ? (
              <span className={cn("tabular-nums", active ? "text-background/70" : "text-muted-foreground/80")}>{formatCount(count)}</span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}
