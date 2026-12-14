"use client";

import { useEffect, useMemo, useState } from "react";
import { Reorder, useDragControls } from "motion/react";
import { Check, ChevronsUpDown, GripVertical, Loader2, Plus, Trash2 } from "lucide-react";
import { previewAdminReleaseNotes } from "@/lib/api/releases";
import type { ReleaseToolChange, ReleaseToolChangeType, ToolCatalogEntry } from "@/lib/api/types";
import { useAuthStore } from "@/lib/auth-store";
import { useToolCatalogQuery } from "@/lib/release-hooks";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { RichContent } from "@/components/ui/rich-editor";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";

/**
 * 工具变更（docs/releases.md「工具变更」）：这一版动过哪些工具、怎么动的。
 *
 * 客户端靠它点亮工具角标、列出各工具的更新日志；说明正文末尾的「工具更新」一节由它生成，
 * 正文里不必再写一遍。工具从工具目录里选（目录由应用仓库的 CI 推送），一行一条说明，
 * 拖动左侧把手调整先后，先后即生成的说明里的顺序。
 */

export const TOOL_CHANGE_TYPES: Array<{ value: ReleaseToolChangeType; label: string }> = [
  { value: "new", label: "新上架" },
  { value: "improved", label: "功能更新" },
  { value: "fixed", label: "问题修复" }
];

export const TOOL_NOTE_MAX = 500;
export const TOOL_NOTES_MAX = 20;
export const TOOL_CHANGES_MAX = 200;

export type ToolChangeRow = {
  key: string;
  toolId: string;
  /** 保存时的名称快照；工具已不在目录里时用它显示 */
  title?: string;
  type: ReleaseToolChangeType;
  notesText: string;
};

let rowSeq = 0;
const nextRowKey = () => `tool-change-${++rowSeq}`;

export function toToolChangeRows(changes?: ReleaseToolChange[] | null): ToolChangeRow[] {
  return (changes ?? []).map((change) => ({
    key: nextRowKey(),
    toolId: change.toolId,
    title: change.title,
    type: change.type,
    notesText: change.notes.join("\n")
  }));
}

export function rowNotes(row: ToolChangeRow): string[] {
  return row.notesText
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
}

export function toToolChanges(rows: ToolChangeRow[]): ReleaseToolChange[] {
  return rows
    .filter((row) => row.toolId)
    .map((row) => ({ toolId: row.toolId, type: row.type, notes: rowNotes(row) }));
}

/** 逐行检查；返回第一个问题，没有问题返回 null。与服务端校验同一套规则。 */
export function validateToolChangeRows(rows: ToolChangeRow[], catalog: ToolCatalogEntry[]): string | null {
  if (rows.length > TOOL_CHANGES_MAX) return `一个版本最多记录 ${TOOL_CHANGES_MAX} 个工具`;
  const seen = new Set<string>();
  for (const [index, row] of rows.entries()) {
    if (!row.toolId) return `第 ${index + 1} 行还没选工具`;
    if (!catalog.some((tool) => tool.id === row.toolId)) return `第 ${index + 1} 行的工具已不在工具目录里`;
    if (seen.has(row.toolId)) return `第 ${index + 1} 行的工具重复了，同一工具请合并成一行`;
    seen.add(row.toolId);
    const notes = rowNotes(row);
    if (notes.length > TOOL_NOTES_MAX) return `第 ${index + 1} 行最多写 ${TOOL_NOTES_MAX} 条说明`;
    if (notes.some((note) => [...note].length > TOOL_NOTE_MAX)) return `第 ${index + 1} 行的每条说明不超过 ${TOOL_NOTE_MAX} 个字符`;
  }
  return null;
}

export function ReleaseToolChangesEditor({
  appKey,
  rows,
  onChange,
  error
}: {
  appKey: string;
  rows: ToolChangeRow[];
  onChange: (rows: ToolChangeRow[]) => void;
  error?: string;
}) {
  const catalogQuery = useToolCatalogQuery(appKey);
  const catalog = useMemo(() => catalogQuery.data?.tools ?? [], [catalogQuery.data]);
  const byId = useMemo(() => new Map(catalog.map((tool) => [tool.id, tool])), [catalog]);
  const used = useMemo(() => new Set(rows.map((row) => row.toolId).filter(Boolean)), [rows]);

  const patchRow = (key: string, changes: Partial<ToolChangeRow>) =>
    onChange(rows.map((row) => (row.key === key ? { ...row, ...changes } : row)));

  const addRow = () => onChange([...rows, { key: nextRowKey(), toolId: "", type: "improved", notesText: "" }]);

  if (catalogQuery.isLoading) {
    return (
      <div className="flex items-center gap-2 rounded-xl border border-dashed px-4 py-6 text-xs text-muted-foreground">
        <Loader2 className="size-3.5 animate-spin" />
        正在读取工具目录
      </div>
    );
  }

  if (!catalog.length) {
    return (
      <div className="rounded-xl border border-dashed px-4 py-6 text-center text-xs leading-5 text-muted-foreground">
        这个应用还没有同步工具目录，暂时不能记录工具变更。
        <br />
        工具目录由应用仓库的 CI 推送，见「发布中心 → 工具目录」。
      </div>
    );
  }

  return (
    <div className="space-y-3">
      {rows.length ? (
        <Reorder.Group axis="y" values={rows} onReorder={onChange} className="space-y-2">
          {rows.map((row, index) => (
            <ToolChangeRowItem
              key={row.key}
              row={row}
              index={index}
              catalog={catalog}
              tool={byId.get(row.toolId)}
              used={used}
              onPatch={(changes) => patchRow(row.key, changes)}
              onRemove={() => onChange(rows.filter((item) => item.key !== row.key))}
            />
          ))}
        </Reorder.Group>
      ) : (
        <p className="rounded-xl border border-dashed px-4 py-6 text-center text-xs text-muted-foreground">
          这一版没有记录工具变更
        </p>
      )}
      <div className="flex items-center justify-between gap-3">
        {error ? <p className="text-xs text-destructive">{error}</p> : <span className="text-[11px] text-muted-foreground">共 {catalog.length} 个工具可选</span>}
        <Button variant="outline" size="sm" className="h-8 gap-1.5 text-xs" onClick={addRow} disabled={rows.length >= TOOL_CHANGES_MAX}>
          <Plus className="size-3.5" />
          添加工具
        </Button>
      </div>
      {rows.some((row) => row.toolId) ? <GeneratedSectionPreview appKey={appKey} rows={rows} /> : null}
    </div>
  );
}

function ToolChangeRowItem({
  row,
  index,
  catalog,
  tool,
  used,
  onPatch,
  onRemove
}: {
  row: ToolChangeRow;
  index: number;
  catalog: ToolCatalogEntry[];
  tool?: ToolCatalogEntry;
  used: Set<string>;
  onPatch: (changes: Partial<ToolChangeRow>) => void;
  onRemove: () => void;
}) {
  const controls = useDragControls();
  const missing = Boolean(row.toolId && !tool);

  return (
    <Reorder.Item value={row} dragListener={false} dragControls={controls} className={cn("rounded-xl border bg-card", missing && "border-destructive/60")}>
      <div className="flex flex-wrap items-center gap-2 px-2 pt-2">
        <button
          type="button"
          className="cursor-grab touch-none rounded-md p-1 text-muted-foreground hover:bg-muted active:cursor-grabbing"
          onPointerDown={(event) => controls.start(event)}
          aria-label="拖动排序"
        >
          <GripVertical className="size-4" />
        </button>
        <span className="w-5 text-center font-mono text-xs tabular-nums text-muted-foreground">{index + 1}</span>
        <ToolPicker
          value={row.toolId}
          label={tool?.title ?? row.title}
          catalog={catalog}
          used={used}
          invalid={missing}
          onSelect={(id) => onPatch({ toolId: id, title: undefined })}
        />
        <Select value={row.type} onValueChange={(value) => onPatch({ type: value as ReleaseToolChangeType })}>
          <SelectTrigger size="sm" className="w-28 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {TOOL_CHANGE_TYPES.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="flex-1" />
        <Button variant="ghost" size="icon" className="size-8 text-muted-foreground hover:text-destructive" onClick={onRemove} aria-label="删除这一行">
          <Trash2 className="size-4" />
        </Button>
      </div>
      <div className="px-2 pt-2 pb-2 sm:pl-[3.75rem]">
        <Textarea
          value={row.notesText}
          rows={Math.min(6, Math.max(2, row.notesText.split("\n").length))}
          placeholder={"一行一条，例如：\n新增倒计时提醒\n修复横屏时按钮被遮挡"}
          className="min-h-0 resize-y text-sm"
          onChange={(event) => onPatch({ notesText: event.target.value })}
        />
        {missing ? <p className="mt-1 text-xs text-destructive">工具「{row.title ?? row.toolId}」已不在工具目录里，请换一个或删除这一行</p> : null}
      </div>
    </Reorder.Item>
  );
}

function ToolPicker({
  value,
  label,
  catalog,
  used,
  invalid,
  onSelect
}: {
  value: string;
  label?: string;
  catalog: ToolCatalogEntry[];
  used: Set<string>;
  invalid: boolean;
  onSelect: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const groups = useMemo(() => {
    const map = new Map<string, ToolCatalogEntry[]>();
    for (const tool of catalog) {
      const key = tool.category || "其他";
      map.set(key, [...(map.get(key) ?? []), tool]);
    }
    return [...map.entries()];
  }, [catalog]);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          size="sm"
          role="combobox"
          aria-expanded={open}
          className={cn("h-8 w-56 justify-between gap-2 text-xs font-normal", !value && "text-muted-foreground", invalid && "border-destructive/60")}
        >
          <span className="truncate">{value ? (label ?? value) : "选择工具"}</span>
          <ChevronsUpDown className="size-3.5 shrink-0 opacity-60" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-0">
        <Command>
          <CommandInput placeholder="按名称、id 或分类搜索" />
          <CommandList className="max-h-72">
            <CommandEmpty>没有找到工具</CommandEmpty>
            {groups.map(([category, tools]) => (
              <CommandGroup key={category} heading={category}>
                {tools.map((tool) => {
                  const taken = used.has(tool.id) && tool.id !== value;
                  return (
                    <CommandItem
                      key={tool.id}
                      value={tool.id}
                      keywords={[tool.title, tool.category ?? ""]}
                      disabled={taken}
                      onSelect={() => {
                        onSelect(tool.id);
                        setOpen(false);
                      }}
                      className="gap-2"
                    >
                      <Check className={cn("size-3.5", tool.id === value ? "opacity-100" : "opacity-0")} />
                      <span className="flex-1 truncate">{tool.title}</span>
                      {taken ? (
                        <Badge variant="outline" className="text-[10px]">
                          已添加
                        </Badge>
                      ) : (
                        <span className="font-mono text-[10px] text-muted-foreground">{tool.id}</span>
                      )}
                    </CommandItem>
                  );
                })}
              </CommandGroup>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

/** 生成的「工具更新」一节：与保存同一条渲染，客户端在正文末尾看到的就是它。 */
function GeneratedSectionPreview({ appKey, rows }: { appKey: string; rows: ToolChangeRow[] }) {
  const token = useAuthStore((s) => s.accessToken);
  const changes = useMemo(() => toToolChanges(rows), [rows]);
  const source = JSON.stringify(changes);
  const [state, setState] = useState<{ source: string; html: string; error: string | null } | null>(null);

  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      previewAdminReleaseNotes(token, appKey, { format: "markdown", markdown: "", toolChanges: JSON.parse(source) as ReleaseToolChange[] }, controller.signal)
        .then((result) => setState({ source, html: result.html, error: null }))
        .catch((error: unknown) => {
          if (controller.signal.aborted) return;
          setState((prev) => ({ source, html: prev?.html ?? "", error: error instanceof Error ? error.message : "预览失败" }));
        });
    }, 400);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [appKey, source, token]);

  const stale = state?.source !== source;
  return (
    <div className="rounded-xl border bg-muted/20 p-4">
      <div className="mb-2 flex items-center justify-between">
        <span className="text-xs font-medium text-muted-foreground">说明末尾自动生成</span>
        {stale ? <Loader2 className="size-3.5 animate-spin text-muted-foreground" aria-label="正在预览" /> : null}
      </div>
      {state?.error ? <p className="mb-2 text-xs text-destructive">{state.error}</p> : null}
      {state?.html ? <RichContent html={state.html} /> : null}
    </div>
  );
}
