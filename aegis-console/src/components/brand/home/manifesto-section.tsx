"use client";

import { useMemo, useRef } from "react";
import { m, useScroll, useTransform, type MotionValue } from "motion/react";
import { manifesto } from "@/components/brand/home/home-content";
import { usePinned } from "@/components/brand/home/scroll";

/** 未点亮时的不透明度：读得出字形，又明显退在后面 */
const DIM = 0.16;
/** 逐字点亮占用的进度区间，两端各留一段静止 */
const RANGE_START = 0.12;
const RANGE_END = 0.82;
/** 每个字的过渡跨度是平均字距的几倍：大于 1 时相邻几个字同时在亮，读起来是一道光扫过 */
const SPREAD = 5;

function Glyph({
  char,
  progress,
  start,
  end,
}: {
  char: string;
  progress: MotionValue<number>;
  start: number;
  end: number;
}) {
  const opacity = useTransform(progress, [start, end], [DIM, 1]);
  return <m.span style={{ opacity }}>{char}</m.span>;
}

/**
 * 第二幕：宣言。
 *
 * 一段话以浅灰整体出现，舞台钉住期间随滚动逐字变成前景色。
 * 读屏软件读到的是整句（外层 aria-label），逐字的 span 对它隐藏。
 * 「减少动态效果」下不钉住，整段直接以前景色显示。
 */
export function ManifestoSection() {
  const pinned = usePinned();
  const ref = useRef<HTMLElement>(null);
  const { scrollYProgress } = useScroll({ target: ref, offset: ["start start", "end end"] });

  // 每个字在整段里的序号，决定它在进度区间里的位置
  const lines = useMemo(() => {
    const total = manifesto.reduce((sum, line) => sum + Array.from(line).length, 0);
    const step = (RANGE_END - RANGE_START) / total;
    let index = 0;
    return manifesto.map((line) =>
      Array.from(line).map((char) => {
        const start = RANGE_START + index * step;
        index += 1;
        return { char, start, end: Math.min(start + step * SPREAD, RANGE_END + step) };
      })
    );
  }, []);

  const text = (
    <p
      aria-label={manifesto.join("")}
      className="mx-auto max-w-5xl px-5 text-center text-[clamp(1.75rem,4.6vw,3.75rem)] leading-[1.35] font-semibold tracking-[0.02em] text-balance"
    >
      {lines.map((glyphs, lineIndex) => (
        <span key={lineIndex} aria-hidden className="block">
          {pinned
            ? glyphs.map((glyph, glyphIndex) => (
                <Glyph key={glyphIndex} progress={scrollYProgress} {...glyph} />
              ))
            : manifesto[lineIndex]}
        </span>
      ))}
    </p>
  );

  if (!pinned) {
    return (
      <section ref={ref} className="py-28 md:py-40">
        {text}
      </section>
    );
  }

  return (
    <section ref={ref} className="relative h-[160vh] md:h-[200vh]">
      <div className="sticky top-0 flex h-svh items-center">{text}</div>
    </section>
  );
}
