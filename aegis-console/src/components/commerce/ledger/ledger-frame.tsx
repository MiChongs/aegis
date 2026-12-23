"use client";

import type { ReactNode } from "react";
import { Copy } from "lucide-react";
import { toast } from "sonner";
import { ListPagination, RefreshButton } from "@/components/payment/payment-list-parts";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatOrderTime, relativeOrderTime } from "@/components/payment/payment-order-meta";
import { cn } from "@/lib/utils";

/**
 * 订单、退款、余额流水、会员记录四张明细共用的骨架：
 * 筛选条、表格、加载与空态、分页。四处的行为必须一致，否则人会以为筛选语义也不一样。
 */

export type LedgerColumn<T> = {
  key: string;
  label: string;
  right?: boolean;
  /** 窄屏先收起次要列，关键信息留在前几列 */
  hide?: "md" | "lg" | "xl";
  cell: (row: T) => ReactNode;
  className?: string;
};

const HIDE = { md: "hidden md:table-cell", lg: "hidden lg:table-cell", xl: "hidden xl:table-cell" };

type LedgerQuery<T> = {
  data?: { items?: T[] | null; total?: number };
  isPending: boolean;
  isError: boolean;
  isFetching: boolean;
  refetch: () => unknown;
};

export function LedgerFrame<T>({
  query,
  columns,
  rowKey,
  onOpen,
  filters,
  actions,
  filtered,
  onClear,
  page,
  onPage,
  pageSize,
  noun,
  unit = "笔"
}: {
  query: LedgerQuery<T>;
  columns: LedgerColumn<T>[];
  rowKey: (row: T) => string | number;
  onOpen?: (row: T) => void;
  filters: ReactNode;
  actions?: ReactNode;
  filtered: boolean;
  onClear: () => void;
  page: number;
  onPage: (page: number) => void;
  pageSize: number;
  noun: string;
  unit?: string;
}) {
  const rows = query.data?.items ?? [];
  const total = query.data?.total ?? 0;
  // 右对齐的数字紧挨着下一列左对齐的文字会粘在一起，给后者让出间距
  const afterNumber = new Set(columns.filter((column, i) => !column.right && columns[i - 1]?.right).map((column) => column.key));
  const cellClass = (column: LedgerColumn<T>) =>
    cn("first:pl-5 last:pr-5", afterNumber.has(column.key) && "pl-8", column.right && "text-right", column.hide && HIDE[column.hide], column.className);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        {filters}
        {filtered ? (
          <Button size="sm" variant="ghost" className="h-9 text-muted-foreground" onClick={onClear}>
            清除筛选
          </Button>
        ) : null}
        <div className="ml-auto flex items-center gap-2">
          <RefreshButton fetching={query.isFetching} onClick={() => void query.refetch()} />
          {actions}
        </div>
      </div>

      <div className="overflow-hidden rounded-2xl border bg-card">
        {query.isPending ? (
          <div className="divide-y">
            {Array.from({ length: 8 }, (_, i) => (
              <div key={i} className="flex items-center gap-4 px-5 py-4">
                <Skeleton className="h-4 w-48" />
                <Skeleton className="ml-auto h-4 w-20" />
                <Skeleton className="hidden h-4 w-24 md:block" />
                <Skeleton className="hidden h-4 w-16 md:block" />
              </div>
            ))}
          </div>
        ) : query.isError ? (
          <Notice title={`${noun}加载失败`} action="重试" onAction={() => void query.refetch()} />
        ) : rows.length === 0 ? (
          <Notice title={filtered ? `没有符合条件的${noun}` : `暂无${noun}`} action={filtered ? "清除筛选" : undefined} onAction={onClear} />
        ) : (
          <>
            <Table>
              <TableHeader>
                <TableRow className="hover:bg-transparent">
                  {columns.map((column) => (
                    <TableHead key={column.key} className={cn(cellClass(column), "h-10 text-xs font-medium text-muted-foreground")}>
                      {column.label}
                    </TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody className={cn("transition-opacity", query.isFetching && "opacity-60")}>
                {rows.map((row) => (
                  <TableRow
                    key={rowKey(row)}
                    tabIndex={onOpen ? 0 : undefined}
                    className={cn(onOpen && "cursor-pointer outline-none focus-visible:bg-muted")}
                    onClick={onOpen ? () => onOpen(row) : undefined}
                    onKeyDown={
                      onOpen
                        ? (event) => {
                            if (event.key !== "Enter" || event.target !== event.currentTarget) return;
                            onOpen(row);
                          }
                        : undefined
                    }
                  >
                    {columns.map((column) => (
                      <TableCell key={column.key} className={cn(cellClass(column), "py-3 align-middle")}>
                        {column.cell(row)}
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            <ListPagination page={page} totalPages={Math.max(1, Math.ceil(total / pageSize))} total={total} unit={unit} onPage={onPage} />
          </>
        )}
      </div>
    </div>
  );
}

function Notice({ title, action, onAction }: { title: string; action?: string; onAction: () => void }) {
  return (
    <div className="flex h-64 flex-col items-center justify-center gap-3">
      <p className="text-sm text-muted-foreground">{title}</p>
      {action ? (
        <Button size="sm" variant="outline" onClick={onAction}>
          {action}
        </Button>
      ) : null}
    </div>
  );
}

/** 单号：等宽、可复制，点复制不触发整行 */
export function CodeText({ value, label = "单号", className }: { value?: string | null; label?: string; className?: string }) {
  if (!value) return <span className="text-muted-foreground/60">–</span>;
  return (
    <span className={cn("inline-flex max-w-full items-center gap-1 font-mono text-xs text-muted-foreground", className)}>
      <span className="truncate">{value}</span>
      <button
        type="button"
        aria-label={`复制${label}`}
        className="shrink-0 rounded p-0.5 opacity-0 transition-opacity outline-none hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring [tr:hover_&]:opacity-100"
        onClick={(event) => {
          event.stopPropagation();
          void navigator.clipboard.writeText(value);
          toast.success(`已复制${label}`);
        }}
      >
        <Copy className="size-3" />
      </button>
    </span>
  );
}

/** 点用户即按该用户筛选 */
export function UserLink({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <button
      type="button"
      title="只看该用户"
      className="max-w-36 truncate rounded text-sm outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
      onClick={(event) => {
        event.stopPropagation();
        onClick();
      }}
    >
      {children}
    </button>
  );
}

export function TimeText({ value, extra }: { value?: string | null; extra?: Array<[string, string | null | undefined]> }) {
  if (!value) return <span className="text-muted-foreground/60">–</span>;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="text-sm whitespace-nowrap text-muted-foreground tabular-nums">{relativeOrderTime(value)}</span>
      </TooltipTrigger>
      <TooltipContent className="tabular-nums">
        <p>{formatOrderTime(value, true)}</p>
        {extra?.map(([label, time]) => (time ? <p key={label}>{`${label} ${formatOrderTime(time, true)}`}</p> : null))}
      </TooltipContent>
    </Tooltip>
  );
}
