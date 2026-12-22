"use client";

import type { ReactNode } from "react";
import { ApiError } from "@/lib/api-client";
import type { Release, ReleaseStatus, ReleaseUpdateType, ReleaseVisibility } from "@/lib/api/types";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

/** 发布中心共用的取值表与小部件。取值与后端 internal/domain/app/release.go 一一对应。 */

export const DATA_FONT = "font-mono tabular-nums";

export const RELEASE_PLATFORMS = [
  { value: "android", label: "Android" },
  { value: "android_tv", label: "Android TV" },
  { value: "ios", label: "iOS" },
  { value: "harmony", label: "HarmonyOS" },
  { value: "windows", label: "Windows" },
  { value: "macos", label: "macOS" },
  { value: "linux", label: "Linux" },
  { value: "web", label: "Web" },
  { value: "all", label: "全平台" }
];

export const RELEASE_STATUSES: Array<{
  value: ReleaseStatus;
  label: string;
  variant: "success" | "warning" | "secondary" | "danger" | "info";
}> = [
  { value: "draft", label: "草稿", variant: "secondary" },
  { value: "scheduled", label: "待发布", variant: "info" },
  { value: "published", label: "下发中", variant: "success" },
  { value: "paused", label: "已暂停", variant: "warning" },
  { value: "revoked", label: "已撤回", variant: "danger" }
];

export const UPDATE_TYPES: Array<{ value: ReleaseUpdateType; label: string; hint: string }> = [
  { value: "optional", label: "可选更新", hint: "用户可跳过此版本" },
  { value: "recommended", label: "推荐更新", hint: "醒目提示，仍可稍后" },
  { value: "force", label: "强制更新", hint: "不更新无法继续使用" }
];

export const VISIBILITIES: Array<{ value: ReleaseVisibility; label: string; hint: string }> = [
  { value: "public", label: "公开", hint: "所有人可见，含未登录用户与官网" },
  { value: "signed_in", label: "仅登录用户", hint: "未登录用户与官网访客不可见" },
  { value: "testers", label: "仅内测名单", hint: "只有内测名单中的用户与设备可见" }
];

export const COMMON_ABIS = ["arm64-v8a", "armeabi-v7a", "x86_64", "x86", "universal"];

/** 灰度比例一律用万分位，10000 为全量 */
export const BPS_FULL = 10_000;

/** 与后端权限目录一致（internal/authz/tree.go 的 version.release 与 app.channel） */
export const RELEASE_PERMISSIONS = {
  write: "version:release:write",
  publish: "version:release:publish",
  delete: "version:release:delete",
  channel: "app:channel:write"
} as const;

/** 漏斗配色：红绿在色觉障碍下接近，失败另用虚线并始终带文字 */
export const FUNNEL_COLORS = {
  offered: { light: "#a1a1aa", dark: "#71717a" },
  downloaded: { light: "#2a78d6", dark: "#5b9df0" },
  installed: { light: "#0f9f6e", dark: "#2fae7c" },
  failed: { light: "#e34948", dark: "#ee6a5f" }
};

export const HISTORY_ACTIONS: Record<string, string> = {
  created: "新建",
  updated: "修改",
  duplicated: "复制",
  imported: "导入",
  published: "发布",
  scheduled: "预约发布",
  paused: "暂停",
  resumed: "恢复下发",
  revoked: "撤回",
  rollout: "调整灰度",
  plan: "修改放量计划",
  stage_advanced: "进入下一阶段",
  guard_paused: "熔断暂停",
  deleted: "删除"
};

/** 12.5% 这样的写法，最多两位小数 */
export function formatBps(bps?: number | null) {
  return `${Number(((bps ?? 0) / 100).toFixed(2))}%`;
}

export function formatHold(minutes: number) {
  if (minutes <= 0) return "手动";
  if (minutes % 1440 === 0) return `${minutes / 1440} 天`;
  if (minutes % 60 === 0) return `${minutes / 60} 小时`;
  if (minutes > 60) return `${Math.floor(minutes / 60)} 小时 ${minutes % 60} 分`;
  return `${minutes} 分钟`;
}

export function formatNumber(value?: number | null) {
  return (value ?? 0).toLocaleString("zh-CN");
}

export const CHANNEL_LEVELS = [
  { value: "stable", label: "正式" },
  { value: "beta", label: "Beta" },
  { value: "alpha", label: "Alpha" },
  { value: "canary", label: "Canary" },
  { value: "nightly", label: "Nightly" }
];

export function platformLabel(value?: string) {
  return RELEASE_PLATFORMS.find((item) => item.value === value)?.label ?? value ?? "—";
}

export function updateTypeLabel(value?: string) {
  return UPDATE_TYPES.find((item) => item.value === value)?.label ?? "可选更新";
}

export function visibilityLabel(value?: string) {
  return VISIBILITIES.find((item) => item.value === value)?.label ?? "公开";
}

export function ReleaseStatusBadge({ release, className }: { release: Pick<Release, "status" | "effectiveStatus">; className?: string }) {
  const meta =
    RELEASE_STATUSES.find((item) => item.value === (release.effectiveStatus || release.status)) ?? RELEASE_STATUSES[0];
  return (
    <Badge variant={meta.variant} className={className}>
      {meta.label}
    </Badge>
  );
}

export function UpdateTypeBadge({ value }: { value?: string }) {
  if (value === "force") return <Badge variant="danger">强制更新</Badge>;
  if (value === "recommended") return <Badge variant="warning">推荐更新</Badge>;
  return <Badge variant="outline">可选更新</Badge>;
}

export function ChannelDot({ color, className }: { color?: string; className?: string }) {
  return (
    <span
      className={cn("inline-block size-2 shrink-0 rounded-full bg-muted-foreground/40", className)}
      style={color ? { backgroundColor: color } : undefined}
    />
  );
}

export function formatBytes(bytes?: number | null) {
  const value = bytes ?? 0;
  if (value <= 0) return "—";
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  if (value < 1024 * 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MB`;
  return `${(value / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

export function percent(part: number, whole: number) {
  if (!whole) return "—";
  return `${((part / whole) * 100).toFixed(1)}%`;
}

/** 一行标签值。详情面板里大量用到，统一行高与对齐。 */
export function FieldRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 py-1.5 text-sm">
      <span className="shrink-0 text-muted-foreground">{label}</span>
      <span className="min-w-0 text-right">{children}</span>
    </div>
  );
}

/** 逗号、空格、换行分隔的列表 → 去重后的数组。 */
export function parseList(text: string): string[] {
  const out: string[] = [];
  for (const raw of text.split(/[\s,，;；]+/)) {
    const item = raw.trim();
    if (item && !out.includes(item)) out.push(item);
  }
  return out;
}

export function parseIdList(text: string): number[] {
  return parseList(text)
    .map((item) => Number(item))
    .filter((item) => Number.isInteger(item) && item > 0);
}

/** 当前浏览器时区下的 datetime-local 值 → ISO。 */
export function localInputToIso(value: string): string | null {
  if (!value.trim()) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date.toISOString();
}

export function errorText(error: unknown, fallback: string) {
  return error instanceof ApiError ? error.message : fallback;
}

/** 失败率：安装成功与失败里失败的占比；没有样本返回 null */
export function failureRate(stat?: { installed: number; failed: number } | null) {
  const total = (stat?.installed ?? 0) + (stat?.failed ?? 0);
  return total ? ((stat?.failed ?? 0) / total) * 100 : null;
}

/** 页面里的一块：标题行 + 内容 */
export function Block({
  title,
  action,
  children,
  className,
  bodyClassName
}: {
  title: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClassName?: string;
}) {
  return (
    <section className={cn("min-w-0 overflow-hidden rounded-xl border bg-card", className)}>
      <header className="flex min-h-11 items-center justify-between gap-3 border-b px-4 py-1.5">
        <h3 className="text-sm font-medium">{title}</h3>
        {action}
      </header>
      <div className={cn("p-4", bodyClassName)}>{children}</div>
    </section>
  );
}

export function Blank({ children, className }: { children: ReactNode; className?: string }) {
  return <p className={cn("py-10 text-center text-sm text-muted-foreground", className)}>{children}</p>;
}

/** 分段单选。选中态用前景色底，放在卡片、弹窗、页面底色上都看得清。 */
export function Segmented<T extends string | number>({
  label,
  value,
  onChange,
  options,
  className
}: {
  label: string;
  value: T;
  onChange: (value: T) => void;
  options: Array<{ value: T; label: ReactNode }>;
  className?: string;
}) {
  return (
    <div role="radiogroup" aria-label={label} className={cn("inline-flex rounded-lg bg-foreground/[0.06] p-0.5", className)}>
      {options.map((option, index) => {
        const on = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={on ? 0 : -1}
            className={cn(
              "inline-flex min-h-7 flex-1 items-center justify-center gap-1.5 whitespace-nowrap rounded-md px-3 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
              on ? "bg-foreground font-medium text-background" : "text-muted-foreground hover:text-foreground"
            )}
            onClick={() => onChange(option.value)}
            onKeyDown={(event) => {
              const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
              if (!step) return;
              event.preventDefault();
              const next = (index + step + options.length) % options.length;
              onChange(options[next]!.value);
              (event.currentTarget.parentElement?.children[next] as HTMLElement | undefined)?.focus();
            }}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
