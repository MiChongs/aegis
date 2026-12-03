"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronUp, Search, X } from "lucide-react";
import { useStickToBottomContext } from "use-stick-to-bottom";
import { Button } from "@/components/ui/button";

// 会话里标出搜索词：从搜索结果点开一条时，会话流里所有命中处染色，并滚到第一处。
//
// 用 CSS Custom Highlight API（CSS.highlights + ::highlight()）给文字范围染色，不改 DOM：
// 消息正文是 Markdown 渲染出来的节点树，往里插 <mark> 会和 React 的协调打架；Range 只是指向文字的位置，
// 消息变了重新算一遍即可。样式在 globals.css 的 ::highlight(desk-search) 一节。不支持的浏览器只是不染色。
//
// 必须放在 <StickToBottom> 里面：要拿它的滚动容器，并在跳到命中处之前停掉「贴底跟随」，否则会被拉回最底部。

const ALL = "desk-search";
const CURRENT = "desk-search-current";

function supported() {
  return typeof CSS !== "undefined" && "highlights" in CSS && typeof Highlight !== "undefined";
}

/** 在 root 下找出所有命中词的文字范围（不区分大小写），按文档顺序 */
function findRanges(root: HTMLElement, terms: string[]) {
  const needles = terms.map((term) => term.toLowerCase()).filter(Boolean);
  const ranges: Range[] = [];
  if (!needles.length) return ranges;
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: (node) =>
      // 按钮、提示这类控件文字不算
      node.parentElement?.closest("button, [data-search-skip]") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
  });
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = (node.textContent ?? "").toLowerCase();
    const hits: [number, number][] = [];
    for (const needle of needles) {
      let at = text.indexOf(needle);
      while (at >= 0) {
        hits.push([at, at + needle.length]);
        at = text.indexOf(needle, at + needle.length);
      }
    }
    hits.sort((a, b) => a[0] - b[0]);
    let last = -1;
    for (const [start, end] of hits) {
      if (start < last) continue; // 长词与短词重叠时留先出现的那个
      const range = document.createRange();
      range.setStart(node, start);
      range.setEnd(node, end);
      ranges.push(range);
      last = end;
    }
  }
  return ranges;
}

/** 换一句搜索时由调用方换 key 重新挂载：「已跳到第一处」「不再标出」都跟着这一句走 */
export function ThreadSearchHighlights({ terms, version }: { terms: string[]; version: unknown }) {
  const { contentRef, scrollRef, stopScroll } = useStickToBottomContext();
  const [count, setCount] = useState(0);
  const [index, setIndex] = useState(0);
  const [dismissed, setDismissed] = useState(false);
  const rangesRef = useRef<Range[]>([]);
  const jumpedRef = useRef(false);
  const key = terms.join("\u0000");

  const focus = useCallback(
    (next: number, smooth: boolean) => {
      const ranges = rangesRef.current;
      const scroller = scrollRef.current;
      if (!ranges.length || !scroller || !supported()) return;
      const i = ((next % ranges.length) + ranges.length) % ranges.length;
      setIndex(i);
      CSS.highlights.set(CURRENT, new Highlight(ranges[i]));
      // 停掉贴底跟随，再把命中处滚到可视区上三分之一处（只滚会话这一个容器）
      stopScroll();
      const rect = ranges[i].getBoundingClientRect();
      const box = scroller.getBoundingClientRect();
      scroller.scrollTo({ top: scroller.scrollTop + rect.top - box.top - box.height / 3, behavior: smooth ? "smooth" : "auto" });
    },
    [scrollRef, stopScroll]
  );

  useEffect(() => {
    const root = contentRef.current;
    if (!root || !supported() || dismissed) return;
    // 等这一帧的消息排版完（贴底的首次滚动也在这之前）再量位置
    const frame = requestAnimationFrame(() => {
      const ranges = findRanges(root, terms);
      rangesRef.current = ranges;
      setCount(ranges.length);
      if (ranges.length) CSS.highlights.set(ALL, new Highlight(...ranges));
      else CSS.highlights.delete(ALL);
      CSS.highlights.delete(CURRENT);
      if (ranges.length && !jumpedRef.current) {
        jumpedRef.current = true;
        focus(0, false);
      }
    });
    return () => cancelAnimationFrame(frame);
    // version：消息有增删改时重新算
  }, [contentRef, key, version, dismissed, focus, terms]);

  useEffect(
    () => () => {
      if (!supported()) return;
      CSS.highlights.delete(ALL);
      CSS.highlights.delete(CURRENT);
    },
    []
  );

  if (!terms.length || count === 0 || dismissed) return null;
  return (
    <div
      data-search-skip
      className="absolute right-4 top-3 z-10 flex items-center gap-0.5 rounded-full border bg-background/95 py-0.5 pl-2.5 pr-1 text-xs shadow-sm backdrop-blur"
    >
      <Search className="mr-1 size-3 text-muted-foreground" />
      <span className="max-w-32 truncate text-muted-foreground" title={terms.join("、")}>
        {terms.join("、")}
      </span>
      <span className="ml-1.5 tabular-nums text-foreground">
        {index + 1}/{count}
      </span>
      <Button size="icon-xs" variant="ghost" aria-label="上一处" onClick={() => focus(index - 1, true)}>
        <ChevronUp />
      </Button>
      <Button size="icon-xs" variant="ghost" aria-label="下一处" onClick={() => focus(index + 1, true)}>
        <ChevronDown />
      </Button>
      <Button
        size="icon-xs"
        variant="ghost"
        aria-label="不再标出"
        onClick={() => {
          setDismissed(true);
          if (supported()) {
            CSS.highlights.delete(ALL);
            CSS.highlights.delete(CURRENT);
          }
        }}
      >
        <X />
      </Button>
    </div>
  );
}
