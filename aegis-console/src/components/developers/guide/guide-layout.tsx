"use client";

import { useEffect, useState } from "react";
import { ChevronDown, Info, TriangleAlert } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { GUIDE_PHASES, GUIDE_SECTIONS, STEP_NUMBERS } from "@/components/developers/guide/guide-content";
import { cn } from "@/lib/utils";

/** 当前读到哪一节：取标题已经越过顶栏下沿的最后一节 */
export function useActiveSection(): string {
  const [active, setActive] = useState(GUIDE_SECTIONS[0].id);

  useEffect(() => {
    let frame = 0;
    function measure() {
      frame = 0;
      let current = GUIDE_SECTIONS[0].id;
      for (const section of GUIDE_SECTIONS) {
        const element = document.getElementById(section.id);
        if (element && element.getBoundingClientRect().top <= 140) current = section.id;
      }
      // 最后一节可能不够一屏高，滚到底时直接算它
      const root = document.documentElement;
      if (root.scrollHeight - window.innerHeight - window.scrollY < 4) {
        current = GUIDE_SECTIONS[GUIDE_SECTIONS.length - 1].id;
      }
      setActive(current);
    }
    function schedule() {
      if (!frame) frame = requestAnimationFrame(measure);
    }
    schedule();
    window.addEventListener("scroll", schedule, { passive: true });
    window.addEventListener("resize", schedule);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", schedule);
      window.removeEventListener("resize", schedule);
    };
  }, []);

  return active;
}

export function GuideNav({ active }: { active: string }) {
  return (
    <nav aria-label="页面目录" className="hidden lg:block">
      <div className="sticky top-11 max-h-[calc(100vh-2.75rem)] space-y-6 overflow-y-auto py-10">
        {GUIDE_PHASES.map((phase) => (
          <div key={phase.key}>
            <p className="mb-1.5 pl-3 text-[13px] font-semibold">{phase.label}</p>
            <ul className="border-l">
              {phase.sections.map((section) => {
                const current = section.id === active;
                return (
                  <li key={section.id}>
                    <a
                      href={`#${section.id}`}
                      aria-current={current ? "location" : undefined}
                      className={cn(
                        "-ml-px flex gap-2 border-l-2 py-1.5 pl-3 text-[13px] transition-colors",
                        current
                          ? "border-(--home-accent) font-medium text-foreground"
                          : "border-transparent text-muted-foreground hover:text-foreground"
                      )}
                    >
                      {STEP_NUMBERS[section.id] ? (
                        <span className="w-3 tabular-nums">{STEP_NUMBERS[section.id]}</span>
                      ) : null}
                      {section.label}
                    </a>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </div>
    </nav>
  );
}

/** 窄屏没有侧栏，顶栏下方固定一条当前位置，点开选章节 */
export function GuideMobileNav({ active }: { active: string }) {
  const section = GUIDE_SECTIONS.find((item) => item.id === active);
  return (
    <div className="sticky top-12 z-30 border-b bg-background md:top-11 lg:hidden">
      <DropdownMenu>
        <DropdownMenuTrigger className="flex h-11 w-full items-center gap-2 px-4 text-sm font-medium md:px-6">
          {STEP_NUMBERS[active] ? (
            <span className="text-(--home-accent) tabular-nums">{STEP_NUMBERS[active]}</span>
          ) : null}
          {section?.label}
          <ChevronDown className="ml-auto size-4 text-muted-foreground" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-h-[70vh] w-[calc(100vw-2rem)] max-w-sm">
          {GUIDE_PHASES.map((phase) => (
            <DropdownMenuGroup key={phase.key}>
              <DropdownMenuLabel className="text-xs text-muted-foreground">{phase.label}</DropdownMenuLabel>
              {phase.sections.map((item) => (
                <DropdownMenuItem key={item.id} asChild>
                  <a href={`#${item.id}`}>
                    {STEP_NUMBERS[item.id] ? <span className="w-3 tabular-nums">{STEP_NUMBERS[item.id]}</span> : null}
                    {item.label}
                  </a>
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/**
 * 一节内容。给了 `aside` 就是左讲解、右代码两栏，代码跟着正文吸顶；
 * 1280px 以下改成上下排列。没有 `aside` 的正文占满整行。
 */
export function GuideStep({
  id,
  title,
  lead,
  aside,
  footer,
  children
}: {
  id: string;
  title: string;
  lead?: React.ReactNode;
  aside?: React.ReactNode;
  /** 排在两栏下面、占满整行的内容（错误码表） */
  footer?: React.ReactNode;
  children?: React.ReactNode;
}) {
  const number = STEP_NUMBERS[id];
  return (
    <section
      id={id}
      aria-labelledby={`${id}-title`}
      className="scroll-mt-24 border-t py-12 first:border-t-0 lg:scroll-mt-11"
    >
      <div className={cn(aside && "grid gap-x-10 gap-y-7 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.12fr)]")}>
        <div className="min-w-0">
          <h2 id={`${id}-title`} className="flex items-center gap-3 text-2xl font-semibold tracking-tight">
            {number ? (
              <span className="inline-flex size-8 shrink-0 items-center justify-center rounded-full border border-(--home-accent) text-sm font-semibold text-(--home-accent) tabular-nums">
                {number}
              </span>
            ) : null}
            {title}
          </h2>
          {lead ? <p className="mt-4 max-w-[68ch] text-[15px] leading-7 text-muted-foreground">{lead}</p> : null}
          {children ? <div className="mt-6 space-y-7">{children}</div> : null}
        </div>
        {aside ? <div className="min-w-0 space-y-4 self-start xl:sticky xl:top-16">{aside}</div> : null}
      </div>
      {footer}
    </section>
  );
}

export function SubSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div>
      <h3 className="text-[15px] font-semibold">{title}</h3>
      <div className="mt-2.5 space-y-3 text-sm leading-6 text-muted-foreground">{children}</div>
    </div>
  );
}

/** 「名称 + 说明」列表，用细线分行 */
export function DefinitionRows({ rows }: { rows: { term: React.ReactNode; detail: React.ReactNode }[] }) {
  return (
    <dl className="divide-y border-y">
      {rows.map((row, index) => (
        <div key={index} className="py-3">
          <dt className="text-sm font-medium">{row.term}</dt>
          <dd className="mt-1 text-sm leading-6 text-muted-foreground">{row.detail}</dd>
        </div>
      ))}
    </dl>
  );
}

export function Note({ tone = "info", children }: { tone?: "info" | "warning"; children: React.ReactNode }) {
  const Icon = tone === "warning" ? TriangleAlert : Info;
  return (
    <div
      className={cn(
        "flex gap-3 rounded-lg px-4 py-3 text-sm leading-6",
        tone === "warning" ? "bg-(--home-accent)/10" : "bg-foreground/[0.06]"
      )}
    >
      <Icon
        aria-hidden
        className={cn("mt-1 size-4 shrink-0", tone === "warning" ? "text-(--home-accent)" : "text-muted-foreground")}
      />
      <div className="min-w-0">{children}</div>
    </div>
  );
}

/** 正文里的字段名、路径。长路径允许断行，不撑破窄屏 */
export function Code({ children }: { children: React.ReactNode }) {
  return (
    <code className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[0.87em] break-words text-foreground">
      {children}
    </code>
  );
}
