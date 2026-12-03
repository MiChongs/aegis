"use client";

import * as React from "react";
import type { DateRange } from "react-day-picker";
import { CalendarDays, ChevronDown, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import type { AdminUserSummary } from "@/lib/api/apps";
import { cn } from "@/lib/utils";
import {
  DATE_PRESETS,
  PRECISE_FIELDS,
  STATUS_OPTIONS,
  VIP_OPTIONS,
  activeFilters,
  clearAllFilters,
  formatCount,
  matchedDatePreset,
  parseDateInput,
  presetRange,
  toDateInput,
  type UserQueryState
} from "./shared";

/**
 * 筛选栏：所有条件平铺成几段，状态与会员两段直接带人数。
 *
 * 文本条件边输入边生效（350ms 防抖），没有「应用」按钮；任何一项变化都回到第 1 页。
 * 宽屏时常驻在列表左侧，窄屏时收进工具栏的「筛选」弹层，两处是同一个组件。
 */
export function FilterPanel({
  state,
  summary,
  summaryLoading,
  onChange,
  className
}: {
  state: UserQueryState;
  summary?: AdminUserSummary;
  summaryLoading: boolean;
  onChange: (next: UserQueryState) => void;
  className?: string;
}) {
  const patch = (partial: Partial<UserQueryState>) => onChange({ ...state, ...partial, page: 1 });
  const filterCount = activeFilters(state).filter((item) => item.key !== "keyword").length;
  const preciseActive = PRECISE_FIELDS.some((field) => state[field.key].trim());

  return (
    <div className={cn("flex flex-col", className)}>
      <div className="flex h-10 items-center justify-between px-4">
        <span className="text-xs font-semibold">筛选</span>
        {filterCount ? (
          <Button
            size="sm"
            variant="ghost"
            className="-mr-2 h-7 gap-1 px-2 text-[11px] text-muted-foreground"
            onClick={() => onChange({ ...clearAllFilters(state), keyword: state.keyword })}
          >
            <RotateCcw className="size-3" />
            重置
          </Button>
        ) : null}
      </div>

      <FilterSection title="账号状态">
        <OptionList
          options={STATUS_OPTIONS.map((option) => ({ ...option, count: summary?.[option.countKey] }))}
          value={state.status}
          loading={summaryLoading}
          onChange={(value) => patch({ status: value })}
        />
      </FilterSection>

      <FilterSection title="会员">
        <OptionList
          options={VIP_OPTIONS.map((option) => ({ ...option, count: summary?.[option.countKey] }))}
          value={state.vip}
          loading={summaryLoading}
          onChange={(value) => patch({ vip: value })}
        />
      </FilterSection>

      <FilterSection title="注册时间">
        <DateFilter from={state.createdFrom} to={state.createdTo} onChange={(range) => patch(range)} />
      </FilterSection>

      <FilterSection title="积分">
        <div className="flex items-center gap-1.5">
          <DebouncedInput
            value={state.integralMin}
            inputMode="numeric"
            placeholder="最低"
            aria-label="积分下限"
            sanitize={integerInput}
            onCommit={(value) => patch({ integralMin: value })}
          />
          <span className="text-xs text-muted-foreground">~</span>
          <DebouncedInput
            value={state.integralMax}
            inputMode="numeric"
            placeholder="最高"
            aria-label="积分上限"
            sanitize={integerInput}
            onCommit={(value) => patch({ integralMax: value })}
          />
        </div>
      </FilterSection>

      <FilterSection title="注册属地">
        <DebouncedInput value={state.region} placeholder="省份或城市" aria-label="注册属地" onCommit={(value) => patch({ region: value })} />
      </FilterSection>

      <Collapsible defaultOpen={preciseActive} className="border-t">
        <CollapsibleTrigger className="group/fields flex h-10 w-full items-center justify-between px-4 text-[11px] font-medium text-muted-foreground hover:text-foreground">
          <span className="flex items-center gap-1.5">
            按字段
            {preciseActive ? <span className="size-1.5 rounded-full bg-primary" aria-hidden /> : null}
          </span>
          <ChevronDown className="size-3.5 transition-transform group-data-[state=open]/fields:rotate-180" />
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div className="grid gap-2 px-4 pb-4">
            {PRECISE_FIELDS.map((field) => (
              <label key={field.key} className="grid gap-1">
                <span className="text-[11px] text-muted-foreground">{field.label}</span>
                <DebouncedInput
                  value={state[field.key]}
                  placeholder={field.placeholder}
                  aria-label={field.label}
                  onCommit={(value) => patch({ [field.key]: value })}
                />
              </label>
            ))}
          </div>
        </CollapsibleContent>
      </Collapsible>
    </div>
  );
}

function FilterSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="border-t px-4 pt-3 pb-4">
      <h3 className="mb-2 text-[11px] font-medium text-muted-foreground">{title}</h3>
      {children}
    </section>
  );
}

function OptionList<T extends string>({
  options,
  value,
  loading,
  onChange
}: {
  options: Array<{ value: T; label: string; count?: number; dot?: string }>;
  value: T;
  loading: boolean;
  onChange: (value: T) => void;
}) {
  return (
    <div className="-mx-2 grid gap-px" role="radiogroup">
      {options.map((option) => {
        const active = option.value === value;
        return (
          <button
            key={option.value || "any"}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onChange(option.value)}
            className={cn(
              "flex h-8 items-center gap-2 rounded-lg px-2 text-left text-xs transition-colors focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none",
              active ? "bg-primary/10 font-medium text-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground"
            )}
          >
            <span
              aria-hidden
              className={cn(
                "grid size-3.5 shrink-0 place-items-center rounded-full border",
                active ? "border-primary bg-primary" : "border-muted-foreground/35"
              )}
            >
              {active ? <span className="size-1.5 rounded-full bg-primary-foreground" /> : null}
            </span>
            {option.dot ? <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", option.dot)} /> : null}
            <span className="min-w-0 flex-1 truncate">{option.label}</span>
            {loading ? (
              <Skeleton className="h-3 w-8 rounded" />
            ) : option.count !== undefined ? (
              <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">{formatCount(option.count)}</span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}

function DateFilter({
  from,
  to,
  onChange
}: {
  from: string;
  to: string;
  onChange: (range: { createdFrom: string; createdTo: string }) => void;
}) {
  const [open, setOpen] = React.useState(false);
  const preset = matchedDatePreset(from, to);
  const custom = Boolean(from || to) && !preset;
  const selected: DateRange | undefined = from ? { from: parseDateInput(from), to: parseDateInput(to) } : undefined;

  return (
    <div className="grid gap-1.5">
      <div className="grid grid-cols-2 gap-1.5">
        {DATE_PRESETS.map((item) => {
          const active = preset === item.key;
          return (
            <button
              key={item.key}
              type="button"
              aria-pressed={active}
              onClick={() => onChange(active ? { createdFrom: "", createdTo: "" } : presetRange(item.days))}
              className={cn(
                "h-7 rounded-lg border text-[11px] transition-colors",
                active ? "border-primary/40 bg-primary/10 font-medium text-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground"
              )}
            >
              {item.label}
            </button>
          );
        })}
      </div>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button
            type="button"
            className={cn(
              "flex h-7 items-center gap-1.5 rounded-lg border px-2 text-[11px] transition-colors",
              custom ? "border-primary/40 bg-primary/10 text-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground"
            )}
          >
            <CalendarDays className="size-3.5 shrink-0" />
            <span className="truncate tabular-nums">{custom ? `${from || "不限"} ~ ${to || "至今"}` : "自定义范围"}</span>
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-auto p-0">
          <Calendar
            mode="range"
            numberOfMonths={2}
            defaultMonth={selected?.from}
            selected={selected}
            onSelect={(range) =>
              onChange({
                createdFrom: range?.from ? toDateInput(range.from) : "",
                createdTo: range?.to ? toDateInput(range.to) : ""
              })
            }
          />
          {from || to ? (
            <div className="flex justify-end border-t p-2">
              <Button
                size="sm"
                variant="ghost"
                className="h-7 text-xs"
                onClick={() => {
                  onChange({ createdFrom: "", createdTo: "" });
                  setOpen(false);
                }}
              >
                清除
              </Button>
            </div>
          ) : null}
        </PopoverContent>
      </Popover>
    </div>
  );
}

function integerInput(value: string) {
  const match = value.trim().match(/^-?\d{0,15}/);
  return match ? match[0] : "";
}

/**
 * 边输入边生效的输入框：本地先显示，停手 350ms 才提交。
 * 外部值变化（重置、清除胶囊、套用视图）时跟上外部值。
 */
function DebouncedInput({
  value,
  onCommit,
  sanitize,
  className,
  ...props
}: Omit<React.ComponentProps<typeof Input>, "value" | "onChange"> & {
  value: string;
  onCommit: (value: string) => void;
  sanitize?: (value: string) => string;
}) {
  const [draft, setDraft] = React.useState(value);
  const [synced, setSynced] = React.useState(value);
  if (synced !== value) {
    setSynced(value);
    setDraft(value);
  }

  const commitRef = React.useRef(onCommit);
  React.useEffect(() => {
    commitRef.current = onCommit;
  });

  React.useEffect(() => {
    const next = draft.trim();
    if (next === value.trim() || next === "-") return;
    const timer = window.setTimeout(() => {
      setSynced(next);
      commitRef.current(next);
    }, 350);
    return () => window.clearTimeout(timer);
  }, [draft, value]);

  return (
    <Input
      {...props}
      value={draft}
      onChange={(event) => setDraft(sanitize ? sanitize(event.target.value) : event.target.value)}
      className={cn("h-8 rounded-lg text-xs", className)}
    />
  );
}
