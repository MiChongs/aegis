"use client";

import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";
import { toast } from "sonner";
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ApiError } from "@/lib/api/client";
import { useStorageCatalog } from "@/lib/storage-center-hooks";
import { cn } from "@/lib/utils";
import { SIZE_UNITS, StorageBrandBadge, providerMeta, type SizeUnit } from "./storage-shared";

/** 存储中心各面板共用的外壳与小件。只管展示，业务逻辑留在各自面板。 */

export function StorageCard({
  title,
  icon: Icon,
  aside,
  children,
  className,
  bodyClassName
}: {
  title?: ReactNode;
  icon?: LucideIcon;
  aside?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClassName?: string;
}) {
  return (
    <section className={cn("flex min-w-0 flex-col overflow-hidden rounded-2xl border bg-card", className)}>
      {title ? (
        <header className="flex min-h-12 flex-wrap items-center gap-2 px-4 pt-3 pb-2">
          {Icon ? <Icon className="size-4 text-muted-foreground" /> : null}
          <h3 className="min-w-0 flex-1 truncate text-sm font-semibold">{title}</h3>
          {aside ? <div className="flex shrink-0 items-center gap-2">{aside}</div> : null}
        </header>
      ) : null}
      <div className={cn("min-w-0 flex-1 px-4 pb-4", !title && "pt-4", bodyClassName)}>{children}</div>
    </section>
  );
}

export function StorageEmpty({
  icon: Icon,
  title,
  action,
  className
}: {
  icon: LucideIcon;
  title: string;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <Empty className={cn("gap-4 rounded-2xl border bg-card", className)}>
      <EmptyHeader>
        <EmptyMedia variant="icon" className="mb-0 size-11 rounded-xl text-muted-foreground">
          <Icon className="size-5" />
        </EmptyMedia>
        <EmptyTitle className="text-sm text-muted-foreground">{title}</EmptyTitle>
      </EmptyHeader>
      {action ? <EmptyContent className="flex-row justify-center gap-2">{action}</EmptyContent> : null}
    </Empty>
  );
}

/** 面板内的空状态：不带边框，放在已有卡片里 */
export function InlineEmpty({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("grid place-items-center py-10 text-xs text-muted-foreground", className)}>{children}</div>;
}

export function GroupLabel({ children, count, className }: { children: ReactNode; count?: number; className?: string }) {
  return (
    <div className={cn("flex items-center gap-2 text-xs font-medium text-muted-foreground", className)}>
      {children}
      {count !== undefined ? <span className="rounded-full bg-muted px-1.5 text-[10px] leading-4 tabular-nums">{count}</span> : null}
    </div>
  );
}

/** 存储源的品牌徽章 + 名称 */
export function SourceLabel({ id, provider, name, className }: { id?: number | null; provider?: string; name?: string; className?: string }) {
  const { names, providers, nameOf } = useStorageCatalog();
  const known = id ? names.get(id) : undefined;
  const kind = provider ?? known?.provider;
  return (
    <span className={cn("inline-flex min-w-0 items-center gap-2", className)}>
      <StorageBrandBadge meta={providerMeta(providers, kind ?? "")} provider={kind} size="sm" />
      <span className="truncate text-sm font-medium">{name || nameOf(id)}</span>
    </span>
  );
}

/** 存储源下拉。`all` 给出时多一个「全部」选项，值为 null。 */
export function SourceSelect({
  value,
  onChange,
  all,
  includeShared,
  disabled,
  className
}: {
  value: number | null;
  onChange: (value: number | null) => void;
  all?: string;
  /** 应用可写入的平台存储源也列出来 */
  includeShared?: boolean;
  disabled?: boolean;
  className?: string;
}) {
  const { sources, shared } = useStorageCatalog();
  const options = [
    ...sources.map((item) => ({ id: item.id, name: item.config_name })),
    ...(includeShared ? shared.filter((item) => item.configId > 0).map((item) => ({ id: item.configId, name: `${item.configName}（平台）` })) : [])
  ];
  if (value !== null && !options.some((item) => item.id === value)) options.push({ id: value, name: `#${value}` });
  return (
    <Select
      value={value === null ? "all" : String(value)}
      onValueChange={(next) => onChange(next === "all" ? null : Number(next))}
      disabled={disabled}
    >
      <SelectTrigger size="sm" className={cn("w-44 text-xs", className)}>
        <SelectValue placeholder="选择存储源" />
      </SelectTrigger>
      <SelectContent>
        {all ? <SelectItem value="all">{all}</SelectItem> : null}
        {options.map((item) => (
          <SelectItem key={item.id} value={String(item.id)}>
            {item.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function SizeInput({
  value,
  unit,
  onChange,
  placeholder = "不限",
  onEnter,
  className
}: {
  value: string;
  unit: SizeUnit;
  onChange: (value: string, unit: SizeUnit) => void;
  placeholder?: string;
  onEnter?: () => void;
  className?: string;
}) {
  return (
    <div className={cn("flex items-center", className)}>
      <Input
        value={value}
        inputMode="decimal"
        placeholder={placeholder}
        className="min-w-0 rounded-r-none font-mono"
        onChange={(e) => onChange(e.target.value.replace(/[^\d.]/g, ""), unit)}
        onKeyDown={(e) => e.key === "Enter" && onEnter?.()}
      />
      <Select value={unit} onValueChange={(next) => onChange(value, next as SizeUnit)}>
        <SelectTrigger className="w-[72px] shrink-0 rounded-l-none border-l-0">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {SIZE_UNITS.map((item) => (
            <SelectItem key={item} value={item}>
              {item}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

export function errorText(error: unknown, fallback: string) {
  return error instanceof ApiError ? error.message : fallback;
}

/** 执行一次写操作并提示结果，返回是否成功 */
export async function attempt(action: () => Promise<unknown>, messages: { success?: string; failure: string }): Promise<boolean> {
  try {
    await action();
    if (messages.success) toast.success(messages.success);
    return true;
  } catch (error) {
    toast.error(errorText(error, messages.failure));
    return false;
  }
}

/* ── 分类色 ── */

/** 按固定顺序取用；超出的归入「其他」，不循环取色 */
export const SERIES_COLORS = [
  { light: "#257de0", dark: "#338ced" },
  { light: "#f47230", dark: "#e76624" },
  { light: "#00b894", dark: "#00a888" },
  { light: "#f2a600", dark: "#d28e05" },
  { light: "#ee7fac", dark: "#e24d8b" }
] as const;

const OTHER_COLOR = { light: "#a1a1aa", dark: "#71717a" };

export type Share = { id: number; name: string; size: number; count: number };
export type ColoredShare = Share & { color: { light: string; dark: string }; other?: boolean };

/** 给占比分段配色：颜色跟着存储源走（按 ID 排位），大小变化不会换色 */
export function colorShares(items: Share[]): ColoredShare[] {
  const used = items.filter((item) => item.size > 0 || item.count > 0);
  const bySize = [...used].sort((a, b) => b.size - a.size);
  const shown = bySize.slice(0, SERIES_COLORS.length);
  const slots = new Map([...shown].sort((a, b) => a.id - b.id).map((item, index) => [item.id, SERIES_COLORS[index]!]));
  const result: ColoredShare[] = shown.map((item) => ({ ...item, color: slots.get(item.id)! }));
  const rest = bySize.slice(SERIES_COLORS.length);
  if (rest.length > 0) {
    result.push({
      id: -1,
      name: `其他 ${rest.length} 个`,
      size: rest.reduce((sum, item) => sum + item.size, 0),
      count: rest.reduce((sum, item) => sum + item.count, 0),
      color: OTHER_COLOR,
      other: true
    });
  }
  return result;
}

/** 深浅两档色值经 CSS 变量给到同一个元素 */
export function swatchStyle(color: { light: string; dark: string }) {
  return { "--swatch": color.light, "--swatch-dark": color.dark } as React.CSSProperties;
}
export const SWATCH = "bg-[var(--swatch)] dark:bg-[var(--swatch-dark)]";
