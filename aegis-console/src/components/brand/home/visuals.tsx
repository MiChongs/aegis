"use client";

import { useEffect, useMemo, useRef, type ReactNode } from "react";
import {
  animate,
  m,
  useInView,
  useMotionValue,
  useMotionValueEvent,
  useReducedMotion,
} from "motion/react";
import { cn } from "@/lib/utils";

/**
 * 首页的视觉原语：底纹、遮罩逐行揭示与数字滚动。
 * 全部由 `globals.css` 里 `--home-*` 那组令牌着色，深浅两套各自成立。
 *
 * 两条约束：
 *
 * 1. **不在动画帧里 setState。** 数字滚动走 MotionValue 写 `textContent`。
 * 2. **数字的静态值必须出现在 SSR 输出里。** 滚动只是动效，
 *    没有 JS 的时候页面上得是真实数字而不是 0。
 */

/* ─────────────────────────── 底纹 ─────────────────────────── */

type PatternProps = {
  variant?: "grid" | "dots";
  /** 网格边长，默认 56px */
  size?: number;
  /** 溶解遮罩，默认顶部椭圆 */
  mask?: string;
  className?: string;
};

export function Pattern({ variant = "grid", size, mask, className }: PatternProps) {
  return (
    <div
      aria-hidden
      className={cn(
        "pointer-events-none absolute inset-0",
        variant === "grid" ? "home-grid-pattern" : "home-dot-pattern",
        className
      )}
      style={
        {
          ...(size ? { "--home-grid-size": `${size}px` } : {}),
          ...(mask ? { "--home-grid-mask": mask } : {}),
        } as React.CSSProperties
      }
    />
  );
}

/* ─────────────────────────── 文字动画 ─────────────────────────── */

/** 与全站切换同一条曲线族，收尾极慢，像被"推"到位而不是弹到位 */
export const TEXT_EASE: [number, number, number, number] = [0.16, 1, 0.3, 1];

/**
 * 遮罩逐行揭示。
 *
 * 外层 `overflow-hidden` 是关键：文字从自己那一行的下沿升上来，
 * 看起来是被"印"出来的。淡入 + 位移做不出这个效果，那只是元素在飘。
 */
export function MaskLine({
  children,
  delay = 0,
  duration = 0.9,
  className,
}: {
  children: ReactNode;
  delay?: number;
  duration?: number;
  className?: string;
}) {
  const reduced = useReducedMotion();

  if (reduced) return <span className={cn("block", className)}>{children}</span>;

  return (
    <span className={cn("block overflow-hidden", className)}>
      <m.span
        className="block"
        initial={{ y: "108%" }}
        animate={{ y: 0 }}
        transition={{ duration, ease: TEXT_EASE, delay }}
      >
        {children}
      </m.span>
    </span>
  );
}

/* ─────────────────────────── 数字滚动 ─────────────────────────── */

/**
 * 进入视口时从 0 滚到目标值。
 *
 * 静态文本直接渲染在 span 里（SSR 输出的就是真实数字），动画只是把
 * `textContent` 逐帧改写；因此 JS 没跑起来、或者 reduce 档下，
 * 页面上仍然是那个数，不会停在 0。
 */
export function CountUp({ value, className }: { value: string; className?: string }) {
  const reduced = useReducedMotion();
  const ref = useRef<HTMLSpanElement>(null);
  const inView = useInView(ref, { once: true, margin: "-40px" });

  // "1000+" → { target: 1000, suffix: "+" }；纯文本则 target 为 null
  const { target, suffix } = useMemo(() => {
    const matched = /^(\d+)(.*)$/.exec(value);
    return matched
      ? { target: Number(matched[1]), suffix: matched[2] ?? "" }
      : { target: null, suffix: "" };
  }, [value]);

  const count = useMotionValue(target ?? 0);

  useMotionValueEvent(count, "change", (latest) => {
    if (ref.current) ref.current.textContent = `${Math.round(latest)}${suffix}`;
  });

  useEffect(() => {
    if (target === null || reduced || !inView) return;
    count.set(0);
    const controls = animate(count, target, {
      duration: 1.4,
      ease: [0.22, 1, 0.36, 1],
    });
    return () => controls.stop();
  }, [count, inView, reduced, target]);

  return (
    <span ref={ref} className={className}>
      {value}
    </span>
  );
}
