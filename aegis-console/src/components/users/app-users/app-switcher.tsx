"use client";

import { useState } from "react";
import { Check, ChevronsUpDown } from "lucide-react";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import type { AppSummary } from "@/lib/api/types";
import { cn } from "@/lib/utils";

function AppMark({ name, className }: { name?: string; className?: string }) {
  return (
    <span className={cn("grid shrink-0 place-items-center rounded-lg bg-primary/10 font-semibold text-primary", className)} aria-hidden>
      {(name || "应").slice(0, 1)}
    </span>
  );
}

/** 应用切换：应用多了以后下拉列表翻不到头，按名称或 appKey 检索。 */
export function AppSwitcher({
  apps,
  value,
  onChange
}: {
  apps: AppSummary[];
  value: string | null;
  onChange: (appKey: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const current = apps.find((app) => app.appKey === value);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="选择应用"
          className="flex h-10 w-full max-w-72 min-w-0 items-center gap-2.5 rounded-xl border bg-card px-2 text-left shadow-xs transition-colors hover:bg-muted/50 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none sm:w-64"
        >
          <AppMark name={current?.name} className="size-7 text-xs" />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-sm font-medium">{current?.name || "选择应用"}</span>
            <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
              {current ? (
                <>
                  <span className={cn("size-1.5 rounded-full", current.status ? "bg-emerald-500" : "bg-muted-foreground/40")} />
                  {current.status ? "运行中" : "已停用"}
                </>
              ) : null}
            </span>
          </span>
          <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 p-0">
        <Command>
          <CommandInput placeholder="搜索应用" className="text-xs" />
          <CommandList className="max-h-80">
            <CommandEmpty className="py-6 text-center text-xs text-muted-foreground">暂无匹配应用</CommandEmpty>
            <CommandGroup>
              {apps.map((app) => (
                <CommandItem
                  key={app.id}
                  value={`${app.name} ${app.appKey}`}
                  onSelect={() => {
                    onChange(app.appKey);
                    setOpen(false);
                  }}
                  className="gap-2.5 py-2"
                >
                  <AppMark name={app.name} className="size-6 text-[11px]" />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-xs font-medium">{app.name}</span>
                    <span className="block truncate font-mono text-[10px] text-muted-foreground">{app.appKey}</span>
                  </span>
                  <span className={cn("size-1.5 shrink-0 rounded-full", app.status ? "bg-emerald-500" : "bg-muted-foreground/40")} aria-hidden />
                  {app.appKey === value ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
