"use client";

import { useState, type ReactNode } from "react";
import { ArrowDown, ArrowRight, ChevronDown, ChevronsDownUp, ChevronsUpDown, ChevronUp } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { SearchInput } from "../section-kit";
import type { CanvasDirection } from "./org-canvas";

/** 画布工具条：搜索定位（上一个 / 下一个）、方向、展开与收起 */
export function CanvasToolbar({ keyword, onKeyword, hits, onLocate, direction, onDirection, onExpand, onCollapse, placeholder, children }: {
  keyword: string;
  onKeyword: (keyword: string) => void;
  /** 命中的节点，按树的顺序 */
  hits: string[];
  onLocate: (id: string) => void;
  direction: CanvasDirection;
  onDirection: (direction: CanvasDirection) => void;
  onExpand: () => void;
  onCollapse: () => void;
  placeholder: string;
  children?: ReactNode;
}) {
  const [at, setAt] = useState({ keyword: "", index: -1 });
  const position = at.keyword === keyword ? at.index : -1;
  const go = (step: number) => {
    if (hits.length === 0) return;
    const next = position < 0 ? (step > 0 ? 0 : hits.length - 1) : (position + step + hits.length) % hits.length;
    setAt({ keyword, index: next });
    onLocate(hits[next]!);
  };
  return (
    <>
      <div
        className="flex items-center gap-1"
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.nativeEvent.isComposing && keyword) go(e.shiftKey ? -1 : 1);
        }}
      >
        <SearchInput value={keyword} onChange={onKeyword} placeholder={placeholder} className="w-48 sm:w-52" />
        {keyword ? (
          <span className="flex h-8 items-center rounded-md border bg-card pl-2 text-xs text-muted-foreground tabular-nums">
            {position + 1}/{hits.length}
            <Button size="icon-xs" variant="ghost" aria-label="上一个" disabled={hits.length === 0} onClick={() => go(-1)}><ChevronUp /></Button>
            <Button size="icon-xs" variant="ghost" aria-label="下一个" disabled={hits.length === 0} onClick={() => go(1)}><ChevronDown /></Button>
          </span>
        ) : null}
      </div>
      {children}
      <ToggleGroup
        type="single"
        size="sm"
        variant="outline"
        aria-label="布局方向"
        className="bg-card"
        value={direction}
        onValueChange={(v) => v && onDirection(v as CanvasDirection)}
      >
        <ToggleGroupItem value="TB" aria-label="纵向" title="纵向"><ArrowDown /></ToggleGroupItem>
        <ToggleGroupItem value="LR" aria-label="横向" title="横向"><ArrowRight /></ToggleGroupItem>
      </ToggleGroup>
      <Button size="sm" variant="outline" className="bg-card text-xs" onClick={onExpand}><ChevronsUpDown />展开</Button>
      <Button size="sm" variant="outline" className="bg-card text-xs" onClick={onCollapse}><ChevronsDownUp />收起</Button>
    </>
  );
}
