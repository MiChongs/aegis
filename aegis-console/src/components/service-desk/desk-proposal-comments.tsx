"use client";

import { useRef, useState } from "react";
import { Flag, ImagePlus, MessageSquare, ThumbsUp, Trash2, X } from "lucide-react";
import { ApiError } from "@/lib/api/client";
import type { ProposalComment, ProposalCommentSort, TicketAttachment, TicketItem } from "@/lib/api/tickets";
import {
  useCreateProposalCommentMutation,
  useDeleteProposalCommentMutation,
  useProposalCommentsQuery,
  useUploadTicketAttachmentMutation
} from "@/lib/ticket-hooks";
import { notify } from "@/lib/notify";
import { cn } from "@/lib/utils";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { ImageGrid } from "@/components/ui/image-lightbox";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { PersonAvatar, formatDateTime, formatRelativeTime } from "@/components/tickets/ticket-shared";

// 新功能提议的评论（后端 docs/feedback-proposals.md「评论」）。
//
// 提议详情页头投票面板旁的「评论」按钮打开这个对话框：按热度或时间看评论，可以只看被举报过的；
// 处理人以官方身份发评论（用户端以应用名署名、置顶），删除任何一条评论。
// 发评论只在投票中与待做阶段可以（canComment），配图经工单附件接口上传、不带 ticketId，最多 4 张。

const PAGE_SIZE = 20;
const MAX_IMAGES = 4;
const MAX_RUNES = 1000;

/** 页头的「评论 N」按钮与对话框 */
export function ProposalCommentsButton({ ticket }: { ticket: TicketItem }) {
  const [open, setOpen] = useState(false);
  const count = ticket.proposal?.commentCount ?? 0;
  return (
    <>
      <Button size="sm" variant="outline" className="mt-3" onClick={() => setOpen(true)}>
        <MessageSquare />
        评论 {count}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="flex max-h-[85vh] flex-col gap-0 p-0 sm:max-w-2xl">
          <DialogHeader className="border-b px-6 py-4">
            <DialogTitle>评论</DialogTitle>
            <DialogDescription>同应用的用户都能看到。官方评论以应用名署名，排在最前。</DialogDescription>
          </DialogHeader>
          {open ? <CommentsBody key={ticket.id} ticket={ticket} /> : null}
        </DialogContent>
      </Dialog>
    </>
  );
}

function CommentsBody({ ticket }: { ticket: TicketItem }) {
  const [sort, setSort] = useState<ProposalCommentSort>("hot");
  const [reported, setReported] = useState(false);
  const [page, setPage] = useState(1);
  const [pendingDelete, setPendingDelete] = useState<ProposalComment | null>(null);
  const [quote, setQuote] = useState<ProposalComment | null>(null);
  const query = useProposalCommentsQuery(ticket.id, { sort, reported, page, limit: PAGE_SIZE });
  const deleteMut = useDeleteProposalCommentMutation();
  const data = query.data;
  const canDelete = Boolean(ticket.permissions?.edit);

  return (
    <>
      <div className="flex items-center gap-3 border-b px-6 py-2">
        <ToggleGroup
          type="single"
          variant="outline"
          size="sm"
          value={sort}
          onValueChange={(value) => {
            if (value) {
              setSort(value as ProposalCommentSort);
              setPage(1);
            }
          }}
        >
          <ToggleGroupItem value="hot">最热</ToggleGroupItem>
          <ToggleGroupItem value="latest">最新</ToggleGroupItem>
        </ToggleGroup>
        <label className="ml-auto flex items-center gap-2 text-sm text-muted-foreground">
          <Switch
            checked={reported}
            onCheckedChange={(checked) => {
              setReported(checked);
              setPage(1);
            }}
          />
          只看被举报的
        </label>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-3">
        {query.isLoading ? (
          <div className="space-y-4">
            {Array.from({ length: 3 }, (_, i) => (
              <Skeleton key={i} className="h-16 w-full" />
            ))}
          </div>
        ) : query.isError ? (
          <p className="py-8 text-center text-sm text-destructive">
            {query.error instanceof ApiError ? query.error.message : "评论加载失败"}
          </p>
        ) : !data || data.items.length === 0 ? (
          <Empty className="py-10">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <MessageSquare />
              </EmptyMedia>
              <EmptyTitle>{reported ? "没有被举报的评论" : "还没有评论"}</EmptyTitle>
              <EmptyDescription>{reported ? "用户举报过的评论会出现在这里。" : "用户在这条提议下的评论会出现在这里。"}</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <ul className="divide-y">
            {data.items.map((item) => (
              <CommentRow key={item.id} item={item} canDelete={canDelete} onDelete={() => setPendingDelete(item)}
                onQuote={data.canComment && ticket.permissions?.reply ? () => setQuote(item) : undefined} />
            ))}
          </ul>
        )}
        {data && data.totalPages > 1 ? (
          <div className="flex items-center justify-end gap-2 pt-3 text-sm text-muted-foreground">
            <span className="tabular-nums">
              第 {data.page} / {data.totalPages} 页，共 {data.total} 条
            </span>
            <Button size="sm" variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>
              上一页
            </Button>
            <Button size="sm" variant="outline" disabled={page >= data.totalPages} onClick={() => setPage(page + 1)}>
              下一页
            </Button>
          </div>
        ) : null}
      </div>

      {data?.canComment && ticket.permissions?.reply ? (
        <OfficialComposer ticket={ticket} quote={quote} onCancel={() => setQuote(null)} onSent={() => {
          setPage(1);
          setReported(false);
          setQuote(null);
        }} />
      ) : (
        <p className="border-t px-6 py-3 text-sm text-muted-foreground">
          {data && !data.canComment ? "这条提议已上线或不再公开，只能看、不能再评论。" : "你没有回复这条提议的权限，不能发官方评论。"}
        </p>
      )}

      <AlertDialog open={pendingDelete !== null} onOpenChange={(next) => !next && setPendingDelete(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除这条评论？</AlertDialogTitle>
            <AlertDialogDescription>
              {pendingDelete ? `${authorLabel(pendingDelete)}：${excerpt(pendingDelete)}` : null}
              <br />
              删除后用户端不再显示，它的赞、举报与配图一并删除，时间线留一条记录。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleteMut.isPending}
              onClick={async () => {
                if (!pendingDelete) return;
                try {
                  await deleteMut.mutateAsync({ id: ticket.id, commentId: pendingDelete.id });
                  if (quote?.id === pendingDelete.id) setQuote(null);
                  notify.success("评论已删除");
                } catch (error) {
                  notify.error(error instanceof ApiError ? error.message : "删除失败");
                }
                setPendingDelete(null);
              }}
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}

function CommentRow({ item, canDelete, onDelete, onQuote }: { item: ProposalComment; canDelete: boolean; onDelete: () => void; onQuote?: () => void }) {
  const official = item.role === "official";
  return (
    <li className="flex gap-3 py-3">
      <PersonAvatar name={item.authorName} src={official ? undefined : item.authorAvatar} />
      <div className="min-w-0 flex-1 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="font-medium">{item.authorName || "已注销用户"}</span>
          {official ? (
            <Badge variant="info" size="sm">
              官方
            </Badge>
          ) : item.role === "author" ? (
            <Badge variant="outline" size="sm">
              提议人
            </Badge>
          ) : null}
          {item.userId ? <span className="text-xs text-muted-foreground">用户 {item.userId}</span> : null}
          <span className="text-xs text-muted-foreground" title={formatDateTime(item.createdAt)}>
            {formatRelativeTime(item.createdAt)}
          </span>
        </div>
        {item.quote ? (
          <blockquote className="line-clamp-3 border-l-2 pl-2 text-sm break-words text-muted-foreground">
            {item.quote.authorName} · {item.quote.content}{item.quote.imageCount > 0 ? ` [图片 × ${item.quote.imageCount}]` : ""}
          </blockquote>
        ) : null}
        {item.content ? <p className="text-sm break-words whitespace-pre-wrap">{item.content}</p> : null}
        {item.images.length ? (
          <ImageGrid
            images={item.images
              .filter((image) => image.downloadUrl)
              .map((image) => ({ src: image.downloadUrl as string, alt: image.fileName, fileName: image.fileName, size: image.sizeBytes }))}
            thumbClassName="size-16"
          />
        ) : null}
        <div className="flex items-center gap-4 text-xs text-muted-foreground tabular-nums">
          <span className="flex items-center gap-1">
            <ThumbsUp className="size-3.5" />
            {item.likeCount}
          </span>
          {onQuote ? <Button size="sm" variant="ghost" onClick={onQuote}>引用</Button> : null}
          {item.reportCount > 0 ? (
            <span className="flex items-center gap-1 text-destructive">
              <Flag className="size-3.5" />
              举报 {item.reportCount}
            </span>
          ) : null}
        </div>
      </div>
      {canDelete ? (
        <Button size="icon-sm" variant="ghost" className="shrink-0 text-muted-foreground" aria-label="删除评论" onClick={onDelete}>
          <Trash2 />
        </Button>
      ) : null}
    </li>
  );
}

function OfficialComposer({ ticket, quote, onCancel, onSent }: {
  ticket: TicketItem; quote: ProposalComment | null; onCancel: () => void; onSent: () => void
}) {
  const [content, setContent] = useState("");
  const [images, setImages] = useState<TicketAttachment[]>([]);
  const [uploading, setUploading] = useState(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const uploadMut = useUploadTicketAttachmentMutation();
  const createMut = useCreateProposalCommentMutation();
  const runes = Array.from(content.trim()).length;
  const tooLong = runes > MAX_RUNES;
  const canSend = (runes > 0 || images.length > 0) && !tooLong && uploading === 0 && !createMut.isPending;

  const upload = async (files: File[]) => {
    const room = MAX_IMAGES - images.length - uploading;
    const picked = files.filter((file) => file.type.startsWith("image/"));
    if (picked.length > room) notify.error(`最多 ${MAX_IMAGES} 张图片`);
    for (const file of picked.slice(0, Math.max(room, 0))) {
      setUploading((n) => n + 1);
      try {
        // 不带 ticketId：评论配图挂在评论上，不进工单附件
        const saved = await uploadMut.mutateAsync({ file, appid: ticket.appid });
        if (saved.kind && saved.kind !== "image") notify.error(`${file.name} 不是支持的图片格式`);
        else setImages((current) => [...current, saved]);
      } catch (error) {
        notify.error(error instanceof ApiError ? error.message : `${file.name} 上传失败`);
      } finally {
        setUploading((n) => n - 1);
      }
    }
  };

  const send = async () => {
    if (!canSend) return;
    try {
      await createMut.mutateAsync({ id: ticket.id, content: content.trim(), imageIds: images.map((image) => image.id), quoteId: quote?.id.toString() });
      setContent("");
      setImages([]);
      onSent();
      notify.success("官方评论已发出");
    } catch (error) {
      notify.error(error instanceof ApiError ? error.message : "发送失败");
    }
  };

  return (
    <div className="space-y-2 border-t px-6 py-3">
      {quote ? (
        <div className="flex items-center gap-2 border-l-2 pl-2 text-sm text-muted-foreground">
          <span className="line-clamp-2 min-w-0 flex-1 break-words">{authorLabel(quote)} · {excerpt(quote)}</span>
          <Button size="sm" variant="ghost" onClick={onCancel} disabled={createMut.isPending}>取消引用</Button>
        </div>
      ) : null}
      <Textarea
        rows={3}
        value={content}
        onChange={(event) => setContent(event.target.value)}
        onPaste={(event) => {
          const pasted = Array.from(event.clipboardData.files);
          if (pasted.length) {
            event.preventDefault();
            void upload(pasted);
          }
        }}
        onKeyDown={(event) => {
          if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
            event.preventDefault();
            void send();
          }
        }}
        placeholder="以官方身份评论，所有用户都能看到"
        aria-label="官方评论"
      />
      {images.length || uploading ? (
        <div className="flex flex-wrap gap-2">
          {images.map((image) => (
            <div key={image.id} className="relative">
              {/* eslint-disable-next-line @next/next/no-img-element -- 上传后的预览图，地址来自存储代理 */}
              <img src={image.downloadUrl} alt={image.fileName} className="size-16 rounded-md border object-cover" />
              <button
                type="button"
                aria-label="移除图片"
                className="absolute -top-1.5 -right-1.5 rounded-full border bg-background p-0.5 shadow-sm"
                onClick={() => setImages((current) => current.filter((item) => item.id !== image.id))}
              >
                <X className="size-3" />
              </button>
            </div>
          ))}
          {Array.from({ length: uploading }, (_, i) => (
            <Skeleton key={i} className="size-16 rounded-md" />
          ))}
        </div>
      ) : null}
      <div className="flex items-center gap-2">
        <input
          ref={fileInput}
          type="file"
          accept="image/png,image/jpeg,image/webp,image/gif"
          multiple
          hidden
          onChange={(event) => {
            const files = Array.from(event.target.files ?? []);
            event.target.value = "";
            void upload(files);
          }}
        />
        <Button
          size="sm"
          variant="ghost"
          disabled={images.length + uploading >= MAX_IMAGES}
          onClick={() => fileInput.current?.click()}
        >
          <ImagePlus />
          图片
        </Button>
        <span className={cn("ml-auto text-xs tabular-nums", tooLong ? "text-destructive" : "text-muted-foreground")}>
          {runes} / {MAX_RUNES}
        </span>
        <Button size="sm" disabled={!canSend} onClick={() => void send()}>
          发送
        </Button>
      </div>
    </div>
  );
}

function authorLabel(item: ProposalComment) {
  if (item.role === "official") return `官方（${item.authorName}）`;
  return item.authorName || "已注销用户";
}

function excerpt(item: ProposalComment) {
  const text = item.content.trim();
  if (!text) return item.images.length ? "[图片]" : "";
  return text.length > 60 ? `${text.slice(0, 60)}…` : text;
}
