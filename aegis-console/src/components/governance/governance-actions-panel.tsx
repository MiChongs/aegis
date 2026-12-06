"use client";

import { Fragment, useMemo, useState } from "react";
import Link from "next/link";
import { toast } from "sonner";
import { ArrowRight, ChevronDown, Download, History, Lock } from "lucide-react";
import { CommerceRangePicker, commerceRangePreset, type CommerceRange } from "@/components/commerce/commerce-range-picker";
import { ListPagination, ListState, RefreshButton, SearchBox } from "@/components/payment/payment-list-parts";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useAdminToken } from "@/lib/admin-hooks";
import { exportGovernanceCsv, type GovernanceAction, type GovernanceActionParams } from "@/lib/api/platform-governance";
import { formatDateTimeMinute } from "@/lib/datetime";
import { useGovernanceActionsQuery } from "@/lib/platform-governance-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { cn } from "@/lib/utils";
import { ACTION_LABEL, RestrictionChips, StateBadge, actionLabel, errorText, isReliefAction } from "./governance-kit";

/**
 * 治理流水：全站只增不改的动作记录。筛选与导出共用同一组条件，
 * 导出的就是屏幕上筛出来的那一批（上限一万条）。
 */
export function GovernanceActionsPanel({ appid }: { appid?: number }) {
  const token = useAdminToken();
  const [kind, setKind] = useState<"all" | "punitive" | "relief">("all");
  const [action, setAction] = useState("all");
  const [keyword, setKeyword] = useState("");
  const [range, setRange] = useState<CommerceRange>(() => commerceRangePreset(89));
  const [page, setPage] = useState(1);
  const [expanded, setExpanded] = useState<number | null>(null);
  const debounced = useDebouncedValue(keyword.trim());

  const params: GovernanceActionParams = useMemo(
    () => ({
      appid,
      kind: kind === "all" ? undefined : kind,
      action: action === "all" ? undefined : action,
      keyword: debounced || undefined,
      from: range.start,
      to: range.end,
      page,
      limit: 30
    }),
    [appid, kind, action, debounced, range, page]
  );
  const query = useGovernanceActionsQuery(params);
  const items = query.data?.items ?? [];

  const exportCsv = async () => {
    try {
      await exportGovernanceCsv(token as string, "actions", params);
    } catch (error) {
      toast.error(errorText(error, "导出失败"));
    }
  };

  const reset = (fn: () => void) => {
    fn();
    setPage(1);
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          value={kind}
          onChange={(value) => reset(() => setKind(value))}
          options={[
            { value: "all", label: "全部" },
            { value: "punitive", label: "加重" },
            { value: "relief", label: "减轻与解除" }
          ]}
        />
        <Select value={action} onValueChange={(value) => reset(() => setAction(value))}>
          <SelectTrigger className="h-8 w-32 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部动作</SelectItem>
            {(Object.keys(ACTION_LABEL) as GovernanceAction[]).map((key) => (
              <SelectItem key={key} value={key}>
                {ACTION_LABEL[key]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <CommerceRangePicker value={range} onChange={(value) => reset(() => setRange(value))} />
        <SearchBox value={keyword} onChange={(value) => reset(() => setKeyword(value))} placeholder="应用、理由、备注或操作人" className="w-full sm:w-56" />
        <RefreshButton fetching={query.isFetching} onClick={() => void query.refetch()} />
        <Button size="sm" variant="outline" className="ml-auto h-8 gap-1 text-xs" onClick={exportCsv}>
          <Download className="size-3.5" />
          导出 CSV
        </Button>
      </div>

      <div className="overflow-hidden rounded-xl border bg-card">
        {query.isLoading ? (
          <div className="space-y-2 p-4">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </div>
        ) : items.length === 0 ? (
          <ListState icon={<History className="size-5" />} title="暂无治理记录" />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="bg-muted/30">
                <TableHead className="w-36">时间</TableHead>
                {!appid ? <TableHead>应用</TableHead> : null}
                <TableHead>动作</TableHead>
                <TableHead>状态变化</TableHead>
                <TableHead>操作人</TableHead>
                <TableHead>理由</TableHead>
                <TableHead className="w-8" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((record) => (
                <Fragment key={record.id}>
                  <TableRow className="cursor-pointer" onClick={() => setExpanded((prev) => (prev === record.id ? null : record.id))}>
                    <TableCell className="text-xs whitespace-nowrap text-muted-foreground tabular-nums">{formatDateTimeMinute(record.createdAt)}</TableCell>
                    {!appid ? (
                      <TableCell className="max-w-44">
                        <Link
                          href={`/platform/apps/${record.appKey}`}
                          onClick={(event) => event.stopPropagation()}
                          className="block truncate text-sm hover:underline"
                        >
                          {record.appName || `#${record.appid}`}
                        </Link>
                      </TableCell>
                    ) : null}
                    <TableCell>
                      <span className={cn("inline-flex items-center gap-1.5 text-xs font-medium", isReliefAction(record.action) ? "text-emerald-600 dark:text-emerald-400" : "")}>
                        <span className={cn("size-1.5 rounded-full", isReliefAction(record.action) ? "bg-emerald-500" : record.action === "revoke_sessions" ? "bg-sky-500" : "bg-rose-500")} />
                        {actionLabel(record.action)}
                      </span>
                    </TableCell>
                    <TableCell>
                      <span className="flex items-center gap-1">
                        <StateBadge state={record.fromState} size="sm" />
                        {record.fromState !== record.toState ? (
                          <>
                            <ArrowRight className="size-3 text-muted-foreground" />
                            <StateBadge state={record.toState} size="sm" />
                          </>
                        ) : null}
                      </span>
                    </TableCell>
                    <TableCell className="text-xs">{record.operatorName || "系统"}</TableCell>
                    <TableCell className="max-w-72 truncate text-xs text-muted-foreground">{record.reason || "—"}</TableCell>
                    <TableCell>
                      <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", expanded === record.id && "rotate-180")} />
                    </TableCell>
                  </TableRow>
                  {expanded === record.id ? (
                    <TableRow className="bg-muted/20 hover:bg-muted/20">
                      <TableCell colSpan={appid ? 6 : 7}>
                        <dl className="grid gap-3 py-1 text-xs sm:grid-cols-2 lg:grid-cols-4">
                          <div>
                            <dt className="text-[11px] text-muted-foreground">限制项</dt>
                            <dd className="mt-1">
                              <RestrictionChips restrictions={record.restrictions} />
                            </dd>
                          </div>
                          <div>
                            <dt className="text-[11px] text-muted-foreground">到期</dt>
                            <dd className="mt-1">{record.endAt ? formatDateTimeMinute(record.endAt) : "—"}</dd>
                          </div>
                          <div>
                            <dt className="text-[11px] text-muted-foreground">下线会话</dt>
                            <dd className="mt-1 tabular-nums">{record.revokedSessions}</dd>
                          </div>
                          <div>
                            <dt className="text-[11px] text-muted-foreground">来源</dt>
                            <dd className="mt-1 font-mono text-[11px]">{record.operatorIp || "—"}</dd>
                          </div>
                          {record.reason ? (
                            <div className="sm:col-span-2 lg:col-span-4">
                              <dt className="text-[11px] text-muted-foreground">理由</dt>
                              <dd className="mt-1 whitespace-pre-wrap">{record.reason}</dd>
                            </div>
                          ) : null}
                          {record.note ? (
                            <div className="sm:col-span-2 lg:col-span-4">
                              <dt className="flex items-center gap-1 text-[11px] text-amber-600">
                                <Lock className="size-3" />
                                内部备注
                              </dt>
                              <dd className="mt-1 whitespace-pre-wrap">{record.note}</dd>
                            </div>
                          ) : null}
                          {record.caseId ? (
                            <div>
                              <Link href={`/platform/cases/${record.caseId}`} className="text-[11px] text-primary hover:underline">
                                案件 #{record.caseId}
                              </Link>
                            </div>
                          ) : null}
                        </dl>
                      </TableCell>
                    </TableRow>
                  ) : null}
                </Fragment>
              ))}
            </TableBody>
          </Table>
        )}
        {query.data && query.data.total > 0 ? (
          <ListPagination page={query.data.page} totalPages={Math.max(1, query.data.totalPages)} total={query.data.total} unit="条" onPage={setPage} />
        ) : null}
      </div>
    </div>
  );
}
