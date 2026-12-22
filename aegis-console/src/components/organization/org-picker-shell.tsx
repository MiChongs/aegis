"use client";

import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { Check, ChevronDown, Loader2, Search, X } from "lucide-react";

import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

// 选择器共用外壳：已选标签 + 弹出的搜索列表。列表虚拟化，上千部门也只渲染可见的几行。
// Popover 用 modal：在 Dialog / Sheet 里非模态浮层会被外层的滚动锁拦掉滚轮。

export type PickerOption = {
  key: string;
  label: ReactNode;
  disabled?: boolean;
};

export function PickerChip({ children, onRemove, removeLabel }: { children: ReactNode; onRemove?: () => void; removeLabel: string }) {
  return (
    <span className="inline-flex h-6 max-w-44 min-w-0 items-center gap-1 rounded-md bg-secondary pr-0.5 pl-1.5 text-xs text-secondary-foreground">
      <span className="flex min-w-0 items-center gap-1 truncate">{children}</span>
      {onRemove ? (
        <button
          type="button"
          aria-label={`移除 ${removeLabel}`}
          onClick={onRemove}
          className="grid size-5 shrink-0 place-items-center rounded text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          <X className="size-3" />
        </button>
      ) : null}
    </span>
  );
}

export function PickerShell({
  chips, hasValue, placeholder, options, selected, onSelect, onClear, multiple, loading, keyword, onKeyword, open, onOpenChange,
  rowHeight = 36, ariaLabel,
}: {
  chips: ReactNode;
  hasValue: boolean;
  placeholder: string;
  options: PickerOption[];
  selected: ReadonlySet<string>;
  onSelect: (key: string) => void;
  onClear: () => void;
  multiple?: boolean;
  loading?: boolean;
  keyword: string;
  onKeyword: (keyword: string) => void;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  rowHeight?: number;
  ariaLabel?: string;
}) {
  return (
    <Popover
      modal
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next);
        if (!next) onKeyword("");
      }}
    >
      <PopoverAnchor asChild>
        <div
          className={cn(
            "flex min-h-9 w-full min-w-0 flex-wrap items-center gap-1 rounded-md border border-input bg-transparent p-1 text-sm shadow-xs transition-[color,box-shadow] dark:bg-input/30",
            "has-[[data-picker-trigger]:focus-visible]:border-ring has-[[data-picker-trigger]:focus-visible]:ring-[3px] has-[[data-picker-trigger]:focus-visible]:ring-ring/50",
          )}
        >
          {chips}
          <PopoverTrigger
            data-picker-trigger
            aria-label={ariaLabel ?? placeholder}
            aria-haspopup="listbox"
            className="flex h-6 min-w-16 flex-1 items-center gap-2 px-2 text-left text-muted-foreground outline-none"
          >
            <span className="min-w-0 flex-1 truncate">{hasValue ? "" : placeholder}</span>
            <ChevronDown className="size-4 shrink-0 opacity-50" />
          </PopoverTrigger>
          {hasValue ? (
            <button
              type="button"
              aria-label="清空"
              onClick={onClear}
              className="grid size-6 shrink-0 place-items-center rounded text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
            >
              <X className="size-3.5" />
            </button>
          ) : null}
        </div>
      </PopoverAnchor>
      <PopoverContent align="start" className="w-(--radix-popover-trigger-width) min-w-64 p-0">
        <PickerList
          options={options}
          selected={selected}
          loading={loading}
          keyword={keyword}
          onKeyword={onKeyword}
          multiple={multiple}
          rowHeight={rowHeight}
          onSelect={(key) => {
            onSelect(key);
            if (!multiple) {
              onOpenChange(false);
              onKeyword("");
            }
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

function PickerList({ options, selected, loading, keyword, onKeyword, multiple, rowHeight, onSelect }: {
  options: PickerOption[];
  selected: ReadonlySet<string>;
  loading?: boolean;
  keyword: string;
  onKeyword: (keyword: string) => void;
  multiple?: boolean;
  rowHeight: number;
  onSelect: (key: string) => void;
}) {
  "use no memo";
  const listId = useId();
  const scrollRef = useRef<HTMLDivElement>(null);
  // 高亮跟着关键字走：换了关键字就是新一批结果，回到第一项
  const [cursor, setCursor] = useState({ keyword, index: 0 });
  const active = cursor.keyword === keyword ? Math.min(cursor.index, options.length - 1) : 0;
  const virtualizer = useVirtualizer({
    count: options.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => rowHeight,
    overscan: 8,
  });

  const move = (index: number) => {
    if (options.length === 0) return;
    const next = Math.max(0, Math.min(options.length - 1, index));
    setCursor({ keyword, index: next });
    virtualizer.scrollToIndex(next);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "ArrowDown") move(active + 1);
    else if (e.key === "ArrowUp") move(active - 1);
    else if (e.key === "Home" && !keyword) move(0);
    else if (e.key === "End" && !keyword) move(options.length - 1);
    else if (e.key === "Enter") {
      const option = options[active];
      if (option && !option.disabled) onSelect(option.key);
    } else return;
    e.preventDefault();
  };

  return (
    <div>
      <div className="flex h-10 items-center gap-2 border-b px-3">
        <Search className="size-4 shrink-0 text-muted-foreground" />
        <input
          autoFocus
          role="combobox"
          aria-expanded
          aria-label="搜索"
          aria-controls={listId}
          aria-activedescendant={options[active] ? `${listId}-${active}` : undefined}
          value={keyword}
          onChange={(e) => onKeyword(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder="搜索"
          className="h-full min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
        />
        {loading ? <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" /> : null}
      </div>
      <div ref={scrollRef} className="max-h-64 overflow-y-auto overscroll-contain p-1">
        {options.length === 0 ? (
          <p className="py-8 text-center text-xs text-muted-foreground">{loading ? "加载中" : "暂无结果"}</p>
        ) : (
          <div
            id={listId}
            role="listbox"
            aria-multiselectable={multiple}
            className="relative"
            style={{ height: virtualizer.getTotalSize() }}
          >
            {virtualizer.getVirtualItems().map((row) => {
              const option = options[row.index]!;
              const picked = selected.has(option.key);
              return (
                <div
                  key={option.key}
                  id={`${listId}-${row.index}`}
                  role="option"
                  aria-selected={picked}
                  aria-disabled={option.disabled}
                  aria-posinset={row.index + 1}
                  aria-setsize={options.length}
                  onPointerMove={() => {
                    if (active !== row.index) setCursor({ keyword, index: row.index });
                  }}
                  onClick={() => {
                    if (!option.disabled) onSelect(option.key);
                  }}
                  className={cn(
                    "absolute inset-x-0 top-0 flex cursor-default items-center gap-2 rounded-md px-2 text-sm",
                    row.index === active && !option.disabled && "bg-accent",
                    option.disabled && "opacity-45",
                  )}
                  style={{ height: row.size, transform: `translateY(${row.start}px)` }}
                >
                  <div className="flex min-w-0 flex-1 items-center gap-2">{option.label}</div>
                  {picked ? <Check className="size-4 shrink-0" /> : null}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
