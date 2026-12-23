"use client";

import { useMemo, useState } from "react";
import { ChevronLeft, ChevronRight, ListFilter, Loader2, LogOut, Search, X } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { CountryFlag } from "@/components/ui/country-flag";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatTime, relativeTime } from "@/components/users/detail/user-detail-shared";
import { ApiError } from "@/lib/api-client";
import type { AppSummary, OnlineUserItem } from "@/lib/api/types";
import { useRevokeOnlineUserSessionsMutation } from "@/lib/admin-hooks";
import { useLive, useLiveUsers } from "@/lib/online-live/hooks";
import type { LiveDimensionKey, LiveFilterKey, LiveGeo } from "@/lib/online-live/types";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { cn } from "@/lib/utils";
import { DIMENSION_TABS, FILTER_LABELS, Segmented, bucketLabel, formatCount } from "./live-shared";
import { pointKey, pointName } from "./online-map";
import type { OnlineState } from "./online-state";
import { OnlineUserSheet } from "./online-user-sheet";
import { OnlineIdentity, SourceBadge, connectionsOf, describeClient, displayName, locationOf } from "./online-user-shared";
import { ClientIcon, ConfirmActionDialog, durationSince } from "./session-shared";

const PAGE_SIZE = 20;
const SOURCE_OPTIONS = [
  { value: "all", label: "全部" },
  { value: "ws", label: "实时连接" },
  { value: "http", label: "接口活跃" }
] as const;

/** 在线用户：可跨应用查看，搜索与筛选在服务端进行，覆盖全部在线用户。 */
export function OnlineUsers({ state, apps }: { state: OnlineState; apps: AppSummary[] }) {
  const { app, page, filter, setFilter, setPage, clearFilter } = state;
  const query = useDebouncedValue(state.q.trim(), 350);
  const { list, loading, fetching, error, refresh } = useLiveUsers(app, page, PAGE_SIZE, query, filter);
  const geo = useLive((s) => (s.geo?.app === app ? s.geo : undefined));
  const [opened, setOpened] = useState<OnlineUserItem | null>(null);
  const [sheetOpen, setSheetOpen] = useState(false);
  const [kicking, setKicking] = useState<OnlineUserItem | null>(null);
  const kick = useRevokeOnlineUserSessionsMutation();

  const appById = useMemo(() => new Map(apps.map((a) => [a.id, a])), [apps]);
  const appName = (id: number) => appById.get(id)?.name || `应用 #${id}`;
  const items = list?.items ?? [];
  const total = list?.total ?? 0;
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const chips = (Object.entries(filter) as [LiveFilterKey, string][]).filter(([key]) => key !== "source");
  const filtered = chips.length > 0 || filter.source !== undefined || query !== "";
  // 抽屉开着时跟随列表刷新
  const current = opened ? items.find((i) => i.appid === opened.appid && i.userId === opened.userId) ?? opened : null;

  async function confirmKick() {
    const target = kicking;
    const appKey = target ? appById.get(target.appid)?.appKey : undefined;
    if (!target || !appKey) return;
    try {
      await kick.mutateAsync({ appKey, userId: target.userId });
      toast.success(`${displayName(target)} 已下线`);
      setKicking(null);
      setSheetOpen(false);
      refresh();
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "操作失败");
    }
  }

  return (
    <section className="overflow-hidden rounded-2xl border bg-card">
      <div className="space-y-3 border-b p-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-56 flex-1 sm:max-w-sm">
            <Search className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={state.q}
              onChange={(e) => state.setSearch(e.target.value)}
              placeholder="账号、昵称、用户 ID、IP 或设备标识"
              aria-label="搜索在线用户"
              className="h-9 pl-8 text-sm"
            />
          </div>
          <Segmented
            label="来源"
            value={(filter.source === "ws" || filter.source === "http" ? filter.source : "all") as "all" | "ws" | "http"}
            options={SOURCE_OPTIONS}
            onChange={(value) => setFilter("source", value === "all" ? null : value)}
          />
          <FilterMenu app={app} onPick={setFilter} />
          <span className="ml-auto flex items-center gap-2 text-xs text-muted-foreground tabular-nums">
            {fetching ? <Loader2 className="size-3.5 animate-spin" /> : null}
            {list ? `${formatCount(total)} 人` : ""}
          </span>
        </div>
        {chips.length > 0 ? (
          <div className="flex flex-wrap items-center gap-1.5">
            {chips.map(([key, value]) => (
              <button
                key={key}
                type="button"
                onClick={() => setFilter(key, null)}
                aria-label={`移除筛选：${FILTER_LABELS[key]}`}
                className="inline-flex h-7 max-w-64 items-center gap-1.5 rounded-full bg-foreground/[0.06] pr-2 pl-2.5 text-xs transition-colors hover:bg-foreground/10"
              >
                <span className="text-muted-foreground">{FILTER_LABELS[key]}</span>
                <span className="truncate font-medium">{chipValue(key, value, geo)}</span>
                <X className="size-3 shrink-0 text-muted-foreground" />
              </button>
            ))}
            <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={clearFilter}>清除</Button>
          </div>
        ) : null}
      </div>

      {loading ? (
        <div className="divide-y">
          {Array.from({ length: 8 }).map((_, i) => (
            <div key={i} className="flex items-center gap-4 px-4 py-3">
              <Skeleton className="size-9 rounded-xl" />
              <Skeleton className="h-4 w-32" />
              <Skeleton className="ml-auto h-4 w-1/3" />
            </div>
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="flex min-h-64 flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
          {error ?? (filtered ? "没有匹配的在线用户" : "暂无在线用户")}
          {error ? (
            <Button variant="outline" size="sm" onClick={refresh}>重试</Button>
          ) : filtered ? (
            <Button variant="outline" size="sm" onClick={clearFilter}>清除条件</Button>
          ) : null}
        </div>
      ) : (
        <div className={cn("overflow-x-auto transition-opacity", fetching && "opacity-60")}>
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="pl-4">用户</TableHead>
                {app === 0 ? <TableHead className="hidden md:table-cell">应用</TableHead> : null}
                <TableHead>来源</TableHead>
                <TableHead className="hidden sm:table-cell">位置</TableHead>
                <TableHead className="hidden lg:table-cell">设备</TableHead>
                <TableHead className="hidden xl:table-cell">在线时长</TableHead>
                <TableHead className="hidden sm:table-cell">最近活跃</TableHead>
                <TableHead className="w-12 pr-3" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((item) => {
                const conn = connectionsOf(item)[0];
                const client = describeClient(conn);
                const open = () => {
                  setOpened(item);
                  setSheetOpen(true);
                };
                return (
                  <TableRow key={`${item.appid}:${item.userId}`} className="cursor-pointer" onClick={open}>
                    <TableCell className="max-w-60 py-2.5 pl-4">
                      <button type="button" className="max-w-full text-left" onClick={(e) => { e.stopPropagation(); open(); }}>
                        <OnlineIdentity item={item} />
                      </button>
                    </TableCell>
                    {app === 0 ? (
                      <TableCell className="hidden max-w-36 truncate text-xs md:table-cell">{appName(item.appid)}</TableCell>
                    ) : null}
                    <TableCell><SourceBadge source={item.realtimeConnections > 0 ? "ws" : "http"} /></TableCell>
                    <TableCell className="hidden max-w-52 text-xs sm:table-cell">
                      <div className="flex items-center gap-1.5">
                        <CountryFlag code={conn?.countryCode} size={14} />
                        <span className="truncate">{locationOf(conn) || item.location || "未知"}</span>
                      </div>
                      <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{item.ip || conn?.ip}</div>
                    </TableCell>
                    <TableCell className="hidden max-w-64 text-xs lg:table-cell">
                      <span className="flex items-center gap-2">
                        <ClientIcon kind={client.kind} />
                        <span className="truncate" title={client.label}>{client.label}</span>
                        {item.connections > 1 ? (
                          <span className="shrink-0 rounded-full bg-foreground/[0.06] px-1.5 text-[11px] leading-5 tabular-nums">共 {item.connections} 台</span>
                        ) : null}
                      </span>
                    </TableCell>
                    <TableCell className="hidden text-xs tabular-nums xl:table-cell">{durationSince(item.connectedAt) || "未知"}</TableCell>
                    <TableCell className="hidden text-xs sm:table-cell" title={formatTime(item.lastSeenAt)}>{relativeTime(item.lastSeenAt)}</TableCell>
                    <TableCell className="pr-3 text-right">
                      <Button
                        variant="ghost"
                        size="icon"
                        className="size-8 text-muted-foreground hover:text-destructive"
                        aria-label={`强制 ${displayName(item)} 下线`}
                        title="强制下线"
                        disabled={!appById.has(item.appid)}
                        onClick={(e) => { e.stopPropagation(); setKicking(item); }}
                      >
                        <LogOut className="size-3.5" />
                      </Button>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}

      {pages > 1 || page > 1 ? (
        <div className="flex items-center justify-end gap-1.5 border-t px-4 py-2.5 text-xs text-muted-foreground">
          <Button variant="outline" size="icon" className="size-8" aria-label="上一页" disabled={page <= 1} onClick={() => setPage(Math.min(page - 1, pages))}>
            <ChevronLeft className="size-4" />
          </Button>
          <span className="min-w-16 text-center tabular-nums">{page} / {pages}</span>
          <Button variant="outline" size="icon" className="size-8" aria-label="下一页" disabled={page >= pages} onClick={() => setPage(page + 1)}>
            <ChevronRight className="size-4" />
          </Button>
        </div>
      ) : null}

      <OnlineUserSheet
        item={current}
        open={sheetOpen}
        appKey={current ? appById.get(current.appid)?.appKey : undefined}
        appName={current ? appName(current.appid) : ""}
        onOpenChange={setSheetOpen}
        onKick={setKicking}
      />
      <ConfirmActionDialog
        open={kicking !== null}
        onOpenChange={(open) => !open && setKicking(null)}
        title={`强制 ${kicking ? displayName(kicking) : ""} 下线？`}
        description={`该用户在「${kicking ? appName(kicking.appid) : ""}」的全部登录会话将失效，需要重新登录。`}
        confirmLabel="强制下线"
        pending={kick.isPending}
        onConfirm={confirmKick}
      />
    </section>
  );
}

function chipValue(key: LiveFilterKey, value: string, geo?: LiveGeo) {
  if (key === "point") {
    const point = geo?.points.find((p) => pointKey(p) === value);
    return point ? pointName(point) : value;
  }
  if (key === "countryCode") return geo?.countries.find((c) => c.code === value)?.name || value;
  return bucketLabel(value, key);
}

/** 筛选项来自当前分布，只列真实出现过的取值；「其他」是合计，不能筛。 */
function FilterMenu({ app, onPick }: { app: number; onPick: (key: LiveFilterKey, value: string) => void }) {
  const [open, setOpen] = useState(false);
  const dims = useLive((s) => (app ? (s.snapshot?.focus?.appid === app ? s.snapshot.focus.dims : undefined) : s.snapshot?.dims));
  const groups = DIMENSION_TABS.filter((d): d is { key: LiveDimensionKey; label: string } => d.key !== "source");
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className="h-8 gap-1.5 text-xs">
          <ListFilter className="size-3.5" />
          筛选
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-0">
        <Command>
          <CommandInput placeholder="平台、版本、机型、地区" />
          <CommandList className="max-h-80">
            <CommandEmpty>暂无可筛选的项</CommandEmpty>
            {groups.map(({ key, label }) => {
              const buckets = (dims?.[key] ?? []).filter((b) => b.key !== "*");
              if (buckets.length === 0) return null;
              return (
                <CommandGroup key={key} heading={label}>
                  {buckets.map((b) => (
                    <CommandItem
                      key={b.key}
                      value={`${label} ${bucketLabel(b.key, key)}`}
                      onSelect={() => {
                        onPick(key, b.key);
                        setOpen(false);
                      }}
                    >
                      <span className="truncate">{bucketLabel(b.key, key)}</span>
                      <span className="ml-auto text-xs text-muted-foreground tabular-nums">{formatCount(b.count)}</span>
                    </CommandItem>
                  ))}
                </CommandGroup>
              );
            })}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
