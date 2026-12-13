"use client";

import { useRef } from "react";
import Link from "next/link";
import { ArrowUpRight } from "lucide-react";
import { m, useScroll, useTransform, type MotionValue } from "motion/react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import { CodeBlock } from "@/components/developers/code-block";
import {
  integrationSection,
  securityLevels,
  type HomeSecurityLevel,
} from "@/components/brand/home/home-content";
import { Reveal, SECTION_CONTAINER } from "@/components/brand/home/section";
import { usePinned, useSegment, useWillChange } from "@/components/brand/home/scroll";
import { cn } from "@/lib/utils";

/** 各档示例代码用的语法（决定高亮方案，与档位一一对应） */
const LEVEL_LANGUAGE: Record<string, string> = {
  standard: "bash",
  signed: "kotlin",
  sealed: "http",
};

const COUNT = securityLevels.length;

/** 后一张卡叠上来时露出的上一张卡的高度 */
const STACK_OFFSET = 28;

/**
 * 第 n 张卡（n ≥ 1）滑入的进度区间。第一张卡从一开始就在，
 * 其余各张在自己那一段的前 60% 内从下方升到位，后 40% 停住留给阅读。
 */
function enterRange(index: number): [number, number] {
  const start = index / COUNT - 0.1;
  return [start, start + 0.6 / COUNT];
}

function LevelCard({ level, className }: { level: HomeSecurityLevel; className?: string }) {
  return (
    <div
      className={cn(
        "flex flex-col overflow-hidden rounded-2xl border bg-card shadow-[0_30px_80px_-40px_rgb(0_0_0/0.35)]",
        className
      )}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b px-5 py-3.5">
        <span className="font-mono text-sm font-semibold">{level.label}</span>
        <Badge variant="secondary" className="font-normal">
          {level.tagline}
        </Badge>
        <span className="ml-auto text-xs text-muted-foreground">{level.requirement}</span>
      </div>
      <CodeBlock
        code={level.code}
        language={LEVEL_LANGUAGE[level.key] ?? "bash"}
        className="min-h-0 flex-1 rounded-none border-0 bg-background"
      />
    </div>
  );
}

/** 舞台上的一张卡：从下方升入，之后被下一张卡压住时缩小并变暗 */
function StackedCard({
  level,
  index,
  progress,
  willChange,
}: {
  level: HomeSecurityLevel;
  index: number;
  progress: MotionValue<number>;
  willChange: string;
}) {
  const isFirst = index === 0;
  const isLast = index === COUNT - 1;
  // 输入区间必须落在 0 到 1 之内（见 scroll.tsx）：第一张不需要滑入、
  // 最后一张不会被压住，这两处用整段 [0, 1] 配相同的输出，值恒定
  const enter = isFirst ? [0, 1] : enterRange(index);
  const covered = isLast ? [0, 1] : enterRange(index + 1);

  const y = useTransform(progress, enter, [isFirst ? "0%" : "115%", "0%"]);
  const scale = useTransform(progress, covered, [1, isLast ? 1 : 0.94]);
  const dim = useTransform(progress, covered, [0, isLast ? 0 : 0.55]);

  return (
    <m.div
      className="absolute inset-x-0 bottom-0 origin-top"
      style={{ top: index * STACK_OFFSET, y, scale, willChange, zIndex: index }}
    >
      <LevelCard level={level} className="size-full" />
      <m.div
        aria-hidden
        className="pointer-events-none absolute inset-0 rounded-2xl bg-background"
        style={{ opacity: dim }}
      />
    </m.div>
  );
}

/** 左栏的档位清单：当前叠到最上层的那一档高亮 */
function LevelIndexRow({
  level,
  index,
  progress,
}: {
  level: HomeSecurityLevel;
  index: number;
  progress: MotionValue<number>;
}) {
  const active = useSegment(progress, index, COUNT);
  const opacity = useTransform(active, [0, 1], [0.32, 1]);
  return (
    <m.li className="flex items-baseline gap-3 py-2" style={{ opacity }}>
      <span className="w-20 font-mono text-sm font-semibold">{level.label}</span>
      <span className="text-sm text-muted-foreground">{level.tagline}</span>
    </m.li>
  );
}

function IntegrationLinks() {
  // 两个是同一件事的两个去处（读规格 / 查接口），因此用 ButtonGroup 粘成一个分段控件
  return (
    <ButtonGroup>
      <Button asChild variant="outline">
        <Link href={integrationSection.docs.href}>
          {integrationSection.docs.label}
          <ArrowUpRight />
        </Link>
      </Button>
      <Button asChild variant="outline">
        <Link href={integrationSection.api.href}>
          {integrationSection.api.label}
          <ArrowUpRight />
        </Link>
      </Button>
    </ButtonGroup>
  );
}

/**
 * 第四幕：三档接入。
 *
 * 宽屏上舞台钉住 300vh：standard 卡一开始就在，滚动时 signed、sealed
 * 依次从下方升起叠到上一张之上，上一张缩小到 0.94 并变暗，只露出顶边。
 * 一层压一层的画面直接说明「每一档都叠加在上一档之上」。
 * 窄屏与「减少动态效果」下三张卡纵向排列。
 */
export function IntegrationSection() {
  const pinned = usePinned({ wideOnly: true });
  const ref = useRef<HTMLElement>(null);
  const willChange = useWillChange(ref);
  const { scrollYProgress } = useScroll({ target: ref, offset: ["start start", "end end"] });

  const heading = (
    <div className="flex flex-col gap-3">
      <span className="text-xs font-medium tracking-[0.18em] text-muted-foreground uppercase">
        {integrationSection.eyebrow}
      </span>
      <h2 className="text-3xl font-semibold tracking-tight text-balance md:text-4xl">
        {integrationSection.title}
      </h2>
      <p className="text-base leading-relaxed text-pretty text-muted-foreground">
        {integrationSection.description}
      </p>
    </div>
  );

  if (!pinned) {
    return (
      <section ref={ref} id="integration" className="scroll-mt-16 py-24">
        <div className={`${SECTION_CONTAINER} flex flex-col gap-10`}>
          <Reveal>{heading}</Reveal>
          {securityLevels.map((level) => (
            <Reveal key={level.key}>
              <LevelCard level={level} />
            </Reveal>
          ))}
          <Reveal>
            <IntegrationLinks />
          </Reveal>
        </div>
      </section>
    );
  }

  return (
    <section ref={ref} id="integration" className="relative h-[300vh]">
      <div className="sticky top-0 flex h-svh items-center pt-11">
        <div
          className={`${SECTION_CONTAINER} grid items-center gap-10 md:grid-cols-[minmax(0,19rem)_minmax(0,1fr)] lg:grid-cols-[minmax(0,24rem)_minmax(0,1fr)] lg:gap-20`}
        >
          <div className="flex flex-col gap-8">
            {heading}
            <ol className="flex flex-col">
              {securityLevels.map((level, index) => (
                <LevelIndexRow
                  key={level.key}
                  level={level}
                  index={index}
                  progress={scrollYProgress}
                />
              ))}
            </ol>
            <IntegrationLinks />
          </div>

          <div className="relative h-[min(30rem,62svh)] overflow-hidden rounded-2xl">
            {securityLevels.map((level, index) => (
              <StackedCard
                key={level.key}
                level={level}
                index={index}
                progress={scrollYProgress}
                willChange={willChange}
              />
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}
