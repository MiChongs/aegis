"use client";

import { useMemo } from "react";
import NumberFlow from "@number-flow/react";
import { motion, useReducedMotion } from "motion/react";
import {
  Activity,
  ArrowRight,
  ChevronRight,
  Database,
  FileText,
  Plus,
  Route,
  Trash2,
  TriangleAlert,
  Truck,
  type LucideIcon
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatRelative } from "@/lib/datetime";
import {
  useStorageCatalog,
  useStorageEventsQuery,
  useStorageUsageQuery
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { StorageEventList } from "./storage-events-panel";
import { InlineEmpty, SWATCH, SourceLabel, StorageCard, StorageEmpty, colorShares, errorText, swatchStyle, type ColoredShare } from "./storage-kit";
import { migrationProgress } from "./storage-migrations-panel";
import { StateBadge, StorageBrandBadge, formatSize, providerMeta, sizeParts } from "./storage-shared";
import type { StorageNavigate } from "./storage-shell";
import { StorageTopology } from "./storage-topology";

/** 概览：占用多少、写到哪里、哪里有问题。 */
export function StorageOverviewPanel({ onNavigate }: { onNavigate: StorageNavigate }) {
  const { isPlatform, can } = useStorageScope();
  const { overview, loading, error, providers, sources, shared, overviews, nameOf } = useStorageCatalog();
  // 应用的文件大多写在平台存储源里，按存储源的分布只有用量接口答得出来
  const usage = useStorageUsageQuery().data;
  const events = useStorageEventsQuery({ limit: 8 });

  const shares = useMemo(() => {
    // 没有用量权限或没有分布数据时，按存储源自己的用量算
    if (usage?.configs.length) return colorShares(usage.configs.map((item) => ({ ...item, name: item.name || nameOf(item.id) })));
    return colorShares(
      overviews.map((item) => ({
        id: item.config.id,
        name: item.config.config_name,
        size: item.usage?.usedBytes ?? 0,
        count: item.usage?.objects ?? 0
      }))
    );
  }, [usage, overviews, nameOf]);

  if (loading) return <OverviewSkeleton />;
  if (!overview) return <StorageEmpty icon={TriangleAlert} title={errorText(error, "加载失败")} />;

  const files = overview.files;
  const used = files ? files.totalSize : overview.totals.usedBytes;
  const objects = files ? files.totalFiles : overview.totals.objects;
  const running = overview.migrations.filter((item) => ["pending", "running", "paused"].includes(item.status));
  const problems = overviews.filter((item) => ["backoff", "degraded", "full", "near_full"].includes(item.state));
  const empty = sources.length === 0 && shared.length === 0;

  if (empty) {
    return (
      <StorageEmpty
        icon={Database}
        title="暂无存储源"
        action={
          can("config.write") ? (
            <Button size="sm" onClick={() => onNavigate("sources")}>
              <Plus className="size-3.5" />
              添加存储源
            </Button>
          ) : null
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <CapacityCard used={used} capacity={files ? 0 : overview.totals.capacityBytes} shares={shares} onNavigate={onNavigate} canBrowse={can("file.read")} />
        <div className="grid grid-cols-2 gap-3">
          <Kpi
            icon={Database}
            label={isPlatform ? "存储源" : "自有存储源"}
            value={overview.totals.configs}
            hint={isPlatform ? `${overview.pools?.length ?? 0} 个存储池` : `${shared.length} 个平台存储可用`}
            onClick={() => onNavigate("sources")}
          />
          <Kpi
            icon={FileText}
            label="文件"
            value={objects}
            hint={files ? `${files.activeFiles.toLocaleString()} 个活跃` : undefined}
            onClick={can("file.read") ? () => onNavigate("files") : undefined}
          />
          <Kpi
            icon={TriangleAlert}
            label="异常存储源"
            value={overview.totals.unhealthy}
            tone={overview.totals.unhealthy > 0 ? "danger" : undefined}
            hint={`${overview.totals.healthy} 个正常`}
            onClick={() => onNavigate("events")}
          />
          {files ? (
            <Kpi
              icon={Trash2}
              label="回收站"
              value={files.deletedFiles}
              hint={formatSize(files.deletedSize)}
              onClick={can("file.read") ? () => onNavigate("files", { status: "deleted" }) : undefined}
            />
          ) : (
            <Kpi
              icon={Truck}
              label="进行中的迁移"
              value={running.length}
              onClick={can("migration.read") ? () => onNavigate("migrations") : undefined}
            />
          )}
        </div>
      </div>

      <StorageCard title="写入路径" icon={Route} bodyClassName="border-t p-0">
        <StorageTopology
          overview={overview}
          providers={providers}
          isPlatform={isPlatform}
          onSource={() => onNavigate("sources")}
          onPool={can("pool.read") ? () => onNavigate("pools") : undefined}
        />
      </StorageCard>

      <div className="grid gap-4 xl:grid-cols-2">
        <div className="space-y-4">
          <StorageCard title="需要处理" icon={TriangleAlert}>
            {problems.length === 0 ? (
              <InlineEmpty>全部正常</InlineEmpty>
            ) : (
              <ul className="-mx-2 space-y-0.5">
                {problems.map((item) => (
                  <li key={item.config.id}>
                    <button
                      type="button"
                      onClick={() => onNavigate("sources", { q: item.config.config_name })}
                      className="flex w-full items-center gap-3 rounded-xl px-2 py-2 text-left transition-colors hover:bg-muted/60"
                    >
                      <StorageBrandBadge meta={providerMeta(providers, item.config.provider)} provider={item.config.provider} size="sm" />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-sm font-medium">{item.config.config_name}</span>
                        <span className="block truncate text-[11px] text-muted-foreground">
                          {item.health?.backoffUntil && item.state === "backoff" ? `${formatRelative(item.health.backoffUntil)}重试` : null}
                          {item.state === "degraded" ? (item.health?.lastError ?? `连续失败 ${item.health?.consecutiveFailures ?? 0} 次`) : null}
                          {item.state === "full" || item.state === "near_full"
                            ? `${formatSize(item.usage?.usedBytes ?? 0)} / ${formatSize(item.capacityBytes)}`
                            : null}
                        </span>
                      </span>
                      <StateBadge state={item.state} />
                      <ChevronRight className="size-4 text-muted-foreground" />
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </StorageCard>

          {running.length > 0 ? (
            <StorageCard
              title="进行中的迁移"
              icon={Truck}
              aside={can("migration.read") ? <MoreButton onClick={() => onNavigate("migrations")} /> : null}
            >
              <ul className="space-y-4">
                {running.map((item) => {
                  const progress = migrationProgress(item);
                  return (
                    <li key={item.id} className="space-y-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <SourceLabel id={item.sourceConfigId} name={item.sourceName} />
                        <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                        <SourceLabel id={item.targetConfigId} name={item.targetName} />
                        <span className="ml-auto text-xs font-medium tabular-nums">{Math.floor(progress.percent)}%</span>
                      </div>
                      <Progress value={progress.percent} className="h-1.5" />
                    </li>
                  );
                })}
              </ul>
            </StorageCard>
          ) : null}
        </div>

        <StorageCard title="最近事件" icon={Activity} aside={<MoreButton onClick={() => onNavigate("events")} />}>
          {events.isLoading ? <Skeleton className="h-40 rounded-xl" /> : <StorageEventList events={events.data ?? []} compact />}
        </StorageCard>
      </div>
    </div>
  );
}

function MoreButton({ onClick }: { onClick: () => void }) {
  return (
    <Button size="xs" variant="ghost" className="text-muted-foreground" onClick={onClick}>
      全部
      <ChevronRight />
    </Button>
  );
}

function CapacityCard({
  used,
  capacity,
  shares,
  canBrowse,
  onNavigate
}: {
  used: number;
  capacity: number;
  shares: ColoredShare[];
  canBrowse: boolean;
  onNavigate: StorageNavigate;
}) {
  const reduced = useReducedMotion();
  const total = shares.reduce((sum, item) => sum + item.size, 0);
  const { value, unit } = sizeParts(used);
  return (
    <StorageCard bodyClassName="flex flex-col gap-5 p-5">
      <div className="flex items-end justify-between gap-4">
        <div>
          <div className="text-xs text-muted-foreground">已用空间</div>
          <div className="mt-1 flex items-baseline gap-1.5">
            <NumberFlow value={value} format={{ maximumFractionDigits: 1 }} className="text-4xl leading-none font-semibold tracking-tight" />
            <span className="text-lg font-medium text-muted-foreground">{unit}</span>
          </div>
        </div>
        {capacity > 0 ? (
          <div className="text-right text-xs text-muted-foreground tabular-nums">
            <div>容量 {formatSize(capacity)}</div>
            <div>{((used / capacity) * 100).toFixed(1)}%</div>
          </div>
        ) : null}
      </div>

      {/* 分段之间留 2px，相邻两色不直接相接 */}
      <div className="flex h-3 gap-0.5 overflow-hidden rounded-full bg-muted">
        {total > 0
          ? shares
              .filter((item) => item.size > 0)
              .map((item) => (
                <Tooltip key={item.id}>
                  <TooltipTrigger asChild>
                    <motion.div
                      className={cn("h-full min-w-1", SWATCH)}
                      style={swatchStyle(item.color)}
                      initial={reduced ? false : { flexGrow: 0 }}
                      animate={{ flexGrow: item.size / total }}
                      transition={{ duration: 0.5, ease: "easeOut" }}
                    />
                  </TooltipTrigger>
                  <TooltipContent>
                    {item.name} {formatSize(item.size)}
                  </TooltipContent>
                </Tooltip>
              ))
          : null}
      </div>

      {shares.length === 0 ? (
        <InlineEmpty className="py-4">暂无文件</InlineEmpty>
      ) : (
        <ul className="grid gap-x-6 gap-y-1 sm:grid-cols-2">
          {shares.map((item) => {
            const content = (
              <>
                <span className={cn("size-2.5 shrink-0 rounded-[3px]", SWATCH)} style={swatchStyle(item.color)} />
                <span className="min-w-0 flex-1 truncate text-left text-sm">{item.name}</span>
                <span className="text-sm font-medium tabular-nums">{formatSize(item.size)}</span>
                <span className="w-11 text-right text-xs text-muted-foreground tabular-nums">
                  {total > 0 ? `${((item.size / total) * 100).toFixed(1)}%` : "0%"}
                </span>
              </>
            );
            return (
              <li key={item.id}>
                {canBrowse && !item.other ? (
                  <button
                    type="button"
                    onClick={() => onNavigate("files", { source: item.id })}
                    className="-mx-2 flex w-[calc(100%+1rem)] items-center gap-2.5 rounded-lg px-2 py-1.5 transition-colors hover:bg-muted/60"
                  >
                    {content}
                  </button>
                ) : (
                  <div className="flex items-center gap-2.5 py-1.5">{content}</div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </StorageCard>
  );
}

function Kpi({
  icon: Icon,
  label,
  value,
  hint,
  tone,
  onClick
}: {
  icon: LucideIcon;
  label: string;
  value: number;
  hint?: string;
  tone?: "danger";
  onClick?: () => void;
}) {
  const Comp = onClick ? "button" : "div";
  return (
    <Comp
      type={onClick ? "button" : undefined}
      onClick={onClick}
      className={cn(
        "group flex min-w-0 flex-col justify-between gap-3 rounded-2xl border bg-card p-4 text-left transition-colors",
        onClick && "hover:border-foreground/20",
        tone === "danger" && "border-red-500/40"
      )}
    >
      <span className="flex items-center gap-2 text-xs text-muted-foreground">
        <Icon className={cn("size-3.5", tone === "danger" && "text-red-500")} />
        {label}
        {onClick ? <ChevronRight className="ml-auto size-3.5 opacity-0 transition-opacity group-hover:opacity-100" /> : null}
      </span>
      <span>
        <NumberFlow value={value} className={cn("text-2xl leading-none font-semibold tracking-tight", tone === "danger" && "text-red-600 dark:text-red-400")} />
        <span className="mt-1 block h-4 truncate text-[11px] text-muted-foreground tabular-nums">{hint}</span>
      </span>
    </Comp>
  );
}

function OverviewSkeleton() {
  return (
    <div className="space-y-4">
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <Skeleton className="h-60 rounded-2xl" />
        <div className="grid grid-cols-2 gap-3">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className="h-28 rounded-2xl" />
          ))}
        </div>
      </div>
      <Skeleton className="h-72 rounded-2xl" />
    </div>
  );
}
