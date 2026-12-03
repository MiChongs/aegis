"use client";

import { Fragment, useId, useMemo, useState, type ReactNode, type RefObject } from "react";
import {
  AlertTriangle,
  BookOpen,
  Clock,
  CornerDownLeft,
  Hash,
  ListFilter,
  Search,
  Star,
  X,
  Zap
} from "lucide-react";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { useTicketCategoriesQuery, useTicketSearchSuggestQuery, useTicketSearchSyntax } from "@/lib/ticket-hooks";
import { useDeskSearchStore, type DeskSavedSearch, type DeskSearchEntry } from "@/lib/ticket-search-store";
import type { TicketSearchFilter, TicketSearchInfo, TicketSearchKey } from "@/lib/api/tickets";
import {
  DATE_PRESETS,
  NUMBER_PRESETS,
  appendSearchToken,
  findSearchKey,
  formatSearchValue,
  keyCompletionText,
  matchSearchKeys,
  matchSearchOptions,
  removeSearchToken,
  replaceRange,
  searchContextAt,
  splitHighlight,
  tokenizeSearch
} from "@/lib/ticket-search";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { Kbd } from "@/components/tickets/ticket-shared";
import { useDeskApps } from "./desk-app-rail";
import { useDesk } from "./desk-context";
import type { DeskState, SetDeskState } from "./desk-state";

// 服务台搜索：一个输入框写完整一句搜索（关键词 + 限定条件），语法见后端 docs/ticket-search.md。
//
// 输入框下方的下拉面板跟着光标走：
//   空输入       → 收藏的搜索、最近搜索、快捷条件
//   写普通词     → 能补成哪些条件（受 → 受理人:）、包含这个词的最近搜索
//   写条件的值   → 这个条件的取值（枚举选项、常用时间、按出现次数排的受理人 / 应用 / 标签……）
// ↑↓ 选择，回车 / Tab 写入；没选中任何一项时回车就是「就搜这句」，记进最近搜索。
// 搜索框下方的「解读」一行由列表接口回传的 search 画出：认出了哪些条件（点 × 从搜索框里删掉那一段）、
// 哪里写得不对、状态是不是由搜索决定的。语法目录、建议取值都以后端为准，前端不另写一份。

const EMPTY_RECENT: DeskSearchEntry[] = [];
const EMPTY_SAVED: DeskSavedSearch[] = [];

/** 空输入时给的快捷条件 */
const QUICK_FILTERS: { token: string; label: string }[] = [
  { token: "受理人:我", label: "我受理的" },
  { token: "is:awaiting", label: "等我回复" },
  { token: "is:overdue", label: "已超时" },
  { token: "受理人:无", label: "未指派" },
  { token: "创建:今天", label: "今天提交" },
  { token: "has:image", label: "带图片" },
  { token: "评分:<3", label: "差评" }
];

type Option = {
  id: string;
  group: string;
  icon?: ReactNode;
  label: ReactNode;
  hint?: ReactNode;
  meta?: ReactNode;
  /** 选中这一项做什么：run 整句搜索；key 补键名（留着面板接着选值）；value 写入当前条件的值（写完收起） */
  action: { type: "run"; query: string } | { type: "key"; key: TicketSearchKey; typed: string } | { type: "value"; value: string };
  actions?: ReactNode;
};

export function DeskSearchBox({
  state,
  setState,
  searchRef,
  onCommit
}: {
  state: DeskState;
  setState: SetDeskState;
  searchRef: RefObject<HTMLInputElement | null>;
  /** 回车或从面板选了整句：记进最近搜索 */
  onCommit: (query: string) => void;
}) {
  const { kind, noun, person } = useDesk();
  const catalog = useTicketSearchSyntax();
  const listId = useId();
  const [open, setOpen] = useState(false);
  const [help, setHelp] = useState(false);
  const [cursor, setCursor] = useState(0);
  const [active, setActive] = useState(-1);
  const value = state.q;

  const recent = useDeskSearchStore((s) => s.recent[kind]) ?? EMPTY_RECENT;
  const saved = useDeskSearchStore((s) => s.saved[kind]) ?? EMPTY_SAVED;
  const removeRecent = useDeskSearchStore((s) => s.removeRecent);
  const clearRecent = useDeskSearchStore((s) => s.clearRecent);
  const saveSearch = useDeskSearchStore((s) => s.save);
  const unsave = useDeskSearchStore((s) => s.unsave);

  const ctx = useMemo(() => searchContextAt(value, Math.min(cursor, value.length), catalog), [value, cursor, catalog]);
  const partial = useDebouncedValue(ctx.mode === "value" ? ctx.partial : "", 200);
  const suggestKey = ctx.mode === "value" && ctx.key.suggest ? ctx.key.key : null;
  const suggestQuery = useTicketSearchSuggestQuery(
    open && suggestKey ? { key: suggestKey, q: partial || undefined, kind, appid: state.app ?? undefined, limit: 8 } : null
  );

  /** 改搜索框的内容并把光标放到 nextCursor */
  const write = (next: string, nextCursor: number, keepOpen = true) => {
    void setState({ q: next });
    setCursor(nextCursor);
    setActive(-1);
    setOpen(keepOpen);
    requestAnimationFrame(() => {
      const input = searchRef.current;
      if (!input) return;
      input.focus();
      input.setSelectionRange(nextCursor, nextCursor);
    });
  };
  const runQuery = (query: string) => {
    write(query, query.length, false);
    onCommit(query);
  };

  const options = useMemo<Option[]>(() => {
    const list: Option[] = [];
    const savedSet = new Set(saved.map((item) => item.query));
    const recentOption = (entry: DeskSearchEntry, index: number): Option => ({
      id: `recent-${index}`,
      group: "最近搜索",
      icon: <Clock />,
      label: <span className="truncate font-mono text-[13px]">{entry.query}</span>,
      action: { type: "run", query: entry.query },
      actions: (
        <>
          <RowAction
            label={savedSet.has(entry.query) ? "取消收藏" : "收藏这句搜索"}
            onClick={() => (savedSet.has(entry.query) ? unsave(kind, entry.query) : saveSearch(kind, entry.query))}
          >
            <Star className={cn(savedSet.has(entry.query) && "fill-amber-400 text-amber-500")} />
          </RowAction>
          <RowAction label="从最近搜索里删掉" onClick={() => removeRecent(kind, entry.query)}>
            <X />
          </RowAction>
        </>
      )
    });

    if (!value.trim()) {
      saved.forEach((entry, index) =>
        list.push({
          id: `saved-${index}`,
          group: "收藏的搜索",
          icon: <Star className="fill-amber-400 text-amber-500" />,
          label: <span className="truncate">{entry.name}</span>,
          hint: entry.name !== entry.query ? <span className="font-mono">{entry.query}</span> : undefined,
          action: { type: "run", query: entry.query },
          actions: (
            <RowAction label="取消收藏" onClick={() => unsave(kind, entry.query)}>
              <X />
            </RowAction>
          )
        })
      );
      recent.forEach((entry, index) => list.push(recentOption(entry, index)));
      QUICK_FILTERS.forEach((item) =>
        list.push({
          id: `quick-${item.token}`,
          group: "快捷条件",
          icon: <Zap />,
          label: item.label,
          meta: <code className="text-[11px] text-muted-foreground">{item.token}</code>,
          action: { type: "run", query: item.token }
        })
      );
      return list;
    }

    if (ctx.mode === "value") {
      const key = ctx.key;
      const group = key.label;
      const lower = ctx.partial.toLowerCase();
      if (key.me && (!lower || "我me".includes(lower))) list.push({ id: "v-me", group, label: "我", action: { type: "value", value: "我" } });
      if (key.none && (!lower || "无none".includes(lower))) {
        list.push({ id: "v-none", group, label: "无", hint: noneHint(key.key), action: { type: "value", value: "无" } });
      }
      if (key.type === "enum") {
        matchSearchOptions(key, ctx.partial).forEach((option) =>
          list.push({
            id: `v-${option.value}`,
            group,
            label: option.label,
            meta: <code className="text-[11px] text-muted-foreground">{option.value}</code>,
            action: { type: "value", value: option.label }
          })
        );
      } else if (key.type === "date") {
        DATE_PRESETS.filter((preset) => !lower || preset.label.includes(lower) || preset.value.includes(lower)).forEach((preset) =>
          list.push({
            id: `v-${preset.value}`,
            group,
            label: preset.label,
            meta: <code className="text-[11px] text-muted-foreground">{preset.value}</code>,
            action: { type: "value", value: preset.value }
          })
        );
      } else if (key.type === "number") {
        (NUMBER_PRESETS[key.key] ?? []).forEach((preset) =>
          list.push({
            id: `v-${preset.value}`,
            group,
            label: preset.label,
            meta: <code className="text-[11px] text-muted-foreground">{preset.value}</code>,
            action: { type: "value", value: preset.value }
          })
        );
      }
      if (key.suggest) {
        (suggestQuery.data ?? []).forEach((item, index) =>
          list.push({
            id: `s-${index}-${item.value}`,
            group: suggestQuery.isPlaceholderData ? `${group}（更新中）` : group,
            label: <HighlightText text={item.label} terms={ctx.partial ? [ctx.partial] : []} />,
            hint: item.hint ? <HighlightText text={item.hint} terms={ctx.partial ? [ctx.partial] : []} /> : undefined,
            meta: <span className="tabular-nums text-[11px] text-muted-foreground">{item.count} 条</span>,
            action: { type: "value", value: item.value }
          })
        );
      }
      return list;
    }

    if (ctx.mode === "word" && ctx.text) {
      matchSearchKeys(catalog, ctx.text).forEach((key) =>
        list.push({
          id: `k-${key.key}`,
          group: "条件",
          icon: <ListFilter />,
          label: (
            <span>
              {key.label}
              <span className="ml-1.5 font-mono text-[11px] text-muted-foreground">{keyCompletionText(key, ctx.text)}:</span>
            </span>
          ),
          hint: key.hint,
          action: { type: "key", key, typed: ctx.text }
        })
      );
      const lower = ctx.text.toLowerCase();
      recent
        .filter((entry) => entry.query.toLowerCase().includes(lower) && entry.query !== value.trim())
        .slice(0, 4)
        .forEach((entry, index) => list.push(recentOption(entry, index)));
      return list;
    }

    // 光标停在空白处：可以接着加条件
    catalog.forEach((key) =>
      list.push({
        id: `k-${key.key}`,
        group: "添加条件",
        icon: <ListFilter />,
        label: (
          <span>
            {key.label}
            <span className="ml-1.5 font-mono text-[11px] text-muted-foreground">{keyCompletionText(key, "")}:</span>
          </span>
        ),
        hint: key.hint,
        action: { type: "key", key, typed: "" }
      })
    );
    return list;
  }, [value, ctx, catalog, recent, saved, suggestQuery.data, suggestQuery.isPlaceholderData, kind, removeRecent, saveSearch, unsave]);

  const applyOption = (option: Option) => {
    const action = option.action;
    if (action.type === "run") {
      runQuery(action.query);
      return;
    }
    if (action.type === "key") {
      const next = replaceRange(value, ctx.from, ctx.to, `${keyCompletionText(action.key, action.typed)}:`, false);
      write(next.value, next.cursor);
      return;
    }
    const next = replaceRange(value, ctx.from, ctx.to, formatSearchValue(action.value), true);
    write(next.value, next.cursor, false);
  };

  // 写条件的值时默认选中第一项（回车即写入）；其余时候回车就是搜索这句
  const defaultActive = ctx.mode === "value" && options.length > 0 ? 0 : -1;
  const current = active >= 0 && active < options.length ? active : defaultActive;

  const move = (delta: 1 | -1) => {
    if (!options.length) return;
    const base = current < 0 ? (delta > 0 ? -1 : options.length) : current;
    setActive((base + delta + options.length) % options.length);
  };

  const groups = useMemo(() => {
    const out: { name: string; items: { option: Option; index: number }[] }[] = [];
    options.forEach((option, index) => {
      const last = out[out.length - 1];
      if (last && last.name === option.group) last.items.push({ option, index });
      else out.push({ name: option.group, items: [{ option, index }] });
    });
    return out;
  }, [options]);

  const syncCursor = () => setCursor(searchRef.current?.selectionStart ?? value.length);
  const showPanel = open && (options.length > 0 || help || (!value.trim() && catalog.length > 0));

  return (
    <div className="relative min-w-0 flex-1">
      <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <input
        ref={searchRef}
        value={value}
        role="combobox"
        aria-expanded={showPanel}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={current >= 0 && showPanel ? `${listId}-${current}` : undefined}
        aria-label={`搜索${noun}`}
        spellCheck={false}
        autoComplete="off"
        onChange={(event) => {
          void setState({ q: event.target.value });
          setCursor(event.target.selectionStart ?? event.target.value.length);
          setActive(-1);
          setOpen(true);
        }}
        onFocus={() => {
          syncCursor();
          setOpen(true);
        }}
        onBlur={() => {
          setOpen(false);
          setHelp(false);
        }}
        onClick={syncCursor}
        onKeyUp={(event) => {
          // 左右移动光标后，补全跟着光标所在的词走
          if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) syncCursor();
        }}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "ArrowDown") {
            event.preventDefault();
            setOpen(true);
            move(1);
          } else if (event.key === "ArrowUp") {
            event.preventDefault();
            move(-1);
          } else if (event.key === "Enter") {
            event.preventDefault();
            if (showPanel && current >= 0) applyOption(options[current]);
            else {
              setOpen(false);
              onCommit(value);
            }
          } else if (event.key === "Tab" && showPanel && options.length > 0 && (current >= 0 || ctx.mode !== "blank")) {
            event.preventDefault();
            applyOption(options[Math.max(current, 0)]);
          } else if (event.key === "Escape") {
            event.stopPropagation();
            if (showPanel) setOpen(false);
            else if (value) void setState({ q: "" });
            else event.currentTarget.blur();
          }
        }}
        placeholder={`搜索 #编号、标题、${person}、内容，或写条件 状态:待受理`}
        className="h-8 w-full rounded-lg bg-muted/60 pl-8 pr-8 text-sm outline-none transition-colors placeholder:text-muted-foreground focus-visible:bg-background focus-visible:ring-2 focus-visible:ring-ring/40"
      />
      {value ? (
        <button
          type="button"
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => write("", 0)}
          aria-label="清空搜索"
          className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground transition-colors hover:text-foreground"
        >
          <X className="size-3.5" />
        </button>
      ) : (
        <Kbd className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2">/</Kbd>
      )}

      {showPanel ? (
        <div
          // 面板里点什么都不让输入框失焦：失焦即收起面板
          onMouseDown={(event) => event.preventDefault()}
          className="absolute left-0 top-full z-50 mt-1.5 w-[max(100%,24rem)] max-w-[min(32rem,calc(100vw-2rem))] overflow-hidden rounded-xl border bg-popover text-popover-foreground shadow-lg"
        >
          {help ? (
            <SyntaxHelp
              catalog={catalog}
              onPick={(example) => {
                const next = appendSearchToken(value, example);
                write(next, next.length);
                setHelp(false);
              }}
            />
          ) : (
            <div id={listId} role="listbox" aria-label="搜索建议" className="max-h-[min(60vh,26rem)] overflow-y-auto p-1">
              {groups.map((group) => (
                <Fragment key={group.name}>
                  <div className="flex items-center justify-between px-2 pb-1 pt-2 text-[11px] font-medium text-muted-foreground">
                    {group.name}
                    {group.name === "最近搜索" && !value.trim() ? (
                      <button type="button" className="hover:text-foreground" onClick={() => clearRecent(kind)}>
                        清空
                      </button>
                    ) : null}
                  </div>
                  {group.items.map(({ option, index }) => (
                    <div
                      key={option.id}
                      id={`${listId}-${index}`}
                      role="option"
                      aria-selected={index === current}
                      onMouseEnter={() => setActive(index)}
                      onClick={() => applyOption(option)}
                      className={cn(
                        "group/opt flex min-h-8 cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-sm [&_svg]:size-3.5 [&_svg]:shrink-0",
                        index === current ? "bg-accent text-accent-foreground" : "text-foreground"
                      )}
                    >
                      {option.icon ? <span className="text-muted-foreground">{option.icon}</span> : null}
                      <span className="flex min-w-0 flex-1 flex-col">
                        <span className="truncate">{option.label}</span>
                        {option.hint ? <span className="truncate text-xs text-muted-foreground">{option.hint}</span> : null}
                      </span>
                      {option.meta}
                      {option.actions ? (
                        <span
                          className="flex shrink-0 items-center opacity-0 transition-opacity group-hover/opt:opacity-100 group-aria-selected/opt:opacity-100"
                          onClick={(event) => event.stopPropagation()}
                        >
                          {option.actions}
                        </span>
                      ) : null}
                    </div>
                  ))}
                </Fragment>
              ))}
              {ctx.mode === "value" && ctx.key.suggest && suggestQuery.isLoading ? (
                <p className="px-2 py-2 text-xs text-muted-foreground">正在取常用的{ctx.key.label}…</p>
              ) : null}
              {ctx.mode === "value" && options.length === 0 && !suggestQuery.isLoading ? (
                <p className="px-2 py-2 text-xs text-muted-foreground">{ctx.key.hint}</p>
              ) : null}
            </div>
          )}
          <div className="flex items-center gap-3 border-t bg-muted/30 px-3 py-1.5 text-[11px] text-muted-foreground">
            <span className="inline-flex items-center gap-1">
              <Kbd className="h-4 min-w-4 text-[9px]">↑↓</Kbd>选择
            </span>
            <span className="inline-flex items-center gap-1">
              <Kbd className="h-4 min-w-4 text-[9px]">
                <CornerDownLeft className="size-2.5" />
              </Kbd>
              {current >= 0 ? "写入" : "搜索"}
            </span>
            <span className="inline-flex items-center gap-1">
              <Kbd className="h-4 min-w-4 text-[9px]">Esc</Kbd>收起
            </span>
            <button
              type="button"
              onClick={() => setHelp((prev) => !prev)}
              className={cn("ml-auto inline-flex items-center gap-1 hover:text-foreground", help && "text-foreground")}
            >
              <BookOpen className="size-3" />
              {help ? "返回建议" : "搜索语法"}
            </button>
          </div>
        </div>
      ) : null}
    </div>
  );
}

function noneHint(key: string) {
  switch (key) {
    case "assignee":
      return "还没有受理人";
    case "app":
      return "平台内部";
    case "category":
      return "未分类";
    case "group":
      return "不在任何处理组";
    case "tag":
      return "没有标签";
    case "rating":
      return "还没评价";
    default:
      return undefined;
  }
}

function RowAction({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={label}
          onClick={onClick}
          className="flex size-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
        >
          {children}
        </button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

/** 语法说明：每个条件的写法与例子，点例子追加到搜索框 */
function SyntaxHelp({ catalog, onPick }: { catalog: TicketSearchKey[]; onPick: (example: string) => void }) {
  return (
    <div className="max-h-[min(60vh,26rem)] overflow-y-auto p-3 text-xs">
      <div className="mb-3 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 text-muted-foreground">
        <code className="text-foreground">闪退 登录</code>
        <span>空格分开的词都要命中</span>
        <code className="text-foreground">&quot;无法登录&quot;</code>
        <span>引号里是一个整体</span>
        <code className="text-foreground">-广告</code>
        <span>排除；条件前加 - 同样是排除</span>
        <code className="text-foreground">#476</code>
        <span>按编号找单，已结的也找得到</span>
        <code className="text-foreground">状态:待受理,处理中</code>
        <span>逗号分开的值任一命中</span>
      </div>
      <div className="space-y-1">
        {catalog.map((key) => (
          <div key={key.key} className="flex items-start gap-2 rounded-md px-1.5 py-1 hover:bg-muted/60">
            <span className="w-14 shrink-0 font-medium text-foreground">{key.label}</span>
            <span className="min-w-0 flex-1 text-muted-foreground">
              {key.hint}
              <span className="ml-1 font-mono text-[10px] opacity-70">{[key.key, ...key.aliases.filter((alias) => alias !== key.label)].join(" / ")}</span>
            </span>
            <button
              type="button"
              onClick={() => onPick(key.example)}
              className="shrink-0 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-foreground transition-colors hover:bg-primary/10 hover:text-primary"
            >
              {key.example}
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}

// ─────────────── 搜索解读 ───────────────

/**
 * 搜索框下面的一行：后端认出了哪些条件、哪里写得不对、状态是不是由搜索决定的。
 * 条件胶囊上的 × 按原文把那一段从搜索框里删掉；星标把整句收藏起来。
 */
export function DeskSearchSummary({
  q,
  appid,
  info,
  setState
}: {
  q: string;
  /** 当前选中的应用：分类 ID 换名字时取该应用 + 平台级的分类 */
  appid: number | null;
  info?: TicketSearchInfo;
  setState: SetDeskState;
}) {
  const { kind } = useDesk();
  const catalog = useTicketSearchSyntax();
  const { apps } = useDeskApps();
  const categories = useTicketCategoriesQuery(appid ?? 0);
  const saved = useDeskSearchStore((s) => s.saved[kind]) ?? EMPTY_SAVED;
  const saveSearch = useDeskSearchStore((s) => s.save);
  const unsave = useDeskSearchStore((s) => s.unsave);
  const trimmed = q.trim();
  const isSaved = saved.some((item) => item.query === trimmed);

  // in: 不进 filters（它改的是关键词的范围），这里从原文里找出来单独显示
  const fieldTokens = useMemo(
    () => tokenizeSearch(q).filter((token) => token.key && findSearchKey(catalog, token.key)?.key === "in"),
    [q, catalog]
  );
  const inKey = catalog.find((key) => key.key === "in");

  if (!trimmed || !info) return null;
  const filters = dedupeByRaw(info.filters);
  const warnings = info.warnings ?? [];
  if (filters.length === 0 && fieldTokens.length === 0 && warnings.length === 0 && !info.exactLookup) return null;

  const label = (filter: TicketSearchFilter) => {
    // 应用、分类写的是 ID 时换成名字（补全写入的就是 ID）
    if ((filter.key === "app" || filter.key === "category") && filter.values?.length) {
      const names = filter.values.map((value) => {
        if (!/^\d+$/.test(value)) return value;
        const id = Number(value);
        if (filter.key === "app") return apps.find((app) => app.appid === id)?.appName ?? (id === 0 ? "平台内部" : value);
        return categories.data?.find((item) => item.id === id)?.name ?? value;
      });
      const extra = [filter.none ? "无" : null].filter(Boolean) as string[];
      const name = filter.key === "app" ? "应用" : "分类";
      return `${filter.negate ? "排除 " : ""}${name}：${[...names, ...extra].join("、")}`;
    }
    return filter.label;
  };
  const remove = (raw: string) => void setState({ q: removeSearchToken(q, raw) });

  return (
    <div className="flex flex-col gap-1.5 border-b px-3 py-2">
      <div className="flex flex-wrap items-center gap-1.5">
        {info.exactLookup ? (
          <span className="inline-flex h-6 items-center gap-1 rounded-full bg-primary/10 px-2.5 text-xs text-primary">
            <Hash className="size-3" />
            按编号查找，不限状态
          </span>
        ) : null}
        {filters.map((filter) => (
          <Chip key={filter.raw} negate={filter.negate} onRemove={() => remove(filter.raw)}>
            {label(filter)}
          </Chip>
        ))}
        {fieldTokens.map((token) => (
          <Chip key={token.raw} onRemove={() => remove(token.raw)}>
            只搜：
            {inKey
              ? (token.raw.split(/[:：]/)[1] ?? "")
                  .split(/[,，、]/)
                  .map((value) => inKey.options?.find((o) => o.value === value || o.label === value || o.aliases?.includes(value))?.label ?? value)
                  .join("、")
              : token.raw}
          </Chip>
        ))}
        {info.statusFromQuery && !info.exactLookup ? (
          <span className="text-[11px] text-muted-foreground">状态以搜索条件为准</span>
        ) : null}
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={() => (isSaved ? unsave(kind, trimmed) : saveSearch(kind, trimmed))}
              aria-label={isSaved ? "取消收藏这句搜索" : "收藏这句搜索"}
              className="ml-auto flex size-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              <Star className={cn("size-3.5", isSaved && "fill-amber-400 text-amber-500")} />
            </button>
          </TooltipTrigger>
          <TooltipContent>{isSaved ? "取消收藏" : "收藏这句搜索，空搜索框里一点即用"}</TooltipContent>
        </Tooltip>
      </div>
      {warnings.length > 0 ? (
        <p className="flex items-start gap-1.5 text-xs text-amber-600 dark:text-amber-400">
          <AlertTriangle className="mt-0.5 size-3 shrink-0" />
          <span>{warnings.join("；")}，这几项没有生效</span>
        </p>
      ) : null}
    </div>
  );
}

/** is: 里混写几类值时后端拆成几条、共用一段原文：胶囊按原文合成一个 */
function dedupeByRaw(filters: TicketSearchFilter[]) {
  const seen = new Map<string, TicketSearchFilter>();
  for (const filter of filters) {
    const prev = seen.get(filter.raw);
    if (!prev) seen.set(filter.raw, filter);
    else seen.set(filter.raw, { ...prev, label: `${prev.label}；${filter.label.replace(/^排除 /, "")}` });
  }
  return [...seen.values()];
}

function Chip({ children, negate, onRemove }: { children: ReactNode; negate?: boolean; onRemove: () => void }) {
  return (
    <span
      className={cn(
        "inline-flex h-6 max-w-full items-center gap-1 rounded-full pl-2.5 pr-1 text-xs",
        negate ? "bg-destructive/10 text-destructive" : "bg-muted text-foreground"
      )}
    >
      <span className="truncate">{children}</span>
      <button
        type="button"
        onClick={onRemove}
        aria-label="去掉这个条件"
        className="flex size-4 shrink-0 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
      >
        <X className="size-3" />
      </button>
    </span>
  );
}

// ─────────────── 高亮 ───────────────

/** 把文字里的搜索词标出来（列表行的标题、提单人、摘要） */
export function HighlightText({ text, terms }: { text: string; terms: string[] }) {
  if (!terms.length || !text) return <>{text}</>;
  return (
    <>
      {splitHighlight(text, terms).map((part, index) =>
        part.match ? (
          <mark key={index} className="rounded-[3px] bg-amber-200/70 px-px text-inherit dark:bg-amber-400/30">
            {part.text}
          </mark>
        ) : (
          <Fragment key={index}>{part.text}</Fragment>
        )
      )}
    </>
  );
}
