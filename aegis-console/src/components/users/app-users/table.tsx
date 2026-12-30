"use client";

import * as React from "react";
import Link from "next/link";
import {
  columnVisibilityFeature,
  flexRender,
  rowSelectionFeature,
  tableFeatures,
  useTable,
  type ColumnDef,
  type ColumnVisibilityState,
  type RowSelectionState
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowDown, ArrowUp, AtSign, Copy, Crown, ExternalLink, MoreHorizontal, Phone } from "lucide-react";
import { toast } from "sonner";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { NumberChip } from "@/components/apps/user-number/number-shared";
import type { AdminAppUserItem } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import {
  displayName,
  fmtDate,
  fmtTime,
  formatCount,
  initials,
  regionLabel,
  relativeTime,
  vipState,
  type SortField,
  type UserQueryState
} from "./shared";

/**
 * 用户台账。一列回答一个问题：这是谁、怎么联系、有什么、是不是会员、能不能用、从哪来。
 *
 * - 点行打开右侧预览，点名字进详情（名字是真链接，可以新标签打开）。
 * - 不注册客户端排序：数据是服务端分页的，本地排序只排得了这一页。
 * - getRowId 用真实用户 ID：下标会让选中态在翻页重拉后漂到别人身上。
 * - 单页超过 60 行时虚拟滚动（单页可到 500 条）。
 */

const tableFeaturesSet = tableFeatures({ rowSelectionFeature, columnVisibilityFeature });

type UserColumnDef = ColumnDef<typeof tableFeaturesSet, AdminAppUserItem>;

const VIRTUALIZE_THRESHOLD = 60;

export type Density = "compact" | "default" | "comfortable";
export type ResultView = "table" | "grid";

export const DENSITY: Record<Density, { rowHeight: number; cellClass: string; label: string }> = {
  compact: { rowHeight: 48, cellClass: "py-1.5", label: "紧凑" },
  default: { rowHeight: 60, cellClass: "py-2.5", label: "标准" },
  comfortable: { rowHeight: 72, cellClass: "py-3.5", label: "宽松" }
};

/** 可显隐的列 → 菜单文案。勾选列与操作列永远显示。 */
export const COLUMN_LABELS: Record<string, string> = {
  contact: "联系方式",
  assets: "积分与经验",
  vip: "会员",
  status: "状态",
  register: "注册"
};

/** 语义唯一、可点表头排序的列 */
const HEADER_SORT: Partial<Record<string, SortField>> = {
  user: "account",
  assets: "integral",
  vip: "vipExpireAt",
  register: "createdAt"
};

async function copyText(value: string, label: string) {
  try {
    await navigator.clipboard.writeText(value);
    toast.success(`已复制${label}`);
  } catch {
    toast.error("复制失败");
  }
}

export function UserAvatar({ item, className }: { item: AdminAppUserItem; className?: string }) {
  const enabled = item.enabled !== false;
  return (
    <div className="relative shrink-0">
      <Avatar className={cn("ring-1 ring-border", className)} preview={false}>
        <AvatarImage src={typeof item.avatar === "string" ? item.avatar : ""} alt="" />
        <AvatarFallback className="text-[11px] font-medium">{initials(item.nickname, item.account)}</AvatarFallback>
      </Avatar>
      {/* 状态点长在头像上：扫一列头像就能数出受限的人 */}
      <span
        aria-label={enabled ? "正常" : "受限"}
        className={cn("absolute -right-px -bottom-px size-2.5 rounded-full ring-2 ring-card", enabled ? "bg-emerald-500" : "bg-red-500")}
      />
    </div>
  );
}

export function VipBadge({ item }: { item: AdminAppUserItem }) {
  const state = vipState(item);
  if (state === "lifetime") {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-orange-500/12 px-2 py-0.5 text-[11px] font-medium text-orange-700 dark:text-orange-300">
        <Crown className="size-3" />
        永久
      </span>
    );
  }
  if (state === "active") {
    return (
      <div className="min-w-0">
        <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/12 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">
          <Crown className="size-3" />
          会员
        </span>
        <div className="mt-0.5 text-[11px] text-muted-foreground tabular-nums">至 {fmtDate(item.vipExpireAt)}</div>
      </div>
    );
  }
  if (state === "expired") {
    return <span className="text-[11px] text-muted-foreground tabular-nums">{fmtDate(item.vipExpireAt)} 到期</span>;
  }
  return <span className="text-xs text-muted-foreground/50">—</span>;
}

export function StatusPill({ item }: { item: AdminAppUserItem }) {
  if (item.enabled !== false) {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-400">
        <span className="size-1.5 rounded-full bg-emerald-500" />
        正常
      </span>
    );
  }
  const until = item.disabledEndTime ? fmtTime(item.disabledEndTime).slice(5) : "";
  return (
    <div className="min-w-0">
      <span className="inline-flex items-center gap-1.5 rounded-full bg-red-500/10 px-2 py-0.5 text-[11px] font-medium text-red-700 dark:text-red-400">
        <span className="size-1.5 rounded-full bg-red-500" />
        受限
      </span>
      <div className="mt-0.5 max-w-[180px] truncate text-[11px] text-muted-foreground" title={item.disabledReason || undefined}>
        {until ? `至 ${until}` : "长期"}
        {item.disabledReason ? `，${item.disabledReason}` : ""}
      </div>
    </div>
  );
}

export function AppUsersTable({
  data,
  loading,
  view,
  density,
  visibility,
  query,
  onSort,
  selection,
  onSelectionChange,
  activeUserId,
  onPreview,
  detailHref,
  empty
}: {
  data: AdminAppUserItem[];
  loading: boolean;
  view: ResultView;
  density: Density;
  visibility: ColumnVisibilityState;
  query: UserQueryState;
  onSort: (field: SortField) => void;
  selection: RowSelectionState;
  onSelectionChange: (next: RowSelectionState) => void;
  activeUserId: number | null;
  onPreview: (user: AdminAppUserItem) => void;
  detailHref: (user: AdminAppUserItem) => string;
  empty: React.ReactNode;
}) {
  "use no memo";
  // TanStack Virtual 的实例是可变对象，React Compiler 记忆化后滚动时列表不更新
  const columns = React.useMemo<UserColumnDef[]>(
    () => [
      {
        id: "user",
        header: "用户",
        cell: ({ row }) => {
          const item = row.original;
          return (
            <div className="flex min-w-0 items-center gap-3">
              <UserAvatar item={item} className="size-9" />
              <div className="min-w-0">
                <Link
                  href={detailHref(item)}
                  onClick={(event) => event.stopPropagation()}
                  className="block truncate text-sm font-medium underline-offset-4 hover:underline"
                >
                  {displayName(item)}
                </Link>
                <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-muted-foreground">
                  {item.account && item.nickname ? <span className="truncate">@{item.account}</span> : null}
                  <NumberChip number={item.number} tier={item.numberTier} />
                  <span className="shrink-0 font-mono text-[10px] text-muted-foreground/70">#{item.id}</span>
                </div>
              </div>
            </div>
          );
        }
      },
      {
        id: "contact",
        header: "联系方式",
        cell: ({ row }) => {
          const { email, phone } = row.original;
          if (!email && !phone) return <span className="text-xs text-muted-foreground/50">—</span>;
          return (
            <div className="min-w-0 space-y-0.5">
              {email ? (
                <div className="flex items-center gap-1.5 text-xs">
                  <AtSign className="size-3 shrink-0 text-muted-foreground" />
                  <span className="truncate">{email}</span>
                </div>
              ) : null}
              {phone ? (
                <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                  <Phone className="size-3 shrink-0" />
                  <span className="truncate tabular-nums">{phone}</span>
                </div>
              ) : null}
            </div>
          );
        }
      },
      {
        id: "assets",
        header: "积分与经验",
        cell: ({ row }) => (
          <div className="space-y-0.5 text-xs tabular-nums">
            <div className="font-medium">{formatCount(row.original.integral)}</div>
            <div className="text-[11px] text-muted-foreground">经验 {formatCount(row.original.experience)}</div>
          </div>
        )
      },
      {
        id: "vip",
        header: "会员",
        cell: ({ row }) => <VipBadge item={row.original} />
      },
      {
        id: "status",
        header: "状态",
        cell: ({ row }) => <StatusPill item={row.original} />
      },
      {
        id: "register",
        header: "注册",
        cell: ({ row }) => {
          const item = row.original;
          const location = regionLabel(item.registerProvince, item.registerCity);
          return (
            <div className="min-w-0 space-y-0.5">
              <div className="truncate text-xs" title={fmtTime(item.registerTime || item.createdAt)}>
                {relativeTime(item.registerTime || item.createdAt)}
              </div>
              {item.registerIp || location ? (
                <div className="flex min-w-0 items-center gap-1.5 truncate text-[11px] text-muted-foreground">
                  {location ? <span className="shrink-0">{location}</span> : null}
                  {item.registerIp ? <span className="truncate font-mono text-muted-foreground/80">{item.registerIp}</span> : null}
                </div>
              ) : null}
            </div>
          );
        }
      },
      {
        id: "actions",
        header: "",
        cell: ({ row }) => <RowActions item={row.original} detailHref={detailHref(row.original)} />
      }
    ],
    [detailHref]
  );

  const table = useTable({
    features: tableFeaturesSet,
    data,
    columns,
    getRowId: (row) => String(row.id),
    state: { rowSelection: selection, columnVisibility: visibility },
    onRowSelectionChange: (updater) => onSelectionChange(typeof updater === "function" ? updater(selection) : updater)
  });

  const rows = table.getRowModel().rows;
  const scrollRef = React.useRef<HTMLDivElement>(null);
  const virtualize = view === "table" && rows.length > VIRTUALIZE_THRESHOLD;
  const rowHeight = DENSITY[density].rowHeight;
  const visibleColumns = table.getVisibleFlatColumns();
  const colSpan = visibleColumns.length + 1;

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => rowHeight,
    overscan: 12,
    enabled: virtualize
  });

  // 预览切到的那一位滚进视野：用键盘逐个翻看时，表格跟着走
  React.useEffect(() => {
    if (activeUserId === null) return;
    const index = rows.findIndex((row) => row.original.id === activeUserId);
    if (index < 0) return;
    if (virtualize) {
      virtualizer.scrollToIndex(index, { align: "auto" });
      return;
    }
    scrollRef.current?.querySelector(`[data-user-id="${activeUserId}"]`)?.scrollIntoView({ block: "nearest" });
  }, [activeUserId, rows, virtualize, virtualizer]);

  const virtualRows = virtualizer.getVirtualItems();
  const paddingTop = virtualize && virtualRows.length ? virtualRows[0].start : 0;
  const paddingBottom = virtualize && virtualRows.length ? virtualizer.getTotalSize() - virtualRows[virtualRows.length - 1].end : 0;
  const visibleRows = virtualize ? virtualRows.map((item) => rows[item.index]) : rows;

  const allSelected = rows.length > 0 && rows.every((row) => row.getIsSelected());
  const someSelected = rows.some((row) => row.getIsSelected());

  if (view === "grid") {
    return <UserGrid rows={rows} loading={loading} empty={empty} activeUserId={activeUserId} onPreview={onPreview} detailHref={detailHref} />;
  }

  return (
    <div ref={scrollRef} className={cn("overflow-auto", virtualize && "max-h-[calc(100vh-16rem)] min-h-72")}>
      {/* 不用 shadcn 的 <Table> 外壳：它自带 overflow 容器，会抢走 virtualizer 依赖的滚动元素 */}
      <table className="w-full caption-bottom text-sm">
        <TableHeader className="sticky top-0 z-10 bg-card [&_tr]:border-b">
          <TableRow className="hover:bg-transparent">
            <TableHead className="w-11 pr-0 pl-4">
              <Checkbox
                checked={allSelected ? true : someSelected ? "indeterminate" : false}
                aria-label="全选本页"
                disabled={!rows.length}
                onCheckedChange={(checked) => table.toggleAllRowsSelected(Boolean(checked))}
              />
            </TableHead>
            {table.getHeaderGroups()[0]?.headers.map((header) => {
              const field = HEADER_SORT[header.column.id];
              const active = field && query.sort === field;
              return (
                <TableHead
                  key={header.id}
                  aria-sort={active ? (query.order === "asc" ? "ascending" : "descending") : undefined}
                  className={cn("h-10 px-3 text-[11px] font-medium text-muted-foreground", header.column.id === "actions" && "w-12")}
                >
                  {field ? (
                    <button
                      type="button"
                      onClick={() => onSort(field)}
                      className={cn("inline-flex items-center gap-1 rounded hover:text-foreground", active && "text-foreground")}
                    >
                      {flexRender(header.column.columnDef.header, header.getContext())}
                      {active ? query.order === "asc" ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" /> : null}
                    </button>
                  ) : (
                    flexRender(header.column.columnDef.header, header.getContext())
                  )}
                </TableHead>
              );
            })}
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading && !rows.length ? (
            Array.from({ length: 8 }).map((_, index) => (
              <TableRow key={index} className="hover:bg-transparent">
                <TableCell className="pr-0 pl-4">
                  <Skeleton className="size-4 rounded" />
                </TableCell>
                {visibleColumns.map((column) => (
                  <TableCell key={column.id} className="px-3 py-3">
                    {column.id === "user" ? (
                      <div className="flex items-center gap-3">
                        <Skeleton className="size-9 rounded-full" />
                        <div className="space-y-1.5">
                          <Skeleton className="h-3.5 w-24 rounded" />
                          <Skeleton className="h-3 w-16 rounded" />
                        </div>
                      </div>
                    ) : column.id === "actions" ? (
                      <Skeleton className="size-7 rounded-md" />
                    ) : (
                      <div className="space-y-1.5">
                        <Skeleton className="h-3.5 w-20 rounded" />
                        <Skeleton className="h-3 w-14 rounded" />
                      </div>
                    )}
                  </TableCell>
                ))}
              </TableRow>
            ))
          ) : !rows.length ? (
            <TableRow className="hover:bg-transparent">
              <TableCell colSpan={colSpan} className="whitespace-normal">
                {empty}
              </TableCell>
            </TableRow>
          ) : (
            <>
              {paddingTop > 0 ? (
                <tr aria-hidden>
                  <td style={{ height: paddingTop }} colSpan={colSpan} />
                </tr>
              ) : null}
              {visibleRows.map((row) => {
                const previewing = row.original.id === activeUserId;
                return (
                  <TableRow
                    key={row.id}
                    data-user-id={row.original.id}
                    data-state={row.getIsSelected() ? "selected" : undefined}
                    style={virtualize ? { height: rowHeight } : undefined}
                    className={cn(
                      "group cursor-pointer",
                      previewing && "bg-primary/[0.06] shadow-[inset_3px_0_0_var(--color-primary)] hover:bg-primary/[0.08]"
                    )}
                    onClick={() => onPreview(row.original)}
                  >
                    <TableCell className="pr-0 pl-4" onClick={(event) => event.stopPropagation()}>
                      <Checkbox
                        checked={row.getIsSelected()}
                        aria-label={`选择 ${row.original.account ?? row.original.id}`}
                        onCheckedChange={(checked) => row.toggleSelected(Boolean(checked))}
                      />
                    </TableCell>
                    {row.getVisibleCells().map((cell) => (
                      <TableCell
                        key={cell.id}
                        className={cn("max-w-[260px] px-3", DENSITY[density].cellClass)}
                        onClick={cell.column.id === "actions" ? (event) => event.stopPropagation() : undefined}
                      >
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </TableCell>
                    ))}
                  </TableRow>
                );
              })}
              {paddingBottom > 0 ? (
                <tr aria-hidden>
                  <td style={{ height: paddingBottom }} colSpan={colSpan} />
                </tr>
              ) : null}
            </>
          )}
        </TableBody>
      </table>
    </div>
  );
}

function RowActions({ item, detailHref }: { item: AdminAppUserItem; detailHref: string }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          size="icon"
          variant="ghost"
          className="size-7 text-muted-foreground opacity-60 group-hover:opacity-100 data-[state=open]:bg-accent data-[state=open]:opacity-100"
          aria-label={`用户 ${item.account ?? item.id} 的操作`}
        >
          <MoreHorizontal className="size-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        <DropdownMenuItem asChild className="text-xs">
          <Link href={detailHref}>
            <ExternalLink className="size-3.5" />
            打开详情
          </Link>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {item.number ? (
          <DropdownMenuItem className="text-xs" onSelect={() => void copyText(String(item.number), "号码")}>
            <Copy className="size-3.5" />
            复制号码
          </DropdownMenuItem>
        ) : null}
        {item.publicId ? (
          <DropdownMenuItem className="text-xs" onSelect={() => void copyText(String(item.publicId), "对外 ID")}>
            <Copy className="size-3.5" />
            复制对外 ID
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem className="text-xs" onSelect={() => void copyText(String(item.id), "用户 ID")}>
          <Copy className="size-3.5" />
          复制用户 ID
        </DropdownMenuItem>
        {item.account ? (
          <DropdownMenuItem className="text-xs" onSelect={() => void copyText(item.account ?? "", "账号")}>
            <Copy className="size-3.5" />
            复制账号
          </DropdownMenuItem>
        ) : null}
        {item.email ? (
          <DropdownMenuItem className="text-xs" onSelect={() => void copyText(item.email ?? "", "邮箱")}>
            <Copy className="size-3.5" />
            复制邮箱
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

type GridRow = {
  id: string;
  original: AdminAppUserItem;
  getIsSelected: () => boolean;
  toggleSelected: (value?: boolean) => void;
};

/** 卡片视图：按人浏览，头像与身份优先 */
function UserGrid({
  rows,
  loading,
  empty,
  activeUserId,
  onPreview,
  detailHref
}: {
  rows: GridRow[];
  loading: boolean;
  empty: React.ReactNode;
  activeUserId: number | null;
  onPreview: (user: AdminAppUserItem) => void;
  detailHref: (user: AdminAppUserItem) => string;
}) {
  if (loading && !rows.length) {
    return (
      <div className="grid gap-3 p-4 @2xl/results:grid-cols-2 @5xl/results:grid-cols-3">
        {Array.from({ length: 6 }).map((_, index) => (
          <div key={index} className="space-y-3 rounded-xl border p-4">
            <div className="flex items-center gap-3">
              <Skeleton className="size-11 rounded-full" />
              <div className="space-y-1.5">
                <Skeleton className="h-3.5 w-24 rounded" />
                <Skeleton className="h-3 w-16 rounded" />
              </div>
            </div>
            <Skeleton className="h-3 w-full rounded" />
            <Skeleton className="h-3 w-2/3 rounded" />
          </div>
        ))}
      </div>
    );
  }
  if (!rows.length) return <div className="p-4">{empty}</div>;

  return (
    <div className="grid gap-3 p-4 @2xl/results:grid-cols-2 @5xl/results:grid-cols-3">
      {rows.map((row) => {
        const item = row.original;
        const selected = row.getIsSelected();
        const previewing = item.id === activeUserId;
        return (
          <div
            key={row.id}
            role="button"
            tabIndex={0}
            data-user-id={item.id}
            onClick={() => onPreview(item)}
            onKeyDown={(event) => {
              if (event.key === "Enter" || event.key === " ") {
                event.preventDefault();
                onPreview(item);
              }
            }}
            data-state={selected ? "selected" : undefined}
            className={cn(
              "group relative flex cursor-pointer flex-col gap-3 rounded-xl border bg-card p-4 transition-colors",
              "hover:border-foreground/20 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
              "data-[state=selected]:border-primary/40 data-[state=selected]:bg-primary/5",
              previewing && "border-primary/50 ring-2 ring-primary/20"
            )}
          >
            <div className="absolute top-3 right-3" onClick={(event) => event.stopPropagation()}>
              <Checkbox
                checked={selected}
                aria-label={`选择 ${item.account ?? item.id}`}
                onCheckedChange={(checked) => row.toggleSelected(Boolean(checked))}
                className={cn("transition-opacity", !selected && "opacity-0 group-hover:opacity-100 focus-visible:opacity-100")}
              />
            </div>
            <div className="flex min-w-0 items-center gap-3 pr-6">
              <UserAvatar item={item} className="size-11" />
              <div className="min-w-0">
                <div className="flex min-w-0 items-center gap-1.5">
                  <Link
                    href={detailHref(item)}
                    onClick={(event) => event.stopPropagation()}
                    className="truncate text-sm font-semibold underline-offset-4 hover:underline"
                  >
                    {displayName(item)}
                  </Link>
                  {vipState(item) === "active" || vipState(item) === "lifetime" ? (
                    <Crown className="size-3.5 shrink-0 text-amber-500" aria-label="会员" />
                  ) : null}
                </div>
                <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-muted-foreground">
                  {item.account ? <span className="truncate">@{item.account}</span> : null}
                  <NumberChip number={item.number} tier={item.numberTier} />
                  <span className="shrink-0 font-mono text-[10px] text-muted-foreground/70">#{item.id}</span>
                </div>
              </div>
            </div>
            <div className="min-h-9 space-y-1 text-xs">
              {item.email ? (
                <div className="flex items-center gap-1.5 truncate">
                  <AtSign className="size-3 shrink-0 text-muted-foreground" />
                  <span className="truncate">{item.email}</span>
                </div>
              ) : null}
              {item.phone ? (
                <div className="flex items-center gap-1.5 text-muted-foreground">
                  <Phone className="size-3 shrink-0" />
                  <span className="tabular-nums">{item.phone}</span>
                </div>
              ) : null}
              {!item.email && !item.phone ? <span className="text-muted-foreground/60">—</span> : null}
            </div>
            <div className="mt-auto flex items-end justify-between gap-2 border-t pt-3">
              <div className="flex gap-4 text-xs">
                <div>
                  <div className="text-[11px] text-muted-foreground">积分</div>
                  <div className="font-semibold tabular-nums">{formatCount(item.integral)}</div>
                </div>
                <div>
                  <div className="text-[11px] text-muted-foreground">经验</div>
                  <div className="font-semibold tabular-nums">{formatCount(item.experience)}</div>
                </div>
              </div>
              <div className="flex flex-col items-end gap-1">
                <div className="flex items-center gap-1">
                  <StatusPill item={item} />
                </div>
                <span className="text-[11px] text-muted-foreground">{relativeTime(item.registerTime || item.createdAt)}注册</span>
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}
