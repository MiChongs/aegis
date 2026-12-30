"use client";

import { useState, type ReactNode } from "react";
import { ArrowLeft, Copy, Download, MoreHorizontal, Pencil } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { RichContent } from "@/components/ui/rich-editor";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { Release, ReleaseInstallIssue } from "@/lib/api/types";
import { formatDateTimeMinute } from "@/lib/datetime";
import { useReleaseAudiencesQuery, useReleaseDetailQuery, useReleaseRuleCatalogQuery, useReleaseStatsQuery } from "@/lib/release-hooks";
import { cn } from "@/lib/utils";
import { availableActions, RELEASE_ACTIONS, useReleaseActions, type ReleaseActionKind } from "./release-actions";
import { displayName } from "./release-audience";
import { ChannelTag } from "./release-board";
import { DimensionBars, FunnelSteps, FunnelTrend } from "./release-charts";
import { ReachView, ReleaseChecklistView } from "./release-checklist";
import { ReleaseHistory } from "./release-history";
import { RolloutRail } from "./release-rollout";
import { describeRule, isEmptyRule } from "./release-rule-builder";
import {
  Blank,
  Block,
  DATA_FONT,
  errorText,
  failureRate,
  FieldRow,
  formatBytes,
  formatNumber,
  platformLabel,
  RELEASE_PERMISSIONS,
  ReleaseStatusBadge,
  Segmented,
  updateTypeLabel,
  visibilityLabel
} from "./release-shared";
import { RELEASE_VIEWS, type ReleaseState, type SetReleaseState } from "./release-state";
import { TOOL_CHANGE_TYPES } from "./release-tool-changes";

type Props = { appKey: string; releaseId: number; can: (permission: string) => boolean; state: ReleaseState; setState: SetReleaseState };

export function ReleaseWorkspace({ appKey, releaseId, can, state, setState }: Props) {
  const query = useReleaseDetailQuery(appKey, releaseId);
  const back = () => void setState({ id: null, view: null });
  const actions = useReleaseActions(appKey, {
    onDuplicated: (created) => void setState({ id: created.id, view: null, edit: String(created.id) }),
    onDeleted: back
  });
  const release = query.data;
  if (!release) {
    return (
      <div className="space-y-4">
        <BackButton onClick={back} />
        {query.isError ? (
          <Blank>{errorText(query.error, "加载失败")}</Blank>
        ) : (
          <>
            <Skeleton className="h-40 rounded-xl" />
            <Skeleton className="h-96 rounded-xl" />
          </>
        )}
      </div>
    );
  }
  const available = availableActions(release, can);
  const lead: ReleaseActionKind | undefined = (["publish", "resume", "advance"] as const).find((kind) => available.includes(kind));
  const rest = available.filter((kind) => kind !== lead && kind !== "rollout");

  return (
    <div className="space-y-4">
      <BackButton onClick={back} />
      <section className="overflow-hidden rounded-xl border bg-card">
        <div className="flex flex-wrap items-start gap-4 p-5">
          <div className="min-w-0 basis-full space-y-2 sm:flex-1 sm:basis-0">
            <div className="flex flex-wrap items-center gap-3">
              <h2 className={cn("text-3xl font-semibold tracking-tight", DATA_FONT)}>{release.version}</h2>
              <ReleaseStatusBadge release={release} />
            </div>
            {release.title ? <p className="text-sm">{release.title}</p> : null}
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
              <span className={DATA_FONT}>{release.versionCode}</span>
              <span>{platformLabel(release.platform)}</span>
              <ChannelTag release={release} />
              <span>{updateTypeLabel(release.updateType)}</span>
              <span>{visibilityLabel(release.visibility)}</span>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {can(RELEASE_PERMISSIONS.write) ? (
              <Button size="sm" variant="outline" onClick={() => void setState({ edit: String(release.id) })}>
                <Pencil className="size-3.5" />
                编辑
              </Button>
            ) : null}
            {lead ? <ActionButton kind={lead} onClick={() => actions.run(lead, release)} /> : null}
            {rest.length ? (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button size="icon" variant="outline" className="size-8" aria-label="更多操作">
                    <MoreHorizontal className="size-4" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-40">
                  {rest.map((kind) => {
                    const Icon = RELEASE_ACTIONS[kind].icon;
                    return (
                      <DropdownMenuItem key={kind} variant={RELEASE_ACTIONS[kind].danger ? "destructive" : "default"} onSelect={() => actions.run(kind, release)}>
                        <Icon className="size-4" />
                        {RELEASE_ACTIONS[kind].label}
                      </DropdownMenuItem>
                    );
                  })}
                </DropdownMenuContent>
              </DropdownMenu>
            ) : null}
          </div>
        </div>
        <div className="border-t px-5 py-4">
          <div className="mb-3 flex min-h-8 items-center justify-between gap-3">
            <span className="text-sm font-medium">{release.rolloutPlan?.enabled ? "自动放量" : "灰度比例"}</span>
            {available.includes("rollout") ? (
              <Button size="sm" variant="ghost" className="h-8" onClick={() => actions.run("rollout", release)}>
                <RELEASE_ACTIONS.rollout.icon className="size-3.5" />
                调整
              </Button>
            ) : null}
          </div>
          <RolloutRail release={release} />
          {release.statusReason ? <p className="mt-3 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">{release.statusReason}</p> : null}
        </div>
      </section>

      <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Tabs value={state.view} onValueChange={(view) => void setState({ view: view as ReleaseState["view"] })} className="min-w-0 gap-4">
          <div className="overflow-x-auto">
            <TabsList>
              {RELEASE_VIEWS.map((view) => (
                <TabsTrigger key={view.value} value={view.value} className="px-3">
                  {view.label}
                </TabsTrigger>
              ))}
            </TabsList>
          </div>
          <TabsContent value="analytics">
            <Analytics appKey={appKey} releaseId={release.id} />
          </TabsContent>
          <TabsContent value="audience">
            <AudiencePanel appKey={appKey} release={release} />
          </TabsContent>
          <TabsContent value="packages">
            <Packages release={release} />
          </TabsContent>
          <TabsContent value="notes">
            <Notes release={release} />
          </TabsContent>
          <TabsContent value="history">
            <Block title="操作历史">
              <ReleaseHistory appKey={appKey} releaseId={release.id} />
            </Block>
          </TabsContent>
        </Tabs>
        <aside className="grid gap-4 md:grid-cols-2 xl:grid-cols-1">
          <Block title="发布检查">
            <ReleaseChecklistView appKey={appKey} releaseId={release.id} />
          </Block>
          <Block title="信息">
            <FieldRow label={release.effectiveStatus === "scheduled" ? "预约发布" : "发布时间"}>{formatDateTimeMinute(release.effectiveStatus === "scheduled" ? release.publishAt : release.publishedAt)}</FieldRow>
            <FieldRow label="创建时间">{formatDateTimeMinute(release.createdAt)}</FieldRow>
            <FieldRow label="最近更新">{formatDateTimeMinute(release.updatedAt)}</FieldRow>
            <FieldRow label="最低系统">{release.minOsVersion || "不限"}</FieldRow>
            <FieldRow label="最低支持版本">
              <span className={release.minSupportedCode ? DATA_FONT : undefined}>{release.minSupportedCode || "不限"}</span>
            </FieldRow>
            <FieldRow label="累计下载">
              <span className={DATA_FONT}>{formatNumber(release.downloadCount)}</span>
            </FieldRow>
          </Block>
        </aside>
      </div>
      {actions.dialogs}
    </div>
  );
}

export function BackButton({ onClick, label = "全部版本" }: { onClick: () => void; label?: string }) {
  return (
    <Button size="sm" variant="ghost" className="-ml-2 h-8 text-muted-foreground" onClick={onClick}>
      <ArrowLeft className="size-4" />
      {label}
    </Button>
  );
}

function ActionButton({ kind, onClick }: { kind: ReleaseActionKind; onClick: () => void }) {
  const Icon = RELEASE_ACTIONS[kind].icon;
  return (
    <Button size="sm" onClick={onClick}>
      <Icon className="size-3.5" />
      {RELEASE_ACTIONS[kind].label}
    </Button>
  );
}

const DIMENSIONS = [
  { key: "source", label: "来源版本" },
  { key: "os", label: "系统" },
  { key: "brand", label: "品牌" },
  { key: "region", label: "地区" }
];

function Analytics({ appKey, releaseId }: { appKey: string; releaseId: number }) {
  const [days, setDays] = useState(14);
  const [dimension, setDimension] = useState("source");
  const query = useReleaseStatsQuery(appKey, releaseId, days);
  const stats = query.data;
  if (query.isPending) return <Skeleton className="h-96 rounded-xl" />;
  if (!stats) return <Blank>{errorText(query.error, "加载失败")}</Blank>;
  const rows = (stats.dimensions?.[dimension] ?? []).filter((row) => row.installed + row.failed > 0).slice(0, 10);
  const label = (value: string) => (!value ? "未知" : dimension === "region" ? displayName("region", value) : dimension === "source" && value === "0" ? "首次安装" : value);
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <span className="text-sm text-muted-foreground">
          失败率 <span className={cn("text-foreground", DATA_FONT)}>{failureRate(stats.window)?.toFixed(1).concat("%") ?? "—"}</span>
        </span>
        <Segmented label="时间范围" value={days} onChange={setDays} options={[7, 14, 30, 90].map((value) => ({ value, label: `${value} 天` }))} />
      </div>
      <FunnelSteps funnel={stats.window} />
      <Block title="趋势">
        <FunnelTrend daily={stats.daily} height={260} />
      </Block>
      <Block
        title="安装结果"
        action={
          <Segmented label="维度" value={dimension} onChange={setDimension} options={DIMENSIONS.map((item) => ({ value: item.key, label: item.label }))} />
        }
      >
        {rows.length ? <DimensionBars rows={rows.map((row) => ({ ...row, label: label(row.value) }))} /> : <Blank>暂无数据</Blank>}
      </Block>
      <Block title="安装问题" bodyClassName="p-0">
        {stats.issues?.length ? <Issues items={stats.issues} /> : <Blank>暂无安装问题</Blank>}
      </Block>
    </div>
  );
}

const METHODS: Record<string, string> = { session: "应用内安装", system: "系统安装器", chooser: "选择安装器", download: "下载" };

function Issues({ items }: { items: ReleaseInstallIssue[] }) {
  return (
    <ul className="divide-y">
      {items.slice(0, 20).map((item, index) => (
        <li key={index} className="flex items-start gap-3 px-4 py-3 text-sm">
          <Badge variant={item.event === "failed" ? "danger" : "warning"}>{item.event === "failed" ? "失败" : "异常"}</Badge>
          <div className="min-w-0 flex-1">
            <div className="break-words">{item.message || `状态码 ${item.status}`}</div>
            <div className="mt-0.5 flex flex-wrap gap-x-3 text-xs text-muted-foreground">
              <span>{METHODS[item.method] ?? item.method}</span>
              {item.stage ? <span>{item.stage}</span> : null}
              {item.brand ? <span>{item.brand}</span> : null}
              {item.sdk ? <span>API {item.sdk}</span> : null}
            </div>
          </div>
          <span className={cn("shrink-0", DATA_FONT)}>{formatNumber(item.count)}</span>
        </li>
      ))}
    </ul>
  );
}

function range(min?: string | number, max?: string | number) {
  if (min && max) return `${min} 至 ${max}`;
  if (min) return `${min} 及以上`;
  return max ? `${max} 及以下` : "";
}

function AudiencePanel({ appKey, release }: { appKey: string; release: Release }) {
  const catalog = useReleaseRuleCatalogQuery(appKey);
  const audiences = useReleaseAudiencesQuery(appKey);
  const t = release.targeting ?? {};
  const names = (ids?: number[]) => (ids ?? []).map((id) => audiences.data?.find((item) => item.id === id)?.name ?? `#${id}`).join("、");
  const conditions: Array<[string, ReactNode]> = [
    ["人群", names(t.audienceIds)],
    ["排除人群", names(t.excludeAudienceIds)],
    ["地区", (t.regions ?? []).map((code) => displayName("region", code)).join("、")],
    ["语言", (t.locales ?? []).map((code) => displayName("language", code)).join("、")],
    ["品牌", (t.brands ?? []).join("、")],
    ["机型", (t.deviceModels ?? []).join("、")],
    ["架构", (t.abis ?? []).join("、")],
    ["系统 API", range(t.minOsVersion, t.maxOsVersion)],
    ["系统版本", range(t.minOsVersionName, t.maxOsVersionName)],
    ["来源版本", range(t.minSourceVersionCode, t.maxSourceVersionCode)],
    ["规则", t.rule && !isEmptyRule(t.rule) ? describeRule(t.rule, catalog.data) : ""],
    ["内测名单", count(t.testerUserIds, t.testerDeviceIds)],
    ["排除名单", count(t.excludeUserIds, t.excludeDeviceIds)]
  ];
  const shown = conditions.filter(([, value]) => value);
  return (
    <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_18rem]">
      <Block title="定向条件">
        {shown.length ? shown.map(([label, value]) => <FieldRow key={label} label={label}>{value}</FieldRow>) : <Blank>不限条件</Blank>}
      </Block>
      <Block title="受众预估">
        <ReachView
          appKey={appKey}
          input={{
            releaseId: release.id,
            platform: release.platform,
            versionCode: release.versionCode,
            visibility: release.visibility,
            channelId: release.channel?.id,
            targeting: t,
            rolloutBps: release.rolloutBps
          }}
        />
      </Block>
    </div>
  );
}

function count(users?: number[], devices?: string[]) {
  return [users?.length ? `${users.length} 个用户` : "", devices?.length ? `${devices.length} 台设备` : ""].filter(Boolean).join("，");
}

function Packages({ release }: { release: Release }) {
  if (!release.assets.length) return <Block title="安装包"><Blank>暂无安装包</Blank></Block>;
  return (
    <div className="space-y-3">
      {release.assets.map((asset) => (
        <Block
          key={asset.id}
          title={
            <span className="flex items-center gap-2">
              <span className={DATA_FONT}>{asset.abi}</span>
              {asset.label ? <span className="font-normal text-muted-foreground">{asset.label}</span> : null}
            </span>
          }
          action={
            asset.downloadUrl ? (
              <Button asChild size="sm" variant="ghost" className="h-8">
                <a href={asset.downloadUrl} target="_blank" rel="noreferrer">
                  <Download className="size-3.5" />
                  下载
                </a>
              </Button>
            ) : null
          }
        >
          <div className="grid gap-x-8 md:grid-cols-2">
            <FieldRow label="大小">{formatBytes(asset.fileSize)}</FieldRow>
            <FieldRow label="下载次数">
              <span className={DATA_FONT}>{formatNumber(asset.downloadCount)}</span>
            </FieldRow>
            {asset.meta?.packageName ? <FieldRow label="包名"><span className={cn("break-all", DATA_FONT)}>{asset.meta.packageName}</span></FieldRow> : null}
            {asset.meta?.versionName ? <FieldRow label="包内版本"><span className={DATA_FONT}>{asset.meta.versionName}{asset.meta.versionCode ? ` (${asset.meta.versionCode})` : ""}</span></FieldRow> : null}
            {asset.meta?.minOsLabel ? <FieldRow label="最低系统">{asset.meta.minOsLabel}</FieldRow> : null}
            {asset.meta?.nativeAbis?.length ? <FieldRow label="原生架构"><span className={DATA_FONT}>{asset.meta.nativeAbis.join(", ")}</span></FieldRow> : null}
          </div>
          <Digest label="SHA-256" value={asset.sha256} />
          <Digest label="签名证书" value={asset.meta?.signerSha256} />
        </Block>
      ))}
    </div>
  );
}

function Digest({ label, value }: { label: string; value?: string }) {
  if (!value) return null;
  return (
    <div className="mt-2 flex items-center gap-3 rounded-lg bg-muted px-3 py-2 text-xs">
      <span className="shrink-0 text-muted-foreground">{label}</span>
      <span className={cn("min-w-0 flex-1 truncate", DATA_FONT)} title={value}>
        {value}
      </span>
      <Button
        size="icon"
        variant="ghost"
        className="size-6"
        aria-label={`复制${label}`}
        onClick={() => navigator.clipboard.writeText(value).then(() => toast.success("已复制"), () => toast.error("复制失败"))}
      >
        <Copy className="size-3" />
      </Button>
    </div>
  );
}

function Notes({ release }: { release: Release }) {
  return (
    <div className="space-y-4">
      <Block title="更新说明">{release.notes ? <RichContent html={release.notes} /> : <Blank>暂无更新说明</Blank>}</Block>
      {release.toolChanges.length ? (
        <Block title="工具变更" bodyClassName="p-0">
          <ul className="divide-y">
            {release.toolChanges.map((change) => (
              <li key={change.toolId} className="flex gap-3 px-4 py-3 text-sm">
                <Badge variant="outline">{TOOL_CHANGE_TYPES.find((type) => type.value === change.type)?.label ?? change.type}</Badge>
                <div className="min-w-0">
                  <div className="font-medium">{change.title || change.toolId}</div>
                  {(change.notes ?? []).map((note, index) => (
                    <p key={index} className="text-muted-foreground">
                      {note}
                    </p>
                  ))}
                </div>
              </li>
            ))}
          </ul>
        </Block>
      ) : null}
    </div>
  );
}
