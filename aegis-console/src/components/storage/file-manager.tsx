"use client";

import { useMemo, useState, type ReactNode } from "react";
import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates, type inferParserType } from "nuqs";
import {
  ArrowDown,
  ArrowUp,
  ChevronLeft,
  ChevronRight,
  FolderOpen,
  FolderTree,
  Home,
  LayoutGrid,
  Loader2,
  Rows3,
  RotateCcw,
  Search,
  SearchX,
  SlidersHorizontal,
  Trash2,
  TriangleAlert,
  X
} from "lucide-react";
import { toast } from "sonner";
import { Field, Segmented } from "@/components/traffic/traffic-kit";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { ResizableGroup, ResizableHandle, ResizablePanel, usePanelLayout } from "@/components/ui/resizable";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import type { StorageBatchAction, StorageObject, StorageObjectFolder, StorageObjectListResult, StorageObjectQuery, StorageObjectSort } from "@/lib/api/types";
import { formatDate, formatDateTime, fromLocalDateValue } from "@/lib/datetime";
import { useBatchStorageObjectsMutation, useCleanupTrashMutation, useStorageCatalog, useStorageObjectsQuery } from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { useMediaQuery } from "@/lib/use-media-query";
import { cn } from "@/lib/utils";
import { FileDetail } from "./file-detail";
import {
  FileKindIcon,
  FileThumbnail,
  FolderIcon,
  KIND_LABELS,
  MasqueradeBadge,
  ObjectStatusBadge,
  baseName,
  evictThumbnailCache,
  folderSegments,
  parseSizeInput
} from "./file-shared";
import { FileTree } from "./file-tree";
import { StorageEmpty, attempt, errorText } from "./storage-kit";
import { formatSize } from "./storage-shared";

const PAGE_SIZE = { list: 50, grid: 48 } as const;
const TRASH_DAYS = 30;

/** 与后端内容类型的写法一致：斜杠结尾按大类前缀匹配 */
const TYPES = [
  { value: "all", label: "全部类型" },
  { value: "image/", label: KIND_LABELS.image },
  { value: "video/", label: KIND_LABELS.video },
  { value: "audio/", label: KIND_LABELS.audio },
  { value: "application/pdf", label: KIND_LABELS.pdf },
  { value: "text/", label: KIND_LABELS.text }
];

const STATUSES = ["active", "deleted", "pending_review", "all"] as const;
const STATUS_LABELS: Record<(typeof STATUSES)[number], string> = {
  active: "活跃",
  deleted: "回收站",
  pending_review: "待审核",
  all: "全部"
};
const SORTS = ["createdAt", "size", "fileName", "objectKey"] as const satisfies readonly StorageObjectSort[];
const SORT_LABELS: Record<(typeof SORTS)[number], string> = {
  createdAt: "上传时间",
  size: "大小",
  fileName: "文件名",
  objectKey: "对象键"
};

/** 位置、筛选、排序与分页都在地址里：刷新与分享链接都回到同一个画面 */
const PARAMS = {
  source: parseAsInteger,
  folder: parseAsString.withDefault(""),
  q: parseAsString.withDefault(""),
  type: parseAsString.withDefault("all"),
  status: parseAsStringLiteral(STATUSES).withDefault("active"),
  uploader: parseAsStringLiteral(["all", "user", "admin"] as const).withDefault("all"),
  owner: parseAsInteger,
  min: parseAsString.withDefault(""),
  max: parseAsString.withDefault(""),
  from: parseAsString.withDefault(""),
  to: parseAsString.withDefault(""),
  sort: parseAsStringLiteral(SORTS).withDefault("createdAt"),
  order: parseAsStringLiteral(["asc", "desc"] as const).withDefault("desc"),
  view: parseAsStringLiteral(["list", "grid"] as const).withDefault("list"),
  page: parseAsInteger.withDefault(1)
};
type Params = inferParserType<typeof PARAMS>;

const NO_ADVANCED = { uploader: null, min: null, max: null, from: null, to: null } as const;

function countAdvanced(params: Params) {
  return [params.uploader !== "all", params.min, params.max, params.from, params.to].filter(Boolean).length;
}

export function FileManagerPanel() {
  const { target } = useStorageScope();
  const [params, setParams] = useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
  const keyword = useDebouncedValue(params.q.trim());
  const [picked, setPicked] = useState<{ key: string; ids: ReadonlySet<number> }>({ key: "", ids: new Set() });
  const [detail, setDetail] = useState<StorageObject | null>(null);
  const [treeOpen, setTreeOpen] = useState(false);
  const wide = useMediaQuery("(min-width: 1024px)");
  const roomy = useMediaQuery("(min-width: 1440px)");
  const inlineDetail = roomy && detail !== null;
  const layout = usePanelLayout({
    id: "aegis-storage-files",
    panelIds: inlineDetail ? ["tree", "files", "detail"] : ["tree", "files"]
  });

  const limit = PAGE_SIZE[params.view];
  const page = Math.max(1, params.page);
  // 搜索命中散在各级目录里，按层看没有意义：有关键字就在当前目录下平铺
  const folderView = keyword === "";
  const query = useMemo<StorageObjectQuery>(
    () => ({
      configId: params.source ?? undefined,
      appId: target.kind === "platform" ? (params.owner ?? undefined) : undefined,
      folder: params.folder,
      folderView,
      keyword: keyword || undefined,
      contentType: params.type === "all" ? undefined : params.type,
      status: params.status === "all" ? undefined : params.status,
      uploaderType: params.uploader === "all" ? undefined : params.uploader,
      minSize: parseSizeInput(params.min),
      maxSize: parseSizeInput(params.max),
      createdFrom: fromLocalDateValue(params.from, "start") || undefined,
      createdTo: fromLocalDateValue(params.to, "end") || undefined,
      sort: params.sort,
      order: params.order,
      page,
      limit
    }),
    [params, target.kind, keyword, folderView, page, limit]
  );
  const objects = useStorageObjectsQuery(query);
  const items = objects.data?.items ?? [];
  const folders = objects.data?.folders ?? [];

  // 勾选跟着筛选条件走：条件一变，上一批勾选就不再算数。翻页与切视图则保留。
  const selectionKey = JSON.stringify({ ...query, page: 0, limit: 0, sort: "", order: "" });
  const selected = picked.key === selectionKey ? picked.ids : new Set<number>();
  const select = (ids: ReadonlySet<number>) => setPicked({ key: selectionKey, ids });
  const toggle = (id: number) => {
    const next = new Set(selected);
    if (!next.delete(id)) next.add(id);
    select(next);
  };
  const allOnPage = items.length > 0 && items.every((item) => selected.has(item.id));
  const togglePage = () => {
    const next = new Set(selected);
    for (const item of items) {
      if (allOnPage) next.delete(item.id);
      else next.add(item.id);
    }
    select(next);
  };

  /** 改动位置、筛选或排序都回到第一页 */
  const patch = (next: Partial<{ [K in keyof Params]: Params[K] | null }>) => setParams({ ...next, page: null });
  const goTo = (source: number | null, folder: string) => {
    setTreeOpen(false);
    patch({ source, folder });
  };

  const forget = (ids: number[]) => {
    const next = new Set(selected);
    for (const id of ids) {
      evictThumbnailCache(id);
      next.delete(id);
    }
    select(next);
    if (detail && ids.includes(detail.id)) setDetail(null);
  };

  const tree = (
    <FileTree
      selection={{ source: params.source, folder: params.folder }}
      scope={{ appId: query.appId, status: query.status }}
      onSelect={(next) => goTo(next.source, next.folder)}
    />
  );
  const detailView = detail ? (
    <FileDetail
      key={detail.id}
      object={items.find((item) => item.id === detail.id) ?? detail}
      onClose={inlineDetail ? () => setDetail(null) : undefined}
      onMutated={(id) => forget([id])}
    />
  ) : null;

  const listProps = { folders, items, selected, activeId: detail?.id, onFolder: (item: StorageObjectFolder) => goTo(params.source, item.path), onToggle: toggle, onOpen: setDetail };
  const files = (
    <div className="flex h-full min-h-0 flex-col">
      <FileToolbar params={params} patch={patch} onView={(view) => setParams({ view, page: null })} />
      <div className="flex min-h-10 flex-wrap items-center gap-2 border-b px-3 py-1.5">
        {!wide ? (
          <Button size="xs" variant="outline" onClick={() => setTreeOpen(true)}>
            <FolderTree />
            目录
          </Button>
        ) : null}
        <Breadcrumb source={params.source} folder={params.folder} onNavigate={goTo} />
        {objects.data ? (
          <span className="ml-auto text-xs text-muted-foreground tabular-nums">
            {describeScope(objects.data, params.status)}
          </span>
        ) : null}
      </div>
      {selected.size > 0 ? (
        <BatchBar ids={[...selected]} status={params.status} onClear={() => select(new Set())} onDone={forget} />
      ) : params.status === "deleted" ? (
        <TrashBar />
      ) : null}

      <div className="min-h-0 flex-1 overflow-y-auto">
        {objects.isLoading ? (
          <FileSkeleton view={params.view} />
        ) : !objects.data ? (
          <StorageEmpty icon={TriangleAlert} title={errorText(objects.error, "加载失败")} className="m-3 border-0" />
        ) : items.length === 0 && folders.length === 0 ? (
          <StorageEmpty
            icon={params.q || countAdvanced(params) || params.type !== "all" ? SearchX : FolderOpen}
            title={params.q || countAdvanced(params) || params.type !== "all" ? "暂无匹配文件" : params.status === "deleted" ? "回收站为空" : "暂无文件"}
            className="m-3 border-0"
            action={
              params.q || countAdvanced(params) || params.type !== "all" ? (
                <Button size="sm" variant="outline" onClick={() => patch({ q: null, type: null, ...NO_ADVANCED })}>
                  清除筛选
                </Button>
              ) : null
            }
          />
        ) : params.view === "grid" ? (
          <GridView {...listProps} />
        ) : (
          <ListView
            {...listProps}
            allSelected={allOnPage ? true : items.some((item) => selected.has(item.id)) ? "indeterminate" : false}
            onToggleAll={togglePage}
            sort={params.sort}
            order={params.order}
            onSort={(sort) => patch({ sort, order: params.sort === sort && params.order === "desc" ? "asc" : "desc" })}
          />
        )}
      </div>
      <Pagination
        page={page}
        pages={Math.max(1, Math.ceil((objects.data?.total ?? 0) / limit))}
        fetching={objects.isFetching}
        onPage={(next) => setParams({ page: next })}
      />
    </div>
  );

  return (
    <>
      <div className="h-[calc(100dvh-13rem)] min-h-[560px] overflow-hidden rounded-2xl border bg-card">
        {wide ? (
          <ResizableGroup orientation="horizontal" id="storage-files" defaultLayout={layout.defaultLayout} onLayoutChanged={layout.onLayoutChanged}>
            <ResizablePanel id="tree" defaultSize={256} minSize={200} maxSize={420} groupResizeBehavior="preserve-pixel-size">
              <div className="h-full overflow-y-auto">{tree}</div>
            </ResizablePanel>
            <ResizableHandle />
            <ResizablePanel id="files" minSize={420}>
              {files}
            </ResizablePanel>
            {inlineDetail ? (
              <>
                <ResizableHandle />
                <ResizablePanel id="detail" defaultSize={380} minSize={320} maxSize={560} groupResizeBehavior="preserve-pixel-size">
                  {detailView}
                </ResizablePanel>
              </>
            ) : null}
          </ResizableGroup>
        ) : (
          files
        )}
      </div>

      <Sheet open={!wide && treeOpen} onOpenChange={setTreeOpen}>
        <SheetContent side="left" className="w-[min(320px,85vw)] gap-0 overflow-y-auto p-0">
          <SheetTitle className="flex h-12 shrink-0 items-center border-b px-4 text-sm">目录</SheetTitle>
          {tree}
        </SheetContent>
      </Sheet>
      <Sheet open={!roomy && detail !== null} onOpenChange={(open) => !open && setDetail(null)}>
        <SheetContent side="right" className="w-[min(480px,100vw)] gap-0 p-0 sm:max-w-none">
          <SheetTitle className="sr-only">文件详情</SheetTitle>
          {!roomy ? detailView : null}
        </SheetContent>
      </Sheet>
    </>
  );
}

/** 当前位置（含子目录）在所选状态下的文件数与大小 */
function describeScope(data: StorageObjectListResult, status: Params["status"]) {
  const count = data.folders.reduce((sum, item) => sum + item.fileCount, data.total);
  const own =
    status === "active" ? data.summary.activeSize : status === "deleted" ? data.summary.deletedSize : status === "all" ? data.summary.totalSize : null;
  const files = `${count.toLocaleString()} 个文件`;
  // 接口不单独汇总待审核文件的大小
  return own === null ? files : `${files}，${formatSize(data.folders.reduce((sum, item) => sum + item.totalSize, own))}`;
}

type Patch = (next: Partial<{ [K in keyof Params]: Params[K] | null }>) => void;

/* ── 工具栏 ── */

function FileToolbar({ params, patch, onView }: { params: Params; patch: Patch; onView: (view: Params["view"]) => void }) {
  const { isPlatform } = useStorageScope();
  const apps = useAdminAppsQuery().data ?? [];
  const advanced = countAdvanced(params);
  return (
    <div className="flex flex-wrap items-center gap-2 border-b p-3">
      <div className="relative min-w-40 flex-1 sm:max-w-64">
        <Search className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input
          value={params.q}
          placeholder="搜索文件名或对象键"
          className="h-8 px-8 text-xs"
          onChange={(e) => patch({ q: e.target.value })}
        />
        {params.q ? (
          <button
            type="button"
            aria-label="清除搜索"
            className="absolute top-1/2 right-2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
            onClick={() => patch({ q: null })}
          >
            <X className="size-3.5" />
          </button>
        ) : null}
      </div>
      <Segmented
        ariaLabel="状态"
        value={params.status}
        onChange={(status) => patch({ status })}
        options={STATUSES.map((value) => ({ value, label: STATUS_LABELS[value] }))}
      />
      <Select value={params.type} onValueChange={(type) => patch({ type })}>
        <SelectTrigger size="sm" className="w-28 text-xs" aria-label="文件类型">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {TYPES.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {isPlatform ? (
        <Select
          value={params.owner === null ? "all" : String(params.owner)}
          onValueChange={(value) => patch({ owner: value === "all" ? null : Number(value) })}
        >
          <SelectTrigger size="sm" className="w-36 text-xs" aria-label="应用">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部应用</SelectItem>
            {apps.map((app) => (
              <SelectItem key={app.id} value={String(app.id)}>
                {app.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : null}
      <Popover>
        <PopoverTrigger asChild>
          <Button size="sm" variant={advanced > 0 ? "secondary" : "outline"}>
            <SlidersHorizontal className="size-3.5" />
            筛选
            {advanced > 0 ? <span className="tabular-nums">{advanced}</span> : null}
          </Button>
        </PopoverTrigger>
        <PopoverContent align="end" className="w-80 space-y-4">
          <Field label="上传者">
            <Segmented
              ariaLabel="上传者"
              value={params.uploader}
              onChange={(uploader) => patch({ uploader })}
              options={[
                { value: "all", label: "全部" },
                { value: "user", label: "用户" },
                { value: "admin", label: "管理员" }
              ]}
            />
          </Field>
          <Field label="大小">
            <Range
              from={<Input value={params.min} placeholder="100 KB" aria-label="最小" className="h-8 text-xs" onChange={(e) => patch({ min: e.target.value })} />}
              to={<Input value={params.max} placeholder="10 MB" aria-label="最大" className="h-8 text-xs" onChange={(e) => patch({ max: e.target.value })} />}
            />
          </Field>
          <Field label="上传时间">
            <Range
              from={<Input type="date" value={params.from} aria-label="开始日期" className="h-8 text-xs" onChange={(e) => patch({ from: e.target.value })} />}
              to={<Input type="date" value={params.to} aria-label="结束日期" className="h-8 text-xs" onChange={(e) => patch({ to: e.target.value })} />}
            />
          </Field>
          <Button size="sm" variant="ghost" className="w-full" disabled={advanced === 0} onClick={() => patch(NO_ADVANCED)}>
            <RotateCcw className="size-3.5" />
            重置
          </Button>
        </PopoverContent>
      </Popover>
      <div className="ml-auto flex items-center gap-2">
        {/* 列表视图点表头排序，网格视图没有表头 */}
        {params.view === "grid" ? (
          <>
            <Select value={params.sort} onValueChange={(sort) => patch({ sort: sort as Params["sort"] })}>
              <SelectTrigger size="sm" className="w-28 text-xs" aria-label="排序">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SORTS.map((value) => (
                  <SelectItem key={value} value={value}>
                    {SORT_LABELS[value]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button
              size="icon-sm"
              variant="outline"
              aria-label={params.order === "asc" ? "升序" : "降序"}
              onClick={() => patch({ order: params.order === "asc" ? "desc" : "asc" })}
            >
              {params.order === "asc" ? <ArrowUp className="size-3.5" /> : <ArrowDown className="size-3.5" />}
            </Button>
          </>
        ) : null}
        <Segmented
          ariaLabel="视图"
          value={params.view}
          onChange={onView}
          options={[
            { value: "list", label: <Rows3 aria-label="列表" className="size-3.5" /> },
            { value: "grid", label: <LayoutGrid aria-label="网格" className="size-3.5" /> }
          ]}
        />
      </div>
    </div>
  );
}

function Range({ from, to }: { from: ReactNode; to: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2 text-xs text-muted-foreground">
      {from}
      至
      {to}
    </div>
  );
}

function Breadcrumb({ source, folder, onNavigate }: { source: number | null; folder: string; onNavigate: (source: number | null, folder: string) => void }) {
  const { nameOf } = useStorageCatalog();
  const crumbs = [
    ...(source !== null ? [{ name: nameOf(source), source, path: "" }] : []),
    ...folderSegments(folder).map((item) => ({ ...item, source }))
  ];
  return (
    <nav aria-label="目录路径" className="flex min-w-0 flex-wrap items-center gap-0.5 text-xs">
      <button
        type="button"
        aria-label="全部文件"
        onClick={() => onNavigate(null, "")}
        className="grid size-6 place-items-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
      >
        <Home className="size-3.5" />
      </button>
      {crumbs.map((item, index) => (
        <span key={`${item.source}:${item.path}`} className="flex min-w-0 items-center gap-0.5">
          <ChevronRight className="size-3 shrink-0 text-muted-foreground/60" />
          <button
            type="button"
            aria-current={index === crumbs.length - 1 ? "location" : undefined}
            onClick={() => onNavigate(item.source, item.path)}
            className={cn(
              "max-w-40 truncate rounded-md px-1.5 py-1 transition-colors hover:bg-muted",
              index === crumbs.length - 1 ? "font-medium" : "text-muted-foreground"
            )}
          >
            {item.name}
          </button>
        </span>
      ))}
    </nav>
  );
}

/* ── 批量与回收站 ── */

const ACTION_LABELS: Record<StorageBatchAction, string> = { delete: "移入回收站", restore: "恢复", purge: "彻底删除" };

function BatchBar({
  ids,
  status,
  onClear,
  onDone
}: {
  ids: number[];
  status: Params["status"];
  onClear: () => void;
  onDone: (ids: number[]) => void;
}) {
  const { can } = useStorageScope();
  const batch = useBatchStorageObjectsMutation();
  const [purging, setPurging] = useState(false);
  const trashed = status === "deleted";

  async function run(action: StorageBatchAction) {
    await attempt(
      async () => {
        const result = await batch.mutateAsync({ action, ids });
        onDone(ids);
        // 报服务端实际处理的个数，与勾选数不同时另外说明
        toast.success(
          `已${ACTION_LABELS[action]} ${result.affected} 个文件`,
          result.skipped > 0 ? { description: `跳过 ${result.skipped} 个` } : undefined
        );
      },
      { failure: "操作失败" }
    );
  }

  return (
    <div className="flex flex-wrap items-center gap-2 border-b bg-muted/50 px-3 py-2 text-xs">
      <span className="font-medium tabular-nums">已选 {ids.length} 个</span>
      <Button size="xs" variant="ghost" onClick={onClear}>
        取消选择
      </Button>
      <div className="ml-auto flex items-center gap-2">
        {batch.isPending ? <Loader2 className="size-3.5 animate-spin text-muted-foreground" /> : null}
        {(trashed || status === "all") && can("file.restore") ? (
          <Button size="xs" variant="outline" disabled={batch.isPending} onClick={() => run("restore")}>
            <RotateCcw />
            恢复
          </Button>
        ) : null}
        {trashed && can("file.purge") ? (
          <Button size="xs" variant="destructive" disabled={batch.isPending} onClick={() => setPurging(true)}>
            <Trash2 />
            彻底删除
          </Button>
        ) : null}
        {!trashed && can("file.delete") ? (
          <Button size="xs" variant="destructive" disabled={batch.isPending} onClick={() => run("delete")}>
            <Trash2 />
            移入回收站
          </Button>
        ) : null}
      </div>
      <PurgeDialog open={purging} title={`彻底删除 ${ids.length} 个文件？删除后无法恢复。`} onOpenChange={setPurging} onConfirm={() => run("purge")} />
    </div>
  );
}

function TrashBar() {
  const { isPlatform, can } = useStorageScope();
  const cleanup = useCleanupTrashMutation();
  const [confirming, setConfirming] = useState(false);
  if (!can("file.purge")) return null;
  return (
    <div className="flex items-center justify-end border-b px-3 py-2">
      <Button size="xs" variant="outline" disabled={cleanup.isPending} onClick={() => setConfirming(true)}>
        {cleanup.isPending ? <Loader2 className="animate-spin" /> : <Trash2 />}
        清理 {TRASH_DAYS} 天前的文件
      </Button>
      <PurgeDialog
        open={confirming}
        title={`彻底删除${isPlatform ? "全部应用" : "该应用"}回收站中 ${TRASH_DAYS} 天前的文件？删除后无法恢复。`}
        onOpenChange={setConfirming}
        onConfirm={() =>
          attempt(
            async () => {
              const result = await cleanup.mutateAsync(TRASH_DAYS);
              toast.success(`已清理 ${result.deleted} 个文件`);
            },
            { failure: "清理失败" }
          )
        }
      />
    </div>
  );
}

function PurgeDialog({ open, title, onOpenChange, onConfirm }: { open: boolean; title: string; onOpenChange: (open: boolean) => void; onConfirm: () => void }) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>取消</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={onConfirm}>
            彻底删除
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/* ── 视图 ── */

type ViewProps = {
  folders: StorageObjectFolder[];
  items: StorageObject[];
  selected: ReadonlySet<number>;
  activeId?: number;
  onFolder: (folder: StorageObjectFolder) => void;
  onToggle: (id: number) => void;
  onOpen: (object: StorageObject) => void;
};

function nameOfFile(object: StorageObject) {
  return object.fileName || baseName(object.objectKey);
}

const LIST_COLUMNS = "grid grid-cols-[16px_minmax(0,1fr)_76px] items-center gap-3 px-3 md:grid-cols-[16px_minmax(0,1fr)_76px_92px]";

function ListView({
  folders,
  items,
  selected,
  activeId,
  allSelected,
  sort,
  order,
  onFolder,
  onToggle,
  onToggleAll,
  onOpen,
  onSort
}: ViewProps & {
  allSelected: boolean | "indeterminate";
  sort: Params["sort"];
  order: Params["order"];
  onToggleAll: () => void;
  onSort: (sort: Params["sort"]) => void;
}) {
  const header = (key: Params["sort"], label: string, className?: string) => (
    <button type="button" onClick={() => onSort(key)} className={cn("flex items-center gap-1 hover:text-foreground", className)}>
      {label}
      {sort === key ? order === "asc" ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" /> : null}
    </button>
  );
  return (
    <div>
      <div className={cn(LIST_COLUMNS, "sticky top-0 z-10 h-9 border-b bg-card text-xs text-muted-foreground")}>
        <Checkbox checked={allSelected} onCheckedChange={onToggleAll} aria-label="全选本页" disabled={items.length === 0} />
        {header("fileName", "名称")}
        {header("size", "大小", "justify-end")}
        {header("createdAt", "上传时间", "hidden justify-end md:flex")}
      </div>
      <ul className="p-1">
        {folders.map((item) => (
          <li key={item.path}>
            <button type="button" onClick={() => onFolder(item)} className={cn(LIST_COLUMNS, "h-11 w-full rounded-lg px-2 text-left text-xs transition-colors hover:bg-muted/60")}>
              <span aria-hidden />
              <span className="flex min-w-0 items-center gap-3">
                <span className="grid size-8 shrink-0 place-items-center">
                  <FolderIcon className="size-5" />
                </span>
                <span className="truncate text-sm font-medium">{item.name}</span>
              </span>
              <span className="text-right text-muted-foreground tabular-nums">{formatSize(item.totalSize)}</span>
              <span className="hidden text-right text-muted-foreground tabular-nums md:block">{item.fileCount.toLocaleString()} 个</span>
            </button>
          </li>
        ))}
        {items.map((object) => {
          const name = nameOfFile(object);
          const checked = selected.has(object.id);
          return (
            <li
              key={object.id}
              className={cn(
                LIST_COLUMNS,
                "h-12 rounded-lg px-2 text-xs transition-colors hover:bg-muted/60",
                (checked || activeId === object.id) && "bg-muted"
              )}
            >
              <Checkbox checked={checked} onCheckedChange={() => onToggle(object.id)} aria-label={`选择 ${name}`} />
              <button type="button" onClick={() => onOpen(object)} className="flex h-full min-w-0 items-center gap-3 text-left">
                <FileThumbnail object={object} size={96} className="size-8 shrink-0 rounded-md" iconClassName="size-4" />
                <span className="min-w-0 flex-1">
                  <span className="flex items-center gap-1.5">
                    <span className="truncate text-sm font-medium">{name}</span>
                    {object.status !== "active" ? <ObjectStatusBadge status={object.status} /> : null}
                    <MasqueradeBadge metadata={object.metadata} />
                  </span>
                  <span className="block truncate font-mono text-[11px] text-muted-foreground">{object.objectKey}</span>
                </span>
              </button>
              <span className="text-right text-muted-foreground tabular-nums">{formatSize(object.size)}</span>
              <span className="hidden text-right text-muted-foreground tabular-nums md:block" title={formatDateTime(object.createdAt)}>
                {formatDate(object.createdAt)}
              </span>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

const GRID = "grid grid-cols-[repeat(auto-fill,minmax(148px,1fr))] gap-3 p-3";

function GridView({ folders, items, selected, activeId, onFolder, onToggle, onOpen }: ViewProps) {
  return (
    <div className={GRID}>
      {folders.map((item) => (
        <button
          key={item.path}
          type="button"
          onClick={() => onFolder(item)}
          className="flex flex-col justify-between rounded-xl border p-3 text-left transition-colors hover:border-foreground/25"
        >
          <FolderIcon className="size-8" />
          <span className="mt-4 w-full">
            <span className="block truncate text-xs font-medium">{item.name}</span>
            <span className="block truncate text-[11px] text-muted-foreground tabular-nums">
              {item.fileCount.toLocaleString()} 个，{formatSize(item.totalSize)}
            </span>
          </span>
        </button>
      ))}
      {items.map((object) => {
        const name = nameOfFile(object);
        const checked = selected.has(object.id);
        return (
          <div
            key={object.id}
            className={cn(
              "group relative overflow-hidden rounded-xl border transition-colors hover:border-foreground/25",
              (checked || activeId === object.id) && "border-foreground/60 hover:border-foreground/60"
            )}
          >
            <Checkbox
              checked={checked}
              onCheckedChange={() => onToggle(object.id)}
              aria-label={`选择 ${name}`}
              className={cn(
                "absolute top-2 left-2 z-10 bg-card transition-opacity dark:bg-card",
                !checked && "opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
              )}
            />
            {object.status !== "active" ? (
              <div className="absolute top-2 right-2 z-10">
                <ObjectStatusBadge status={object.status} />
              </div>
            ) : null}
            <button type="button" onClick={() => onOpen(object)} className="block w-full text-left">
              <FileThumbnail object={object} size={256} className="aspect-[4/3] w-full" />
              <span className="block px-2.5 py-2">
                <span className="flex items-center gap-1.5">
                  <FileKindIcon contentType={object.contentType} className="size-3.5" />
                  <span className="min-w-0 flex-1 truncate text-xs font-medium">{name}</span>
                </span>
                <span className="mt-0.5 flex justify-between text-[11px] text-muted-foreground tabular-nums">
                  <span>{formatSize(object.size)}</span>
                  <span>{formatDate(object.createdAt)}</span>
                </span>
              </span>
            </button>
          </div>
        );
      })}
    </div>
  );
}

function FileSkeleton({ view }: { view: Params["view"] }) {
  if (view === "grid") {
    return (
      <div className={GRID}>
        {Array.from({ length: 12 }).map((_, index) => (
          <Skeleton key={index} className="aspect-[4/5] rounded-xl" />
        ))}
      </div>
    );
  }
  return (
    <div className="space-y-2 p-3">
      {Array.from({ length: 10 }).map((_, index) => (
        <Skeleton key={index} className="h-10 rounded-lg" />
      ))}
    </div>
  );
}

function Pagination({ page, pages, fetching, onPage }: { page: number; pages: number; fetching: boolean; onPage: (page: number) => void }) {
  return (
    <div className="flex h-11 shrink-0 items-center justify-end gap-2 border-t px-3 text-xs text-muted-foreground">
      {fetching ? <Loader2 className="mr-auto size-3.5 animate-spin" /> : null}
      <span className="tabular-nums">
        {page} / {pages}
      </span>
      <Button size="icon-xs" variant="outline" aria-label="上一页" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        <ChevronLeft />
      </Button>
      <Button size="icon-xs" variant="outline" aria-label="下一页" disabled={page >= pages} onClick={() => onPage(page + 1)}>
        <ChevronRight />
      </Button>
    </div>
  );
}
