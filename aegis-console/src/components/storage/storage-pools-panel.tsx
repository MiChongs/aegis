"use client";

import { useState } from "react";
import {
  CircleCheck,
  CircleMinus,
  Ellipsis,
  FlaskConical,
  Layers,
  Loader2,
  Pencil,
  Plus,
  RotateCcw,
  Star,
  Trash2,
  TriangleAlert
} from "lucide-react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { StoragePool, StoragePoolMember, StoragePoolPlan } from "@/lib/api/storage-center";
import { formatRelative } from "@/lib/datetime";
import {
  useDeleteStoragePoolMutation,
  useResetStorageHealthMutation,
  useSimulateStoragePoolMutation,
  useStorageCatalog
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { SWATCH, StorageEmpty, SizeInput, attempt, colorShares, errorText, swatchStyle } from "./storage-kit";
import { StoragePoolEditor } from "./storage-pool-editor";
import {
  MODE_META,
  STRATEGY_META,
  StateBadge,
  StorageBrandBadge,
  UsageMeter,
  formatSize,
  joinSize,
  providerMeta,
  type SizeUnit
} from "./storage-shared";

function canWrite(member: StoragePoolMember) {
  return member.mode !== "readonly" && !["disabled", "backoff", "full"].includes(member.state ?? "");
}

export function StoragePoolsPanel() {
  const { can } = useStorageScope();
  const { overview, pools, sources, loading, error } = useStorageCatalog();
  const remove = useDeleteStoragePoolMutation();
  const [editing, setEditing] = useState<{ pool: StoragePool | null } | null>(null);
  const [simulating, setSimulating] = useState<StoragePool | null>(null);
  const [deleting, setDeleting] = useState<StoragePool | null>(null);

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-72 rounded-2xl" />
        <Skeleton className="h-72 rounded-2xl" />
      </div>
    );
  }
  if (!overview) return <StorageEmpty icon={TriangleAlert} title={errorText(error, "加载失败")} />;

  const createButton = can("pool.write") ? (
    <Button size="sm" onClick={() => setEditing({ pool: null })}>
      <Plus className="size-3.5" />
      新建存储池
    </Button>
  ) : null;

  return (
    <div className="space-y-4">
      {pools.length === 0 ? (
        <StorageEmpty icon={Layers} title="暂无存储池" action={createButton} />
      ) : (
        <>
          {createButton ? <div className="flex justify-end">{createButton}</div> : null}
          {pools.map((pool) => (
            <PoolCard
              key={pool.id}
              pool={pool}
              onEdit={can("pool.write") ? () => setEditing({ pool }) : undefined}
              onSimulate={can("pool.write") ? () => setSimulating(pool) : undefined}
              onDelete={can("pool.delete") ? () => setDeleting(pool) : undefined}
            />
          ))}
        </>
      )}

      <StoragePoolEditor
        open={Boolean(editing)}
        pool={editing?.pool ?? null}
        sources={sources}
        onOpenChange={(open) => !open && setEditing(null)}
      />
      <SimulateDialog key={simulating?.id ?? 0} pool={simulating} onOpenChange={(open) => !open && setSimulating(null)} />
      <AlertDialog open={Boolean(deleting)} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除存储池 {deleting?.name}？已写入的对象不受影响。</AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={async () => {
                if (!deleting) return;
                await attempt(() => remove.mutateAsync(deleting.id), { success: "已删除", failure: "删除失败" });
                setDeleting(null);
              }}
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function PoolCard({
  pool,
  onEdit,
  onSimulate,
  onDelete
}: {
  pool: StoragePool;
  onEdit?: () => void;
  onSimulate?: () => void;
  onDelete?: () => void;
}) {
  const members = [...pool.members].sort((a, b) => a.priority - b.priority);
  const writable = members.filter(canWrite).length;
  const used = members.reduce((sum, member) => sum + (member.usage?.usedBytes ?? 0), 0);
  // 任何一个成员不限容量，整个池就没有上限
  const capacity = members.length > 0 && members.every((member) => member.capacityBytes > 0)
    ? members.reduce((sum, member) => sum + member.capacityBytes, 0)
    : 0;
  const shares = colorShares(
    members.map((member) => ({
      id: member.configId,
      name: member.config?.name ?? `#${member.configId}`,
      size: member.usage?.usedBytes ?? 0,
      count: member.usage?.objects ?? 0
    }))
  );
  const facts = [
    { label: "策略", value: STRATEGY_META[pool.strategy].label },
    { label: "可写成员", value: `${writable} / ${members.length}`, warn: members.length > 0 && writable === 0 },
    { label: "最多尝试", value: `${pool.maxAttempts} 个` },
    { label: "读取回退", value: pool.readFallback ? "开启" : "关闭" },
    { label: "容量预警", value: `${pool.warnPercent}%` }
  ];
  return (
    <section className={cn("overflow-hidden rounded-2xl border bg-card", !pool.enabled && "opacity-70")}>
      <header className="flex items-start gap-3 p-4">
        <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-violet-500/12 text-violet-600 dark:text-violet-400">
          <Layers className="size-5" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <h3 className="truncate text-sm font-semibold">{pool.name}</h3>
            {pool.isDefault ? (
              <Badge variant="info" size="sm" className="gap-1">
                <Star className="size-3" />
                默认
              </Badge>
            ) : null}
            {!pool.enabled ? (
              <Badge variant="outline" size="sm">
                已停用
              </Badge>
            ) : null}
          </div>
          {pool.description ? <p className="mt-0.5 truncate text-xs text-muted-foreground">{pool.description}</p> : null}
        </div>
        {onSimulate ? (
          <Button size="sm" variant="outline" onClick={onSimulate}>
            <FlaskConical className="size-3.5" />
            模拟写入
          </Button>
        ) : null}
        {onEdit || onDelete ? (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="icon-sm" variant="ghost" className="text-muted-foreground" aria-label={`${pool.name} 的操作`}>
                <Ellipsis />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-36">
              {onEdit ? (
                <DropdownMenuItem onClick={onEdit}>
                  <Pencil />
                  编辑
                </DropdownMenuItem>
              ) : null}
              {onEdit && onDelete ? <DropdownMenuSeparator /> : null}
              {onDelete ? (
                <DropdownMenuItem variant="destructive" onClick={onDelete}>
                  <Trash2 />
                  删除
                </DropdownMenuItem>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        ) : null}
      </header>

      <div className="space-y-4 px-4 pb-4">
        <div className="space-y-2">
          <div className="flex items-baseline justify-between text-xs tabular-nums">
            <span className="text-sm font-semibold">{formatSize(used)}</span>
            <span className="text-muted-foreground">{capacity > 0 ? `容量 ${formatSize(capacity)}` : "容量不限"}</span>
          </div>
          <div className="flex h-2.5 gap-0.5 overflow-hidden rounded-full bg-muted">
            {shares
              .filter((item) => item.size > 0)
              .map((item) => (
                <Tooltip key={item.id}>
                  <TooltipTrigger asChild>
                    <div
                      className={cn("h-full min-w-1", SWATCH)}
                      style={{ ...swatchStyle(item.color), width: `${(item.size / Math.max(capacity, used)) * 100}%` }}
                    />
                  </TooltipTrigger>
                  <TooltipContent>
                    {item.name} {formatSize(item.size)}
                  </TooltipContent>
                </Tooltip>
              ))}
          </div>
        </div>
        <dl className="flex flex-wrap gap-x-6 gap-y-2">
          {facts.map((fact) => (
            <div key={fact.label}>
              <dt className="text-[11px] text-muted-foreground">{fact.label}</dt>
              <dd className={cn("text-xs font-medium tabular-nums", fact.warn && "text-red-600 dark:text-red-400")}>{fact.value}</dd>
            </div>
          ))}
        </dl>
      </div>

      {members.length === 0 ? (
        <div className="border-t py-8 text-center text-xs text-muted-foreground">暂无成员</div>
      ) : (
        <ol className="divide-y border-t">
          {members.map((member, index) => (
            <MemberRow
              key={member.configId}
              member={member}
              index={index}
              pool={pool}
              color={shares.find((item) => item.id === member.configId)?.color}
            />
          ))}
        </ol>
      )}
    </section>
  );
}

function MemberRow({
  member,
  index,
  pool,
  color
}: {
  member: StoragePoolMember;
  index: number;
  pool: StoragePool;
  color?: { light: string; dark: string };
}) {
  const { can } = useStorageScope();
  const { providers } = useStorageCatalog();
  const reset = useResetStorageHealthMutation();
  const health = member.health;
  const cooling = member.state === "backoff" || member.state === "degraded";
  return (
    <li className="grid items-center gap-x-4 gap-y-2 px-4 py-3 md:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_9rem]">
      <div className="flex min-w-0 items-center gap-3">
        <span className="w-4 text-center font-mono text-xs text-muted-foreground tabular-nums">{index + 1}</span>
        <StorageBrandBadge meta={providerMeta(providers, member.config?.provider ?? "")} provider={member.config?.provider} size="sm" />
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            {color ? <span className={cn("size-2 shrink-0 rounded-[3px]", SWATCH)} style={swatchStyle(color)} /> : null}
            <span className="truncate text-sm font-medium">{member.config?.name ?? `#${member.configId}`}</span>
            {member.mode !== "active" ? (
              <Badge variant="outline" size="sm">
                {MODE_META[member.mode].label}
              </Badge>
            ) : null}
            {pool.strategy === "weighted" ? (
              <span className="text-[11px] text-muted-foreground tabular-nums">权重 {member.weight}</span>
            ) : null}
          </div>
          {cooling && health ? (
            <Tooltip>
              <TooltipTrigger asChild>
                <div className="flex items-center gap-1 text-[11px] text-red-600 dark:text-red-400">
                  <TriangleAlert className="size-3 shrink-0" />
                  <span className="truncate">
                    {health.backoffUntil ? `${formatRelative(health.backoffUntil)}重试` : `连续失败 ${health.consecutiveFailures} 次`}
                  </span>
                </div>
              </TooltipTrigger>
              {health.lastError ? (
                <TooltipContent className="max-w-sm font-mono text-[11px] break-all">{health.lastError}</TooltipContent>
              ) : null}
            </Tooltip>
          ) : (
            <div className="text-[11px] text-muted-foreground tabular-nums">
              {health?.uploads ? `写入 ${health.uploads.toLocaleString()} 次` : "暂无写入"}
              {health?.lastLatencyMs ? `，${health.lastLatencyMs} ms` : ""}
            </div>
          )}
        </div>
      </div>
      <UsageMeter used={member.usage?.usedBytes ?? 0} capacity={member.capacityBytes} warnPercent={pool.warnPercent} />
      <div className="flex items-center justify-end gap-1">
        {cooling && can("config.probe") ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                size="icon-xs"
                variant="ghost"
                aria-label="恢复写入"
                onClick={() => attempt(() => reset.mutateAsync(member.configId), { success: "已恢复写入", failure: "操作失败" })}
              >
                <RotateCcw />
              </Button>
            </TooltipTrigger>
            <TooltipContent>恢复写入</TooltipContent>
          </Tooltip>
        ) : null}
        <StateBadge state={member.state} />
      </div>
    </li>
  );
}

function SimulateDialog({ pool, onOpenChange }: { pool: StoragePool | null; onOpenChange: (open: boolean) => void }) {
  const simulate = useSimulateStoragePoolMutation();
  const [size, setSize] = useState("10");
  const [unit, setUnit] = useState<SizeUnit>("MB");
  const [plan, setPlan] = useState<StoragePoolPlan | null>(null);

  async function run() {
    if (!pool) return;
    await attempt(async () => setPlan(await simulate.mutateAsync({ poolId: pool.id, size: joinSize(size, unit) })), {
      failure: "模拟失败"
    });
  }

  return (
    <Dialog open={Boolean(pool)} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="text-base">模拟写入到 {pool?.name}</DialogTitle>
        </DialogHeader>
        <div className="flex items-center gap-2">
          <SizeInput
            className="flex-1"
            placeholder="文件大小"
            value={size}
            unit={unit}
            onEnter={run}
            onChange={(nextSize, nextUnit) => {
              setSize(nextSize);
              setUnit(nextUnit);
            }}
          />
          <Button onClick={run} disabled={simulate.isPending}>
            {simulate.isPending ? <Loader2 className="size-4 animate-spin" /> : <FlaskConical className="size-4" />}
            模拟
          </Button>
        </div>
        {plan ? (
          <div className="space-y-1.5">
            {plan.target === 0 ? (
              <div className="rounded-xl bg-red-500/10 px-3 py-2 text-xs text-red-700 dark:text-red-300">没有可写入的成员</div>
            ) : null}
            {plan.steps.map((step, index) => {
              const target = step.configId === plan.target;
              return (
                <div
                  key={step.configId}
                  className={cn("flex items-center gap-2.5 rounded-xl px-3 py-2 text-sm", target ? "bg-emerald-500/10" : "bg-muted/60")}
                >
                  {step.eligible ? (
                    <CircleCheck className={cn("size-4", target ? "text-emerald-500" : "text-muted-foreground")} />
                  ) : (
                    <CircleMinus className="size-4 text-muted-foreground" />
                  )}
                  <span className="w-4 font-mono text-xs text-muted-foreground">{index + 1}</span>
                  <span className={cn("font-medium", !step.eligible && "text-muted-foreground")}>{step.name}</span>
                  <span className="ml-auto truncate text-[11px] text-muted-foreground">
                    {target ? "写入这里" : step.eligible ? "失败时尝试" : step.reason}
                  </span>
                </div>
              );
            })}
          </div>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
