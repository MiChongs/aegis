"use client";

import { useState, type ReactNode } from "react";
import { Check, Copy, Crown, Loader2, type LucideIcon } from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Input } from "@/components/ui/input";
import { useOrgMetadataQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";

// ── 标识 ──

/** 没有 Logo 的组织按名称取一个固定底色，列表里靠它一眼分辨 */
const LOGO_TINTS = [
  "bg-sky-500/12 text-sky-700 dark:text-sky-300",
  "bg-violet-500/12 text-violet-700 dark:text-violet-300",
  "bg-emerald-500/12 text-emerald-700 dark:text-emerald-300",
  "bg-amber-500/14 text-amber-700 dark:text-amber-300",
  "bg-rose-500/12 text-rose-700 dark:text-rose-300",
  "bg-teal-500/12 text-teal-700 dark:text-teal-300",
];

function tintOf(seed: string) {
  let hash = 0;
  for (const ch of seed) hash = (hash * 31 + (ch.codePointAt(0) ?? 0)) >>> 0;
  return LOGO_TINTS[hash % LOGO_TINTS.length]!;
}

const LOGO_SIZE = {
  sm: "size-7 rounded-lg text-xs",
  md: "size-10 rounded-xl text-sm",
  lg: "size-14 rounded-2xl text-xl",
};

export function OrgLogo({ name, logoURL, size = "md", className }: {
  name: string;
  logoURL?: string;
  size?: "sm" | "md" | "lg";
  className?: string;
}) {
  return (
    <Avatar aria-hidden preview={false} className={cn("shrink-0 border", LOGO_SIZE[size], className)}>
      {logoURL ? <AvatarImage src={logoURL} alt="" className="rounded-none object-cover" /> : null}
      <AvatarFallback className={cn("rounded-none font-semibold", tintOf(name), LOGO_SIZE[size], "size-full")}>
        {[...name.trim()][0]?.toUpperCase() ?? "?"}
      </AvatarFallback>
    </Avatar>
  );
}

const PERSON_SIZE = {
  xs: "size-5 text-[10px]",
  sm: "size-7 text-xs",
  md: "size-9 text-sm",
  lg: "size-12 text-base",
};

export function PersonAvatar({ name, avatar, size = "sm", className }: {
  name: string;
  avatar?: string;
  size?: "xs" | "sm" | "md" | "lg";
  className?: string;
}) {
  return (
    <Avatar aria-hidden preview={false} className={cn("shrink-0", PERSON_SIZE[size], className)}>
      {avatar ? <AvatarImage src={avatar} alt="" /> : null}
      <AvatarFallback className={cn("font-medium text-muted-foreground", PERSON_SIZE[size], "size-full")}>
        {[...name.trim()][0]?.toUpperCase() ?? "?"}
      </AvatarFallback>
    </Avatar>
  );
}

/** 系统生成的代码：等宽展示，点一下复制 */
export function CodeChip({ code }: { code: string }) {
  const [copied, setCopied] = useState(false);
  if (!code) return null;
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error("复制失败");
    }
  };
  return (
    <button
      type="button"
      aria-label={`复制 ${code}`}
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        void copy();
      }}
      className="group/code inline-flex max-w-full items-center gap-1 rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] leading-4 text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
    >
      <span className="truncate">{code}</span>
      {copied ? (
        <Check className="size-3 shrink-0 text-emerald-600 dark:text-emerald-400" />
      ) : (
        <Copy className="size-3 shrink-0 opacity-50 group-hover/code:opacity-100" />
      )}
    </button>
  );
}

const STATUS_VARIANT: Record<string, "success" | "warning" | "danger" | "outline"> = {
  active: "success",
  suspended: "warning",
  expired: "danger",
  archived: "outline",
};

export function OrgStatusBadge({ status }: { status: string }) {
  const { data: meta } = useOrgMetadataQuery();
  // expired 是推导出来的状态，元数据的状态枚举里可能没有
  const label = meta?.orgStatuses.find((s) => s.value === status)?.label ?? (status === "expired" ? "已到期" : status);
  return (
    <Badge variant={STATUS_VARIANT[status] ?? "outline"} size="sm">
      <span className="size-1.5 rounded-full bg-current" aria-hidden />
      {label}
    </Badge>
  );
}

const ROLE_VARIANT: Record<string, "warning" | "info" | "success" | "secondary" | "outline"> = {
  owner: "warning",
  admin: "info",
  manager: "success",
  member: "secondary",
};

export function RoleBadge({ role }: { role: string }) {
  const { data: meta } = useOrgMetadataQuery();
  if (!role) return null;
  return (
    <Badge variant={ROLE_VARIANT[role] ?? "outline"} size="sm">
      {role === "owner" ? <Crown /> : null}
      {meta?.builtinRoles.find((r) => r.key === role)?.name ?? role}
    </Badge>
  );
}

// ── 结果提示 ──

export function gatedToast(result: { approval?: unknown } | void, doneMessage: string) {
  if (result && result.approval) toast.info("已提交审批");
  else toast.success(doneMessage);
}

export function toastError(error: unknown) {
  toast.error(error instanceof Error && error.message ? error.message : "操作失败");
}

// ── 版面 ──

export function SectionCard({ title, actions, children, className }: {
  title: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section className={cn("flex min-w-0 flex-col overflow-hidden rounded-2xl border bg-card", className)}>
      <header className="flex min-h-12 flex-wrap items-center gap-2 px-4 pt-3 pb-2">
        <h3 className="min-w-0 flex-1 truncate text-sm font-semibold">{title}</h3>
        {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
      </header>
      <div className="min-w-0 flex-1 px-4 pb-4">{children}</div>
    </section>
  );
}

export function EmptyState({ icon: Icon, title, action }: { icon: LucideIcon; title: string; action?: ReactNode }) {
  return (
    <Empty className="gap-4 md:p-10">
      <EmptyHeader>
        <EmptyMedia variant="icon" className="mb-0 size-11 rounded-xl text-muted-foreground">
          <Icon className="size-5" />
        </EmptyMedia>
        <EmptyTitle className="text-sm font-medium text-muted-foreground">{title}</EmptyTitle>
      </EmptyHeader>
      {action ? <EmptyContent className="flex-row justify-center gap-2">{action}</EmptyContent> : null}
    </Empty>
  );
}

type ConfirmProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  confirmText?: string;
  danger?: boolean;
  /** 需要原样输入这段文字才能确认 */
  requireText?: string;
  pending?: boolean;
  /** 弹窗不会自己关闭：成功后由调用方置 open = false，失败时停在原处可重试 */
  onConfirm: () => void | Promise<unknown>;
};

export function ConfirmDialog({ open, onOpenChange, ...rest }: ConfirmProps) {
  return (
    <AlertDialog open={open} onOpenChange={(next) => (rest.pending ? undefined : onOpenChange(next))}>
      <AlertDialogContent {...(rest.description ? {} : { "aria-describedby": undefined })}>
        <ConfirmBody {...rest} />
      </AlertDialogContent>
    </AlertDialog>
  );
}

function ConfirmBody({ title, description, confirmText = "确认", danger, requireText, pending, onConfirm }: Omit<ConfirmProps, "open" | "onOpenChange">) {
  const [typed, setTyped] = useState("");
  const blocked = Boolean(requireText) && typed.trim() !== requireText?.trim();
  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        // 弹窗可能渲染在另一个表单的 React 子树里，提交事件会沿组件树冒泡
        e.stopPropagation();
        if (!blocked && !pending) void onConfirm();
      }}
    >
      <AlertDialogHeader>
        <AlertDialogTitle className="text-base">{title}</AlertDialogTitle>
        {description ? <AlertDialogDescription>{description}</AlertDialogDescription> : null}
      </AlertDialogHeader>
      {requireText ? (
        <label className="grid gap-2 text-sm">
          <span className="text-muted-foreground">
            输入 <span className="font-medium break-all text-foreground select-all">{requireText}</span>
          </span>
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoFocus />
        </label>
      ) : null}
      <AlertDialogFooter>
        <AlertDialogCancel disabled={pending}>取消</AlertDialogCancel>
        <Button type="submit" variant={danger ? "destructive" : "default"} disabled={blocked || pending}>
          {pending ? <Loader2 className="animate-spin" /> : null}
          {confirmText}
        </Button>
      </AlertDialogFooter>
    </form>
  );
}
