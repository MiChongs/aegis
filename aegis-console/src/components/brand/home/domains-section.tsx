"use client";

import { useRef } from "react";
import { m, useScroll, useTransform, type MotionValue } from "motion/react";
import { Badge } from "@/components/ui/badge";
import { ConsoleShot } from "@/components/brand/home/console-shot";
import { domains, domainsSection, type HomeDomain } from "@/components/brand/home/home-content";
import { Reveal, SECTION_CONTAINER } from "@/components/brand/home/section";
import { usePinned, useSegment, useWillChange } from "@/components/brand/home/scroll";

const COUNT = domains.length;

/** 相邻两屏之间平移所占的进度：其余进度停在原位，留给访客读完一屏 */
const SWIPE = 0.07;

/**
 * 轨道位移的关键帧：每个交界点 `k/COUNT` 前后各 SWIPE 完成一次整屏平移。
 * 输入严格递增且都在 [0, 1] 内（WAAPI 加速的要求，见 scroll.tsx 的 useSegment）。
 */
const TRACK_INPUT = Array.from({ length: COUNT - 1 }, (_, i) => {
  const edge = (i + 1) / COUNT;
  return [edge - SWIPE, edge + SWIPE];
}).flat();
const TRACK_OUTPUT = Array.from({ length: COUNT - 1 }, (_, i) => [
  `${(-i * 100) / COUNT}%`,
  `${(-(i + 1) * 100) / COUNT}%`,
]).flat();

/**
 * 截图列宽度：版心内的剩余宽度与「视口高度换算出的宽度」取小，
 * 顶部标题、页名与底部留白之外的高度刚好放下一张 16:10 的截图。
 * 外层必须是确定宽度（w-full）：按内容收缩的外层会让百分比宽度失去参照，
 * 截图还没加载的那几屏会缩成一条。
 */
const SHOT_COLUMN = "w-[min(100%,calc((100svh-15rem)*1.6))]";

function DomainTags({ tags }: { tags: string[] }) {
  return (
    <div className="flex flex-wrap gap-2">
      {tags.map((tag) => (
        <Badge key={tag} variant="outline" className="rounded-full px-3 py-1 font-normal">
          {tag}
        </Badge>
      ))}
    </div>
  );
}

function DomainCopy({ domain, index }: { domain: HomeDomain; index: number }) {
  return (
    <>
      <span className="font-mono text-xs text-muted-foreground tabular-nums">
        {String(index + 1).padStart(2, "0")} / {String(COUNT).padStart(2, "0")}
      </span>
      <h3 className="text-3xl font-semibold tracking-tight md:text-4xl">{domain.label}</h3>
      <p className="text-lg leading-relaxed text-pretty text-muted-foreground">{domain.title}</p>
      <DomainTags tags={domain.tags} />
    </>
  );
}

/** 截图上方的一行页名：说明这张图是控制台的哪一页 */
function DomainPage({ domain }: { domain: HomeDomain }) {
  return (
    <span className="flex items-center gap-2 text-xs text-muted-foreground">
      <span className="size-1.5 rounded-full" style={{ background: "var(--home-accent)" }} />
      控制台 / {domain.page}
    </span>
  );
}

/** 顶部的一段进度：名称在本屏时点亮，下沿细线随本屏进度伸长 */
function DomainStep({
  domain,
  index,
  progress,
}: {
  domain: HomeDomain;
  index: number;
  progress: MotionValue<number>;
}) {
  const active = useSegment(progress, index, COUNT, SWIPE);
  const opacity = useTransform(active, [0, 1], [0.4, 1]);
  const fill = useTransform(progress, [index / COUNT, (index + 1) / COUNT], [0, 1]);

  return (
    <li className="flex min-w-0 flex-1 flex-col gap-2">
      <m.span className="truncate text-sm font-medium" style={{ opacity }}>
        {domain.label}
      </m.span>
      <span className="relative h-0.5 overflow-hidden rounded-full bg-border">
        <m.span
          className="absolute inset-0 origin-left rounded-full"
          style={{ scaleX: fill, background: "var(--home-accent)" }}
        />
      </span>
    </li>
  );
}

/** 轨道上的一屏：停稳时文字与截图完全显现，平移途中文字淡出、截图略微缩小 */
function DomainSlide({
  domain,
  index,
  progress,
  willChange,
}: {
  domain: HomeDomain;
  index: number;
  progress: MotionValue<number>;
  willChange: string;
}) {
  const settled = useSegment(progress, index, COUNT, SWIPE);
  const copyOpacity = useTransform(settled, [0, 1], [0.2, 1]);
  const shotScale = useTransform(settled, [0, 1], [0.92, 1]);

  return (
    <div className="h-full shrink-0" style={{ width: `${100 / COUNT}%` }}>
      <div
        className={`${SECTION_CONTAINER} grid h-full items-center gap-12 md:grid-cols-[minmax(0,18rem)_minmax(0,1fr)] lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)] lg:gap-16`}
      >
        <m.div className="flex flex-col gap-5" style={{ opacity: copyOpacity }}>
          <DomainCopy domain={domain} index={index} />
        </m.div>

        <m.div className="flex w-full justify-end" style={{ scale: shotScale, willChange }}>
          <div className={`flex flex-col gap-3 ${SHOT_COLUMN}`}>
            <DomainPage domain={domain} />
            <ConsoleShot
              name={domain.key}
              alt={domain.shotAlt}
              className="aspect-[16/10] w-full"
              sizes="(min-width: 1280px) 52rem, 70vw"
            />
          </div>
        </m.div>
      </div>
    </div>
  );
}

/**
 * 第三幕：四个能力域，横向轨道。
 *
 * 宽屏上舞台钉住 400vh，纵向滚动驱动四屏横向平移：每屏停稳时左侧是名称、
 * 一句结论与标签，右侧是控制台对应页面的截图；只在交界点前后 SWIPE 的进度里
 * 整屏平移，任何时刻画面上只有一组内容。顶部四段进度标明当前在哪一屏。
 * 窄屏与「减少动态效果」下改为纵向排列，进入视口时淡入。
 */
export function DomainsSection() {
  const pinned = usePinned({ wideOnly: true });
  const ref = useRef<HTMLElement>(null);
  const willChange = useWillChange(ref);
  const { scrollYProgress } = useScroll({ target: ref, offset: ["start start", "end end"] });
  const x = useTransform(scrollYProgress, TRACK_INPUT, TRACK_OUTPUT);

  const heading = (
    <div className="flex flex-col gap-3">
      <span className="text-xs font-medium tracking-[0.18em] text-muted-foreground uppercase">
        {domainsSection.eyebrow}
      </span>
      <h2 className="text-3xl font-semibold tracking-tight text-balance md:text-4xl">
        {domainsSection.title}
      </h2>
    </div>
  );

  if (!pinned) {
    return (
      <section ref={ref} id="domains" className="scroll-mt-16 py-24">
        <div className={SECTION_CONTAINER}>
          <Reveal>{heading}</Reveal>
          <div className="mt-14 flex flex-col gap-20">
            {domains.map((domain, index) => (
              <Reveal key={domain.key} className="flex flex-col gap-5">
                <DomainCopy domain={domain} index={index} />
                <div className="mt-3 flex flex-col gap-3">
                  <DomainPage domain={domain} />
                  <ConsoleShot name={domain.key} alt={domain.shotAlt} className="aspect-[16/10] w-full" />
                </div>
              </Reveal>
            ))}
          </div>
        </div>
      </section>
    );
  }

  return (
    <section ref={ref} id="domains" className="relative h-[400vh]">
      <div className="sticky top-0 flex h-svh flex-col overflow-hidden pt-11">
        <div className={`${SECTION_CONTAINER} flex shrink-0 items-end justify-between gap-10 pt-10`}>
          {heading}
          <ol className="flex w-[min(100%,30rem)] gap-4 pb-1.5">
            {domains.map((domain, index) => (
              <DomainStep key={domain.key} domain={domain} index={index} progress={scrollYProgress} />
            ))}
          </ol>
        </div>

        <div className="min-h-0 flex-1 pb-8">
          <m.div className="flex h-full" style={{ width: `${COUNT * 100}%`, x, willChange }}>
            {domains.map((domain, index) => (
              <DomainSlide
                key={domain.key}
                domain={domain}
                index={index}
                progress={scrollYProgress}
                willChange={willChange}
              />
            ))}
          </m.div>
        </div>
      </div>
    </section>
  );
}
