"use client";

import { useRef } from "react";
import { m, useScroll, useTransform, type MotionValue } from "motion/react";
import { Badge } from "@/components/ui/badge";
import { DOMAIN_PANELS } from "@/components/brand/home/domain-panels";
import { domains, domainsSection, type HomeDomain } from "@/components/brand/home/home-content";
import { Reveal, SECTION_CONTAINER } from "@/components/brand/home/section";
import { usePinned, useSegment, useWillChange } from "@/components/brand/home/scroll";

const COUNT = domains.length;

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

/** 左栏的一行：序号与名称，当前项高亮，下沿一条随本段进度伸长的细线 */
function DomainIndexRow({
  domain,
  index,
  progress,
}: {
  domain: HomeDomain;
  index: number;
  progress: MotionValue<number>;
}) {
  const active = useSegment(progress, index, COUNT);
  const opacity = useTransform(active, [0, 1], [0.32, 1]);
  const fill = useTransform(progress, [index / COUNT, (index + 1) / COUNT], [0, 1]);

  return (
    <li className="flex flex-col gap-3 py-3">
      <m.span className="flex items-baseline gap-3 text-xl font-semibold" style={{ opacity }}>
        <span className="font-mono text-xs font-normal text-muted-foreground tabular-nums">
          {String(index + 1).padStart(2, "0")}
        </span>
        {domain.label}
      </m.span>
      <span className="relative h-px overflow-hidden bg-border">
        <m.span
          className="absolute inset-0 origin-left"
          style={{ scaleX: fill, background: "var(--home-accent)" }}
        />
      </span>
    </li>
  );
}

/** 左栏下方的说明与标签，四段叠放在同一位置交叉淡化 */
function DomainCaption({
  domain,
  index,
  progress,
}: {
  domain: HomeDomain;
  index: number;
  progress: MotionValue<number>;
}) {
  const opacity = useSegment(progress, index, COUNT);
  const y = useTransform(opacity, [0, 1], [12, 0]);
  return (
    <m.div className="absolute inset-0 flex flex-col gap-5" style={{ opacity, y }}>
      <p className="text-lg leading-relaxed text-pretty">{domain.title}</p>
      <DomainTags tags={domain.tags} />
    </m.div>
  );
}

/** 右栏的示意面板：进入时自下而上、离开时向上，伴随轻微缩放 */
function DomainStagePanel({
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
  const Panel = DOMAIN_PANELS[domain.key];
  const opacity = useSegment(progress, index, COUNT, 0.06);
  // 第一块从一开始就在原位，最后一块停在原位直到舞台离开：省掉那一端的点
  const center = (index + 0.5) / COUNT;
  const yInput = [
    ...(index === 0 ? [] : [center - 0.25]),
    center,
    ...(index === COUNT - 1 ? [] : [center + 0.25]),
  ];
  const yOutput = [...(index === 0 ? [] : [48]), 0, ...(index === COUNT - 1 ? [] : [-48])];
  const y = useTransform(progress, yInput, yOutput);
  const scale = useTransform(opacity, [0, 1], [0.96, 1]);

  return (
    <m.div className="absolute inset-0" style={{ opacity, y, scale, willChange }}>
      <Panel />
    </m.div>
  );
}

/**
 * 第三幕：四个能力域。
 *
 * 宽屏上舞台钉住 400vh，每个能力域占 100vh 的滚动距离：
 * 左栏四个名称依次高亮，名称下的细线随本段进度伸长；
 * 左栏下方的说明与右栏示意面板在交界处交叉淡化，面板同时自下而上位移。
 * 窄屏与「减少动态效果」下改为纵向排列的卡片，进入视口时淡入。
 */
export function DomainsSection() {
  const pinned = usePinned({ wideOnly: true });
  const ref = useRef<HTMLElement>(null);
  const willChange = useWillChange(ref);
  const { scrollYProgress } = useScroll({ target: ref, offset: ["start start", "end end"] });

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
          <div className="mt-12 flex flex-col gap-16">
            {domains.map((domain, index) => {
              const Panel = DOMAIN_PANELS[domain.key];
              return (
                <Reveal key={domain.key} className="flex flex-col gap-5">
                  <span className="flex items-baseline gap-3 text-xl font-semibold">
                    <span className="font-mono text-xs font-normal text-muted-foreground tabular-nums">
                      {String(index + 1).padStart(2, "0")}
                    </span>
                    {domain.label}
                  </span>
                  <p className="text-base leading-relaxed text-pretty">{domain.title}</p>
                  <DomainTags tags={domain.tags} />
                  <div className="h-80">
                    <Panel />
                  </div>
                </Reveal>
              );
            })}
          </div>
        </div>
      </section>
    );
  }

  return (
    <section ref={ref} id="domains" className="relative h-[400vh]">
      <div className="sticky top-0 flex h-svh items-center pt-11">
        <div
          className={`${SECTION_CONTAINER} grid items-center gap-16 lg:grid-cols-[minmax(0,26rem)_minmax(0,1fr)] md:grid-cols-[minmax(0,20rem)_minmax(0,1fr)] md:gap-10 lg:gap-20`}
        >
          <div className="flex flex-col gap-8">
            {heading}
            <ol className="flex flex-col">
              {domains.map((domain, index) => (
                <DomainIndexRow
                  key={domain.key}
                  domain={domain}
                  index={index}
                  progress={scrollYProgress}
                />
              ))}
            </ol>
            <div className="relative h-40">
              {domains.map((domain, index) => (
                <DomainCaption
                  key={domain.key}
                  domain={domain}
                  index={index}
                  progress={scrollYProgress}
                />
              ))}
            </div>
          </div>

          <div className="relative h-[min(34rem,68svh)]">
            {domains.map((domain, index) => (
              <DomainStagePanel
                key={domain.key}
                domain={domain}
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
