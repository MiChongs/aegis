"use client";

import { useState } from "react";
import { BookmarkPlus, Bookmark, Check, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { useUserViewStore } from "@/lib/app-users-view-store";
import { applyFilterParams, filterParams, type UserQueryState } from "./shared";

/**
 * 保存的视图：把一组筛选条件存成一个名字，按应用隔离。
 * 存的是查询串，新增筛选字段时旧视图照常可用。
 */
export function SavedViews({ state, onChange }: { state: UserQueryState; onChange: (next: UserQueryState) => void }) {
  const views = useUserViewStore((store) => store.views);
  const save = useUserViewStore((store) => store.save);
  const remove = useUserViewStore((store) => store.remove);
  const [name, setName] = useState("");
  const [open, setOpen] = useState(false);

  const scoped = views.filter((view) => view.appKey === state.appKey);
  const current = filterParams(state).toString();
  const canSave = Boolean(name.trim() && state.appKey && current);

  function saveCurrent() {
    if (!canSave || !state.appKey) return;
    save({ name: name.trim(), appKey: state.appKey, query: current });
    setName("");
  }

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <Button size="sm" variant="outline" className="h-8 gap-1.5 text-xs">
          <Bookmark className="size-3.5" />
          视图
          {scoped.length ? <span className="text-muted-foreground tabular-nums">{scoped.length}</span> : null}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <DropdownMenuLabel className="text-xs">保存的视图</DropdownMenuLabel>
        {scoped.length ? (
          scoped.map((view) => {
            const active = view.query === current;
            return (
              <DropdownMenuItem
                key={view.id}
                className="group/view justify-between gap-2 text-xs"
                onSelect={() => onChange(applyFilterParams(state, view.query))}
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  {active ? <Check className="size-3.5 text-primary" /> : <span className="size-3.5" />}
                  <span className="truncate">{view.name}</span>
                </span>
                <button
                  type="button"
                  aria-label={`删除视图 ${view.name}`}
                  className="shrink-0 text-muted-foreground opacity-0 group-hover/view:opacity-100 group-data-[highlighted]/view:opacity-100 hover:text-destructive"
                  onClick={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    remove(view.id);
                  }}
                >
                  <Trash2 className="size-3" />
                </button>
              </DropdownMenuItem>
            );
          })
        ) : (
          <div className="px-2 py-3 text-center text-xs text-muted-foreground">暂无视图</div>
        )}
        <DropdownMenuSeparator />
        <div className="flex items-center gap-1.5 p-1.5">
          <Input
            value={name}
            placeholder={current ? "为当前筛选命名" : "先设定筛选条件"}
            disabled={!current}
            className="h-7 text-xs"
            onChange={(event) => setName(event.target.value)}
            onKeyDown={(event) => {
              // 下拉菜单会把字母键当作菜单项的快速定位，输入框里要拦下来
              event.stopPropagation();
              if (event.key === "Enter") saveCurrent();
            }}
          />
          <Button size="icon" variant="ghost" className="size-7 shrink-0" aria-label="保存当前筛选为视图" disabled={!canSave} onClick={saveCurrent}>
            <BookmarkPlus className="size-3.5" />
          </Button>
        </div>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
