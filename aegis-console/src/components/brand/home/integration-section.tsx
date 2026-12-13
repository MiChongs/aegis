"use client";

import { useRef } from "react";
import Link from "next/link";
import { ArrowUpRight } from "lucide-react";
import { m, useScroll, useTransform, type MotionValue } from "motion/react";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import {
  integrationRequest,
  integrationSection,
  securityLevels,
  type HomeRequestLine,
  type HomeSecurityLevel,
  type HomeSecurityLevelKey,
} from "@/components/brand/home/home-content";
import { Reveal, SECTION_CONTAINER } from "@/components/brand/home/section";
import { usePinned, useSegment, useWillChange } from "@/components/brand/home/scroll";
import { cn } from "@/lib/utils";

const COUNT = securityLevels.length;
const LEVEL_INDEX = Object.fromEntries(securityLevels.map((level, index) => [level.key, index])) as Record<
  HomeSecurityLevelKey,
  number
>;

/** 报文行高（与 leading-6 一致）、报文头高、报文上下留白、说明区高，单位 px */
const LINE = 24;
const HEAD = 44;
const PAD = 16;
const NOTE = 84;

/** 某一档下仍在报文里的行 */
function linesAt(levelIndex: number) {
  return integrationRequest.filter(
    (line) =>
      LEVEL_INDEX[line.from] <= levelIndex && (line.until === undefined || LEVEL_INDEX[line.until] > levelIndex)
  );
}

/** 报文最长时的行数，决定舞台高度 */
const MAX_LINES = Math.max(...securityLevels.map((_, index) => linesAt(index).length));

/** 换档过渡占进度的半宽：换档发生在 1/3 与 2/3 处，前后各留这么多 */
const EDGE = 0.07;

/** 在 `at` 前后 EDGE 内从 0 平滑升到 1 */
function ramp(progress: number, at: number) {
  const t = Math.min(1, Math.max(0, (progress - (at - EDGE)) / (2 * EDGE)));
  return t * t * (3 - 2 * t);
}

/** 一行在当前进度下展开的程度：0 是收起不占位，1 是完整一行 */
function presence(line: HomeRequestLine, progress: number) {
  const from = LEVEL_INDEX[line.from];
  const enter = from === 0 ? 1 : ramp(progress, from / COUNT);
  const leave = line.until === undefined ? 0 : ramp(progress, LEVEL_INDEX[line.until] / COUNT);
  return enter * (1 - leave);
}

/** 新增行的底色：只在它所属的那一档是当前档时亮起 */
function highlight(line: HomeRequestLine, progress: number) {
  const from = LEVEL_INDEX[line.from];
  if (from === 0) return 0;
  const enter = ramp(progress, from / COUNT);
  const next = from + 1 < COUNT ? ramp(progress, (from + 1) / COUNT) : 0;
  return enter * (1 - next) * presence(line, progress);
}

/** 第 index 行上方所有行展开程度之和，即这一行的纵向位置（以行为单位） */
function offsetOf(index: number, progress: number) {
  let sum = 0;
  for (let i = 0; i < index; i++) sum += presence(integrationRequest[i], progress);
  return sum;
}

function visibleLines(progress: number) {
  return offsetOf(integrationRequest.length, progress);
}

/** 一行报文的文字：方法、请求头名称弱化，取值保持正文色 */
function LineText({ line }: { line: HomeRequestLine }) {
  if (line.kind === "request") {
    const space = line.text.indexOf(" ");
    return (
      <>
        <span className="font-semibold text-primary">{line.text.slice(0, space)}</span>
        {line.text.slice(space)}
      </>
    );
  }
  if (line.kind === "header") {
    const colon = line.text.indexOf(":");
    return (
      <>
        <span className="text-muted-foreground">{line.text.slice(0, colon + 1)}</span>
        {line.text.slice(colon + 1)}
      </>
    );
  }
  if (line.kind === "cipher") return <span className="text-muted-foreground">{line.text}</span>;
  return <>{line.text}</>;
}

/** 行首的「+」与行底色共用一层，表示这一行由当前档新增 */
function LineRow({
  line,
  added,
  className,
  style,
}: {
  line: HomeRequestLine;
  added: React.ReactNode;
  className?: string;
  style?: React.ComponentProps<typeof m.div>["style"];
}) {
  return (
    <m.div className={cn("flex h-6 items-center font-mono text-[13px] leading-6", className)} style={style}>
      {added}
      <span className="w-6 shrink-0" aria-hidden />
      <span className="min-w-0 truncate whitespace-pre pr-5 group-data-[scroll]/request:overflow-visible">
        <LineText line={line} />
      </span>
    </m.div>
  );
}

function AddedMark({ style, visible }: { style?: React.ComponentProps<typeof m.span>["style"]; visible?: boolean }) {
  return (
    <m.span
      aria-hidden
      className={cn(
        "pointer-events-none absolute inset-0 flex items-center bg-primary/10 pl-2 font-mono text-[13px] text-primary",
        visible === false && "hidden"
      )}
      style={style}
    >
      +
    </m.span>
  );
}

/** 舞台上的一行：位置跟随上方各行的展开程度，透明度跟随自身 */
function AnimatedLine({
  line,
  index,
  progress,
  willChange,
}: {
  line: HomeRequestLine;
  index: number;
  progress: MotionValue<number>;
  willChange: string;
}) {
  const y = useTransform(progress, (value) => offsetOf(index, value) * LINE);
  // 先让出位置再显出文字，收起时反过来，避免两行文字叠在一起
  const opacity = useTransform(progress, (value) => Math.min(1, Math.max(0, (presence(line, value) - 0.45) / 0.55)));
  const mark = useTransform(progress, (value) => highlight(line, value));

  return (
    <LineRow
      line={line}
      className="absolute inset-x-0 top-0"
      style={{ y, opacity, willChange }}
      added={<AddedMark style={{ opacity: mark }} />}
    />
  );
}

/** 报文头右侧与说明区的档位文字，三档叠在同一格里交替显出 */
function LevelSwap({
  level,
  index,
  progress,
  field,
}: {
  level: HomeSecurityLevel;
  index: number;
  progress: MotionValue<number>;
  field: "label" | "note";
}) {
  const opacity = useSegment(progress, index, COUNT);
  return (
    <m.span
      className={cn("[grid-area:1/1]", field === "label" ? "font-mono text-xs font-semibold" : "text-pretty")}
      style={{ opacity }}
      aria-hidden={index > 0 ? true : undefined}
    >
      {level[field]}
    </m.span>
  );
}

/**
 * 钉住时的报文面板。高度会随行数变化，但只用 transform 实现：
 * 面板背景分成顶部、中段、底部三片，中段按行数纵向缩放，
 * 底部（含说明区）随最后一行平移，整块再上移一半差值保持在舞台中央。
 */
function RequestStage({ progress, willChange }: { progress: MotionValue<number>; willChange: string }) {
  const body = MAX_LINES * LINE;
  const stageHeight = HEAD + PAD + body + PAD + NOTE;
  const lift = useTransform(progress, (value) => ((MAX_LINES - visibleLines(value)) * LINE) / 2);
  const middleScale = useTransform(progress, (value) => visibleLines(value) / MAX_LINES);
  const capY = useTransform(progress, (value) => visibleLines(value) * LINE);

  return (
    <div className="relative" style={{ height: stageHeight }}>
      <m.div className="absolute inset-x-0 top-0" style={{ y: lift, willChange }}>
        {/* 背景三片：相邻处各重叠 1px，缩放时不露出接缝 */}
        <div
          aria-hidden
          className="absolute inset-x-0 top-0 rounded-t-2xl border-x border-t bg-card"
          style={{ height: HEAD + PAD + 1 }}
        />
        <m.div
          aria-hidden
          className="absolute inset-x-0 origin-top border-x bg-card"
          style={{ top: HEAD + PAD, height: body + 1, scaleY: middleScale, willChange }}
        />
        <m.div
          aria-hidden
          className="absolute inset-x-0 rounded-b-2xl border-x border-b bg-card shadow-[0_30px_60px_-40px_rgb(0_0_0/0.35)]"
          style={{ top: HEAD + PAD, height: PAD + NOTE, y: capY, willChange }}
        />

        <div className="relative flex items-center justify-between border-b px-5" style={{ height: HEAD }}>
          <span className="text-xs text-muted-foreground">{integrationSection.requestLabel}</span>
          <span className="grid justify-items-end">
            {securityLevels.map((level, index) => (
              <LevelSwap key={level.key} level={level} index={index} progress={progress} field="label" />
            ))}
          </span>
        </div>

        {/* 左右各让出 1px 的边框，新增行的底色不压住面板边线 */}
        <div className="relative mx-px" style={{ marginTop: PAD, height: body }}>
          {integrationRequest.map((line, index) => (
            <AnimatedLine
              key={`${line.kind}-${line.text}`}
              line={line}
              index={index}
              progress={progress}
              willChange={willChange}
            />
          ))}
        </div>

        <m.div
          className="absolute inset-x-0 border-t px-5 pt-4 text-sm leading-6 text-muted-foreground"
          style={{ top: HEAD + PAD + PAD, height: NOTE, y: capY, willChange }}
        >
          <span className="grid">
            {securityLevels.map((level, index) => (
              <LevelSwap key={level.key} level={level} index={index} progress={progress} field="note" />
            ))}
          </span>
        </m.div>
      </m.div>
    </div>
  );
}

/** 不钉住时的一档报文：静态呈现，本档新增的行带底色 */
function StaticRequest({ level, index }: { level: HomeSecurityLevel; index: number }) {
  return (
    <div className="overflow-hidden rounded-2xl border bg-card">
      <div className="flex h-11 items-center justify-between border-b px-5">
        <span className="text-xs text-muted-foreground">{integrationSection.requestLabel}</span>
        <span className="font-mono text-xs font-semibold">{level.label}</span>
      </div>
      {/* 窄屏放不下整行时横向滚动，保留完整报文；行宽撑到最长一行，底色铺满 */}
      <div data-scroll className="group/request overflow-x-auto py-4 [&>div]:min-w-max">
        {linesAt(index).map((line) => (
          <LineRow
            key={`${line.kind}-${line.text}`}
            line={line}
            className="relative"
            added={<AddedMark visible={index > 0 && LEVEL_INDEX[line.from] === index} />}
          />
        ))}
      </div>
      <p className="border-t px-5 py-4 text-sm leading-6 text-pretty text-muted-foreground">{level.note}</p>
    </div>
  );
}

/** 左栏的档位清单：当前档高亮 */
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
 * 宽屏上舞台钉住 300vh，右侧始终是同一个登录请求：standard 只有明文 JSON；
 * 滚到 signed 时路径与请求体不动，插入签名相关的请求头；滚到 sealed 时
 * Content-Type 与请求体换成密文，再补上加密握手的请求头。每一档新增的行
 * 带底色与「+」，读者看到的就是「同一批路径，每一档叠加在上一档之上」。
 * 窄屏与「减少动态效果」下三档报文纵向排列，静态标出各档新增的行。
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
          {securityLevels.map((level, index) => (
            <Reveal key={level.key}>
              <StaticRequest level={level} index={index} />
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
                <LevelIndexRow key={level.key} level={level} index={index} progress={scrollYProgress} />
              ))}
            </ol>
            <IntegrationLinks />
          </div>

          <RequestStage progress={scrollYProgress} willChange={willChange} />
        </div>
      </div>
    </section>
  );
}
