"use client";

import type { ColumnVisibilityState } from "@tanstack/react-table";
import {
  ArrowDownWideNarrow,
  ArrowUpDown,
  ArrowUpNarrowWide,
  Columns3,
  Download,
  LayoutGrid,
  List,
  Loader2,
  Rows2,
  Rows3,
  Rows4,
  SlidersHorizontal,
  X
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { SavedViews } from "./saved-views";
import { SORT_LABELS, activeFilters, clearAllFilters, clearFilter, formatCount, type SortField, type UserQueryState } from "./shared";
import { COLUMN_LABELS, DENSITY, type Density, type ResultView } from "./table";

const DENSITY_ICON: Record<Density, typeof Rows3> = { compact: Rows4, default: Rows3, comfortable: Rows2 };
const DENSITY_ORDER: Density[] = ["compact", "default", "comfortable"];

/**
 * 结果区工具栏：上排是「看到多少、怎么看」，下排是「筛了什么」。
 * 已筛条件必须摆在明面上：条件藏在筛选栏里而列表是空的，管理员会找不到原因。
 */
export function ResultsToolbar({
  state,
  onChange,
  total,
  loading,
  fetching,
  view,
  onViewChange,
  density,
  onDensityChange,
  visibility,
  onVisibilityChange,
  onExport,
  exporting,
  filterPanel
}: {
  state: UserQueryState;
  onChange: (next: UserQueryState) => void;
  total: number;
  loading: boolean;
  fetching: boolean;
  view: ResultView;
  onViewChange: (view: ResultView) => void;
  density: Density;
  onDensityChange: (density: Density) => void;
  visibility: ColumnVisibilityState;
  onVisibilityChange: (next: ColumnVisibilityState) => void;
  onExport: () => void;
  exporting: boolean;
  /** 窄屏时收进弹层的筛选栏；宽屏时筛选栏常驻左侧，这里不显示入口 */
  filterPanel: React.ReactNode;
}) {
  const filters = activeFilters(state);
  const filterCount = filters.filter((item) => item.key !== "keyword").length;
  const sortDefault = state.sort === "createdAt" && state.order === "desc";
  const DensityIcon = DENSITY_ICON[density];

  const applySort = (sort: SortField, order: "asc" | "desc") => onChange({ ...state, sort, order, page: 1 });

  return (
    <div className="border-b">
      <div className="flex flex-wrap items-center gap-2 px-4 py-2.5">
        <div className="flex min-w-0 items-baseline gap-2">
          <span className="text-sm font-semibold tabular-nums">{loading ? "—" : formatCount(total)}</span>
          <span className="text-xs text-muted-foreground">位用户</span>
          {fetching && !loading ? <Loader2 className="size-3 self-center animate-spin text-muted-foreground" aria-label="正在刷新" /> : null}
        </div>

        <div className="ml-auto flex flex-wrap items-center gap-1.5">
          <div className="@5xl/users:hidden">
            <Popover>
              <PopoverTrigger asChild>
                <Button size="sm" variant="outline" className="h-8 gap-1.5 text-xs" data-active={filterCount > 0}>
                  <SlidersHorizontal className="size-3.5" />
                  筛选
                  {filterCount ? (
                    <span className="grid h-4 min-w-4 place-items-center rounded-full bg-primary px-1 text-[10px] text-primary-foreground tabular-nums">
                      {filterCount}
                    </span>
                  ) : null}
                </Button>
              </PopoverTrigger>
              <PopoverContent align="end" className="max-h-[min(640px,75vh)] w-72 overflow-y-auto p-0">
                {filterPanel}
              </PopoverContent>
            </Popover>
          </div>

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="sm" variant="outline" data-active={!sortDefault} className="h-8 gap-1.5 text-xs data-[active=true]:border-primary/40">
                {state.order === "asc" ? <ArrowUpNarrowWide className="size-3.5" /> : <ArrowDownWideNarrow className="size-3.5" />}
                {SORT_LABELS[state.sort]}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-44">
              <DropdownMenuLabel className="text-xs">排序</DropdownMenuLabel>
              <DropdownMenuRadioGroup value={state.sort} onValueChange={(value) => applySort(value as SortField, state.order)}>
                {(Object.keys(SORT_LABELS) as SortField[]).map((field) => (
                  <DropdownMenuRadioItem key={field} value={field} className="text-xs">
                    {SORT_LABELS[field]}
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
              <DropdownMenuSeparator />
              <DropdownMenuRadioGroup value={state.order} onValueChange={(value) => applySort(state.sort, value as "asc" | "desc")}>
                <DropdownMenuRadioItem value="desc" className="text-xs">
                  降序
                </DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="asc" className="text-xs">
                  升序
                </DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
              {!sortDefault ? (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem className="text-xs text-muted-foreground" onSelect={() => applySort("createdAt", "desc")}>
                    <ArrowUpDown className="size-3.5" />
                    恢复默认
                  </DropdownMenuItem>
                </>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>

          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            value={view}
            onValueChange={(value) => value && onViewChange(value as ResultView)}
            aria-label="显示方式"
          >
            <ToggleGroupItem value="table" aria-label="列表" className="h-8 w-8">
              <List className="size-3.5" />
            </ToggleGroupItem>
            <ToggleGroupItem value="grid" aria-label="卡片" className="h-8 w-8">
              <LayoutGrid className="size-3.5" />
            </ToggleGroupItem>
          </ToggleGroup>

          {view === "table" ? (
            <>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    size="icon"
                    variant="outline"
                    className="size-8"
                    aria-label={`行高：${DENSITY[density].label}，点击切换`}
                    onClick={() => onDensityChange(DENSITY_ORDER[(DENSITY_ORDER.indexOf(density) + 1) % DENSITY_ORDER.length])}
                  >
                    <DensityIcon className="size-3.5" />
                  </Button>
                </TooltipTrigger>
                <TooltipContent side="top" className="text-xs">
                  行高：{DENSITY[density].label}
                </TooltipContent>
              </Tooltip>

              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button size="icon" variant="outline" className="size-8" aria-label="选择显示的列">
                    <Columns3 className="size-3.5" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-40">
                  <DropdownMenuLabel className="text-xs">显示的列</DropdownMenuLabel>
                  <DropdownMenuSeparator />
                  {Object.entries(COLUMN_LABELS).map(([id, label]) => (
                    <DropdownMenuCheckboxItem
                      key={id}
                      className="text-xs"
                      checked={visibility[id] !== false}
                      onSelect={(event) => event.preventDefault()}
                      onCheckedChange={(checked) => onVisibilityChange({ ...visibility, [id]: Boolean(checked) })}
                    >
                      {label}
                    </DropdownMenuCheckboxItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          ) : null}

          <span className="mx-0.5 hidden h-5 w-px bg-border sm:block" aria-hidden />

          <SavedViews state={state} onChange={onChange} />

          <Button size="sm" variant="outline" className="h-8 gap-1.5 text-xs" disabled={exporting || !state.appKey} onClick={onExport}>
            {exporting ? <Loader2 className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
            导出
          </Button>
        </div>
      </div>

      {filters.length ? (
        <div className="flex flex-wrap items-center gap-1.5 px-4 pb-2.5">
          {filters.map((filter) => (
            <span
              key={`${filter.key}-${filter.value}`}
              className={cn(
                "inline-flex h-6 max-w-full items-center gap-1 rounded-full border bg-muted/40 pr-0.5 pl-2.5 text-[11px]",
                filter.key === "keyword" && "border-primary/30 bg-primary/5"
              )}
            >
              <span className="text-muted-foreground">{filter.label}</span>
              <span className="max-w-[180px] truncate font-medium">{filter.value}</span>
              <button
                type="button"
                aria-label={`移除${filter.label}条件`}
                className="grid size-5 place-items-center rounded-full text-muted-foreground hover:bg-background hover:text-foreground"
                onClick={() => onChange(clearFilter(state, filter.key))}
              >
                <X className="size-3" />
              </button>
            </span>
          ))}
          {filters.length > 1 ? (
            <Button size="sm" variant="ghost" className="h-6 px-2 text-[11px] text-muted-foreground" onClick={() => onChange(clearAllFilters(state))}>
              全部清除
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
