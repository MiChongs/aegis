"use client";

import { useMemo } from "react";
import { parseAsInteger, parseAsStringLiteral, useQueryStates } from "nuqs";
import {
  Activity,
  ArrowRightLeft,
  CircleCheck,
  CircleX,
  Gauge,
  Layers,
  Settings2,
  Timer,
  TriangleAlert,
  Truck,
  type LucideIcon
} from "lucide-react";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { StorageEvent, StorageEventLevel } from "@/lib/api/storage-center";
import { formatDate, formatDateTime, formatRelative } from "@/lib/datetime";
import { useStorageCatalog, useStorageEventsQuery } from "@/lib/storage-center-hooks";
import { cn } from "@/lib/utils";
import { InlineEmpty, SourceSelect, StorageCard, StorageEmpty, errorText } from "./storage-kit";

const KIND_META: Record<string, { label: string; icon: LucideIcon }> = {
  failover: { label: "切换", icon: ArrowRightLeft },
  backoff: { label: "退避", icon: Timer },
  recovered: { label: "恢复", icon: CircleCheck },
  near_full: { label: "将满", icon: Gauge },
  full: { label: "已满", icon: Gauge },
  exhausted: { label: "不可写", icon: CircleX },
  migration: { label: "迁移", icon: Truck },
  config: { label: "配置", icon: Settings2 }
};

const LEVEL_TONE: Record<StorageEventLevel, string> = {
  info: "bg-sky-500/12 text-sky-600 dark:text-sky-400",
  warn: "bg-amber-500/12 text-amber-600 dark:text-amber-400",
  error: "bg-red-500/12 text-red-600 dark:text-red-400"
};

const LEVELS = ["all", "error", "warn", "info"] as const;
const FILTERS = {
  level: parseAsStringLiteral(LEVELS).withDefault("all"),
  pool: parseAsInteger,
  source: parseAsInteger
};

/** 事件时间线，按天分组。`compact` 用在概览里，不分组。 */
export function StorageEventList({ events, compact }: { events: StorageEvent[]; compact?: boolean }) {
  const groups = useMemo(() => {
    if (compact) return [["", events]] as Array<[string, StorageEvent[]]>;
    const map = new Map<string, StorageEvent[]>();
    for (const event of events) {
      const day = formatDate(event.createdAt);
      const items = map.get(day);
      if (items) items.push(event);
      else map.set(day, [event]);
    }
    return [...map.entries()];
  }, [events, compact]);

  if (events.length === 0) return <InlineEmpty>暂无事件</InlineEmpty>;

  return (
    <div className="space-y-6">
      {groups.map(([day, items]) => (
        <section key={day || "all"}>
          {day ? <h4 className="mb-3 text-xs font-medium text-muted-foreground tabular-nums">{day}</h4> : null}
          <ol>
            {items.map((event, index) => (
              <EventRow key={event.id} event={event} last={index === items.length - 1} compact={compact} />
            ))}
          </ol>
        </section>
      ))}
    </div>
  );
}

function EventRow({ event, last, compact }: { event: StorageEvent; last: boolean; compact?: boolean }) {
  const meta = KIND_META[event.kind] ?? { label: event.kind, icon: TriangleAlert };
  const Icon = meta.icon;
  const error = typeof event.detail?.error === "string" ? event.detail.error : "";
  return (
    <li className="relative flex gap-3 pb-4 last:pb-0">
      {!last ? <span aria-hidden className="absolute top-8 bottom-1 left-[13px] w-px bg-border" /> : null}
      <span className={cn("grid size-7 shrink-0 place-items-center rounded-full", LEVEL_TONE[event.level] ?? LEVEL_TONE.info)}>
        <Icon className="size-3.5" />
      </span>
      <div className="min-w-0 flex-1 pt-1">
        <div className="flex items-start gap-3">
          <p className={cn("min-w-0 flex-1 text-sm break-words", compact && "line-clamp-2")}>{event.message}</p>
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="shrink-0 text-[11px] leading-5 text-muted-foreground tabular-nums">{formatRelative(event.createdAt)}</span>
            </TooltipTrigger>
            <TooltipContent>{formatDateTime(event.createdAt)}</TooltipContent>
          </Tooltip>
        </div>
        {!compact ? (
          <div className="mt-1 flex flex-wrap items-center gap-1.5">
            <Badge variant="secondary" size="sm">
              {meta.label}
            </Badge>
            {event.poolName ? (
              <Badge variant="outline" size="sm" className="gap-1">
                <Layers className="size-3" />
                {event.poolName}
              </Badge>
            ) : null}
            {event.configName ? (
              <Badge variant="outline" size="sm">
                {event.configName}
              </Badge>
            ) : null}
          </div>
        ) : null}
        {error && !compact ? (
          <div className="mt-1.5 rounded-lg bg-muted/60 px-2.5 py-1.5 font-mono text-[11px] break-all text-muted-foreground">{error}</div>
        ) : null}
      </div>
    </li>
  );
}

export function StorageEventsPanel() {
  const { pools } = useStorageCatalog();
  const [filters, setFilters] = useQueryStates(FILTERS, { history: "replace", clearOnDefault: true });
  const query = useStorageEventsQuery({
    level: filters.level === "all" ? undefined : filters.level,
    poolId: filters.pool ?? undefined,
    configId: filters.source ?? undefined,
    limit: 200
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          ariaLabel="级别"
          value={filters.level}
          onChange={(level) => setFilters({ level })}
          options={[
            { value: "all", label: "全部" },
            { value: "error", label: "错误" },
            { value: "warn", label: "警告" },
            { value: "info", label: "信息" }
          ]}
        />
        {pools.length > 0 ? (
          <Select
            value={filters.pool === null ? "all" : String(filters.pool)}
            onValueChange={(value) => setFilters({ pool: value === "all" ? null : Number(value) })}
          >
            <SelectTrigger size="sm" className="w-40 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部存储池</SelectItem>
              {pools.map((pool) => (
                <SelectItem key={pool.id} value={String(pool.id)}>
                  {pool.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        <SourceSelect all="全部存储源" value={filters.source} onChange={(source) => setFilters({ source })} />
      </div>
      {query.isLoading ? (
        <StorageCard>
          <div className="space-y-3">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-12 rounded-xl" />
            ))}
          </div>
        </StorageCard>
      ) : !query.data ? (
        <StorageEmpty icon={TriangleAlert} title={errorText(query.error, "加载失败")} />
      ) : query.data.length === 0 ? (
        <StorageEmpty icon={Activity} title="暂无事件" />
      ) : (
        <StorageCard bodyClassName="p-5">
          <StorageEventList events={query.data} />
        </StorageCard>
      )}
    </div>
  );
}
