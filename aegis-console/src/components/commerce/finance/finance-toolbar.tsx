"use client";

import { useState } from "react";
import type { DateRange } from "react-day-picker";
import { CalendarDays, ChevronDown, SlidersHorizontal } from "lucide-react";
import { toast } from "sonner";
import { RANGE_PRESETS, dayText, resolveRange, type CommerceState, type SetCommerceState } from "@/components/commerce/commerce-state";
import { Segmented } from "@/components/releases/release-shared";
import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import { Label } from "@/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { FinanceReport } from "@/lib/api/finance";
import { useMediaQuery } from "@/lib/use-media-query";
import { cn } from "@/lib/utils";

const MAX_DAYS = 366;

/** 概览与财务报表共用的范围条：时间、对比口径、粒度、币种。两页看的是同一份数据。 */
export function FinanceToolbar({
  state,
  setState,
  report,
  children
}: {
  state: CommerceState;
  setState: SetCommerceState;
  report?: FinanceReport;
  children?: React.ReactNode;
}) {
  const currencies = report?.currencies ?? [];
  return (
    <div className="flex flex-wrap items-center gap-2">
      <RangeControl value={state.range} onChange={(range) => void setState({ range })} />
      <Popover>
        <PopoverTrigger asChild>
          <Button variant="outline" size="sm" className="h-9">
            <SlidersHorizontal className="size-3.5" />
            {state.compare === "year" ? "同比" : "环比"}
            {state.by === "auto" ? null : `，按${{ day: "天", week: "周", month: "月" }[state.by]}`}
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-auto space-y-4">
          <div className="space-y-2">
            <Label className="text-xs text-muted-foreground">对比</Label>
            <Segmented
              label="对比"
              className="flex"
              value={state.compare}
              onChange={(compare) => void setState({ compare })}
              options={[
                { value: "previous", label: "上一周期" },
                { value: "year", label: "去年同期" }
              ]}
            />
          </div>
          <div className="space-y-2">
            <Label className="text-xs text-muted-foreground">粒度</Label>
            <Segmented
              label="粒度"
              className="flex"
              value={state.by}
              onChange={(by) => void setState({ by })}
              options={[
                { value: "auto", label: "自动" },
                { value: "day", label: "天" },
                { value: "week", label: "周" },
                { value: "month", label: "月" }
              ]}
            />
          </div>
        </PopoverContent>
      </Popover>
      {currencies.length > 1 ? (
        <Select value={report?.currency} onValueChange={(currency) => void setState({ currency })}>
          <SelectTrigger className="h-9 w-28" aria-label="币种">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {currencies.map((item) => (
              <SelectItem key={item.code} value={item.code}>
                {item.code}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : null}
      <div className="ml-auto flex items-center gap-2">{children}</div>
    </div>
  );
}

function RangeControl({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const [open, setOpen] = useState(false);
  const mobile = useMediaQuery("(max-width: 767px)");
  const range = resolveRange(value);
  const [draft, setDraft] = useState<DateRange | undefined>();
  const selected = draft ?? { from: new Date(`${range.start}T00:00:00`), to: new Date(`${range.end}T00:00:00`) };

  function pick(next: DateRange | undefined) {
    // 已有完整区间时再点一下是重新起头，而不是拉伸旧区间
    if (!draft && next) {
      const anchor = next.from && next.from.getTime() !== selected.from?.getTime() ? next.from : next.to;
      setDraft({ from: anchor, to: undefined });
      return;
    }
    if (!next?.from || !next.to) {
      setDraft(next);
      return;
    }
    if ((next.to.getTime() - next.from.getTime()) / 86_400_000 >= MAX_DAYS) {
      toast.error(`最多选择 ${MAX_DAYS} 天`);
      return;
    }
    onChange(`${dayText(next.from)}_${dayText(next.to)}`);
    setDraft(undefined);
    setOpen(false);
  }

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setDraft(undefined);
      }}
    >
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className="h-9 gap-2">
          <CalendarDays className="size-3.5" />
          <span className="tabular-nums">{range.label}</span>
          <ChevronDown className="size-3.5 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="flex w-auto flex-col p-0 sm:flex-row">
        <div className="grid grid-cols-4 gap-1 border-b p-2 sm:w-28 sm:grid-cols-1 sm:content-start sm:border-r sm:border-b-0">
          {RANGE_PRESETS.map((preset) => (
            <Button
              key={preset.key}
              size="sm"
              variant="ghost"
              className={cn("justify-start text-xs font-normal", range.preset === preset.key && "bg-muted font-medium")}
              onClick={() => {
                onChange(preset.key);
                setOpen(false);
              }}
            >
              {preset.label}
            </Button>
          ))}
        </div>
        <Calendar
          mode="range"
          numberOfMonths={mobile ? 1 : 2}
          defaultMonth={selected.from}
          selected={selected}
          onSelect={pick}
          disabled={{ after: new Date() }}
        />
      </PopoverContent>
    </Popover>
  );
}
