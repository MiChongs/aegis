"use client";

import { Fragment, useState } from "react";
import Link from "next/link";
import { ChevronDown, ChevronRight } from "lucide-react";
import { AdPolicyPager } from "@/components/apps/ad-policy/ad-policy-pager";
import {
  FORMAT_LABELS,
  OUTCOME_OPTIONS,
  OutcomeBadge,
  STAGE_LABELS,
  formatDuration,
  formatYuan
} from "@/components/apps/ad-metrics/ad-metrics-shared";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { AdEvent, AdMetricsFilter, AdOutcome } from "@/lib/api/ad-metrics";
import { useAdEventsQuery } from "@/lib/ad-metrics-hooks";
import { formatDateTime, formatShortDateTime } from "@/lib/datetime";
import { useDebouncedValue } from "@/lib/use-debounced-value";

const PAGE_SIZE = 20;

const REWARD_STATUS: Record<string, { label: string; variant: "success" | "warning" | "danger" }> = {
  granted: { label: "已到账", variant: "success" },
  pending: { label: "等平台回调", variant: "warning" },
  rejected: { label: "未发放", variant: "danger" }
};

const BIND_LABELS: Record<string, string> = {
  tag: "按发生时的账号",
  token: "按上报令牌"
};

/** 广告事件明细：筛选沿用看板的，另有结局与关键词。 */
export function AdMetricsEvents({ appKey, filter }: { appKey: string; filter: AdMetricsFilter }) {
  const [outcome, setOutcome] = useState<AdOutcome | undefined>(undefined);
  const [keyword, setKeyword] = useState("");
  const [page, setPage] = useState(1);
  const debouncedKeyword = useDebouncedValue(keyword, 300);
  const query = useAdEventsQuery(appKey, {
    ...filter,
    outcome,
    keyword: debouncedKeyword || undefined,
    page,
    limit: PAGE_SIZE
  });
  const items = query.data?.items ?? [];
  const total = query.data?.total ?? 0;

  return (
    <Card>
      <CardContent className="space-y-3 p-4">
        <div className="flex flex-wrap items-center gap-2">
          <Input
            value={keyword}
            onChange={(event) => {
              setKeyword(event.target.value);
              setPage(1);
            }}
            placeholder="搜索账号、设备、错误码、交易号、网络或 IP"
            className="h-8 w-72"
          />
          <Select
            value={outcome ?? "all"}
            onValueChange={(value) => {
              setOutcome(value === "all" ? undefined : (value as AdOutcome));
              setPage(1);
            }}
          >
            <SelectTrigger className="h-8 w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部结局</SelectItem>
              {OUTCOME_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {query.isLoading ? (
          <div className="space-y-2">
            {[0, 1, 2].map((index) => (
              <Skeleton key={index} className="h-10 w-full" />
            ))}
          </div>
        ) : (
          <AdEventTable appKey={appKey} items={items} emptyText={keyword || outcome ? "暂无匹配记录" : "暂无广告记录"} />
        )}
        <AdPolicyPager
          total={total}
          page={page}
          totalPages={Math.max(1, query.data?.totalPages ?? 1)}
          onPage={setPage}
        />
      </CardContent>
    </Card>
  );
}

/** 广告事件表：一行一次尝试，点开看全部事实。用户详情里同样用它（不显示账号列）。 */
export function AdEventTable({
  appKey,
  items,
  showAccount = true,
  emptyText = "暂无广告记录"
}: {
  appKey: string;
  items: AdEvent[];
  showAccount?: boolean;
  emptyText?: string;
}) {
  const [open, setOpen] = useState<number | null>(null);
  if (items.length === 0) {
    return (
      <p className="rounded-xl border border-dashed px-4 py-8 text-center text-xs text-muted-foreground">{emptyText}</p>
    );
  }
  const columns = showAccount ? 7 : 6;
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead className="w-6" />
          {showAccount ? <TableHead>账号</TableHead> : null}
          <TableHead>形式 / 场景</TableHead>
          <TableHead>结局</TableHead>
          <TableHead>网络</TableHead>
          <TableHead>加载 / 展示</TableHead>
          <TableHead className="text-right">时间</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {items.map((item) => {
          const expanded = open === item.id;
          const reward = item.rewardStatus ? REWARD_STATUS[item.rewardStatus] : undefined;
          return (
            <Fragment key={item.id}>
              <TableRow className="cursor-pointer" onClick={() => setOpen(expanded ? null : item.id)}>
                <TableCell className="text-muted-foreground">
                  {expanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                </TableCell>
                {showAccount ? (
                  <TableCell className="text-xs">
                    {item.userId ? (
                      <Link
                        href={`/app-users/${encodeURIComponent(appKey)}/${item.userId}?tab=ad-policy`}
                        className="font-medium hover:underline"
                        onClick={(event) => event.stopPropagation()}
                      >
                        {item.account || `#${item.userId}`}
                      </Link>
                    ) : (
                      <span className="text-muted-foreground">未登录</span>
                    )}
                    {item.deviceId ? (
                      <p className="mt-0.5 max-w-40 truncate font-mono text-[11px] text-muted-foreground">{item.deviceId}</p>
                    ) : null}
                  </TableCell>
                ) : null}
                <TableCell className="text-xs">
                  {FORMAT_LABELS[item.format] ?? item.format}
                  <p className="font-mono text-[11px] text-muted-foreground">{item.scene || "—"}</p>
                </TableCell>
                <TableCell className="text-xs">
                  <span className="flex flex-wrap items-center gap-1">
                    <OutcomeBadge outcome={item.outcome} />
                    {item.rewarded ? (
                      <Badge variant="info" size="sm">
                        得到奖励
                      </Badge>
                    ) : null}
                    {reward ? (
                      <Badge variant={reward.variant} size="sm">
                        {reward.label}
                      </Badge>
                    ) : null}
                  </span>
                  {item.errorCode || item.errorMessage ? (
                    <p className="mt-1 max-w-56 truncate text-[11px] text-muted-foreground" title={item.errorMessage}>
                      {[item.errorCode, item.errorMessage].filter(Boolean).join(" ")}
                    </p>
                  ) : null}
                </TableCell>
                <TableCell className="text-xs">
                  {item.networkName || item.networkId || "—"}
                  {item.ecpm > 0 ? (
                    <p className="text-[11px] tabular-nums text-muted-foreground">eCPM {formatYuan(item.ecpm / 100)}</p>
                  ) : null}
                </TableCell>
                <TableCell className="text-xs tabular-nums text-muted-foreground">
                  {item.cached ? "预加载" : formatDuration(item.loadMs)} / {formatDuration(item.showMs)}
                </TableCell>
                <TableCell className="text-right text-xs text-muted-foreground">{formatShortDateTime(item.occurredAt)}</TableCell>
              </TableRow>
              {expanded ? (
                <TableRow className="bg-muted/30 hover:bg-muted/30">
                  <TableCell colSpan={columns}>
                    <EventFacts item={item} />
                  </TableCell>
                </TableRow>
              ) : null}
            </Fragment>
          );
        })}
      </TableBody>
    </Table>
  );
}

function EventFacts({ item }: { item: AdEvent }) {
  const steps: Array<[string, boolean]> = [
    ["加载到", item.loaded],
    ["展示", item.shown],
    ["点击", item.clicked],
    ["正常播完", item.completed],
    ["跳过", item.skipped],
    ["得到奖励", item.rewarded]
  ];
  const facts: Array<[string, string | undefined]> = [
    ["事件 ID", item.eventId],
    ["广告位", item.placementId],
    ["网络广告位", item.networkPlacementId],
    ["失败阶段", item.failStage ? STAGE_LABELS[item.failStage] ?? item.failStage : undefined],
    ["交易号", item.transId],
    ["SDK 奖励校验", typeof item.rewardVerified === "boolean" ? (item.rewardVerified ? "通过" : "未通过") : undefined],
    ["未发放原因", item.rewardReason],
    ["到账时间", item.grantedAt ? formatDateTime(item.grantedAt) : undefined],
    ["eCPM 原值", item.ecpm > 0 ? `${item.ecpm} ${item.currency || ""}`.trim() : undefined],
    ["账号来源", item.bindSource ? BIND_LABELS[item.bindSource] : undefined],
    ["客户端", [item.platform, item.appVersion].filter(Boolean).join(" ") || undefined],
    ["设备", [item.deviceBrand, item.osVersion].filter(Boolean).join(" ") || undefined],
    ["IP", item.clientIp],
    ["发生 / 收到", `${formatDateTime(item.occurredAt)} / ${formatDateTime(item.createdAt)}`]
  ];
  return (
    <div className="space-y-2 py-1">
      <div className="flex flex-wrap gap-1.5">
        {steps.map(([label, done]) => (
          <Badge key={label} variant={done ? "success" : "outline"} size="sm" className={done ? undefined : "opacity-50"}>
            {label}
          </Badge>
        ))}
      </div>
      <dl className="grid gap-x-6 gap-y-1 text-[11px] sm:grid-cols-2 lg:grid-cols-3">
        {facts
          .filter(([, value]) => value)
          .map(([label, value]) => (
            <div key={label} className="flex min-w-0 gap-2">
              <dt className="shrink-0 text-muted-foreground">{label}</dt>
              <dd className="truncate font-mono" title={value}>
                {value}
              </dd>
            </div>
          ))}
      </dl>
    </div>
  );
}
