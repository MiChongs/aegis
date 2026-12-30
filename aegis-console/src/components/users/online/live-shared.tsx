"use client";

import { useId, type ReactNode } from "react";
import { Loader2, Lock, RotateCw, WifiOff } from "lucide-react";
import { motion, useReducedMotion } from "motion/react";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatClockSeconds } from "@/lib/datetime";
import { useLive, useLiveClient } from "@/lib/online-live/hooks";
import type { LiveDimensionKey, LiveFilterKey } from "@/lib/online-live/types";
import { cn } from "@/lib/utils";

/**
 * 两种在线来源的配色，亮暗各一组，过了色觉与对比度校验；趋势、地图、构成条共用。
 * 地图要具体色值，其余地方用 SOURCE_VARS 注入的 CSS 变量。
 */
export const SOURCE_COLORS = {
  realtime: { light: "#2563eb", dark: "#3b82f6" },
  activity: { light: "#0d9488", dark: "#0d9488" }
} as const;

export const SOURCE_VARS =
  "[--online-realtime:#2563eb] [--online-activity:#0d9488] dark:[--online-realtime:#3b82f6]";

export function sourceLabel(source?: string) {
  return source === "http" ? "接口活跃" : "实时连接";
}

export function SourceDot({ source, className }: { source?: string; className?: string }) {
  return (
    <span
      className={cn("size-2 shrink-0 rounded-full", source === "http" ? "bg-(--online-activity)" : "bg-(--online-realtime)", className)}
    />
  );
}

export function formatCount(value?: number | null) {
  return typeof value === "number" ? value.toLocaleString("zh-CN") : "0";
}

/** 分布桶的显示名：空串为客户端未上报，"*" 为截断后其余项之和。 */
export function bucketLabel(key: string, dimension?: LiveFilterKey) {
  if (key === "") return "未上报";
  if (key === "*") return "其他";
  if (dimension === "source") return sourceLabel(key);
  return key;
}

export const DIMENSION_TABS: Array<{ key: LiveDimensionKey; label: string }> = [
  { key: "platform", label: "平台" },
  { key: "os", label: "系统" },
  { key: "appVersion", label: "版本" },
  { key: "device", label: "机型" },
  { key: "country", label: "国家" },
  { key: "region", label: "地区" },
  { key: "isp", label: "运营商" },
  { key: "source", label: "来源" }
];

export const FILTER_LABELS: Record<LiveFilterKey, string> = {
  ...(Object.fromEntries(DIMENSION_TABS.map((d) => [d.key, d.label])) as Record<LiveDimensionKey, string>),
  countryCode: "国家",
  point: "地点"
};

/** 「3 小时 12 分」样式的时长，入参为秒。 */
export function formatDuration(seconds?: number | null) {
  if (!seconds || seconds < 60) return "不足 1 分钟";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时 ${minutes % 60} 分`;
  return `${Math.floor(hours / 24)} 天 ${hours % 24} 小时`;
}

/**
 * 连接状态：实时、重连中或失败。加密套件与往返时延放在提示里，
 * 失败时给出原因与重试按钮。
 */
export function LiveStatusBadge() {
  const client = useLiveClient();
  const status = useLive((s) => s.status);
  const error = useLive((s) => s.error);
  const latency = useLive((s) => s.latency);
  const updatedAt = useLive((s) => s.snapshot?.at);

  if (status === "failed") {
    return (
      <div className="flex items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-2.5 py-1.5 text-xs text-destructive">
        <WifiOff className="size-3.5" />
        <span className="max-w-64 truncate">{error || "连接失败"}</span>
        <Button variant="ghost" size="sm" className="h-6 gap-1 px-1.5 text-xs" onClick={() => client.retry()}>
          <RotateCw className="size-3" />
          重试
        </Button>
      </div>
    );
  }

  if (status !== "open") {
    return (
      <div className="flex items-center gap-2 rounded-lg border px-2.5 py-1.5 text-xs text-muted-foreground">
        <Loader2 className="size-3.5 animate-spin" />
        <span>{status === "reconnecting" ? "连接中断，正在重连" : "正在建立加密连接"}</span>
      </div>
    );
  }

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <div className="flex cursor-default items-center gap-2 rounded-lg border px-2.5 py-1.5 text-xs">
          <span className="relative flex size-2">
            <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-500/60" />
            <span className="relative inline-flex size-2 rounded-full bg-emerald-500" />
          </span>
          <span className="font-medium">实时</span>
          <Lock className="size-3 text-muted-foreground" />
          <span className="text-muted-foreground tabular-nums">{latency != null ? `${latency} ms` : "加密"}</span>
        </div>
      </TooltipTrigger>
      <TooltipContent side="bottom" className="max-w-72 text-xs leading-5">
        <div>端到端加密：ECDH P-256 密钥交换，AES-256-GCM 逐帧加密</div>
        <div>每次连接使用独立的临时密钥</div>
        {updatedAt ? <div>最近更新 {formatClockSeconds(updatedAt)}</div> : null}
      </TooltipContent>
    </Tooltip>
  );
}

/** 页内卡片：实色底、标题行、可选的右侧附加内容。 */
export function Panel({
  title,
  icon,
  extra,
  className,
  children
}: {
  title: string;
  icon?: ReactNode;
  extra?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section className={cn("flex min-w-0 flex-col rounded-2xl border bg-card", className)}>
      <header className="flex min-h-12 flex-wrap items-center justify-between gap-2 px-4 pt-3 pb-1">
        <h3 className="flex items-center gap-2 text-sm font-semibold [&_svg]:size-4 [&_svg]:text-muted-foreground">
          {icon}
          {title}
        </h3>
        {extra}
      </header>
      {children}
    </section>
  );
}

export function PanelEmpty({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cn("flex min-h-40 flex-1 items-center justify-center px-6 text-center text-xs text-muted-foreground", className)}>
      {children}
    </div>
  );
}

/** 分段切换，选中底块滑动过渡。 */
export function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
  size = "sm",
  className
}: {
  value: T;
  options: ReadonlyArray<{ value: T; label: ReactNode; icon?: ReactNode }>;
  onChange: (value: T) => void;
  label: string;
  size?: "sm" | "default";
  className?: string;
}) {
  const id = useId();
  const reduced = useReducedMotion();
  return (
    <div
      role="group"
      aria-label={label}
      className={cn("inline-flex w-max items-center rounded-lg bg-foreground/[0.06] p-0.5", className)}
    >
      {options.map((option) => {
        const active = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.value)}
            className={cn(
              "relative rounded-md text-xs whitespace-nowrap transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
              size === "sm" ? "h-7 px-2.5" : "h-8 px-3.5",
              active ? "font-medium text-foreground" : "text-muted-foreground hover:text-foreground"
            )}
          >
            {active ? (
              <motion.span
                layoutId={id}
                className="absolute inset-0 rounded-md bg-card shadow-sm ring-1 ring-foreground/5 dark:bg-foreground/15"
                transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 480, damping: 38 }}
              />
            ) : null}
            <span className="relative flex items-center gap-1.5 [&_svg]:size-3.5">
              {option.icon}
              {option.label}
            </span>
          </button>
        );
      })}
    </div>
  );
}

/** 单一色相的占比条。 */
export function ShareBar({ share, muted }: { share: number; muted?: boolean }) {
  return (
    <div className="h-1.5 overflow-hidden rounded-full bg-foreground/[0.06]">
      <div
        className={cn(
          "h-full rounded-full transition-[width] duration-500 motion-reduce:transition-none",
          muted ? "bg-muted-foreground/40" : "bg-(--online-realtime)"
        )}
        style={{ width: `${Math.max(share * 100, 1.5)}%` }}
      />
    </div>
  );
}
