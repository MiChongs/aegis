"use client";

import { useState } from "react";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import type { ReleaseClientBucket, ReleaseClientStats } from "@/lib/api/types";
import { useReleaseClientStatsQuery } from "@/lib/release-hooks";
import { cn } from "@/lib/utils";
import { displayName } from "./release-audience";
import { ShareList } from "./release-charts";
import { Blank, Block, DATA_FONT, errorText, formatNumber, percent, platformLabel, RELEASE_PLATFORMS, Segmented } from "./release-shared";

type GroupKey = "versions" | "systems" | "brands" | "regions" | "locales" | "platforms";

const GROUPS: Array<{ key: GroupKey; title: string; label: (row: ReleaseClientBucket) => string }> = [
  { key: "versions", title: "版本", label: (row) => row.label || row.value },
  { key: "systems", title: "系统", label: (row) => row.label || row.value },
  { key: "brands", title: "品牌", label: (row) => row.label || row.value },
  { key: "regions", title: "地区", label: (row) => displayName("region", row.value) },
  { key: "locales", title: "语言", label: (row) => displayName("language", row.value) },
  { key: "platforms", title: "平台", label: (row) => platformLabel(row.value) }
];

/** 近期活跃客户端的分布：发版前先看清楚用户都在什么版本、什么系统上 */
export function ReleaseClients({ appKey }: { appKey: string }) {
  const [platform, setPlatform] = useState("all");
  const [days, setDays] = useState(30);
  const query = useReleaseClientStatsQuery(appKey, { platform, days });
  const data = query.data;
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <div className="mr-auto flex items-baseline gap-6">
          <Figure label="活跃客户端" value={data ? formatNumber(data.total) : "—"} />
          <Figure label="已登录" value={data ? percent(data.signedIn, data.total) : "—"} />
        </div>
        <Select value={platform} onValueChange={setPlatform}>
          <SelectTrigger className="w-32" aria-label="平台">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部平台</SelectItem>
            {RELEASE_PLATFORMS.filter((item) => item.value !== "all").map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Segmented label="时间范围" value={days} onChange={setDays} options={[7, 30, 90].map((value) => ({ value, label: `${value} 天` }))} />
      </div>
      {query.isPending ? (
        <Skeleton className="h-96 rounded-xl" />
      ) : !data ? (
        <Blank>{errorText(query.error, "加载失败")}</Blank>
      ) : data.total === 0 ? (
        <div className="rounded-xl border bg-card">
          <Blank>暂无活跃客户端</Blank>
        </div>
      ) : (
        <div className={cn("grid items-start gap-4 md:grid-cols-2 2xl:grid-cols-3", query.isPlaceholderData && "opacity-60")}>
          {GROUPS.map((group) => (
            <Group key={group.key} group={group} data={data} />
          ))}
        </div>
      )}
    </div>
  );
}

function Group({ group, data }: { group: (typeof GROUPS)[number]; data: ReleaseClientStats }) {
  const rows = (data[group.key] ?? []).slice(0, 10).map((row) => ({ key: row.value || "unknown", label: row.value ? group.label(row) : "未知", count: row.count }));
  return <Block title={group.title}>{rows.length ? <ShareList rows={rows} total={data.total} /> : <Blank>暂无数据</Blank>}</Block>;
}

function Figure({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className={cn("text-2xl font-semibold tracking-tight", DATA_FONT)}>{value}</div>
    </div>
  );
}
