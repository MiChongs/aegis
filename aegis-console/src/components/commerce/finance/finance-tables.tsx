"use client";

import type { ReactNode } from "react";
import { formatMoney, formatPercent, formatTime } from "@/components/commerce/commerce-format";
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { FinanceTopPayer } from "@/lib/api/finance";
import { cn } from "@/lib/utils";
import { Blank, formatCount } from "./finance-kit";

export type Column<T> = {
  key: string;
  label: string;
  /** 文字列左对齐，其余是数字列右对齐 */
  text?: boolean;
  cell: (row: T) => ReactNode;
  foot?: ReactNode;
};

/** 报表里的数据表：首列左对齐、数字右对齐，合计行固定在末尾 */
export function DataTable<T>({
  columns,
  rows,
  rowKey,
  onRowClick,
  maxHeight,
  empty
}: {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string | number;
  onRowClick?: (row: T) => void;
  maxHeight?: number;
  empty?: string;
}) {
  if (!rows.length) return <Blank className="border-t">{empty}</Blank>;
  const hasFoot = columns.some((column) => column.foot !== undefined);
  const align = (column: Column<T>) => cn("first:pl-5 last:pr-5 whitespace-nowrap", !column.text && "text-right tabular-nums");
  return (
    <div className={cn("border-t [&_[data-slot=table-container]]:max-h-(--table-max)", maxHeight && "[&_[data-slot=table-container]]:overflow-y-auto")} style={{ "--table-max": maxHeight ? `${maxHeight}px` : "none" } as React.CSSProperties}>
      <Table>
        <TableHeader className="sticky top-0 z-10 bg-card">
          <TableRow className="hover:bg-transparent">
            {columns.map((column) => (
              <TableHead key={column.key} className={cn(align(column), "h-10 text-xs font-medium text-muted-foreground")}>
                {column.label}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow
              key={rowKey(row)}
              className={cn(onRowClick && "cursor-pointer")}
              onClick={onRowClick ? () => onRowClick(row) : undefined}
            >
              {columns.map((column) => (
                <TableCell key={column.key} className={cn(align(column), "py-2.5")}>
                  {column.cell(row)}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
        {hasFoot ? (
          <TableFooter className="sticky bottom-0 bg-muted">
            <TableRow className="hover:bg-transparent">
              {columns.map((column) => (
                <TableCell key={column.key} className={cn(align(column), "py-2.5")}>
                  {column.foot}
                </TableCell>
              ))}
            </TableRow>
          </TableFooter>
        ) : null}
      </Table>
    </div>
  );
}

export function TopPayers({ rows, onPick, maxHeight }: { rows: FinanceTopPayer[]; onPick?: (row: FinanceTopPayer) => void; maxHeight?: number }) {
  return (
    <DataTable
      rows={rows}
      rowKey={(row) => row.userId}
      onRowClick={onPick}
      maxHeight={maxHeight}
      empty="暂无付费用户"
      columns={[
        {
          key: "user",
          label: "用户",
          text: true,
          cell: (row) => (
            <span className="flex items-center gap-2">
              <span className="font-medium">{row.nickname || row.account || `#${row.userId}`}</span>
              {row.nickname && row.account ? <span className="text-xs text-muted-foreground">{row.account}</span> : null}
              {row.new ? <span className="rounded bg-muted px-1.5 py-0.5 text-[11px] text-muted-foreground">首次付费</span> : null}
            </span>
          )
        },
        { key: "orders", label: "订单", cell: (row) => formatCount(row.orders) },
        { key: "amount", label: "付款", cell: (row) => <span className="font-medium">{formatMoney(row.amount)}</span> },
        { key: "refunds", label: "退款", cell: (row) => <Dash value={row.refunds} /> },
        { key: "share", label: "占比", cell: (row) => formatPercent(row.share ?? null) },
        { key: "last", label: "最近付款", cell: (row) => <span className="text-muted-foreground">{formatTime(row.lastPaidAt)}</span> }
      ]}
    />
  );
}

/** 金额为 0 时写成短横，让有数的格子跳出来 */
export function Dash({ value }: { value?: string | null }) {
  if (!value || Number(value) === 0) return <span className="text-muted-foreground/60">–</span>;
  return <>{formatMoney(value)}</>;
}
