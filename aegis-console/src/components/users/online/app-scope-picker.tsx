"use client";

import { useMemo, useState } from "react";
import { Check, ChevronsUpDown, Layers } from "lucide-react";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import type { AppSummary } from "@/lib/api/types";
import { useLive } from "@/lib/online-live/hooks";
import { cn } from "@/lib/utils";
import { formatCount } from "./live-shared";

/** 应用范围：全部应用，或按此刻在线人数排好序的某一个。 */
export function AppScopePicker({ apps, value, onChange }: { apps: AppSummary[]; value: number; onChange: (app: number) => void }) {
  const [open, setOpen] = useState(false);
  const online = useLive((s) => s.snapshot?.apps);
  const rows = useMemo(() => {
    const users = new Map((online ?? []).map((a) => [a.appid, a.users]));
    return apps
      .map((a) => ({ id: a.id, name: a.name, appKey: a.appKey, users: users.get(a.id) ?? 0 }))
      .sort((a, b) => b.users - a.users);
  }, [apps, online]);
  const current = rows.find((r) => r.id === value);
  const pick = (id: number) => {
    onChange(id);
    setOpen(false);
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="应用范围"
          className="flex h-9 w-56 min-w-0 items-center gap-2 rounded-lg border bg-card px-2.5 text-left text-sm outline-none transition-colors hover:bg-foreground/[0.03] focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Mark name={current?.name} />
          <span className="min-w-0 flex-1 truncate font-medium">{value === 0 ? "全部应用" : current?.name || `应用 #${value}`}</span>
          <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-0">
        <Command>
          <CommandInput placeholder="搜索应用" />
          <CommandList>
            <CommandEmpty>没有匹配的应用</CommandEmpty>
            <CommandGroup>
              <CommandItem value="全部应用" onSelect={() => pick(0)}>
                <Mark />
                全部应用
                <Check className={cn("ml-auto size-4", value !== 0 && "invisible")} />
              </CommandItem>
              {rows.map((row) => (
                <CommandItem key={row.id} value={`${row.name} ${row.appKey}`} onSelect={() => pick(row.id)}>
                  <Mark name={row.name} />
                  <span className="truncate">{row.name}</span>
                  <span className="ml-auto text-xs text-muted-foreground tabular-nums">{formatCount(row.users)}</span>
                  <Check className={cn("size-4", value !== row.id && "invisible")} />
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function Mark({ name }: { name?: string }) {
  return (
    <span className="grid size-5 shrink-0 place-items-center rounded-md bg-foreground/[0.08] text-[11px] font-semibold" aria-hidden>
      {name ? name.slice(0, 1) : <Layers className="size-3" />}
    </span>
  );
}
