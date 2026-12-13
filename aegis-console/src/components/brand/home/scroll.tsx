"use client";

import { useSyncExternalStore, type ReactNode, type RefObject } from "react";
import { ReactLenis } from "lenis/react";
import { useInView, useReducedMotion, useTransform, type MotionValue } from "motion/react";
import "lenis/dist/lenis.css";

/**
 * 首页滚动叙事的公共部件。
 *
 * 做法与 apple.com 的产品页相同：外层容器给出滚动距离（例如 300vh），
 * 里面一层 `position: sticky` 的舞台钉在视口上，舞台里的元素按容器的
 * 滚动进度（0 → 1）做 transform / opacity 过渡，进度走完舞台随容器离开。
 *
 * 四条约束：
 *
 * 1. **平滑只做一层。** Lenis 负责把滚轮输入变平滑，各幕直接读滚动进度，
 *    不再叠加弹簧或缓动，否则画面会落后于手指，像拖着走。
 * 2. **只动 transform 与 opacity，输入区间严格递增且全部落在 0 到 1 之内。**
 *    motion 会把由滚动进度派生的 opacity / transform 交给浏览器的 ScrollTimeline
 *    在合成线程上播放，关键帧偏移量取 `[0, ...输入区间, 1]`；区间里出现负数或
 *    大于 1 的值，偏移量不再单调，WAAPI 直接抛出「Offsets must be monotonically
 *    non-decreasing」。需要「从一开始就到位」时省掉那一端的点，不写 -1 或 2。
 * 3. **减少动态效果时整页静态。** Lenis 自动退回原生滚动（respectReducedMotion），
 *    各幕不再钉住，直接呈现最终状态，信息一条不少。
 * 4. **窄屏只钉前两幕。** 能力域与接入两幕的舞台需要左右分栏，窄屏上改为纵向排列
 *    加进入淡入，触摸滚动也不必长时间停在同一屏。
 */

/** 与 apple.com 正文动效同一条曲线，起步干脆、收尾很长 */
export const APPLE_EASE: [number, number, number, number] = [0.28, 0.11, 0.32, 1];

export function SmoothScroll({ children }: { children: ReactNode }) {
  return (
    <ReactLenis
      root
      options={{
        lerp: 0.1,
        smoothWheel: true,
        // 顶栏里的分区锚点交给 Lenis 平滑滚动，留出顶栏高度
        anchors: { offset: -48 },
      }}
    >
      {children}
    </ReactLenis>
  );
}

const WIDE_QUERY = "(min-width: 768px)";

function subscribeWide(onChange: () => void) {
  const query = window.matchMedia(WIDE_QUERY);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
}

/**
 * 宽屏判定。服务端按宽屏渲染：用到它的两幕都在首屏以下，
 * 窄屏在水合时切换版式，访客看不到这一下。
 */
function useWide() {
  return useSyncExternalStore(
    subscribeWide,
    () => window.matchMedia(WIDE_QUERY).matches,
    () => true
  );
}

/**
 * 这一幕是否钉住播放。
 *
 * `wideOnly` 的幕在窄屏上退回纵向排列；任何一幕在「减少动态效果」下都不钉住。
 */
export function usePinned({ wideOnly = false }: { wideOnly?: boolean } = {}) {
  const reduced = useReducedMotion();
  const wide = useWide();
  if (reduced) return false;
  return wideOnly ? wide : true;
}

/**
 * 舞台在视口内时返回 `"transform"`，离开后返回 `"auto"`。
 *
 * 只给正在播放的那一幕提升合成层：六幕常驻 `will-change` 会让浏览器
 * 同时为几张满屏大图保留显存，滚到别处时反而更卡。
 */
export function useWillChange(ref: RefObject<HTMLElement | null>) {
  const active = useInView(ref, { margin: "10% 0px" });
  return active ? "transform" : "auto";
}

/**
 * 分段交替：`count` 段平分 0 → 1 的进度，第 `index` 段在自己的区间里取 1、
 * 区间外取 0，交界处用 `fade` 的宽度交叉过渡。第一段从进度 0 起就是 1，
 * 最后一段到进度 1 仍是 1，舞台刚钉住与即将离开时画面都是完整的。
 */
export function useSegment(
  progress: MotionValue<number>,
  index: number,
  count: number,
  fade = 0.05
) {
  const start = index / count;
  const end = (index + 1) / count;
  const first = index === 0;
  const last = index === count - 1;
  const input: number[] = [];
  const output: number[] = [];
  if (!first) {
    input.push(start - fade, start + fade);
    output.push(0, 1);
  }
  if (!last) {
    input.push(end - fade, end + fade);
    output.push(1, 0);
  }
  if (input.length === 0) {
    // 只有一段时全程为 1
    input.push(0, 1);
    output.push(1, 1);
  }
  return useTransform(progress, input, output);
}
