"use client";

import { useState, type ReactNode } from "react";
import {
  ArrowRight,
  Check,
  CirclePause,
  CirclePlay,
  CircleX,
  CornerDownRight,
  Loader2,
  Plus,
  RotateCcw,
  TriangleAlert,
  Truck,
  Unlink
} from "lucide-react";
import { SwitchRow } from "@/components/apps/app-config-primitives";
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
import { Progress } from "@/components/ui/progress";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import type { StorageConfigOverview, StorageMigration, StorageMigrationStatus, StorageProviderMeta } from "@/lib/api/storage-center";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import {
  useClearStorageRedirectMutation,
  useControlStorageMigrationMutation,
  useCreateStorageMigrationMutation,
  useStorageCatalog,
  useStorageMigrationsQuery
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { GroupLabel, SourceLabel, StorageCard, StorageEmpty, attempt, errorText } from "./storage-kit";
import { StateBadge, StorageBrandBadge, formatSize, providerMeta } from "./storage-shared";
import type { StorageNavigate } from "./storage-shell";

const STATUS_META: Record<StorageMigrationStatus, { label: string; variant: "success" | "warning" | "danger" | "info" | "outline" }> = {
  pending: { label: "排队中", variant: "info" },
  running: { label: "迁移中", variant: "info" },
  paused: { label: "已暂停", variant: "warning" },
  completed: { label: "已完成", variant: "success" },
  failed: { label: "已失败", variant: "danger" },
  cancelled: { label: "已取消", variant: "outline" }
};

/** 处理过的对象数与百分比。没有对象的任务完成后直接算 100%。 */
export function migrationProgress(migration: StorageMigration) {
  const done = migration.copiedObjects + migration.skippedObjects + migration.failedObjects;
  const percent =
    migration.totalObjects > 0
      ? Math.min(100, (done / migration.totalObjects) * 100)
      : migration.status === "completed"
        ? 100
        : 0;
  return { done, percent };
}

function isOpen(migration: StorageMigration) {
  return ["pending", "running", "paused", "failed"].includes(migration.status);
}

export function StorageMigrationsPanel({ onNavigate }: { onNavigate: StorageNavigate }) {
  const { can } = useStorageScope();
  const { sources, nameOf } = useStorageCatalog();
  const migrations = useStorageMigrationsQuery();
  const clearRedirect = useClearStorageRedirectMutation();
  const [creating, setCreating] = useState(false);

  if (migrations.isLoading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-36 rounded-2xl" />
        <Skeleton className="h-36 rounded-2xl" />
      </div>
    );
  }
  if (!migrations.data) return <StorageEmpty icon={TriangleAlert} title={errorText(migrations.error, "加载失败")} />;

  const items = migrations.data;
  const open = items.filter(isOpen);
  const history = items.filter((item) => !isOpen(item));
  const redirected = sources.filter((item) => item.redirect_config_id);
  // 要选源与目标，得先看得到存储源
  const createButton =
    can("migration.write") && can("config.read") ? (
      <Button size="sm" onClick={() => setCreating(true)}>
        <Plus className="size-3.5" />
        新建迁移
      </Button>
    ) : null;

  return (
    <div className="space-y-5">
      {items.length === 0 ? (
        <StorageEmpty icon={Truck} title="暂无迁移任务" action={createButton} />
      ) : (
        <>
          {createButton ? <div className="flex justify-end">{createButton}</div> : null}
          {open.length > 0 ? (
            <section className="space-y-2.5">
              <GroupLabel count={open.length}>进行中</GroupLabel>
              <div className="grid gap-4 xl:grid-cols-2">
                {open.map((item) => (
                  <MigrationCard key={item.id} migration={item} />
                ))}
              </div>
            </section>
          ) : null}
          {history.length > 0 ? (
            <section className="space-y-2.5">
              <GroupLabel count={history.length}>历史</GroupLabel>
              <ul className="divide-y overflow-hidden rounded-2xl border bg-card">
                {history.map((item) => (
                  <HistoryRow key={item.id} migration={item} />
                ))}
              </ul>
            </section>
          ) : null}
        </>
      )}

      {redirected.length > 0 ? (
        <StorageCard title="读取转向" icon={CornerDownRight}>
          <ul className="-mx-2 space-y-0.5">
            {redirected.map((item) => (
              <li key={item.id} className="flex min-w-0 items-center gap-2 px-2 py-1.5">
                <SourceLabel id={item.id} provider={item.provider} name={item.config_name} />
                <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                <SourceLabel id={item.redirect_config_id} name={nameOf(item.redirect_config_id)} />
                {can("config.write") ? (
                  <Button
                    size="xs"
                    variant="ghost"
                    className="ml-auto"
                    disabled={clearRedirect.isPending}
                    onClick={() => attempt(() => clearRedirect.mutateAsync(item.id), { success: "已撤销读取转向", failure: "撤销失败" })}
                  >
                    <Unlink />
                    撤销
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        </StorageCard>
      ) : null}

      <CreateSheet
        open={creating}
        busy={new Set(items.filter((item) => ["pending", "running", "paused"].includes(item.status)).map((item) => item.sourceConfigId))}
        onOpenChange={setCreating}
        onAddSource={() => onNavigate("sources")}
      />
    </div>
  );
}

function Route({ migration }: { migration: StorageMigration }) {
  return (
    <div className="flex min-w-0 items-center gap-2">
      <SourceLabel id={migration.sourceConfigId} name={migration.sourceName} />
      <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
      <SourceLabel id={migration.targetConfigId} name={migration.targetName} />
    </div>
  );
}

function Losses({ migration }: { migration: StorageMigration }) {
  return (
    <>
      {migration.recoveredObjects ? <span>副本恢复 {migration.recoveredObjects.toLocaleString()}</span> : null}
      {migration.skippedObjects ? (
        <span className="text-amber-600 dark:text-amber-400">源已丢失 {migration.skippedObjects.toLocaleString()}</span>
      ) : null}
      {migration.failedObjects ? (
        <span className="text-red-600 dark:text-red-400">失败 {migration.failedObjects.toLocaleString()}</span>
      ) : null}
    </>
  );
}

function MigrationCard({ migration }: { migration: StorageMigration }) {
  const { can } = useStorageScope();
  const control = useControlStorageMigrationMutation();
  const { done, percent } = migrationProgress(migration);
  const meta = STATUS_META[migration.status];
  const active = migration.status === "running" || migration.status === "pending";
  const act = (action: "pause" | "resume" | "cancel") =>
    attempt(() => control.mutateAsync({ id: migration.id, action }), { failure: "操作失败" });

  return (
    <StorageCard bodyClassName="space-y-4">
      <div className="flex items-start justify-between gap-3">
        <Route migration={migration} />
        <Badge variant={meta.variant} size="sm" className="shrink-0 gap-1">
          {active ? <Loader2 className="size-3 animate-spin" /> : null}
          {meta.label}
        </Badge>
      </div>

      <div className="space-y-2">
        <div className="flex items-baseline justify-between tabular-nums">
          <span className="text-2xl leading-none font-semibold tracking-tight">{Math.floor(percent)}%</span>
          <span className="text-xs text-muted-foreground">
            {formatSize(migration.copiedBytes)} / {formatSize(migration.totalBytes)}
          </span>
        </div>
        <Progress value={percent} className="h-2" />
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground tabular-nums">
          <span>
            {done.toLocaleString()} / {migration.totalObjects.toLocaleString()} 个
          </span>
          <Losses migration={migration} />
          <span className="ml-auto" title={formatDateTime(migration.createdAt)}>
            {formatRelative(migration.startedAt ?? migration.createdAt)}开始
          </span>
        </div>
      </div>

      {migration.lastError ? (
        <div className="rounded-lg bg-red-500/10 px-2.5 py-1.5 font-mono text-[11px] break-all text-red-700 dark:text-red-300">
          {migration.lastError}
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-1.5">
        {migration.setRedirect ? (
          <Badge variant="outline" size="sm">
            完成后读取转向
          </Badge>
        ) : null}
        {migration.deleteSource ? (
          <Badge variant="outline" size="sm">
            删除源对象
          </Badge>
        ) : null}
        {can("migration.write") ? (
          <div className="ml-auto flex items-center gap-1">
            {active ? (
              <Button size="xs" variant="outline" disabled={control.isPending} onClick={() => act("pause")}>
                <CirclePause />
                暂停
              </Button>
            ) : (
              <Button size="xs" variant="outline" disabled={control.isPending} onClick={() => act("resume")}>
                {migration.status === "failed" ? <RotateCcw /> : <CirclePlay />}
                {migration.status === "failed" ? "重试" : "继续"}
              </Button>
            )}
            <Button size="xs" variant="ghost" className="text-destructive" disabled={control.isPending} onClick={() => act("cancel")}>
              <CircleX />
              取消
            </Button>
          </div>
        ) : null}
      </div>
    </StorageCard>
  );
}

function HistoryRow({ migration }: { migration: StorageMigration }) {
  const meta = STATUS_META[migration.status];
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1.5 px-4 py-3">
      <Route migration={migration} />
      <div className="ml-auto flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground tabular-nums">
        <span>
          {migration.copiedObjects.toLocaleString()} 个，{formatSize(migration.copiedBytes)}
        </span>
        <Losses migration={migration} />
        {migration.createdBy ? <span>{migration.createdBy}</span> : null}
        <span title={formatDateTime(migration.finishedAt ?? migration.createdAt)}>
          {formatRelative(migration.finishedAt ?? migration.createdAt)}
        </span>
        <Badge variant={meta.variant} size="sm">
          {meta.label}
        </Badge>
      </div>
    </li>
  );
}

/* ── 新建 ── */

type PickItem = {
  item: StorageConfigOverview;
  /** 不可选时的原因 */
  blocked?: string;
};

function CreateSheet({
  open,
  busy,
  onOpenChange,
  onAddSource
}: {
  open: boolean;
  busy: Set<number>;
  onOpenChange: (open: boolean) => void;
  onAddSource: () => void;
}) {
  const { can } = useStorageScope();
  const { overviews, providers } = useStorageCatalog();
  const create = useCreateStorageMigrationMutation();
  const [sourceId, setSourceId] = useState<number | null>(null);
  const [targetId, setTargetId] = useState<number | null>(null);
  const [setRedirect, setSetRedirect] = useState(true);
  const [deleteSource, setDeleteSource] = useState(false);
  const [confirming, setConfirming] = useState(false);

  const sourceItems: PickItem[] = overviews.map((item) => ({
    item,
    blocked: busy.has(item.config.id) ? "迁移进行中" : (item.usage?.objects ?? 0) === 0 ? "没有对象" : undefined
  }));
  const targetItems: PickItem[] = overviews
    .filter((item) => item.config.id !== sourceId)
    .map((item) => ({ item, blocked: item.config.enabled ? undefined : "已停用" }));
  const source = overviews.find((item) => item.config.id === sourceId);
  const target = overviews.find((item) => item.config.id === targetId);

  const close = (next: boolean) => {
    if (!next) {
      setSourceId(null);
      setTargetId(null);
      setSetRedirect(true);
      setDeleteSource(false);
    }
    onOpenChange(next);
  };

  async function start() {
    if (!sourceId || !targetId) return;
    const done = await attempt(
      () =>
        create.mutateAsync({
          sourceConfigId: sourceId,
          targetConfigId: targetId,
          setRedirect,
          deleteSource: setRedirect && deleteSource
        }),
      { success: "迁移已开始", failure: "创建失败" }
    );
    setConfirming(false);
    if (done) close(false);
  }

  return (
    <Sheet open={open} onOpenChange={close}>
      <SheetContent side="right" className="w-[min(560px,100vw)] gap-0 p-0 sm:max-w-none">
        <SheetHeader className="border-b px-5 py-4">
          <SheetTitle className="text-base">新建迁移</SheetTitle>
        </SheetHeader>
        <div className="min-h-0 flex-1 space-y-6 overflow-y-auto px-5 py-5">
          <PickList
            title="源存储"
            items={sourceItems}
            selected={sourceId}
            providers={providers}
            onSelect={(id) => {
              setSourceId(id);
              if (id === targetId) setTargetId(null);
            }}
          />
          <PickList
            title="目标存储"
            items={targetItems}
            selected={targetId}
            providers={providers}
            onSelect={setTargetId}
            empty={
              can("config.write") ? (
                <Button size="sm" variant="outline" onClick={onAddSource}>
                  <Plus className="size-3.5" />
                  添加存储源
                </Button>
              ) : null
            }
          />
          <div className="space-y-2">
            <SwitchRow
              label="完成后读取转向目标"
              checked={setRedirect}
              onChange={(next) => {
                setSetRedirect(next);
                if (!next) setDeleteSource(false);
              }}
            />
            <SwitchRow label="删除源对象" checked={deleteSource} disabled={!setRedirect} onChange={setDeleteSource} />
          </div>
        </div>
        <div className="flex items-center gap-3 border-t px-5 py-3">
          {source?.usage ? (
            <span className="text-xs text-muted-foreground tabular-nums">
              {source.usage.objects.toLocaleString()} 个对象，{formatSize(source.usage.usedBytes)}
            </span>
          ) : null}
          <div className="ml-auto flex gap-2">
            <Button variant="ghost" onClick={() => close(false)}>
              取消
            </Button>
            <Button disabled={!source || !target || create.isPending} onClick={() => setConfirming(true)}>
              {create.isPending ? <Loader2 className="size-4 animate-spin" /> : <Truck className="size-4" />}
              开始迁移
            </Button>
          </div>
        </div>
      </SheetContent>

      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              将 {source?.config.config_name} 的对象迁移到 {target?.config.config_name}
              {setRedirect && deleteSource ? "，并删除源对象" : ""}？
            </AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction onClick={start}>开始</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Sheet>
  );
}

/** 可点选的存储源列表。不可选的照样列出并写明原因。 */
function PickList({
  title,
  items,
  selected,
  providers,
  onSelect,
  empty
}: {
  title: string;
  items: PickItem[];
  selected: number | null;
  providers?: StorageProviderMeta[];
  onSelect: (id: number) => void;
  empty?: ReactNode;
}) {
  return (
    <section className="space-y-2">
      <GroupLabel>{title}</GroupLabel>
      <div className="space-y-1.5" role="radiogroup" aria-label={title}>
        {items.map(({ item, blocked }) => {
          const source = item.config;
          const active = selected === source.id;
          const meta = providerMeta(providers, source.provider);
          return (
            <button
              key={source.id}
              type="button"
              role="radio"
              aria-checked={active}
              disabled={Boolean(blocked)}
              onClick={() => onSelect(source.id)}
              className={cn(
                "flex w-full items-center gap-3 rounded-xl border bg-card px-3 py-2.5 text-left transition-colors",
                "hover:border-foreground/25 disabled:cursor-not-allowed disabled:opacity-50 disabled:hover:border-border",
                active && "border-foreground/60 bg-muted/50 hover:border-foreground/60"
              )}
            >
              <StorageBrandBadge meta={meta} provider={source.provider} size="sm" />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{source.config_name}</span>
                <span className="block truncate text-[11px] text-muted-foreground tabular-nums">
                  {item.usage
                    ? `${item.usage.objects.toLocaleString()} 个对象，${formatSize(item.usage.usedBytes)}`
                    : (meta?.name ?? source.provider)}
                </span>
              </span>
              {blocked ? (
                <span className="shrink-0 text-[11px] text-muted-foreground">{blocked}</span>
              ) : (
                <StateBadge state={source.enabled ? item.state : "disabled"} />
              )}
              <span
                className={cn(
                  "grid size-5 shrink-0 place-items-center rounded-full border",
                  active && "border-foreground bg-foreground text-background"
                )}
              >
                {active ? <Check className="size-3" /> : null}
              </span>
            </button>
          );
        })}
      </div>
      {items.every((item) => item.blocked) ? (
        <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
          暂无可选存储源
          {empty}
        </div>
      ) : null}
    </section>
  );
}
