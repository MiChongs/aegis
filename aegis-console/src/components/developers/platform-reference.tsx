"use client";

import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from "@/components/ui/accordion";
import { archLayers, capabilityGroups, faqs } from "@/components/brand/home/home-content";

/**
 * 开发者门户里的平台参考：能力清单、架构分层与常见问题。
 *
 * 数据与首页共用 `brand/home/home-content.ts`，首页只讲四个能力域，
 * 完整清单与细节在这里查。
 */

export function CapabilityCatalog() {
  return (
    <div className="grid gap-x-8 gap-y-7 md:grid-cols-2">
      {capabilityGroups.map((group) => (
        <div key={group.key} className="min-w-0">
          <h3 className="flex items-center gap-2 text-sm font-semibold">
            <group.icon className="size-4 text-muted-foreground" aria-hidden />
            {group.label}
          </h3>
          <p className="mt-1 text-[13px] text-muted-foreground">{group.summary}</p>
          <ul className="mt-3 divide-y rounded-lg border">
            {group.items.map((item) => (
              <li key={item.title} className="flex gap-3 px-3 py-2.5">
                <item.icon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
                <div className="min-w-0">
                  <p className="text-[13px] font-medium">{item.title}</p>
                  <p className="text-[13px] text-muted-foreground">{item.description}</p>
                </div>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

export function ArchitectureLayers() {
  return (
    <ol className="divide-y rounded-lg border">
      {archLayers.map((layer, index) => (
        <li key={layer.name} className="flex gap-4 px-4 py-3">
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {String(index + 1).padStart(2, "0")}
          </span>
          <div className="min-w-0">
            <p className="text-sm font-medium">{layer.name}</p>
            <p className="mt-0.5 text-[13px] text-muted-foreground">{layer.role}</p>
            <p className="mt-1.5 font-mono text-xs break-words text-muted-foreground/80">
              {layer.stack}
            </p>
          </div>
        </li>
      ))}
    </ol>
  );
}

export function FaqList() {
  return (
    <Accordion type="single" collapsible className="w-full">
      {faqs.map((faq) => (
        <AccordionItem key={faq.question} value={faq.question}>
          <AccordionTrigger className="text-sm hover:no-underline">{faq.question}</AccordionTrigger>
          <AccordionContent className="max-w-3xl text-[13px] leading-relaxed text-pretty text-muted-foreground">
            {faq.answer}
          </AccordionContent>
        </AccordionItem>
      ))}
    </Accordion>
  );
}
