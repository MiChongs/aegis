"use client";

import { Boxes, Loader2, ListOrdered, ScanSearch } from "lucide-react";
import { toast } from "sonner";
import { RecordTable, Section, StateBlock, formatInt, type Column } from "@/components/users/detail/kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api-client";
import type { NumberInventoryRow, NumberRuleStat } from "@/lib/api/user-number";
import { useNumberInventoryQuery, useNumberRuleStatsQuery, useSweepNumberRetentionMutation } from "@/lib/user-number-hooks";
import { cn } from "@/lib/utils";

/**
 * 概览里的两张表：1–12 位各位数的库存（在用、保留、冻结、候选、总空间、开放与配额），
 * 以及按规则的统计（持有、等待收回、近 7 天与累计换上）。巡检平时十分钟一轮，这里可以立即跑一轮。
 */

/** 总空间按位数是 9 × 10^(n-1)，12 位约 9000 亿：写成紧凑的中文单位 */
function formatSpace(value: number) {
  if (value >= 1e8) return `${Number((value / 1e8).toPrecision(3))} 亿`;
  if (value >= 1e4) return `${Number((value / 1e4).toPrecision(3))} 万`;
  return formatInt(value);
}

function Num({ value, muted }: { value: number; muted?: boolean }) {
  return <span className={cn("tabular-nums", (muted || value === 0) && "text-muted-foreground")}>{formatInt(value)}</span>;
}

export function NumberInventorySection({ appKey, canWrite }: { appKey: string; canWrite: boolean }) {
  const inventory = useNumberInventoryQuery(appKey);
  const stats = useNumberRuleStatsQuery(appKey);
  const sweep = useSweepNumberRetentionMutation(appKey);

  const runSweep = async () => {
    try {
      const result = await sweep.mutateAsync();
      toast.success(
        `巡检完成：检查 ${result.checked} 人，新进入宽限 ${result.lapsing} 人，恢复资格 ${result.restored} 人，收回 ${result.reclaimed} 人`
      );
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "巡检失败");
    }
  };

  const inventoryColumns: Array<Column<NumberInventoryRow>> = [
    {
      id: "length",
      header: "位数",
      width: "96px",
      cell: (row) => (
        <span className="inline-flex items-center gap-1.5 text-xs">
          <span className="font-mono tabular-nums">{row.length} 位</span>
          {row.short ? <Badge variant="warning" size="sm">短号</Badge> : null}
        </span>
      )
    },
    { id: "inUse", header: "在用", align: "right", cell: (row) => <Num value={row.inUse} /> },
    {
      id: "leadingZero",
      header: "零字头",
      align: "right",
      hideBelow: "md",
      cell: (row) => <Num value={row.leadingZero ?? 0} />
    },
    { id: "reserved", header: "保留", align: "right", cell: (row) => <Num value={row.reserved} /> },
    { id: "frozen", header: "冻结", align: "right", cell: (row) => <Num value={row.frozen} /> },
    { id: "candidate", header: "候选", align: "right", hideBelow: "md", cell: (row) => <Num value={row.candidate} /> },
    { id: "applied", header: "申请中", align: "right", hideBelow: "md", cell: (row) => <Num value={row.applied ?? 0} /> },
    {
      id: "space",
      header: "总空间",
      align: "right",
      hideBelow: "md",
      cell: (row) => <span className="text-xs tabular-nums text-muted-foreground">{formatSpace(row.space)}</span>
    },
    {
      id: "open",
      header: "开放",
      align: "center",
      width: "72px",
      cell: (row) => <Badge variant={row.open ? "success" : "secondary"} size="sm">{row.open ? "开放" : "未开放"}</Badge>
    },
    {
      id: "quota",
      header: "配额 / 剩余",
      align: "right",
      width: "120px",
      cell: (row) =>
        row.short ? (
          row.quota > 0 ? (
            <span className={cn("text-xs tabular-nums", row.remaining === 0 && "text-red-600 dark:text-red-400")}>
              {formatInt(row.quota)} / {formatInt(Math.max(row.remaining, 0))}
            </span>
          ) : (
            <span className="text-xs text-muted-foreground">不限</span>
          )
        ) : (
          <span className="text-xs text-muted-foreground">—</span>
        )
    }
  ];

  const statColumns: Array<Column<NumberRuleStat>> = [
    {
      id: "name",
      header: "规则",
      cell: (row) => (
        <span className="flex min-w-0 items-center gap-1.5 text-xs">
          <span className={cn("truncate font-medium", !row.exists && "text-muted-foreground")}>{row.name}</span>
          {!row.exists ? (
            <Badge variant="secondary" size="sm">已删除</Badge>
          ) : !row.enabled ? (
            <Badge variant="secondary" size="sm">已停用</Badge>
          ) : null}
        </span>
      )
    },
    { id: "holders", header: "持有", align: "right", width: "88px", cell: (row) => <Num value={row.holders} /> },
    {
      id: "lapsing",
      header: "等待收回",
      align: "right",
      width: "96px",
      cell: (row) => (
        <span className={cn("tabular-nums", row.lapsing > 0 ? "text-amber-600 dark:text-amber-400" : "text-muted-foreground")}>
          {formatInt(row.lapsing)}
        </span>
      )
    },
    { id: "taken7d", header: "近 7 天换上", align: "right", width: "104px", cell: (row) => <Num value={row.taken7d} /> },
    { id: "takenTotal", header: "累计换上", align: "right", width: "96px", hideBelow: "md", cell: (row) => <Num value={row.takenTotal} /> }
  ];

  return (
    <div className="grid gap-4 xl:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]">
      <Section title="库存" icon={Boxes} tone="info" flush>
        <RecordTable
          columns={inventoryColumns}
          rows={inventory.data?.items}
          rowKey={(row) => row.length}
          loading={inventory.isLoading}
          fetching={inventory.isFetching}
          error={inventory.error}
          onRetry={() => void inventory.refetch()}
          minWidth={560}
          skeletonRows={12}
          empty={<StateBlock compact icon={Boxes} title="暂无库存数据" />}
        />
      </Section>

      <Section
        title="按规则统计"
        icon={ListOrdered}
        tone="violet"
        flush
        actions={
          canWrite ? (
            <Button size="sm" variant="outline" disabled={sweep.isPending} onClick={runSweep}>
              {sweep.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <ScanSearch className="size-3.5" />}
              立即巡检
            </Button>
          ) : null
        }
      >
        <RecordTable
          columns={statColumns}
          rows={stats.data?.items}
          rowKey={(row) => row.rule}
          loading={stats.isLoading}
          fetching={stats.isFetching}
          error={stats.error}
          onRetry={() => void stats.refetch()}
          minWidth={480}
          empty={<StateBlock compact icon={ListOrdered} title="暂无规则" />}
        />
      </Section>
    </div>
  );
}
