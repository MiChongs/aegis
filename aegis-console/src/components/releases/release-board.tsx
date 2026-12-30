"use client";

import { useMemo, useState } from "react";
import { MoreHorizontal, PackageCheck, Pencil, Plus, Search, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import type { Release, ReleaseOverview } from "@/lib/api/types";
import { formatDateTimeMinute, formatRelative } from "@/lib/datetime";
import { useReleaseChannelsQuery, useReleaseOverviewQuery, useReleasesQuery } from "@/lib/release-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { cn } from "@/lib/utils";
import { useNow } from "@/components/firewall/bans/ban-format";
import { availableActions, BulkDialog, RELEASE_ACTIONS, useReleaseActions, type BulkAction } from "./release-actions";
import { FunnelTrend } from "./release-charts";
import { RolloutRail } from "./release-rollout";
import {
  Blank,
  Block,
  ChannelDot,
  DATA_FONT,
  errorText,
  failureRate,
  formatNumber,
  platformLabel,
  RELEASE_PERMISSIONS,
  RELEASE_PLATFORMS,
  RELEASE_STATUSES,
  ReleaseStatusBadge,
  UpdateTypeBadge
} from "./release-shared";
import { RELEASE_SORTS, type ReleaseState, type SetReleaseState } from "./release-state";

const PAGE_SIZE = 20;
const GRID = "grid grid-cols-[1.25rem_minmax(0,1fr)_2rem] items-center gap-x-3 lg:grid-cols-[1.25rem_minmax(0,1.6fr)_7rem_minmax(8rem,1fr)_5.5rem_7rem_2rem]";

type Props = { appKey: string; can: (permission: string) => boolean; state: ReleaseState; setState: SetReleaseState };

export function ReleaseBoard({ appKey, can, state, setState }: Props) {
  const overview = useReleaseOverviewQuery(appKey);
  const channels = useReleaseChannelsQuery(appKey);
  const [selected, setSelected] = useState<number[]>([]);
  const [text, setText] = useState(state.q);
  const keyword = useDebouncedValue(text.trim(), 300);
  const search = (value: string) => {
    setText(value);
    setSelected([]);
    void setState({ q: value.trim(), page: 1 });
  };
  const list = useReleasesQuery(appKey, {
    page: state.page,
    limit: PAGE_SIZE,
    status: state.status === "all" ? undefined : state.status,
    platform: state.platform === "all" ? undefined : state.platform,
    channelId: state.channel === "all" ? undefined : Number(state.channel),
    keyword: keyword || undefined,
    sort: state.sort
  });
  const items = useMemo(() => list.data?.items ?? [], [list.data]);
  const totalPages = Math.max(1, list.data?.totalPages ?? 1);
  const now = useNow();

  const [bulk, setBulk] = useState<BulkAction | null>(null);
  const chosen = items.filter((item) => selected.includes(item.id));
  const actions = useReleaseActions(appKey, { onDuplicated: (created) => void setState({ id: null, edit: String(created.id) }) });
  const filter = (next: Partial<Record<"status" | "platform" | "channel" | "sort", string>>) => {
    setSelected([]);
    void setState({ ...next, page: 1 } as Parameters<SetReleaseState>[0]);
  };
  const filtered = state.status !== "all" || state.platform !== "all" || state.channel !== "all" || Boolean(keyword);
  const canPublish = can(RELEASE_PERMISSIONS.publish);

  return (
    <div className="space-y-4">
      <BoardOverview data={overview.data} loading={overview.isPending} onOpen={(id) => void setState({ id })} />

      <section className="overflow-hidden rounded-xl border bg-card">
        <div className="space-y-3 border-b p-3">
          <StatusTabs overview={overview.data} value={state.status} onChange={(status) => filter({ status })} />
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-52 flex-1">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input aria-label="搜索版本" className="pl-8 pr-8" placeholder="搜索版本名、版本码或标题" value={text} onChange={(event) => search(event.target.value)} />
              {text ? (
                <button type="button" aria-label="清空搜索" className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground" onClick={() => search("")}>
                  <X className="size-3.5" />
                </button>
              ) : null}
            </div>
            <Pick label="平台" value={state.platform} onChange={(platform) => filter({ platform })} options={[{ value: "all", label: "全部平台" }, ...RELEASE_PLATFORMS.filter((item) => item.value !== "all")]} />
            <Pick
              label="渠道"
              value={state.channel}
              onChange={(channel) => filter({ channel })}
              options={[{ value: "all", label: "全部渠道" }, ...(channels.data ?? []).map((item) => ({ value: String(item.id), label: item.name ?? `#${item.id}` }))]}
            />
            <Pick label="排序" value={state.sort} onChange={(sort) => filter({ sort })} options={[...RELEASE_SORTS]} />
          </div>
        </div>

        {chosen.length ? (
          <div className="flex flex-wrap items-center gap-2 border-b bg-muted px-3 py-2 text-sm">
            <span className="mr-auto">
              已选 <span className={DATA_FONT}>{chosen.length}</span> 个
            </span>
            {(["publish", "pause", "resume", "revoke"] as BulkAction[]).map((action) => {
              const Icon = RELEASE_ACTIONS[action].icon;
              return (
                <Button key={action} size="sm" variant="outline" className={cn("h-8", RELEASE_ACTIONS[action].danger && "text-destructive")} onClick={() => setBulk(action)}>
                  <Icon className="size-3.5" />
                  {RELEASE_ACTIONS[action].label}
                </Button>
              );
            })}
            <Button size="icon" variant="ghost" className="size-8" aria-label="取消选择" onClick={() => setSelected([])}>
              <X className="size-4" />
            </Button>
          </div>
        ) : null}

        <div className={cn(GRID, "hidden border-b px-4 py-2 text-xs text-muted-foreground lg:grid")}>
          {canPublish ? (
            <Checkbox
              aria-label="全选本页"
              disabled={!items.length}
              checked={items.length > 0 && chosen.length === items.length ? true : chosen.length ? "indeterminate" : false}
              onCheckedChange={(checked) => setSelected(checked === true ? items.map((item) => item.id) : [])}
            />
          ) : (
            <span />
          )}
          <span>版本</span>
          <span>状态</span>
          <span>放量</span>
          <span className="text-right">下载</span>
          <span className="text-right">{state.sort === "published" ? "发布" : "更新"}</span>
          <span />
        </div>

        {list.isPending ? (
          <div className="space-y-3 p-4">
            {Array.from({ length: 6 }, (_, index) => (
              <Skeleton key={index} className="h-12 w-full" />
            ))}
          </div>
        ) : list.isError ? (
          <Blank>{errorText(list.error, "加载失败")}</Blank>
        ) : items.length === 0 ? (
          <div className="flex flex-col items-center gap-3 py-16 text-sm text-muted-foreground">
            <PackageCheck className="size-8 opacity-40" />
            {filtered ? "没有符合条件的版本" : "暂无版本"}
            {!filtered && can(RELEASE_PERMISSIONS.write) ? (
              <Button size="sm" onClick={() => void setState({ edit: "new" })}>
                <Plus className="size-3.5" />
                新建版本
              </Button>
            ) : null}
          </div>
        ) : (
          <ul className={cn("divide-y", list.isPlaceholderData && "opacity-60")}>
            {items.map((item) => (
              <Row
                key={item.id}
                item={item}
                now={now}
                sort={state.sort}
                selectable={canPublish}
                selected={selected.includes(item.id)}
                onSelect={(checked) => setSelected((ids) => (checked ? [...ids, item.id] : ids.filter((id) => id !== item.id)))}
                onOpen={() => void setState({ id: item.id })}
                onEdit={can(RELEASE_PERMISSIONS.write) ? () => void setState({ edit: String(item.id) }) : undefined}
                actions={availableActions(item, can)}
                onAction={(kind) => actions.run(kind, item)}
              />
            ))}
          </ul>
        )}

        {totalPages > 1 ? (
          <div className="flex items-center justify-between border-t px-4 py-2 text-xs text-muted-foreground">
            <span>共 <span className={DATA_FONT}>{formatNumber(list.data?.total)}</span> 个</span>
            <div className="flex items-center gap-2">
              <Button size="sm" variant="outline" className="h-7" disabled={state.page <= 1} onClick={() => { setSelected([]); void setState({ page: state.page - 1 }); }}>
                上一页
              </Button>
              <span className={DATA_FONT}>
                {state.page} / {totalPages}
              </span>
              <Button size="sm" variant="outline" className="h-7" disabled={state.page >= totalPages} onClick={() => { setSelected([]); void setState({ page: state.page + 1 }); }}>
                下一页
              </Button>
            </div>
          </div>
        ) : null}
      </section>

      {actions.dialogs}
      {bulk ? <BulkDialog appKey={appKey} action={bulk} releases={chosen} onClose={() => setBulk(null)} onDone={() => setSelected([])} /> : null}
    </div>
  );
}

function BoardOverview({ data, loading, onOpen }: { data?: ReleaseOverview; loading: boolean; onOpen: (id: number) => void }) {
  if (loading) {
    return (
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
        <Skeleton className="h-72 rounded-xl" />
        <Skeleton className="h-72 rounded-xl" />
      </div>
    );
  }
  if (!data || data.total === 0) return null;
  const rate = failureRate(data.last14d);
  return (
    <div className="grid gap-4 xl:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
      <Block title="当前下发" bodyClassName="p-0" action={data.rollingOut ? <span className="text-xs text-muted-foreground">{data.rollingOut} 个灰度中</span> : null}>
        {data.latest.length === 0 ? (
          <Blank>暂无下发中的版本</Blank>
        ) : (
          <ul className="max-h-72 divide-y overflow-y-auto">
            {data.latest.map((item) => (
              <li key={item.id}>
                <button type="button" className="w-full space-y-2.5 px-4 py-3 text-left outline-none transition-colors hover:bg-accent focus-visible:bg-accent" onClick={() => onOpen(item.id)}>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <span className={cn("text-base font-semibold", DATA_FONT)}>{item.version}</span>
                    <span className="text-xs text-muted-foreground">{platformLabel(item.platform)}</span>
                    <ChannelTag release={item} />
                    <span className="ml-auto text-xs text-muted-foreground"><span className={DATA_FONT}>{formatNumber(item.downloadCount)}</span> 次下载</span>
                  </div>
                  <RolloutRail release={item} compact />
                </button>
              </li>
            ))}
          </ul>
        )}
      </Block>
      <Block
        title="近 14 天"
        action={
          <span className="text-xs text-muted-foreground">
            失败率 <span className={cn("text-foreground", DATA_FONT, rate !== null && rate >= 10 && "text-destructive")}>{rate === null ? "—" : `${rate.toFixed(1)}%`}</span>
          </span>
        }
      >
        <FunnelTrend daily={data.daily ?? []} height={216} />
      </Block>
    </div>
  );
}

function StatusTabs({ overview, value, onChange }: { overview?: ReleaseOverview; value: string; onChange: (value: string) => void }) {
  const counts: Record<string, number | undefined> = {
    all: overview?.total,
    draft: overview?.draft,
    scheduled: overview?.scheduled,
    published: overview?.live,
    paused: overview?.paused,
    revoked: overview?.revoked
  };
  return (
    <div className="-mx-1 flex gap-1 overflow-x-auto px-1" role="group" aria-label="状态">
      {[{ value: "all", label: "全部" }, ...RELEASE_STATUSES].map((item) => (
        <button
          key={item.value}
          type="button"
          aria-pressed={value === item.value}
          className={cn(
            "flex shrink-0 items-center gap-1.5 rounded-md px-3 py-1.5 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
            value === item.value ? "bg-foreground/[0.08] font-medium" : "text-muted-foreground hover:bg-foreground/[0.04] hover:text-foreground"
          )}
          onClick={() => onChange(item.value)}
        >
          {item.label}
          <span className={cn("text-xs opacity-70", DATA_FONT)}>{counts[item.value] ?? ""}</span>
        </button>
      ))}
    </div>
  );
}

function Pick({ label, value, onChange, options }: { label: string; value: string; onChange: (value: string) => void; options: Array<{ value: string; label: string }> }) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="w-32" aria-label={label}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((option) => (
          <SelectItem key={option.value} value={option.value}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function ChannelTag({ release }: { release: Pick<Release, "channel"> }) {
  if (!release.channel) return null;
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
      <ChannelDot color={release.channel.color} />
      <span className="truncate">{release.channel.name}</span>
    </span>
  );
}

function Row({
  item,
  now,
  sort,
  selectable,
  selected,
  onSelect,
  onOpen,
  onEdit,
  actions,
  onAction
}: {
  item: Release;
  now: number;
  sort: string;
  selectable: boolean;
  selected: boolean;
  onSelect: (checked: boolean) => void;
  onOpen: () => void;
  onEdit?: () => void;
  actions: ReturnType<typeof availableActions>;
  onAction: (kind: ReturnType<typeof availableActions>[number]) => void;
}) {
  const time = item.effectiveStatus === "scheduled" ? item.publishAt : sort === "published" ? item.publishedAt : item.updatedAt;
  return (
    <li className={cn(GRID, "relative px-4 py-3 transition-colors hover:bg-accent/60", selected && "bg-accent")}>
      <span className="relative z-[1] flex">{selectable ? <Checkbox aria-label={`选择 ${item.version}`} checked={selected} onCheckedChange={(checked) => onSelect(checked === true)} /> : null}</span>
      <div className="min-w-0">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
          {/* 整行可点：按钮的点击区铺满这一行，勾选框与菜单叠在它上面 */}
          <button type="button" className={cn("rounded font-semibold outline-none after:absolute after:inset-0 focus-visible:underline", DATA_FONT)} onClick={onOpen}>
            {item.version}
          </button>
          <span className={cn("text-xs text-muted-foreground", DATA_FONT)}>{item.versionCode}</span>
          {item.updateType !== "optional" ? <UpdateTypeBadge value={item.updateType} /> : null}
        </div>
        <div className="mt-1 flex min-w-0 items-center gap-2.5 text-xs text-muted-foreground">
          <span className="shrink-0">{platformLabel(item.platform)}</span>
          <ChannelTag release={item} />
          {item.title ? <span className="truncate">{item.title}</span> : null}
        </div>
        <div className="mt-2 flex items-center gap-3 lg:hidden">
          <ReleaseStatusBadge release={item} />
          <RolloutRail release={item} compact className="flex-1" />
        </div>
      </div>
      <div className="hidden min-w-0 lg:block">
        <ReleaseStatusBadge release={item} />
        {item.statusReason ? (
          <div className="mt-1 truncate text-xs text-muted-foreground" title={item.statusReason}>
            {item.statusReason}
          </div>
        ) : null}
      </div>
      <RolloutRail release={item} compact className="hidden lg:flex" />
      <span className={cn("hidden text-right text-sm lg:block", DATA_FONT)}>{formatNumber(item.downloadCount)}</span>
      <time className="hidden text-right text-xs text-muted-foreground lg:block" title={formatDateTimeMinute(time)}>
        {formatRelative(time, "—", now)}
      </time>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="icon" variant="ghost" className="relative z-[1] size-8" aria-label={`${item.version} 的操作`}>
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-40">
          {onEdit ? (
            <DropdownMenuItem onSelect={onEdit}>
              <Pencil className="size-4" />
              编辑
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem onSelect={onOpen}>查看</DropdownMenuItem>
          )}
          {actions.length ? <DropdownMenuSeparator /> : null}
          {actions.map((kind) => {
            const Icon = RELEASE_ACTIONS[kind].icon;
            return (
              <DropdownMenuItem key={kind} variant={RELEASE_ACTIONS[kind].danger ? "destructive" : "default"} onSelect={() => onAction(kind)}>
                <Icon className="size-4" />
                {RELEASE_ACTIONS[kind].label}
              </DropdownMenuItem>
            );
          })}
        </DropdownMenuContent>
      </DropdownMenu>
    </li>
  );
}
