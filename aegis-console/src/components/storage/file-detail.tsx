"use client";

import { useState, type ReactNode } from "react";
import { Copy, Download, ExternalLink, Link2, Loader2, RotateCcw, Trash2, X } from "lucide-react";
import { toast } from "sonner";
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
import { LightboxOverlay } from "@/components/ui/image-lightbox";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import type { StorageBatchAction, StorageObject } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import {
  useBatchStorageObjectsMutation,
  useStorageCatalog,
  useStorageObjectLinkMutation,
  useStorageObjectPreviewQuery
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import {
  FileKindIcon,
  FileThumbnail,
  KIND_LABELS,
  MasqueradeBadge,
  ObjectStatusBadge,
  baseName,
  evictThumbnailCache,
  fileKindOf
} from "./file-shared";
import { attempt } from "./storage-kit";
import { formatSize } from "./storage-shared";

/** 文件详情。宽屏是右侧一栏，窄屏放在抽屉里；调用方按对象 ID 设 key，换文件即重置。 */
export function FileDetail({
  object,
  onClose,
  onMutated
}: {
  object: StorageObject;
  onClose?: () => void;
  onMutated: (objectId: number) => void;
}) {
  const { isPlatform, can } = useStorageScope();
  const { nameOf } = useStorageCatalog();
  const apps = useAdminAppsQuery().data;
  const link = useStorageObjectLinkMutation();
  const mutate = useBatchStorageObjectsMutation();
  const [purging, setPurging] = useState(false);

  const kind = fileKindOf(object.contentType);
  const name = object.fileName || baseName(object.objectKey);
  const deleted = object.status === "deleted";
  const metadata = object.metadata ?? {};

  async function copy(value: string, label: string) {
    try {
      await navigator.clipboard.writeText(value);
      toast.success(`${label}已复制`);
    } catch {
      toast.error("复制失败");
    }
  }

  async function run(action: StorageBatchAction, success: string) {
    const done = await attempt(() => mutate.mutateAsync({ action, ids: [object.id] }), { success, failure: "操作失败" });
    if (!done) return;
    evictThumbnailCache(object.id);
    onMutated(object.id);
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex min-h-12 items-center gap-2 border-b px-4 py-2">
        <FileKindIcon contentType={object.contentType} />
        <h3 className={cn("min-w-0 flex-1 truncate text-sm font-semibold", !onClose && "pr-8")} title={name}>
          {name}
        </h3>
        {onClose ? (
          <Button size="icon-xs" variant="ghost" aria-label="关闭详情" onClick={onClose}>
            <X />
          </Button>
        ) : null}
      </header>

      <div className="min-h-0 flex-1 space-y-5 overflow-y-auto p-4">
        <Preview object={object} name={name} />

        <div className="flex flex-wrap items-center gap-1.5">
          <ObjectStatusBadge status={object.status} />
          <Badge variant="outline" size="sm">
            {KIND_LABELS[kind]}
          </Badge>
          <Badge variant="outline" size="sm">
            {formatSize(object.size)}
          </Badge>
          <MasqueradeBadge metadata={metadata} />
        </div>

        {can("file.download") ? (
          <div className="grid grid-cols-2 gap-2">
            <Button
              size="sm"
              disabled={link.isPending}
              onClick={() =>
                attempt(
                  async () => {
                    const { url } = await link.mutateAsync({ objectId: object.id, download: true, expiresIn: 600 });
                    window.open(url, "_blank", "noopener,noreferrer");
                  },
                  { failure: "生成下载地址失败" }
                )
              }
            >
              {link.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
              下载
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={link.isPending}
              onClick={() =>
                attempt(async () => copy((await link.mutateAsync({ objectId: object.id, expiresIn: 3600 })).url, "1 小时有效的链接"), {
                  failure: "生成链接失败"
                })
              }
            >
              <Link2 className="size-3.5" />
              复制临时链接
            </Button>
          </div>
        ) : null}

        <dl className="space-y-3 text-xs">
          <Fact label="对象键" mono>
            <span className="min-w-0 flex-1 break-all">{object.objectKey}</span>
            <Button size="icon-xs" variant="ghost" className="-my-1 text-muted-foreground" aria-label="复制对象键" onClick={() => copy(object.objectKey, "对象键")}>
              <Copy />
            </Button>
          </Fact>
          <Fact label="存储源">{nameOf(object.configId)}</Fact>
          {isPlatform ? (
            <Fact label="应用">{object.appId ? (apps?.find((app) => app.id === object.appId)?.name ?? `#${object.appId}`) : "不属于应用"}</Fact>
          ) : null}
          <Fact label="上传者">
            {object.uploaderType === "admin" ? "管理员" : "用户"}
            {object.uploadedBy ? ` #${object.uploadedBy}` : ""}
          </Fact>
          <Fact label="上传时间">{formatDateTime(object.createdAt)}</Fact>
          {object.deletedAt ? <Fact label="删除时间">{formatDateTime(object.deletedAt)}</Fact> : null}
          <Fact label="内容类型" mono>
            {object.contentType || "—"}
          </Fact>
          <Fact label="大小">
            {formatSize(object.size)}（{object.size.toLocaleString()} 字节）
          </Fact>
          <Fact label="ETag" mono>
            {object.etag || "—"}
          </Fact>
        </dl>

        {Object.keys(metadata).length > 0 ? (
          <div className="space-y-1.5">
            <div className="text-xs text-muted-foreground">元数据</div>
            {/* 几行键值对不值得为它加载 Monaco 编辑器 */}
            <pre className="max-h-56 overflow-auto rounded-xl bg-muted/50 p-3 font-mono text-[11px] leading-relaxed">{JSON.stringify(metadata, null, 2)}</pre>
          </div>
        ) : null}
      </div>

      <FileFooter
        deleted={deleted}
        pending={mutate.isPending}
        onRestore={can("file.restore") ? () => run("restore", "已恢复") : undefined}
        onDelete={can("file.delete") ? () => run("delete", "已移入回收站") : undefined}
        onPurge={can("file.purge") ? () => setPurging(true) : undefined}
      />

      <AlertDialog open={purging} onOpenChange={setPurging}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>彻底删除 {name}？删除后无法恢复。</AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => run("purge", "已彻底删除")}>
              彻底删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function FileFooter({
  deleted,
  pending,
  onRestore,
  onDelete,
  onPurge
}: {
  deleted: boolean;
  pending: boolean;
  onRestore?: () => void;
  onDelete?: () => void;
  onPurge?: () => void;
}) {
  if (deleted ? !onRestore && !onPurge : !onDelete) return null;
  return (
    <footer className="flex items-center justify-end gap-2 border-t px-4 py-3">
      {deleted ? (
        <>
          {onRestore ? (
            <Button size="sm" variant="outline" disabled={pending} onClick={onRestore}>
              <RotateCcw className="size-3.5" />
              恢复
            </Button>
          ) : null}
          {onPurge ? (
            <Button size="sm" variant="destructive" disabled={pending} onClick={onPurge}>
              <Trash2 className="size-3.5" />
              彻底删除
            </Button>
          ) : null}
        </>
      ) : (
        <Button size="sm" variant="ghost" className="text-destructive hover:text-destructive" disabled={pending} onClick={onDelete}>
          <Trash2 className="size-3.5" />
          移入回收站
        </Button>
      )}
    </footer>
  );
}

function Fact({ label, mono, children }: { label: string; mono?: boolean; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[64px_minmax(0,1fr)] gap-3">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className={cn("flex min-w-0 items-start gap-1 break-all", mono && "font-mono text-[11px] leading-4")}>{children}</dd>
    </div>
  );
}

function Preview({ object, name }: { object: StorageObject; name: string }) {
  const kind = fileKindOf(object.contentType);
  const playable = kind === "image" || kind === "video" || kind === "audio" || kind === "pdf";
  const preview = useStorageObjectPreviewQuery(object.id, playable);
  const [lightbox, setLightbox] = useState(false);
  const url = preview.data?.url;
  const frame = "grid min-h-44 w-full place-items-center overflow-hidden rounded-xl bg-muted/50";

  if (preview.isLoading) {
    return (
      <div className={frame}>
        <Loader2 className="size-5 animate-spin text-muted-foreground" />
      </div>
    );
  }
  // 没有下载权限或签发失败时，位图还有缩略图可看
  if (!url) return <FileThumbnail object={object} size={512} className="min-h-44 w-full rounded-xl" iconClassName="size-10" />;
  switch (kind) {
    case "image":
      return (
        <>
          <button type="button" aria-label="查看大图" onClick={() => setLightbox(true)} className={cn(frame, "cursor-zoom-in p-2")}>
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img src={url} alt={name} className="max-h-72 w-auto max-w-full rounded-lg object-contain" />
          </button>
          <LightboxOverlay open={lightbox} onClose={() => setLightbox(false)} slides={[{ src: url, alt: name, description: object.objectKey }]} />
        </>
      );
    case "video":
      return <video src={url} controls preload="metadata" className={frame} />;
    case "audio":
      return (
        <div className={cn(frame, "px-4")}>
          <audio src={url} controls preload="metadata" className="w-full" />
        </div>
      );
    default:
      return (
        <div className="space-y-2">
          <object data={url} type="application/pdf" className={cn(frame, "h-72")}>
            <FileKindIcon contentType={object.contentType} className="size-10" />
          </object>
          <Button asChild variant="outline" size="sm" className="w-full">
            <a href={url} target="_blank" rel="noreferrer">
              <ExternalLink className="size-3.5" />
              新窗口打开
            </a>
          </Button>
        </div>
      );
  }
}
