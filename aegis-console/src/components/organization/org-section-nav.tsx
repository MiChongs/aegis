"use client";

import { useEffect, useRef } from "react";
import Link from "next/link";
import { motion, useReducedMotion } from "motion/react";
import { Check, ChevronDown } from "lucide-react";

import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useOrg } from "@/lib/org-context";
import { cn } from "@/lib/utils";
import { ORG_SECTIONS, orgHref } from "./org-sections";
import { useOrgSectionKey } from "./org-switcher";

/** 分区导航：宽屏是一排页签，手机换成下拉，十个分区不用横着划 */
export function OrgSectionNav() {
  const { orgId, can } = useOrg();
  const active = useOrgSectionKey();
  const reduced = useReducedMotion();
  const stripRef = useRef<HTMLUListElement>(null);
  const sections = ORG_SECTIONS.filter((s) => !s.permission || can(s.permission));
  const current = ORG_SECTIONS.find((s) => s.key === active)!;

  // 深链进来时把当前页签滚进可见区，只横滚这一条
  useEffect(() => {
    const strip = stripRef.current;
    const el = strip?.querySelector<HTMLElement>(`[data-section="${active}"]`);
    if (!strip || !el) return;
    strip.scrollTo({ left: Math.max(0, el.offsetLeft - (strip.clientWidth - el.offsetWidth) / 2) });
  }, [active]);

  return (
    <nav aria-label="组织分区" className="sticky top-14 z-20 -mx-1 border-b bg-background px-1 dark:bg-[color-mix(in_oklab,var(--card)_35%,var(--sidebar))]">
      <div className="py-2 sm:hidden">
        <DropdownMenu>
          <DropdownMenuTrigger className="flex h-10 w-full items-center gap-2 rounded-xl border bg-card px-3 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
            <current.icon className="size-4 text-muted-foreground" />
            <span className="flex-1 text-left">{current.title}</span>
            <ChevronDown className="size-4 text-muted-foreground" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-(--radix-dropdown-menu-trigger-width)">
            {sections.map((s) => (
              <DropdownMenuItem key={s.key} asChild className="py-2">
                <Link href={orgHref(orgId, s.key)} aria-current={s.key === active ? "page" : undefined}>
                  <s.icon />
                  <span className="flex-1">{s.title}</span>
                  {s.key === active ? <Check /> : null}
                </Link>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <ul ref={stripRef} className="relative hidden overflow-x-auto [scrollbar-width:none] sm:flex [&::-webkit-scrollbar]:hidden">
        {sections.map((s) => {
          const on = s.key === active;
          return (
            <li key={s.key} data-section={s.key} className="shrink-0">
              <Link
                href={orgHref(orgId, s.key)}
                aria-current={on ? "page" : undefined}
                className={cn(
                  "relative flex h-11 items-center gap-1.5 px-3 text-sm font-medium text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:rounded-md focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset",
                  on && "text-foreground",
                )}
              >
                <s.icon className="size-4" />
                {s.title}
                {on ? (
                  <motion.span
                    layoutId="org-section"
                    aria-hidden
                    className="absolute inset-x-2 bottom-0 h-0.5 rounded-full bg-foreground"
                    transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 500, damping: 40 }}
                  />
                ) : null}
              </Link>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
