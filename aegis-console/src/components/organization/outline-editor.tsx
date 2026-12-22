"use client";

import { useRef } from "react";
import { FolderTree, IndentDecrease, IndentIncrease, TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import type { DeptOutline } from "@/lib/api/organization";
import { countOutline, outlineDuplicates, parseOutline } from "./org-tree";

const STEP = "  ";
const EXAMPLE = "研发中心\n  前端组\n  后端组\n市场部";

/** 选区涉及的每一行整体缩进或回退，返回新文本与新选区 */
function shiftLines(text: string, start: number, end: number, out: boolean) {
  const from = text.lastIndexOf("\n", start - 1) + 1;
  const stop = text.indexOf("\n", end);
  const to = stop < 0 ? text.length : stop;
  let first = 0;
  let total = 0;
  const lines = text.slice(from, to).split("\n").map((line, i) => {
    const next = out ? line.replace(/^(\t| {1,2}|\u3000)/, "") : STEP + line;
    if (i === 0) first = next.length - line.length;
    total += next.length - line.length;
    return next;
  });
  return {
    text: text.slice(0, from) + lines.join("\n") + text.slice(to),
    start: Math.max(from, start + first),
    end: Math.max(from, end + total),
  };
}

/** 缩进文本录入部门，右侧实时预览层级 */
export function OutlineEditor({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const ref = useRef<HTMLTextAreaElement>(null);
  const items = parseOutline(value);
  const duplicates = outlineDuplicates(items);

  const shift = (out: boolean) => {
    const el = ref.current;
    if (!el) return;
    const next = shiftLines(value, el.selectionStart, el.selectionEnd, out);
    onChange(next.text);
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(next.start, next.end);
    });
  };

  return (
    <div className="grid gap-3 md:grid-cols-2">
      <div className="flex min-w-0 flex-col overflow-hidden rounded-xl border">
        <div className="flex h-9 items-center gap-1 border-b px-2">
          <span className="flex-1 px-1 text-xs text-muted-foreground">大纲</span>
          <Button type="button" size="icon-xs" variant="ghost" aria-label="减少缩进" title="Shift + Tab" onClick={() => shift(true)}>
            <IndentDecrease />
          </Button>
          <Button type="button" size="icon-xs" variant="ghost" aria-label="增加缩进" title="Tab" onClick={() => shift(false)}>
            <IndentIncrease />
          </Button>
        </div>
        <Textarea
          ref={ref}
          aria-label="部门大纲"
          value={value}
          placeholder={EXAMPLE}
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            const el = e.currentTarget;
            const lineStart = value.lastIndexOf("\n", el.selectionStart - 1) + 1;
            if (e.key === "Tab") {
              // 光标在空行时放行，键盘用户仍能用 Tab 离开输入框
              const lineEnd = value.indexOf("\n", lineStart);
              if (!value.slice(lineStart, lineEnd < 0 ? undefined : lineEnd).trim()) return;
              e.preventDefault();
              shift(e.shiftKey);
            } else if (e.key === "Enter" && !e.ctrlKey && !e.metaKey) {
              // 换行沿用上一行的缩进
              const lead = /^[ \t\u3000]*/.exec(value.slice(lineStart, el.selectionStart))![0];
              if (!lead) return;
              e.preventDefault();
              const at = el.selectionStart + 1 + lead.length;
              onChange(`${value.slice(0, el.selectionStart)}\n${lead}${value.slice(el.selectionEnd)}`);
              requestAnimationFrame(() => el.setSelectionRange(at, at));
            }
          }}
          className="field-sizing-fixed h-64 flex-1 resize-none rounded-none border-0 bg-transparent font-mono text-sm leading-6 shadow-none focus-visible:ring-0 md:text-sm dark:bg-transparent"
        />
      </div>
      <div className="flex min-w-0 flex-col overflow-hidden rounded-xl border bg-muted/30">
        <div className="flex h-9 items-center justify-between border-b px-3 text-xs text-muted-foreground">
          <span>预览</span>
          <span className="tabular-nums">{countOutline(items)} 个部门</span>
        </div>
        <div className="h-64 overflow-auto p-2">
          {items.length > 0 ? (
            <OutlineTree items={items} />
          ) : (
            <div className="grid h-full place-items-center text-muted-foreground">
              <FolderTree className="size-6 opacity-40" />
            </div>
          )}
        </div>
      </div>
      {duplicates.length > 0 ? (
        <p role="status" className="flex items-center gap-1.5 text-xs text-amber-700 md:col-span-2 dark:text-amber-400">
          <TriangleAlert className="size-3.5 shrink-0" />
          <span className="truncate">同级重名：{duplicates.join("、")}</span>
        </p>
      ) : null}
    </div>
  );
}

function OutlineTree({ items, nested }: { items: DeptOutline[]; nested?: boolean }) {
  return (
    <ul className={nested ? "ml-2.5 border-l pl-2.5" : undefined}>
      {items.map((item, i) => (
        // 预览是输入文本的纯投影，行号就是身份
        <li key={i}>
          <div className="flex h-7 items-center gap-2 text-sm">
            <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-foreground/40" />
            <span className="truncate">{item.name}</span>
          </div>
          {item.children?.length ? <OutlineTree items={item.children} nested /> : null}
        </li>
      ))}
    </ul>
  );
}
