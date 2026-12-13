"use client";

import { useRef } from "react";
import { m, useReducedMotion, useScroll, useTransform } from "motion/react";
import { metrics } from "@/components/brand/home/home-content";
import { Reveal, SECTION_CONTAINER } from "@/components/brand/home/section";
import { CountUp, Pattern } from "@/components/brand/home/visuals";

/**
 * 第五幕：数字。
 *
 * 四个数字都是仓库里数得出来的事实，出处写在 `home-content.ts` 的 `hint` 字段，
 * 页面上只显示标签，悬停时以提示文字给出出处。数字进入视口时从 0 滚上来，
 * SSR 输出的是最终值，没有 JS 或「减少动态效果」下页面上仍是真实数字。
 *
 * 背后的点阵以约 0.3 倍的速度反向位移：区块滚过视口的全程里点阵只走
 * 120px，前后景的速度差就是这里的纵深。
 */
export function MetricsSection() {
  const reduced = useReducedMotion();
  const ref = useRef<HTMLElement>(null);
  const { scrollYProgress } = useScroll({ target: ref, offset: ["start end", "end start"] });
  const patternY = useTransform(scrollYProgress, [0, 1], [-60, 60]);

  return (
    <section ref={ref} className="relative overflow-hidden border-y bg-muted/30">
      <m.div
        aria-hidden
        className="absolute inset-x-0 -inset-y-20"
        style={reduced ? undefined : { y: patternY }}
      >
        <Pattern
          variant="dots"
          mask="linear-gradient(90deg, transparent, #000 20%, #000 80%, transparent)"
        />
      </m.div>

      <div className={`${SECTION_CONTAINER} relative`}>
        <dl className="grid grid-cols-2 gap-x-8 gap-y-12 py-20 md:py-28 lg:grid-cols-4">
          {metrics.map((metric, index) => (
            <Reveal key={metric.label} delay={index * 0.08}>
              <dt className="sr-only">{metric.label}</dt>
              <dd className="flex flex-col items-center text-center" title={metric.hint}>
                <span
                  className="text-5xl font-semibold tracking-tight tabular-nums md:text-6xl"
                  style={{ fontFamily: "var(--font-data)" }}
                >
                  <CountUp value={metric.value} />
                </span>
                <span className="mt-3 text-sm text-muted-foreground">{metric.label}</span>
              </dd>
            </Reveal>
          ))}
        </dl>
      </div>
    </section>
  );
}
