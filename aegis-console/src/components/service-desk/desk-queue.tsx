"use client";

import { useMemo } from "react";
import Link from "next/link";
import NumberFlow from "@number-flow/react";
import { motion } from "motion/react";
import { Crown, Hand, ListOrdered, Pin, PinOff, RefreshCw, Send, Settings2, Users, X } from "lucide-react";
import { notify } from "@/lib/notify";
import { ApiError } from "@/lib/api/client";
import { QUEUE_EMPTY_CODE, type TicketQueueItem, type TicketQueueOverview } from "@/lib/api/ticket-queue";
import type { TicketPriority } from "@/lib/api/tickets";
import {
  useClaimQueuedTicketMutation,
  useDispatchTicketQueueMutation,
  useTicketQueueQuery
} from "@/lib/ticket-queue-hooks";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { PRIORITY_LABEL, PersonAvatar, formatDateTime } from "@/components/tickets/ticket-shared";
import { AppMark, useDeskApps } from "./desk-app-rail";
import { useDesk } from "./desk-context";
import { QueueChannelBadge, QueuePinnedBadge, formatWait } from "./desk-queue-kit";
import { useQueuePin } from "./use-desk-actions";

// 详情区的「队列」视图（地址栏 ?queue=true，没打开任何一条时代替概览）。
//
// 回答三件事：队列现在多长、等得最久的等了多久、下一张该谁接。
// 列表按后端给的处理顺序（置顶 → 档位 / 提前量 → 先来后到），点一行即打开该单，关掉详情回到这里。
// 「领取下一张」是处理人最常用的动作，放在右上角主按钮；「立即派单」按策略给处理组派一轮（要指派权限，后端判定）。
// 队列 30 秒自动刷新一次；领取、派单、置顶之后立即刷新。

const QUEUE_LIMIT = 50;

const PRIORITY_TEXT: Partial<Record<TicketPriority, string>> = {
  urgent: "text-destructive",
  high: "text-amber-600 dark:text-amber-400"
};

const MODE_LABEL = { weighted: "提前量", strict: "严格分级" } as const;

export function settingsQueueHref(appid: number) {
  return `/tickets?tab=settings&section=queue&scope=${appid}`;
}

function errorMessage(error: unknown, fallback: string) {
  return error instanceof ApiError ? error.message : fallback;
}

export function DeskQueue({
  appid,
  onOpen,
  onClose,
  onSelectApp
}: {
  appid: number | null;
  onOpen: (id: number) => void;
  onClose: () => void;
  onSelectApp: (appid: number | null) => void;
}) {
  const desk = useDesk();
  const { apps } = useDeskApps();
  const current = appid === null ? null : apps.find((app) => app.appid === appid);
  const query = useTicketQueueQuery(appid, desk.kind, QUEUE_LIMIT);
  const data = query.data && query.data.appid === appid ? query.data : undefined;
  const claimMut = useClaimQueuedTicketMutation();
  const dispatchMut = useDispatchTicketQueueMutation();

  const claim = async () => {
    if (!appid) return;
    try {
      const ticket = await claimMut.mutateAsync({ appid, kind: desk.kind });
      notify.success(`已领取「${ticket.title}」`);
      onOpen(ticket.id);
    } catch (error) {
      if (error instanceof ApiError && error.code === QUEUE_EMPTY_CODE) notify.info("队列里没有可领取的单");
      else notify.error(errorMessage(error, "领取失败"));
    }
  };

  const dispatch = async () => {
    if (!appid) return;
    try {
      const result = await dispatchMut.mutateAsync(appid);
      if (result.dispatched > 0) notify.success(`已派出 ${result.dispatched} 张`);
      else notify.info("本轮派出 0 张");
    } catch (error) {
      notify.error(errorMessage(error, "派单失败"));
    }
  };

  const enabled = Boolean(data?.enabled);

  return (
    <div className="h-full overflow-y-auto @container/queue">
      <div className="mx-auto flex max-w-4xl flex-col gap-6 p-6 lg:p-8">
        {/* 标题与动作 */}
        <div className="flex flex-wrap items-center gap-3">
          {current ? (
            <AppMark appid={current.appid} name={current.appName} className="size-10 rounded-xl text-base" />
          ) : (
            <span className="flex size-10 items-center justify-center rounded-xl bg-muted text-muted-foreground">
              <ListOrdered className="size-5" />
            </span>
          )}
          <div className="min-w-0 flex-1">
            <h2 className="truncate text-lg font-semibold tracking-tight">排队队列</h2>
            <p className="truncate text-xs text-muted-foreground">
              {current ? current.appName : appid ? `应用 #${appid}` : "未选择应用"}
              {data && enabled ? ` · ${MODE_LABEL[data.policy.mode] ?? data.policy.mode} · ${data.policy.autoDispatch ? "自动派单" : "手动领取"}` : ""}
            </p>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            {enabled ? (
              <>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button size="icon-sm" variant="ghost" aria-label="刷新" onClick={() => void query.refetch()}>
                      <RefreshCw className={cn(query.isFetching && "animate-spin")} />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>刷新</TooltipContent>
                </Tooltip>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button size="icon-sm" variant="ghost" aria-label="排队配置" asChild>
                      <Link href={settingsQueueHref(appid as number)}>
                        <Settings2 />
                      </Link>
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>排队配置</TooltipContent>
                </Tooltip>
                <Button size="sm" variant="outline" disabled={dispatchMut.isPending} onClick={() => void dispatch()}>
                  <Send />
                  立即派单
                </Button>
                <Button size="sm" disabled={claimMut.isPending || !data?.length} onClick={() => void claim()}>
                  <Hand />
                  领取下一张
                </Button>
              </>
            ) : null}
            <Tooltip>
              <TooltipTrigger asChild>
                <Button size="icon-sm" variant="ghost" aria-label="关闭队列" onClick={onClose}>
                  <X />
                </Button>
              </TooltipTrigger>
              <TooltipContent>回到概览</TooltipContent>
            </Tooltip>
          </div>
        </div>

        {appid === null ? (
          <PickApp onSelectApp={onSelectApp} />
        ) : query.isError && !data ? (
          <div className="flex flex-col items-center gap-3 rounded-2xl border border-dashed px-6 py-14 text-center">
            <p className="text-sm text-foreground">{errorMessage(query.error, "队列加载失败")}</p>
            <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
              重试
            </Button>
          </div>
        ) : !data ? (
          <QueueSkeleton />
        ) : !enabled ? (
          <Empty className="rounded-2xl border border-dashed py-14">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <ListOrdered />
              </EmptyMedia>
              <EmptyTitle>{data.policy.enabled ? `排队未覆盖${desk.noun}` : "该应用未开启排队"}</EmptyTitle>
            </EmptyHeader>
            <EmptyContent>
              <Button size="sm" asChild>
                <Link href={settingsQueueHref(appid)}>
                  <Settings2 />
                  去配置
                </Link>
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <QueueBody data={data} onOpen={onOpen} />
        )}
      </div>
    </div>
  );
}

function QueueBody({ data, onOpen }: { data: TicketQueueOverview; onOpen: (id: number) => void }) {
  const { noun } = useDesk();
  const { pin, pendingId } = useQueuePin();
  const maxLength = data.policy.maxLength;

  return (
    <>
      <Metrics data={data} />

      <div className="grid gap-6 @2xl/queue:grid-cols-2">
        <Channels data={data} />
        <Agents data={data} />
      </div>

      <section className="space-y-3">
        <div className="flex items-baseline justify-between gap-3">
          <h3 className="text-sm font-medium">处理顺序</h3>
          <span className="text-xs tabular-nums text-muted-foreground">
            {data.length > data.items.length ? `显示前 ${data.items.length} 张，共 ${data.length} 张` : `共 ${data.length} 张`}
            {maxLength > 0 ? ` · 上限 ${maxLength}` : ""}
          </span>
        </div>
        {data.items.length === 0 ? (
          <p className="rounded-xl border border-dashed px-4 py-10 text-center text-xs text-muted-foreground">队列里暂无{noun}</p>
        ) : (
          <ol className="divide-y overflow-hidden rounded-xl border bg-card">
            {data.items.map((item, index) => (
              <QueueRow
                key={item.id}
                item={item}
                index={index}
                pinning={pendingId === item.id}
                onOpen={onOpen}
                onPin={(pinned) => void pin(item.id, pinned)}
              />
            ))}
          </ol>
        )}
      </section>
    </>
  );
}

function Metrics({ data }: { data: TicketQueueOverview }) {
  const tiles = [
    { label: "等得最久", value: data.length > 0 ? formatWait(data.oldestWaitMinutes) : "—", tone: data.oldestWaitMinutes >= 240 ? "text-destructive" : "" },
    { label: "近 24 小时出队", value: `${data.served24h} 张`, hint: data.served24h > 0 ? `平均等待 ${formatWait(data.avgWaitMinutes24h)}` : undefined },
    {
      label: "现在提交预计等待",
      value: data.estimatedMinutes !== undefined && data.estimatedMinutes !== null ? formatWait(data.estimatedMinutes) : "样本不足"
    }
  ];
  return (
    <div className="grid overflow-hidden rounded-2xl border bg-card @xl/queue:grid-cols-[auto_minmax(0,1fr)]">
      <div className="flex items-end gap-2 border-b px-6 py-5 @xl/queue:border-b-0 @xl/queue:border-r">
        <div>
          <p className="text-xs text-muted-foreground">在排</p>
          <NumberFlow value={data.length} className="text-5xl font-semibold tabular-nums tracking-tight text-foreground" />
        </div>
        <span className="pb-2 text-sm text-muted-foreground">张</span>
      </div>
      <dl className="grid grid-cols-1 divide-y @md/queue:grid-cols-3 @md/queue:divide-x @md/queue:divide-y-0">
        {tiles.map((tile) => (
          <div key={tile.label} className="min-w-0 px-4 py-4">
            <dt className="text-xs text-muted-foreground">{tile.label}</dt>
            <dd className={cn("mt-1 truncate text-base font-semibold tabular-nums text-foreground", tile.tone)}>{tile.value}</dd>
            {tile.hint ? <dd className="truncate text-[11px] text-muted-foreground">{tile.hint}</dd> : null}
          </div>
        ))}
      </dl>
    </div>
  );
}

/** 各通道在排的数量：一条分段条 + 明细 */
function Channels({ data }: { data: TicketQueueOverview }) {
  const levels = useMemo(() => [...data.byLevel].sort((a, b) => Number(b.priority) - Number(a.priority)), [data.byLevel]);
  const total = levels.reduce((acc, level) => acc + level.count, 0);
  return (
    <section className="space-y-3">
      <h3 className="text-sm font-medium">通道</h3>
      {total === 0 ? (
        <p className="text-xs text-muted-foreground">暂无在排</p>
      ) : (
        <div className="space-y-3">
          <div className="flex h-2.5 gap-0.5 overflow-hidden rounded-full bg-muted">
            {levels.map((level) =>
              level.count ? (
                <motion.span
                  key={`${level.tierId}-${level.label}`}
                  initial={{ width: 0 }}
                  animate={{ width: `${(level.count / total) * 100}%` }}
                  transition={{ duration: 0.5, ease: [0.22, 1, 0.36, 1] }}
                  className={cn("h-full", level.priority ? "bg-amber-500" : "bg-muted-foreground/40")}
                />
              ) : null
            )}
          </div>
          <ul className="space-y-1.5">
            {levels.map((level) => (
              <li key={`${level.tierId}-${level.label}`} className="flex items-center gap-2 text-xs">
                <QueueChannelBadge label={level.label} priority={level.priority} />
                <span className="ml-auto tabular-nums text-foreground">{level.count} 张</span>
                <span className="w-28 text-right tabular-nums text-muted-foreground">平均已等 {formatWait(level.avgWaitMinutes)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}

/** 可派单的处理人与手上的负载 */
function Agents({ data }: { data: TicketQueueOverview }) {
  return (
    <section className="space-y-3">
      <h3 className="flex items-center gap-1.5 text-sm font-medium">
        处理人
        <span className="text-xs font-normal tabular-nums text-muted-foreground">{data.agents.length}</span>
      </h3>
      {data.agents.length === 0 ? (
        <p className="text-xs text-muted-foreground">暂无可派单的处理人</p>
      ) : (
        <ul className="space-y-2">
          {data.agents.map((agent) => {
            const name = agent.displayName || agent.account;
            const ratio = agent.capacity > 0 ? Math.min(agent.active / agent.capacity, 1) : 0;
            const full = agent.capacity > 0 && agent.active >= agent.capacity;
            return (
              <li key={agent.adminId} className="flex items-center gap-2.5">
                <PersonAvatar name={name} size="sm" className="size-6 text-[10px]" />
                <span className="min-w-0 flex-1">
                  <span className="flex items-baseline justify-between gap-2 text-xs">
                    <span className="truncate text-foreground" title={agent.account}>
                      {name}
                    </span>
                    <span className={cn("shrink-0 tabular-nums", full ? "font-medium text-amber-600 dark:text-amber-400" : "text-muted-foreground")}>
                      {agent.active} / {agent.capacity}
                    </span>
                  </span>
                  <span className="mt-1 block h-1.5 overflow-hidden rounded-full bg-muted">
                    <span
                      className={cn("block h-full rounded-full", full ? "bg-amber-500" : "bg-primary")}
                      style={{ width: `${ratio * 100}%` }}
                    />
                  </span>
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

function QueueRow({
  item,
  index,
  pinning,
  onOpen,
  onPin
}: {
  item: TicketQueueItem;
  index: number;
  pinning: boolean;
  onOpen: (id: number) => void;
  onPin: (pinned: boolean) => void;
}) {
  const priorityText = PRIORITY_TEXT[item.priority];
  return (
    <motion.li
      initial={{ opacity: 0, y: 4 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.2, delay: Math.min(index, 10) * 0.02 }}
      className="group/qrow relative flex items-center gap-3 px-3 py-2.5 transition-colors hover:bg-muted/50"
    >
      <span
        className={cn(
          "flex size-8 shrink-0 items-center justify-center rounded-lg text-sm font-semibold tabular-nums",
          item.queuePinned
            ? "bg-sky-500/10 text-sky-700 dark:text-sky-300"
            : item.queuePriority
              ? "bg-amber-500/10 text-amber-700 dark:text-amber-300"
              : "bg-muted text-muted-foreground"
        )}
        aria-label={`第 ${item.position} 位`}
      >
        {item.position}
      </span>

      <button
        type="button"
        onClick={() => onOpen(item.id)}
        className="flex min-w-0 flex-1 items-center gap-3 rounded text-left outline-none after:absolute after:inset-0 focus-visible:ring-2 focus-visible:ring-ring/40"
      >
        <PersonAvatar name={item.requesterName} src={item.requesterAvatar} size="sm" className="size-7 text-[10px]" />
        <span className="min-w-0 flex-1">
          <span className="flex items-center gap-1.5">
            <span className="truncate text-sm text-foreground">{item.title}</span>
          </span>
          <span className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
            <span className="truncate">{item.requesterName || "匿名用户"}</span>
            {priorityText ? <span className={cn("shrink-0 font-medium", priorityText)}>{PRIORITY_LABEL[item.priority]}</span> : null}
          </span>
        </span>
      </button>

      <span className="hidden shrink-0 items-center gap-1 @lg/queue:flex">
        {item.queuePinned ? <QueuePinnedBadge /> : null}
        <QueueChannelBadge label={item.queueLevel} priority={item.queuePriority} />
      </span>
      <span className="flex shrink-0 items-center gap-1 @lg/queue:hidden">
        {item.queuePinned ? <Pin className="size-3.5 text-sky-600" aria-label="置顶" /> : null}
        {item.queuePriority ? <Crown className="size-3.5 text-amber-500" aria-label={item.queueLevel} /> : null}
      </span>

      <span className="w-20 shrink-0 text-right text-xs tabular-nums text-muted-foreground" title={`入队于 ${formatDateTime(item.queuedAt)}`}>
        已等 {formatWait(item.waitedMinutes)}
      </span>

      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            size="icon-sm"
            variant="ghost"
            disabled={pinning}
            aria-label={item.queuePinned ? "取消置顶" : "置顶"}
            onClick={() => onPin(!item.queuePinned)}
            className={cn("relative z-10 shrink-0 text-muted-foreground", item.queuePinned && "text-sky-600")}
          >
            {item.queuePinned ? <PinOff /> : <Pin />}
          </Button>
        </TooltipTrigger>
        <TooltipContent>{item.queuePinned ? "取消置顶" : "置顶"}</TooltipContent>
      </Tooltip>
    </motion.li>
  );
}

function PickApp({ onSelectApp }: { onSelectApp: (appid: number | null) => void }) {
  const { apps, query } = useDeskApps();
  const list = apps.filter((app) => app.appid !== 0);
  return (
    <section className="space-y-3">
      <div className="flex items-center gap-2 text-sm text-muted-foreground">
        <Users className="size-4" />
        选择一个应用查看队列
      </div>
      {query.isLoading ? (
        <div className="grid gap-2 sm:grid-cols-2">
          {Array.from({ length: 4 }, (_, index) => (
            <Skeleton key={index} className="h-12 rounded-xl" />
          ))}
        </div>
      ) : list.length === 0 ? (
        <p className="rounded-xl border border-dashed px-4 py-6 text-center text-xs text-muted-foreground">没有可见的应用</p>
      ) : (
        <div className="grid gap-2 @md/queue:grid-cols-2">
          {list.map((app) => (
            <button
              key={app.appid}
              type="button"
              onClick={() => onSelectApp(app.appid)}
              className="flex items-center gap-2.5 rounded-xl border bg-card px-3 py-2.5 text-left outline-none transition-colors hover:border-primary/40 focus-visible:ring-2 focus-visible:ring-ring/40"
            >
              <AppMark appid={app.appid} name={app.appName} className="size-7 text-xs" />
              <span className="min-w-0 flex-1 truncate text-sm font-medium">{app.appName}</span>
              {app.owned ? <Crown className="size-3.5 shrink-0 text-amber-500" aria-label="我创建的" /> : null}
              {app.unaccepted ? <span className="shrink-0 text-xs tabular-nums text-muted-foreground">待受理 {app.unaccepted}</span> : null}
            </button>
          ))}
        </div>
      )}
    </section>
  );
}

function QueueSkeleton() {
  return (
    <div className="space-y-4" aria-busy aria-label="加载中">
      <Skeleton className="h-28 rounded-2xl" />
      <div className="grid gap-4 sm:grid-cols-2">
        <Skeleton className="h-24 rounded-xl" />
        <Skeleton className="h-24 rounded-xl" />
      </div>
      <div className="divide-y overflow-hidden rounded-xl border">
        {Array.from({ length: 5 }, (_, index) => (
          <div key={index} className="flex items-center gap-3 px-3 py-2.5">
            <Skeleton className="size-8 rounded-lg" />
            <Skeleton className="size-7 rounded-full" />
            <div className="flex-1 space-y-1.5">
              <Skeleton className="h-3.5 w-2/3" />
              <Skeleton className="h-3 w-24" />
            </div>
            <Skeleton className="h-4 w-16" />
          </div>
        ))}
      </div>
    </div>
  );
}
