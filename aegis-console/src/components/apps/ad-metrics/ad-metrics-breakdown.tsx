"use client";

import { useState } from "react";
import { Filter } from "lucide-react";
import {
  DIMENSION_OPTIONS,
  filterForGroup,
  formatCount,
  formatDuration,
  formatRate,
  formatYuan
} from "@/components/apps/ad-metrics/ad-metrics-shared";
import { Card, CardContent } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { AdDimension, AdMetricsFilter } from "@/lib/api/ad-metrics";
import { useAdBreakdownQuery } from "@/lib/ad-metrics-hooks";

/**
 * 按维度分组：每组一整套指标，回答「哪个网络填充最差」「哪个版本跳过率高」「哪个场景到账率低」。
 * 点一行把它加进筛选、回到概览，看这一组自己的趋势与失败原因。
 */
export function AdMetricsBreakdown({
  appKey,
  filter,
  onPick
}: {
  appKey: string;
  filter: AdMetricsFilter;
  onPick: (patch: Partial<AdMetricsFilter>) => void;
}) {
  const [dimension, setDimension] = useState<AdDimension>("network");
  const query = useAdBreakdownQuery(appKey, dimension, filter);
  const groups = query.data?.groups ?? [];
  const showRewards = filter.format !== "splash";

  return (
    <Card>
      <CardContent className="space-y-3 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="space-y-0.5">
            <h3 className="text-sm font-medium">分组</h3>
            <p className="text-[11px] text-muted-foreground">按尝试次数排序，最多 50 组；点一行按它筛选</p>
          </div>
          <Select value={dimension} onValueChange={(value) => setDimension(value as AdDimension)}>
            <SelectTrigger className="h-8 w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {DIMENSION_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        {query.isLoading ? (
          <div className="space-y-2">
            {[0, 1, 2, 3].map((index) => (
              <Skeleton key={index} className="h-9 w-full" />
            ))}
          </div>
        ) : groups.length === 0 ? (
          <p className="rounded-xl border border-dashed px-4 py-8 text-center text-xs text-muted-foreground">暂无记录</p>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{DIMENSION_OPTIONS.find((item) => item.value === dimension)?.label}</TableHead>
                  <TableHead className="text-right">请求</TableHead>
                  <TableHead className="text-right">填充率</TableHead>
                  <TableHead className="text-right">展示</TableHead>
                  <TableHead className="text-right">正常播放率</TableHead>
                  <TableHead className="text-right">跳过率</TableHead>
                  <TableHead className="text-right">点击率</TableHead>
                  {showRewards ? <TableHead className="text-right">奖励 / 到账</TableHead> : null}
                  <TableHead className="text-right">失败率</TableHead>
                  <TableHead className="text-right">加载 P50</TableHead>
                  <TableHead className="text-right">eCPM</TableHead>
                  <TableHead className="text-right">预估收益</TableHead>
                  <TableHead className="text-right">受众</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {groups.map((group) => {
                  const patch = filterForGroup(dimension, group.key);
                  return (
                    <TableRow
                      key={group.key}
                      className={patch ? "cursor-pointer" : undefined}
                      onClick={patch ? () => onPick(patch) : undefined}
                    >
                      <TableCell className="text-xs">
                        <span className="inline-flex items-center gap-1.5">
                          {patch ? <Filter className="size-3 text-muted-foreground" /> : null}
                          <span className="font-medium">{group.label || group.key || "（未知）"}</span>
                        </span>
                        {group.label && group.key ? (
                          <p className="font-mono text-[11px] text-muted-foreground">{group.key}</p>
                        ) : null}
                      </TableCell>
                      <Num>{formatCount(group.requests)}</Num>
                      <Num>{formatRate(group.fillRate)}</Num>
                      <Num>{formatCount(group.impressions)}</Num>
                      <Num>{formatRate(group.completionRate)}</Num>
                      <Num>{formatRate(group.skipRate)}</Num>
                      <Num>{formatRate(group.ctr, 2)}</Num>
                      {showRewards ? (
                        <Num>
                          {formatRate(group.rewardRate)} / {formatRate(group.grantRate)}
                        </Num>
                      ) : null}
                      <Num>{formatRate(group.failureRate)}</Num>
                      <Num>{formatDuration(group.p50LoadMs)}</Num>
                      <Num>{group.pricedImpressions ? formatYuan(group.avgEcpm) : "—"}</Num>
                      <Num>{formatYuan(group.estimatedRevenue)}</Num>
                      <Num>{formatCount(group.users)}</Num>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function Num({ children }: { children: React.ReactNode }) {
  return <TableCell className="whitespace-nowrap text-right text-xs tabular-nums">{children}</TableCell>;
}
