"use client";

import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";
import { ToggleGroup } from "radix-ui";

import type { KitTone } from "@/components/apps/detail/app-detail-kit";
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { cn } from "@/lib/utils";

/**
 * 风控平台的外观件：面板、页签容器、分段切换、空状态。全部页签只从这里取，
 * 其余通用控件（数字输入、标签输入、占比条……）沿用流量管理那一套，从这里转出。
 */

export { ArcGauge, Bar, ChipInput, Field, FieldError, Figure, NumberField, SettingRow, StatTile } from "@/components/traffic/traffic-kit";

export function Panel({
  icon: Icon,
  title,
  aside,
  children,
  className,
  bodyClassName,
  id,
}: {
  icon?: LucideIcon;
  /** 面板统一单色，颜色只留给数据与状态 */
  tone?: KitTone;
  title: ReactNode;
  aside?: ReactNode;
  children?: ReactNode;
  className?: string;
  bodyClassName?: string;
  id?: string;
}) {
  const hasBody = children !== null && children !== undefined && children !== false;
  return (
    <section id={id} className={cn("flex min-w-0 flex-col overflow-hidden rounded-xl border bg-card", className)}>
      <header className="flex min-h-12 min-w-0 flex-wrap items-center gap-x-2 gap-y-2 px-4 py-2.5">
        {Icon ? <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" /> : null}
        <h3 className="min-w-0 flex-1 truncate text-sm font-medium">{title}</h3>
        {aside ? <div className="flex min-w-0 flex-wrap items-center gap-1.5">{aside}</div> : null}
      </header>
      {hasBody ? <div className={cn("min-w-0 flex-1 px-4 pb-4", bodyClassName)}>{children}</div> : null}
    </section>
  );
}

/** 页签内容的统一纵向节奏 */
export function TabStack({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("@container flex min-w-0 flex-col gap-4", className)}>{children}</div>;
}

export function Segmented<T extends string>({
  value,
  options,
  onChange,
  className,
  ariaLabel,
}: {
  value: T;
  options: ReadonlyArray<{ value: T; label: ReactNode }>;
  onChange: (value: T) => void;
  className?: string;
  size?: "sm" | "default";
  ariaLabel?: string;
}) {
  return (
    <ToggleGroup.Root
      type="single"
      value={value}
      aria-label={ariaLabel}
      onValueChange={(next) => {
        if (next) onChange(next as T);
      }}
      className={cn("inline-flex w-fit max-w-full flex-wrap items-center gap-0.5 rounded-lg bg-muted p-0.5", className)}
    >
      {options.map((option) => (
        <ToggleGroup.Item
          key={option.value}
          value={option.value}
          className="inline-flex h-7 items-center gap-1.5 rounded-md border border-transparent px-2.5 text-xs font-medium whitespace-nowrap text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 data-[state=on]:border-border data-[state=on]:bg-card data-[state=on]:text-foreground"
        >
          {option.label}
        </ToggleGroup.Item>
      ))}
    </ToggleGroup.Root>
  );
}

export function CardEmpty({ icon: Icon, title, action }: { icon: LucideIcon; title: string; action?: ReactNode }) {
  return (
    <Empty className="gap-3 border-0 p-8">
      <EmptyHeader>
        <EmptyMedia variant="icon" className="mb-0 size-10 rounded-xl text-muted-foreground">
          <Icon className="size-4.5" />
        </EmptyMedia>
        <EmptyTitle className="text-sm font-normal text-muted-foreground">{title}</EmptyTitle>
      </EmptyHeader>
      {action}
    </Empty>
  );
}
