"use client";

import { useMemo, useState, type ReactNode } from "react";
import { parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import {
  createSortedRowModel,
  flexRender,
  rowSortingFeature,
  sortFns,
  tableFeatures,
  useTable,
  type ColumnDef,
  type SortingState
} from "@tanstack/react-table";
import { motion, useReducedMotion } from "motion/react";
import {
  ArrowDown,
  ArrowUp,
  Building2,
  CornerDownRight,
  Database,
  Globe,
  LayoutGrid,
  Layers,
  Lock,
  Plus,
  Rows3,
  Search,
  SearchX,
  Star,
  TriangleAlert
} from "lucide-react";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { StorageConfigOverview, StorageProviderMeta, StorageSharedOption, StorageSource } from "@/lib/api/storage-center";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { useStorageCatalog } from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { GroupLabel, StorageEmpty, errorText } from "./storage-kit";
import {
  CloudflareMark,
  DOWNLOAD_MODE_LABEL,
  StateBadge,
  StorageBrandBadge,
  UsageMeter,
  providerMeta
} from "./storage-shared";
import type { StorageNavigate } from "./storage-shell";
import { useSourceActions } from "./storage-source-actions";

const STATES = ["all", "healthy", "problem", "disabled"] as const;
const VIEWS = ["cards", "table"] as const;
const FILTERS = {
  q: parseAsString.withDefault(""),
  state: parseAsStringLiteral(STATES).withDefault("all"),
  view: parseAsStringLiteral(VIEWS).withDefault("cards")
};

function stateOf(item: StorageConfigOverview) {
  return item.config.enabled ? item.state : "disabled";
}

function matchesState(item: StorageConfigOverview, filter: (typeof STATES)[number]) {
  const state = stateOf(item);
  if (filter === "all") return true;
  if (filter === "disabled") return state === "disabled";
  const problem = ["backoff", "degraded", "full", "near_full"].includes(state);
  return filter === "problem" ? problem : !problem && state !== "disabled";
}

export function StorageSourcesPanel({ onNavigate }: { onNavigate: StorageNavigate }) {
  const { isPlatform, can } = useStorageScope();
  const { overview, overviews, pools, shared, providers, loading, error, nameOf } = useStorageCatalog();
  const [filters, setFilters] = useQueryStates(FILTERS, { history: "replace", clearOnDefault: true });
  const actions = useSourceActions({ onBrowse: (source) => onNavigate("files", { source: source.id }) });

  const items = useMemo(() => {
    const keyword = filters.q.trim().toLowerCase();
    return overviews.filter((item) => {
      if (!matchesState(item, filters.state)) return false;
      if (!keyword) return true;
      const meta = providerMeta(providers, item.config.provider);
      return [item.config.config_name, item.config.description, item.config.provider, meta?.name]
        .some((text) => text?.toLowerCase().includes(keyword));
    });
  }, [overviews, providers, filters]);

  const poolNames = useMemo(() => new Map(pools.map((pool) => [pool.id, pool.name])), [pools]);

  if (loading) return <SourcesSkeleton />;
  if (!overview) return <StorageEmpty icon={TriangleAlert} title={errorText(error, "加载失败")} />;

  const addButtons = can("config.write") ? (
    <>
      <Button size="sm" variant="outline" onClick={actions.connectCloudflare}>
        <CloudflareMark />
        接入 Cloudflare
      </Button>
      <Button size="sm" onClick={actions.add}>
        <Plus className="size-3.5" />
        添加存储源
      </Button>
    </>
  ) : null;

  const rowProps = { providers, poolNames, nameOf, menu: actions.menu, onEdit: can("config.write") ? actions.edit : undefined };

  return (
    <div className="space-y-5">
      {overviews.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-full sm:w-60">
            <Search className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={filters.q}
              placeholder="搜索存储源"
              className="h-8 pl-8 text-xs"
              onChange={(e) => setFilters({ q: e.target.value })}
            />
          </div>
          <Segmented
            ariaLabel="状态"
            value={filters.state}
            onChange={(state) => setFilters({ state })}
            options={[
              { value: "all", label: `全部 ${overviews.length}` },
              { value: "healthy", label: "正常" },
              { value: "problem", label: "异常" },
              { value: "disabled", label: "停用" }
            ]}
          />
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <Segmented
              ariaLabel="视图"
              value={filters.view}
              onChange={(view) => setFilters({ view })}
              options={[
                { value: "cards", label: <LayoutGrid aria-label="卡片" className="size-3.5" /> },
                { value: "table", label: <Rows3 aria-label="表格" className="size-3.5" /> }
              ]}
            />
            {addButtons}
          </div>
        </div>
      ) : null}

      {overviews.length === 0 ? (
        <StorageEmpty icon={Database} title={isPlatform ? "暂无存储源" : "暂无自有存储源"} action={addButtons} />
      ) : items.length === 0 ? (
        <StorageEmpty
          icon={SearchX}
          title="暂无匹配的存储源"
          action={
            <Button size="sm" variant="outline" onClick={() => setFilters({ q: null, state: null })}>
              清除筛选
            </Button>
          }
        />
      ) : filters.view === "table" ? (
        <SourceTable items={items} {...rowProps} />
      ) : (
        <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
          {items.map((item, index) => (
            <SourceCard key={item.config.id} item={item} index={index} {...rowProps} />
          ))}
        </div>
      )}

      {!isPlatform && shared.length > 0 ? <SharedSources items={shared} providers={providers} /> : null}
      {actions.dialogs}
    </div>
  );
}

type RowProps = {
  providers?: StorageProviderMeta[];
  poolNames: Map<number, string>;
  nameOf: (id?: number | null) => string;
  menu: (item: StorageConfigOverview) => ReactNode;
  onEdit?: (source: StorageSource) => void;
};

function SourceName({ source, onEdit, className }: { source: StorageSource; onEdit?: (source: StorageSource) => void; className?: string }) {
  if (!onEdit) return <span className={cn("truncate font-semibold", className)}>{source.config_name}</span>;
  return (
    <button type="button" className={cn("truncate text-left font-semibold hover:underline", className)} onClick={() => onEdit(source)}>
      {source.config_name}
    </button>
  );
}

function SourceCard({ item, index, providers, poolNames, nameOf, menu, onEdit }: RowProps & { item: StorageConfigOverview; index: number }) {
  const reduced = useReducedMotion();
  const source = item.config;
  const meta = providerMeta(providers, source.provider);
  const state = stateOf(item);
  const failing = state === "backoff" || state === "degraded";
  const AccessIcon = source.access_mode === "public" ? Globe : Lock;
  return (
    <motion.article
      initial={reduced ? false : { opacity: 0, y: 8 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.2, delay: Math.min(index, 8) * 0.03 }}
      className={cn(
        "flex min-w-0 flex-col rounded-2xl border bg-card transition-colors hover:border-foreground/20",
        state === "backoff" && "border-red-500/40"
      )}
    >
      <div className={cn("flex items-start gap-3 p-4", state === "disabled" && "opacity-60")}>
        <StorageBrandBadge meta={meta} provider={source.provider} size="lg" />
        <div className="min-w-0 flex-1 pt-0.5">
          <div className="flex items-center gap-1.5">
            <SourceName source={source} onEdit={onEdit} className="text-sm" />
            {source.is_default ? <Star aria-label="默认" className="size-3.5 shrink-0 fill-amber-400 text-amber-400" /> : null}
          </div>
          <div className="mt-0.5 truncate text-xs text-muted-foreground">{source.description || meta?.name || source.provider}</div>
        </div>
        <div className="flex items-center gap-1">
          <HealthHover item={item} />
          {menu(item)}
        </div>
      </div>

      <div className="flex-1 space-y-3 px-4 pb-4">
        <UsageMeter used={item.usage?.usedBytes ?? 0} capacity={item.capacityBytes} />
        {failing && item.health ? (
          <div className="flex items-start gap-2 rounded-lg bg-red-500/10 px-2.5 py-2 text-[11px] text-red-700 dark:text-red-300">
            <TriangleAlert className="mt-px size-3.5 shrink-0" />
            <span className="line-clamp-2 min-w-0 break-all">
              {item.health.lastError ?? `连续失败 ${item.health.consecutiveFailures} 次`}
            </span>
          </div>
        ) : null}
        {source.redirect_config_id ? (
          <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
            <CornerDownRight className="size-3.5" />
            读取转向 {nameOf(source.redirect_config_id)}
          </div>
        ) : null}
      </div>

      <dl className="grid grid-cols-3 divide-x border-t text-center">
        <CardFact label="文件" value={(item.usage?.objects ?? 0).toLocaleString()} />
        <CardFact label="下载" value={DOWNLOAD_MODE_LABEL[source.download_mode]} />
        <CardFact
          label="访问"
          value={
            <span className="inline-flex items-center gap-1">
              <AccessIcon className="size-3" />
              {source.access_mode === "public" ? "公开" : "私有"}
            </span>
          }
        />
      </dl>
      {item.poolIds.length > 0 ? (
        <div className="flex flex-wrap gap-1.5 border-t px-4 py-2.5">
          {item.poolIds.map((id) => (
            <PoolBadge key={id} name={poolNames.get(id) ?? `#${id}`} />
          ))}
        </div>
      ) : null}
    </motion.article>
  );
}

function CardFact({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="min-w-0 px-2 py-2.5">
      <dt className="text-[10px] text-muted-foreground">{label}</dt>
      <dd className="truncate text-xs font-medium tabular-nums">{value}</dd>
    </div>
  );
}

function PoolBadge({ name }: { name: string }) {
  return (
    <Badge variant="outline" size="sm" className="gap-1">
      <Layers className="size-3" />
      {name}
    </Badge>
  );
}

/** 状态徽标，悬停给出健康明细 */
function HealthHover({ item }: { item: StorageConfigOverview }) {
  const health = item.health;
  const facts: Array<[string, string]> = [
    ["写入", `${(health?.uploads ?? 0).toLocaleString()} 次`],
    ["失败", `${(health?.failures ?? 0).toLocaleString()} 次`],
    ["最近耗时", health?.lastLatencyMs ? `${health.lastLatencyMs} ms` : "—"],
    ["最近成功", health?.lastSuccessAt ? formatRelative(health.lastSuccessAt) : "—"],
    ["最近失败", health?.lastFailureAt ? formatRelative(health.lastFailureAt) : "—"],
    ["最近检测", health?.lastProbeAt ? formatRelative(health.lastProbeAt) : "—"]
  ];
  if (health?.backoffUntil && item.state === "backoff") facts.push(["恢复写入", formatRelative(health.backoffUntil)]);
  if (item.usage?.updatedAt) facts.push(["用量更新", formatDateTime(item.usage.updatedAt)]);
  return (
    <HoverCard openDelay={150}>
      <HoverCardTrigger asChild>
        <button type="button" className="rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring/50" aria-label="健康明细">
          <StateBadge state={stateOf(item)} />
        </button>
      </HoverCardTrigger>
      <HoverCardContent align="end" className="w-64 p-3">
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-xs">
          {facts.map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="text-right font-medium tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
        {health?.lastError ? (
          <div className="mt-2 max-h-24 overflow-y-auto border-t pt-2 font-mono text-[11px] break-all text-muted-foreground">{health.lastError}</div>
        ) : null}
      </HoverCardContent>
    </HoverCard>
  );
}

/* ── 表格视图 ── */

const FEATURES = tableFeatures({ rowSortingFeature, sortedRowModel: createSortedRowModel(), sortFns });
type SourceColumn = ColumnDef<typeof FEATURES, StorageConfigOverview>;

function SourceTable({ items, providers, poolNames, menu, onEdit }: RowProps & { items: StorageConfigOverview[] }) {
  const [sorting, setSorting] = useState<SortingState>([]);
  const columns = useMemo<SourceColumn[]>(
    () => [
      {
        id: "name",
        header: "名称",
        accessorFn: (item) => item.config.config_name,
        cell: ({ row }) => {
          const source = row.original.config;
          const meta = providerMeta(providers, source.provider);
          return (
            <div className="flex min-w-48 items-center gap-2.5">
              <StorageBrandBadge meta={meta} provider={source.provider} size="sm" />
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <SourceName source={source} onEdit={onEdit} />
                  {source.is_default ? <Star aria-label="默认" className="size-3 shrink-0 fill-amber-400 text-amber-400" /> : null}
                </div>
                <div className="truncate text-[11px] text-muted-foreground">{meta?.name ?? source.provider}</div>
              </div>
            </div>
          );
        }
      },
      { id: "state", header: "状态", accessorFn: stateOf, cell: ({ row }) => <HealthHover item={row.original} /> },
      {
        id: "used",
        header: "已用",
        accessorFn: (item) => item.usage?.usedBytes ?? 0,
        cell: ({ row }) => (
          <UsageMeter used={row.original.usage?.usedBytes ?? 0} capacity={row.original.capacityBytes} className="w-40" />
        )
      },
      {
        id: "objects",
        header: "文件",
        accessorFn: (item) => item.usage?.objects ?? 0,
        cell: ({ row }) => <span className="tabular-nums">{(row.original.usage?.objects ?? 0).toLocaleString()}</span>
      },
      {
        id: "latency",
        header: "耗时",
        accessorFn: (item) => item.health?.lastLatencyMs ?? 0,
        cell: ({ row }) => (
          <span className="text-muted-foreground tabular-nums">
            {row.original.health?.lastLatencyMs ? `${row.original.health.lastLatencyMs} ms` : "—"}
          </span>
        )
      },
      {
        id: "access",
        header: "访问",
        enableSorting: false,
        accessorFn: (item) => item.config.access_mode,
        cell: ({ row }) => (
          <span className="text-muted-foreground">
            {row.original.config.access_mode === "public" ? "公开" : "私有"}，{DOWNLOAD_MODE_LABEL[row.original.config.download_mode]}
          </span>
        )
      },
      {
        id: "pools",
        header: "存储池",
        enableSorting: false,
        accessorFn: (item) => item.poolIds.length,
        cell: ({ row }) =>
          row.original.poolIds.length > 0 ? (
            <div className="flex flex-wrap gap-1">
              {row.original.poolIds.map((id) => (
                <PoolBadge key={id} name={poolNames.get(id) ?? `#${id}`} />
              ))}
            </div>
          ) : (
            <span className="text-muted-foreground">—</span>
          )
      },
      {
        id: "actions",
        header: "",
        enableSorting: false,
        accessorFn: (item) => item.config.id,
        cell: ({ row }) => <div className="flex justify-end">{menu(row.original)}</div>
      }
    ],
    [providers, poolNames, menu, onEdit]
  );
  const table = useTable({
    features: FEATURES,
    data: items,
    // 应用没有存储池，整列不出现
    columns: poolNames.size > 0 ? columns : columns.filter((column) => column.id !== "pools"),
    getRowId: (item) => String(item.config.id),
    state: { sorting },
    onSortingChange: setSorting
  });
  return (
    <div className="overflow-hidden rounded-2xl border bg-card">
      <Table>
        <TableHeader>
          {table.getHeaderGroups().map((group) => (
            <TableRow key={group.id} className="hover:bg-transparent">
              {group.headers.map((header) => {
                const sorted = header.column.getIsSorted();
                return (
                  <TableHead key={header.id} className="h-10 text-xs text-muted-foreground first:pl-4 last:pr-4">
                    {header.column.getCanSort() ? (
                      <button
                        type="button"
                        className="inline-flex items-center gap-1 hover:text-foreground"
                        onClick={header.column.getToggleSortingHandler()}
                      >
                        {flexRender(header.column.columnDef.header, header.getContext())}
                        {sorted === "asc" ? <ArrowUp className="size-3" /> : sorted === "desc" ? <ArrowDown className="size-3" /> : null}
                      </button>
                    ) : (
                      flexRender(header.column.columnDef.header, header.getContext())
                    )}
                  </TableHead>
                );
              })}
            </TableRow>
          ))}
        </TableHeader>
        <TableBody>
          {table.getRowModel().rows.map((row) => (
            <TableRow key={row.id} className={cn(!row.original.config.enabled && "opacity-60")}>
              {row.getAllCells().map((cell) => (
                <TableCell key={cell.id} className="py-2.5 text-xs first:pl-4 last:pr-4">
                  {flexRender(cell.column.columnDef.cell, cell.getContext())}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/* ── 应用可用的平台存储 ── */

function SharedSources({ items, providers }: { items: StorageSharedOption[]; providers?: StorageProviderMeta[] }) {
  return (
    <section className="space-y-2.5">
      <GroupLabel count={items.length}>
        <Building2 className="size-3.5" />
        可用的平台存储
      </GroupLabel>
      <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
        {items.map((item) => (
          <li
            key={item.poolId ? `pool-${item.poolId}` : item.configId}
            className={cn("flex items-center gap-3 rounded-xl border bg-card px-3 py-2.5", !item.enabled && "opacity-60")}
          >
            {item.poolId ? (
              <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-violet-500/12 text-violet-600 dark:text-violet-400">
                <Layers className="size-3.5" />
              </span>
            ) : (
              <StorageBrandBadge meta={providerMeta(providers, item.provider)} provider={item.provider} size="sm" />
            )}
            <span className="min-w-0 flex-1">
              <span className="block truncate text-sm font-medium">{item.configName}</span>
              <span className="block truncate text-[11px] text-muted-foreground">
                {item.poolId ? "存储池" : (providerMeta(providers, item.provider)?.name ?? item.provider)}
              </span>
            </span>
            {item.isDefault ? (
              <Badge variant="info" size="sm">
                平台默认
              </Badge>
            ) : null}
            {!item.enabled ? (
              <Badge variant="outline" size="sm">
                已停用
              </Badge>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}

function SourcesSkeleton() {
  return (
    <div className="space-y-5">
      <Skeleton className="h-8 w-full max-w-md rounded-lg" />
      <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
        {Array.from({ length: 6 }).map((_, i) => (
          <Skeleton key={i} className="h-48 rounded-2xl" />
        ))}
      </div>
    </div>
  );
}
