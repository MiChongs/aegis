"use client";

import type { ReactNode } from "react";
import { m, useReducedMotion } from "motion/react";
import { APPLE_EASE } from "@/components/brand/home/scroll";
import { cn } from "@/lib/utils";

/**
 * 首页分区的公共排版原语：容器宽度与横向内边距、
 * 「eyebrow → 标题 → 描述」的标题组、以及触发式入场动效。
 *
 * `Reveal` 用于不钉住的内容（数字、收尾、窄屏下的能力域与接入）：
 * 进入视口时淡入上移一次，时长 0.8 秒，曲线与滚动叙事的各幕相同。
 */

export const SECTION_CONTAINER = "mx-auto w-full max-w-7xl px-5 md:px-8";

export function Reveal({
  children,
  delay = 0,
  className,
}: {
  children: ReactNode;
  delay?: number;
  className?: string;
}) {
  const reduced = useReducedMotion();

  if (reduced) return <div className={className}>{children}</div>;

  return (
    <m.div
      initial={{ opacity: 0, y: 24 }}
      whileInView={{ opacity: 1, y: 0 }}
      viewport={{ once: true, margin: "-60px" }}
      transition={{ duration: 0.8, ease: APPLE_EASE, delay }}
      className={className}
    >
      {children}
    </m.div>
  );
}

export function SectionHeading({
  eyebrow,
  title,
  description,
  align = "start",
  className,
}: {
  eyebrow?: string;
  title: string;
  description?: string;
  align?: "start" | "center";
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex flex-col gap-3",
        align === "center" && "items-center text-center",
        className
      )}
    >
      {eyebrow ? (
        <span className="text-xs font-medium tracking-[0.18em] text-muted-foreground uppercase">
          {eyebrow}
        </span>
      ) : null}
      <h2 className="text-2xl font-semibold tracking-tight text-balance sm:text-3xl md:text-4xl">
        {title}
      </h2>
      {description ? (
        <p
          className={cn(
            "max-w-2xl text-sm leading-relaxed text-pretty text-muted-foreground sm:text-base",
            align === "center" && "mx-auto"
          )}
        >
          {description}
        </p>
      ) : null}
    </div>
  );
}

export function Section({
  id,
  children,
  className,
  bordered = false,
}: {
  id?: string;
  children: ReactNode;
  className?: string;
  /** 上沿画一条分隔线。相邻两个分区都开时只会看到一条 */
  bordered?: boolean;
}) {
  return (
    <section
      id={id}
      className={cn(
        "scroll-mt-20 py-16 md:py-24",
        bordered && "border-t",
        className
      )}
    >
      <div className={SECTION_CONTAINER}>{children}</div>
    </section>
  );
}
