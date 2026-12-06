"use client";

import { useRef, type ReactNode } from "react";
import {
  AlertTriangle,
  Archive,
  Ban,
  CheckCircle2,
  Clock,
  FileText,
  Loader2,
  Paperclip,
  ShieldCheck,
  Snowflake,
  Upload,
  X,
  ZapOff,
  type LucideIcon
} from "lucide-react";
import { toast } from "sonner";
import { RingGauge, type KitTone } from "@/components/apps/detail/app-detail-kit";
import { useNow } from "@/components/firewall/bans/ban-format";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ImageGrid } from "@/components/ui/image-lightbox";
import { ApiError } from "@/lib/api/client";
import type {
  CreditLevel,
  GovernanceAction,
  GovernanceAppealStatus,
  GovernanceAttachment,
  GovernanceCaseOutcome,
  GovernanceCaseStatus,
  GovernanceCredit,
  GovernanceRestrictions,
  GovernanceSeverity,
  GovernanceSignalKind,
  GovernanceState,
  NoticeItemStatus,
  NoticeStatus,
  ScheduleStatus
} from "@/lib/api/platform-governance";
import { formatDateTimeMinute, parseInstant } from "@/lib/datetime";
import { useGovernanceUploadMutation } from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";

/**
 * 平台治理的共用口径：状态、动作、申诉、整改、案件、严重度的名称与配色只在这里定义。
 *
 * 颜色与轻重一一对应（越重越暖）：操作者批量选中一屏应用时，靠颜色就能看出自己在动多大的刀。
 * 平台侧与应用侧治理中心共用同一份，两处措辞不一致会让申诉双方说的不是同一件事。
 */

type BadgeVariant = "success" | "warning" | "danger" | "info" | "secondary" | "outline";

export const STATE_META: Record<GovernanceState, { label: string; tone: KitTone; icon: LucideIcon; chip: string }> = {
  active: { label: "正常", tone: "emerald", icon: ShieldCheck, chip: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300" },
  restricted: { label: "部分受限", tone: "amber", icon: AlertTriangle, chip: "border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300" },
  frozen: { label: "冻结", tone: "sky", icon: Snowflake, chip: "border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-300" },
  suspended: { label: "停运", tone: "violet", icon: ZapOff, chip: "border-violet-500/30 bg-violet-500/10 text-violet-700 dark:text-violet-300" },
  banned: { label: "封禁", tone: "rose", icon: Ban, chip: "border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-300" },
  archived: { label: "归档", tone: "muted", icon: Archive, chip: "border-border bg-muted text-muted-foreground" }
};

export const STATE_ORDER: GovernanceState[] = ["active", "restricted", "frozen", "suspended", "banned", "archived"];

export const stateMeta = (state?: string) => STATE_META[(state as GovernanceState) ?? "active"] ?? STATE_META.active;

export const ACTION_LABEL: Record<GovernanceAction, string> = {
  restrict: "部分受限",
  freeze: "冻结",
  suspend: "停运",
  ban: "封禁",
  archive: "归档",
  restore: "解除治理",
  update: "调整治理",
  expire: "到期恢复",
  appeal_approved: "申诉通过",
  appeal_partial: "申诉部分通过",
  escalate: "逾期升级",
  revoke_sessions: "强制下线"
};

export const actionLabel = (action?: string) => ACTION_LABEL[action as GovernanceAction] ?? action ?? "—";

const RELIEF: GovernanceAction[] = ["restore", "expire", "appeal_approved", "appeal_partial"];
export const isReliefAction = (action?: string) => RELIEF.includes(action as GovernanceAction);

export const APPEAL_META: Record<GovernanceAppealStatus, { label: string; variant: BadgeVariant }> = {
  none: { label: "无", variant: "secondary" },
  pending: { label: "待受理", variant: "warning" },
  reviewing: { label: "审理中", variant: "info" },
  need_info: { label: "待补充", variant: "warning" },
  approved: { label: "已通过", variant: "success" },
  partial: { label: "部分通过", variant: "info" },
  rejected: { label: "已驳回", variant: "danger" },
  withdrawn: { label: "已撤回", variant: "secondary" }
};

export const isAppealOpen = (status?: string) => status === "pending" || status === "reviewing" || status === "need_info";

export const NOTICE_META: Record<NoticeStatus, { label: string; variant: BadgeVariant }> = {
  open: { label: "待整改", variant: "warning" },
  submitted: { label: "待验收", variant: "info" },
  accepted: { label: "已通过", variant: "success" },
  escalated: { label: "逾期已升级", variant: "danger" },
  overdue: { label: "已逾期", variant: "danger" },
  cancelled: { label: "已撤销", variant: "secondary" }
};

export const NOTICE_ITEM_META: Record<NoticeItemStatus, { label: string; variant: BadgeVariant }> = {
  pending: { label: "待答复", variant: "secondary" },
  submitted: { label: "待验收", variant: "info" },
  accepted: { label: "已通过", variant: "success" },
  rejected: { label: "已退回", variant: "danger" }
};

export const CASE_META: Record<GovernanceCaseStatus, { label: string; variant: BadgeVariant }> = {
  open: { label: "调查中", variant: "info" },
  rectifying: { label: "整改中", variant: "warning" },
  enforced: { label: "已处置", variant: "danger" },
  closed: { label: "已结案", variant: "secondary" }
};

export const OUTCOME_LABEL: Record<Exclude<GovernanceCaseOutcome, "">, string> = {
  violated: "违规成立",
  rectified: "整改完成",
  dismissed: "不成立"
};

export const SEVERITY_META: Record<GovernanceSeverity, { label: string; variant: BadgeVariant; dot: string }> = {
  low: { label: "轻微", variant: "secondary", dot: "bg-zinc-400" },
  medium: { label: "一般", variant: "info", dot: "bg-sky-500" },
  high: { label: "严重", variant: "warning", dot: "bg-amber-500" },
  critical: { label: "特别严重", variant: "danger", dot: "bg-rose-500" }
};

export const SCHEDULE_META: Record<ScheduleStatus, { label: string; variant: BadgeVariant }> = {
  pending: { label: "待执行", variant: "info" },
  executed: { label: "已执行", variant: "success" },
  cancelled: { label: "已取消", variant: "secondary" },
  failed: { label: "执行失败", variant: "danger" }
};

export const CATEGORY_LABEL: Record<string, string> = {
  policy: "违反平台规则",
  fraud: "欺诈与作弊",
  spam: "垃圾信息与批量注册",
  abuse: "滥用资源",
  security: "安全风险",
  payment: "支付风险",
  content: "违规内容",
  legal: "法律合规",
  other: "其他"
};

export const SIGNAL_LABEL: Record<GovernanceSignalKind, string> = {
  register_surge: "注册突增",
  login_failure: "登录失败率高",
  banned_ratio: "封禁比例高",
  refund_ratio: "退款率高"
};

export const CREDIT_META: Record<CreditLevel, { label: string; tone: KitTone; text: string }> = {
  good: { label: "良好", tone: "emerald", text: "text-emerald-600 dark:text-emerald-400" },
  watch: { label: "关注", tone: "amber", text: "text-amber-600 dark:text-amber-400" },
  warning: { label: "警示", tone: "violet", text: "text-violet-600 dark:text-violet-400" },
  danger: { label: "高危", tone: "rose", text: "text-rose-600 dark:text-rose-400" }
};

export const CAPABILITIES: { field: keyof GovernanceRestrictions; label: string }[] = [
  { field: "blockLogin", label: "登录" },
  { field: "blockRegister", label: "注册" },
  { field: "blockApi", label: "业务接口" },
  { field: "blockPayment", label: "支付下单" },
  { field: "blockStorage", label: "存储写入" },
  { field: "blockNotification", label: "对外通知" },
  { field: "blockAdminWrite", label: "管理端写操作" }
];

export const EMPTY_RESTRICTIONS: GovernanceRestrictions = {
  blockLogin: false,
  blockRegister: false,
  blockApi: false,
  blockPayment: false,
  blockStorage: false,
  blockNotification: false,
  blockAdminWrite: false
};

export const blockedLabels = (r?: GovernanceRestrictions | null) => CAPABILITIES.filter((item) => r?.[item.field]).map((item) => item.label);

// ── 徽标 ──

export function StateBadge({ state, size = "default", className }: { state?: string; size?: "sm" | "default"; className?: string }) {
  const meta = stateMeta(state);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 rounded-full border font-medium whitespace-nowrap",
        size === "sm" ? "px-1.5 text-[11px] leading-[18px]" : "px-2 py-0.5 text-xs",
        meta.chip,
        className
      )}
    >
      <meta.icon className={size === "sm" ? "size-3" : "size-3.5"} />
      {meta.label}
    </span>
  );
}

export function AppealBadge({ status, level, overdue }: { status: GovernanceAppealStatus; level?: number; overdue?: boolean }) {
  const meta = APPEAL_META[status] ?? APPEAL_META.pending;
  return (
    <span className="inline-flex items-center gap-1">
      <Badge variant={meta.variant} size="sm">
        {meta.label}
      </Badge>
      {level && level >= 2 ? (
        <Badge variant="outline" size="sm">
          复审
        </Badge>
      ) : null}
      {overdue ? (
        <Badge variant="danger" size="sm">
          超时
        </Badge>
      ) : null}
    </span>
  );
}

export function NoticeBadge({ status }: { status: NoticeStatus }) {
  const meta = NOTICE_META[status] ?? NOTICE_META.open;
  return (
    <Badge variant={meta.variant} size="sm">
      {meta.label}
    </Badge>
  );
}

export function CaseBadge({ status, outcome }: { status: GovernanceCaseStatus; outcome?: GovernanceCaseOutcome }) {
  const meta = CASE_META[status] ?? CASE_META.open;
  return (
    <Badge variant={meta.variant} size="sm">
      {status === "closed" && outcome ? `${meta.label}·${OUTCOME_LABEL[outcome as Exclude<GovernanceCaseOutcome, "">] ?? outcome}` : meta.label}
    </Badge>
  );
}

export function SeverityBadge({ severity }: { severity: GovernanceSeverity }) {
  const meta = SEVERITY_META[severity] ?? SEVERITY_META.medium;
  return (
    <span className="inline-flex shrink-0 items-center gap-1 text-[11px] font-medium text-muted-foreground">
      <span className={cn("size-1.5 rounded-full", meta.dot)} />
      {meta.label}
    </span>
  );
}

export function ScheduleBadge({ status }: { status: ScheduleStatus }) {
  const meta = SCHEDULE_META[status] ?? SCHEDULE_META.pending;
  return (
    <Badge variant={meta.variant} size="sm">
      {meta.label}
    </Badge>
  );
}

export function RestrictionChips({ restrictions, empty = "无限制", className }: { restrictions?: GovernanceRestrictions | null; empty?: string; className?: string }) {
  const labels = blockedLabels(restrictions);
  if (labels.length === 0) return <span className={cn("text-xs text-muted-foreground", className)}>{empty}</span>;
  return (
    <span className={cn("flex flex-wrap gap-1", className)}>
      {labels.map((label) => (
        <span key={label} className="rounded-md border border-border/70 bg-muted/50 px-1.5 text-[11px] leading-5 text-muted-foreground">
          {label}
        </span>
      ))}
    </span>
  );
}

// ── 信用分 ──

export function CreditDial({ credit, size = 72, showLabel = true }: { credit?: GovernanceCredit | null; size?: number; showLabel?: boolean }) {
  const level = credit?.level ?? "good";
  const meta = CREDIT_META[level];
  return (
    <span className="inline-flex flex-col items-center gap-1">
      <RingGauge value={credit ? credit.score : null} tone={meta.tone} size={size} stroke={Math.max(4, Math.round(size / 12))}>
        <span className="flex flex-col items-center leading-none">
          <span className={cn("font-semibold tabular-nums", size >= 64 ? "text-xl" : "text-sm", meta.text)}>{credit ? credit.score : "—"}</span>
          {size >= 64 ? <span className="mt-0.5 text-[10px] text-muted-foreground">信用分</span> : null}
        </span>
      </RingGauge>
      {showLabel ? <span className={cn("text-[11px] font-medium", meta.text)}>{meta.label}</span> : null}
    </span>
  );
}

export function CreditPill({ score, thresholds }: { score: number; thresholds?: { restrict: number; freeze: number; suspend: number } }) {
  const t = thresholds ?? { restrict: 80, freeze: 60, suspend: 40 };
  const level: CreditLevel = score <= t.suspend ? "danger" : score <= t.freeze ? "warning" : score <= t.restrict ? "watch" : "good";
  const meta = CREDIT_META[level];
  return (
    <span className="inline-flex items-center gap-1.5">
      <span className="relative h-1.5 w-10 overflow-hidden rounded-full bg-muted">
        <span className={cn("absolute inset-y-0 left-0 rounded-full bg-current", meta.text)} style={{ width: `${Math.max(4, score)}%` }} />
      </span>
      <span className={cn("text-xs font-medium tabular-nums", meta.text)}>{score}</span>
    </span>
  );
}

// ── 时间 ──

/** 截止时刻的相对说明：「剩 2 天」/「已逾期 3 小时」。 */
export function deadlineText(value?: string | null, now = Date.now()) {
  const at = parseInstant(value);
  if (!at) return "—";
  const diff = at.getTime() - now;
  const abs = Math.abs(diff);
  const hours = Math.floor(abs / 3_600_000);
  const days = Math.floor(hours / 24);
  const span = days >= 1 ? `${days} 天` : hours >= 1 ? `${hours} 小时` : `${Math.max(1, Math.floor(abs / 60_000))} 分钟`;
  return diff >= 0 ? `剩 ${span}` : `已逾期 ${span}`;
}

export function DeadlineTag({ value, done, className }: { value?: string | null; done?: boolean; className?: string }) {
  const now = useNow();
  const at = parseInstant(value);
  const overdue = !done && at !== null && at.getTime() < now;
  const soon = !done && at !== null && !overdue && at.getTime() - now < 48 * 3_600_000;
  return (
    <span
      title={formatDateTimeMinute(value)}
      className={cn(
        "inline-flex items-center gap-1 text-[11px] tabular-nums",
        overdue ? "text-rose-600 dark:text-rose-400" : soon ? "text-amber-600 dark:text-amber-400" : "text-muted-foreground",
        className
      )}
    >
      <Clock className="size-3" />
      {done ? formatDateTimeMinute(value) : deadlineText(value, now)}
    </span>
  );
}

export function formatSeconds(seconds?: number | null) {
  if (!seconds) return "不设期限";
  const days = seconds / 86400;
  if (days >= 1 && Number.isInteger(days)) return `${days} 天`;
  const hours = seconds / 3600;
  if (hours >= 1 && Number.isInteger(hours)) return `${hours} 小时`;
  return `${Math.round(seconds / 60)} 分钟`;
}

export function errorText(error: unknown, fallback: string) {
  if (error instanceof ApiError) return error.message || fallback;
  if (error instanceof Error) return error.message || fallback;
  return fallback;
}

// ── 附件 ──

function humanSize(size?: number) {
  if (!size) return "";
  if (size >= 1 << 20) return `${(size / (1 << 20)).toFixed(1)} MB`;
  if (size >= 1 << 10) return `${Math.round(size / (1 << 10))} KB`;
  return `${size} B`;
}

const isImage = (item: GovernanceAttachment) => (item.contentType ?? "").startsWith("image/") && Boolean(item.url);

/** 附件展示：图片走查看器网格，其余是可下载的文件行。 */
export function AttachmentList({ items, className }: { items?: GovernanceAttachment[] | null; className?: string }) {
  const list = items ?? [];
  if (list.length === 0) return null;
  const images = list.filter(isImage);
  const files = list.filter((item) => !isImage(item));
  return (
    <div className={cn("flex flex-col gap-2", className)}>
      {images.length > 0 ? (
        <ImageGrid
          images={images.map((item) => ({ src: item.url as string, alt: item.name, fileName: item.name, size: item.size }))}
          thumbClassName="size-16"
        />
      ) : null}
      {files.map((item) => (
        <a
          key={item.ref}
          href={item.url || undefined}
          target="_blank"
          rel="noreferrer"
          className={cn(
            "flex min-w-0 items-center gap-2 rounded-lg border border-border/70 bg-muted/30 px-2.5 py-1.5 text-xs transition-colors",
            item.url ? "hover:bg-muted/60" : "pointer-events-none opacity-60"
          )}
        >
          <FileText className="size-3.5 shrink-0 text-muted-foreground" />
          <span className="min-w-0 flex-1 truncate">{item.name}</span>
          <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">{humanSize(item.size)}</span>
        </a>
      ))}
    </div>
  );
}

/** 附件选择：上传到平台存储（应用侧走应用作用域的接口），已选的可移除。 */
export function AttachmentPicker({
  value,
  onChange,
  scope,
  max = 10,
  className
}: {
  value: GovernanceAttachment[];
  onChange: (next: GovernanceAttachment[]) => void;
  scope: { kind: "platform" } | { kind: "app"; appKey: string };
  max?: number;
  className?: string;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  const upload = useGovernanceUploadMutation(scope);

  const pick = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    const room = max - value.length;
    const picked = Array.from(files).slice(0, Math.max(0, room));
    const next = [...value];
    for (const file of picked) {
      try {
        next.push(await upload.mutateAsync(file));
      } catch (error) {
        toast.error(errorText(error, `「${file.name}」上传失败`));
      }
    }
    onChange(next);
    if (inputRef.current) inputRef.current.value = "";
  };

  return (
    <div className={cn("flex flex-col gap-2", className)}>
      {value.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {value.map((item) => (
            <span key={item.ref} className="inline-flex max-w-56 items-center gap-1 rounded-md border border-border/70 bg-muted/40 py-0.5 pr-1 pl-2 text-[11px]">
              <Paperclip className="size-3 shrink-0 text-muted-foreground" />
              <span className="truncate">{item.name}</span>
              <button
                type="button"
                aria-label={`移除 ${item.name}`}
                className="grid size-4 place-items-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
                onClick={() => onChange(value.filter((other) => other.ref !== item.ref))}
              >
                <X className="size-3" />
              </button>
            </span>
          ))}
        </div>
      ) : null}
      <div>
        <input ref={inputRef} type="file" multiple className="hidden" onChange={(event) => void pick(event.target.files)} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 gap-1 text-xs"
          disabled={upload.isPending || value.length >= max}
          onClick={() => inputRef.current?.click()}
        >
          {upload.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Upload className="size-3.5" />}
          附件
        </Button>
      </div>
    </div>
  );
}

// ── 小件 ──

/** 段落标题：左侧标题，右侧动作。 */
export function SubHeading({ title, count, action, className }: { title: string; count?: number; action?: ReactNode; className?: string }) {
  return (
    <div className={cn("flex min-w-0 items-center justify-between gap-2", className)}>
      <h4 className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
        {title}
        {typeof count === "number" ? <span className="text-[11px] font-normal text-muted-foreground tabular-nums">{count}</span> : null}
      </h4>
      {action}
    </div>
  );
}

/** 判定结论条：能力名 + 现状。 */
export function CapabilityRow({ label, blocked, enforcement }: { label: string; blocked: boolean; enforcement?: string }) {
  return (
    <div className="flex min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-muted/40">
      {blocked ? <Ban className="size-3.5 shrink-0 text-rose-500" /> : <CheckCircle2 className="size-3.5 shrink-0 text-emerald-500" />}
      <span className={cn("min-w-0 flex-1 truncate text-xs", blocked ? "font-medium text-foreground" : "text-muted-foreground")}>{label}</span>
      {enforcement ? <span className="hidden truncate font-mono text-[10px] text-muted-foreground/80 2xl:inline">{enforcement}</span> : null}
      <span className={cn("shrink-0 text-[11px]", blocked ? "text-rose-600 dark:text-rose-400" : "text-muted-foreground")}>{blocked ? "已停用" : "正常"}</span>
    </div>
  );
}
