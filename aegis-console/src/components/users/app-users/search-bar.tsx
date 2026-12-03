"use client";

import * as React from "react";
import { Command as CommandPrimitive } from "cmdk";
import {
  AtSign,
  BadgeCheck,
  Clock3,
  CornerDownLeft,
  Crown,
  Fingerprint,
  Globe2,
  Hash,
  Loader2,
  MapPin,
  Phone,
  ScanLine,
  Search,
  Ticket,
  UserRound,
  X,
  type LucideIcon
} from "lucide-react";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { NumberChip } from "@/components/apps/user-number/number-shared";
import { useAdminAppUserSearchQuery } from "@/lib/admin-hooks";
import type { AdminUserSearchHit, AdminUserSearchKind, AdminUserSearchMatch } from "@/lib/api/apps";
import type { AdminAppUserItem } from "@/lib/api/types";
import { useUserSearchHistoryStore, type UserSearchHistoryEntry } from "@/lib/app-user-search-history-store";
import { cn } from "@/lib/utils";
import { displayName, formatCount, initials, vipState, type UserQueryState } from "./shared";

/**
 * 用户搜索框。
 *
 * 敲字即出联想（`/users/search`）：后端识别输入形态、检索候选人、按「哪个字段命中得多准」重排，
 * 每一行都说清这个人是因为哪个字段被找到的，命中的片段高亮。账号、号码、对外 ID 完全相同的人
 * 单独置顶，回车直接打开。
 *
 * 回车或选「检索方式」才把条件应用到列表：边打字边重查整张表既浪费，也让人看不清自己筛了什么。
 * 空输入时列出本应用的最近搜索。
 */

type ScopeKey = "keyword" | "account" | "nickname" | "email" | "phone" | "inviteCode" | "registerIp" | "markcode" | "customId" | "region";

const SCOPE_META: Record<ScopeKey, { label: string; icon: LucideIcon }> = {
  keyword: { label: "全部字段", icon: Search },
  account: { label: "账号", icon: UserRound },
  nickname: { label: "昵称", icon: UserRound },
  email: { label: "邮箱", icon: AtSign },
  phone: { label: "手机", icon: Phone },
  inviteCode: { label: "邀请码", icon: Ticket },
  registerIp: { label: "注册 IP", icon: Globe2 },
  markcode: { label: "标识码", icon: ScanLine },
  customId: { label: "自定义 ID", icon: Fingerprint },
  region: { label: "注册属地", icon: MapPin }
};

/** 每种输入形态给哪些检索方式，第一项是回车的默认动作 */
const SCOPES_BY_KIND: Record<AdminUserSearchKind, ScopeKey[]> = {
  publicId: ["keyword"],
  userId: ["keyword"],
  number: ["keyword", "phone"],
  email: ["email", "keyword"],
  phone: ["phone", "keyword"],
  ip: ["registerIp", "keyword"],
  text: ["keyword", "account", "nickname", "inviteCode", "markcode", "customId", "region"]
};

const KIND_LABEL: Record<AdminUserSearchKind, string> = {
  publicId: "对外 ID",
  userId: "用户 ID",
  number: "号码",
  email: "邮箱",
  phone: "手机",
  ip: "IP",
  text: ""
};

const FIELD_ICON: Record<string, LucideIcon> = {
  number: Hash,
  publicId: Hash,
  id: Hash,
  account: UserRound,
  nickname: UserRound,
  email: AtSign,
  phone: Phone,
  inviteCode: Ticket,
  registerIp: Globe2,
  markcode: ScanLine,
  pinyin: UserRound
};

/**
 * 与后端 `ClassifyAdminUserSearch` 同一套规则，只用来在联想返回之前先给出检索方式，
 * 避免检索方式在每次返回时跳动；排序与命中判定以后端为准。
 */
export function classifyInput(raw: string): AdminUserSearchKind {
  const value = raw.trim();
  if (!value) return "text";
  if (value.startsWith("#")) {
    const digits = value.slice(1).trim();
    if (/^\d+$/.test(digits) && Number(digits) > 0) {
      return digits.length === 16 && !digits.startsWith("0") ? "publicId" : "userId";
    }
    return "text";
  }
  if (/^\d+$/.test(value)) {
    if (value.length === 16 && !value.startsWith("0")) return "publicId";
    if (value.length <= 12) return "number";
    return "phone";
  }
  if (/^\+\d+$/.test(value)) return "phone";
  if (value.includes("@")) return "email";
  if (/^(\d{1,3}\.){1,3}\d{0,3}$/.test(value)) return "ip";
  if ((value.match(/:/g) ?? []).length >= 2 && /^[0-9a-fA-F:]+$/.test(value)) return "ip";
  return "text";
}

function scopeLabel(scope: ScopeKey, kind: AdminUserSearchKind) {
  if (scope !== "keyword") return `只搜${SCOPE_META[scope].label}`;
  if (kind === "publicId") return "按对外 ID 查找";
  if (kind === "userId") return "按用户 ID 查找";
  if (kind === "number") return "按号码与全部字段";
  return "全部字段";
}

function scopeIcon(scope: ScopeKey, kind: AdminUserSearchKind) {
  if (scope === "keyword" && (kind === "publicId" || kind === "userId" || kind === "number")) return Hash;
  return SCOPE_META[scope].icon;
}

function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = React.useState(value);
  React.useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(timer);
  }, [value, delayMs]);
  return debounced;
}

/** 在原文里标出命中片段。数字字段的原文可能带分隔符（138-0013-8000），找不到连续片段时整段不标。 */
export function Highlight({ value, query, className }: { value: string; query: string; className?: string }) {
  const needle = query.trim().replace(/^#\s*/, "").toLowerCase();
  const index = needle ? value.toLowerCase().indexOf(needle) : -1;
  if (index < 0) return <span className={className}>{value}</span>;
  return (
    <span className={className}>
      {value.slice(0, index)}
      <mark className="rounded-[3px] bg-amber-200/70 px-px text-foreground dark:bg-amber-400/30">
        {value.slice(index, index + needle.length)}
      </mark>
      {value.slice(index + needle.length)}
    </span>
  );
}

function MatchLine({ match, query }: { match: AdminUserSearchMatch; query: string }) {
  const Icon = FIELD_ICON[match.field] ?? Search;
  return (
    <span className="flex min-w-0 items-center gap-1 text-[11px] text-muted-foreground">
      <Icon className="size-3 shrink-0" />
      <span className="shrink-0">{match.label}</span>
      {match.field === "pinyin" ? (
        <span className="truncate">{match.value}</span>
      ) : (
        <Highlight value={match.value} query={query} className="truncate font-mono text-foreground/80" />
      )}
    </span>
  );
}

function HitRow({ hit, query, exact }: { hit: AdminUserSearchHit; query: string; exact?: boolean }) {
  const user = hit.user;
  const vip = vipState(user);
  const enabled = user.enabled !== false;
  const primary = hit.matches[0];
  return (
    <>
      <Avatar className={cn("shrink-0 rounded-full ring-1 ring-border", exact ? "size-10" : "size-8")} preview={false}>
        <AvatarImage src={typeof user.avatar === "string" ? user.avatar : ""} alt="" />
        <AvatarFallback className="text-[10px]">{initials(user.nickname, user.account)}</AvatarFallback>
      </Avatar>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className={cn("truncate font-medium", exact ? "text-sm" : "text-xs")}>{displayName(user)}</span>
          {vip === "active" || vip === "lifetime" ? <Crown className="size-3 shrink-0 text-amber-500" aria-label="会员" /> : null}
          <NumberChip number={user.number} tier={user.numberTier} />
          {!enabled ? (
            <span className="shrink-0 rounded-full bg-red-500/10 px-1.5 text-[10px] leading-4 font-medium text-red-600 dark:text-red-400">受限</span>
          ) : null}
        </div>
        {primary ? <MatchLine match={primary} query={query} /> : null}
      </div>
      {exact ? (
        <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-400">
          <BadgeCheck className="size-3" />
          {primary?.label ?? ""}一致
        </span>
      ) : (
        <span className="shrink-0 font-mono text-[10px] text-muted-foreground/70">#{user.id}</span>
      )}
    </>
  );
}

const ITEM_CLASS =
  "flex cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-2 outline-none data-[selected=true]:bg-accent data-[selected=true]:text-accent-foreground";
const GROUP_CLASS =
  "[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-2 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-muted-foreground";

export function UserSearchBar({
  appKey,
  state,
  onApply,
  onPreviewUser
}: {
  appKey: string | null;
  state: UserQueryState;
  onApply: (next: UserQueryState) => void;
  onPreviewUser: (user: AdminAppUserItem) => void;
}) {
  const inputRef = React.useRef<HTMLInputElement>(null);
  const [input, setInput] = React.useState(state.keyword);
  const [open, setOpen] = React.useState(false);

  const history = useUserSearchHistoryStore((store) => (appKey ? store.byApp[appKey] : undefined));
  const recordHistory = useUserSearchHistoryStore((store) => store.record);
  const removeHistory = useUserSearchHistoryStore((store) => store.remove);
  const clearHistory = useUserSearchHistoryStore((store) => store.clear);

  // 外部改了 keyword（清除胶囊、套用视图、换应用）时输入框跟上
  const appliedKeyword = state.keyword;
  const [syncedKeyword, setSyncedKeyword] = React.useState(appliedKeyword);
  if (syncedKeyword !== appliedKeyword) {
    setSyncedKeyword(appliedKeyword);
    setInput(appliedKeyword);
  }

  const trimmed = input.trim();
  const kind = classifyInput(trimmed);
  const scopes = SCOPES_BY_KIND[kind];

  const debounced = useDebouncedValue(trimmed, 200);
  const searchQuery = useAdminAppUserSearchQuery(open ? appKey : null, debounced, 8);
  const result = searchQuery.data && searchQuery.data.query === debounced ? searchQuery.data : undefined;
  const settling = Boolean(trimmed) && (debounced !== trimmed || (searchQuery.isFetching && !result));
  const hits = result?.items ?? [];
  const exactHits = hits.filter((hit) => hit.score === 3);
  // 只有一位完全一致的人才置顶直达；两位以上说明这个值不唯一（共用邮箱），交给下面的列表
  const exactHit = exactHits.length === 1 ? exactHits[0] : null;
  const otherHits = exactHit ? hits.filter((hit) => hit !== exactHit) : hits;

  // `/` 聚焦搜索：查人是这页最高频的动作
  React.useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) return;
      event.preventDefault();
      inputRef.current?.focus();
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  function close() {
    setOpen(false);
    setInput(appliedKeyword);
  }

  function applyScope(scope: ScopeKey, rawValue: string) {
    const value = rawValue.trim();
    if (!value) return;
    if (appKey) recordHistory(appKey, { query: value, scope });
    // 换检索方式时清掉旧关键字，避免两个条件叠成空集
    onApply({ ...state, keyword: "", [scope]: value, page: 1 });
    setSyncedKeyword(scope === "keyword" ? value : "");
    setInput(scope === "keyword" ? value : "");
    setOpen(false);
    inputRef.current?.blur();
  }

  function openUser(user: AdminAppUserItem) {
    if (appKey && trimmed) recordHistory(appKey, { query: trimmed, scope: "keyword" });
    setOpen(false);
    setInput(appliedKeyword);
    inputRef.current?.blur();
    onPreviewUser(user);
  }

  function clearInput() {
    setInput("");
    if (state.keyword) {
      setSyncedKeyword("");
      onApply({ ...state, keyword: "", page: 1 });
    }
    inputRef.current?.focus();
  }

  const showHistory = open && !trimmed && Boolean(history?.length);
  const showResults = open && Boolean(trimmed);

  return (
    <CommandPrimitive
      shouldFilter={false}
      loop
      className="relative w-full overflow-visible bg-transparent"
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          close();
          inputRef.current?.blur();
        }
      }}
    >
      <div
        className={cn(
          "group/search relative flex h-11 items-center rounded-xl border bg-card shadow-xs transition-[border-color,box-shadow]",
          "focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/30",
          (showHistory || showResults) && "rounded-b-none border-b-transparent focus-within:ring-0"
        )}
      >
        <Search className="pointer-events-none absolute left-3.5 size-4 text-muted-foreground" />
        <CommandPrimitive.Input
          ref={inputRef}
          value={input}
          onValueChange={(value) => {
            setInput(value);
            if (!open) setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onBlur={close}
          placeholder="搜索账号、昵称、号码、邮箱、手机、IP，支持拼音"
          aria-label="搜索用户"
          className="h-full w-full bg-transparent pr-28 pl-10 text-sm outline-none placeholder:text-muted-foreground/80"
        />
        <div className="absolute right-2.5 flex items-center gap-1.5">
          {trimmed && KIND_LABEL[kind] ? (
            <span className="rounded-md bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary">{KIND_LABEL[kind]}</span>
          ) : null}
          {settling ? <Loader2 className="size-3.5 animate-spin text-muted-foreground" aria-label="正在搜索" /> : null}
          {input ? (
            <button
              type="button"
              aria-label="清空搜索"
              className="grid size-6 place-items-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
              // onMouseDown 抢在 blur 之前，否则 blur 先把输入框还原，点击就落空了
              onMouseDown={(event) => {
                event.preventDefault();
                clearInput();
              }}
            >
              <X className="size-3.5" />
            </button>
          ) : (
            <kbd className="pointer-events-none rounded-md border bg-muted px-1.5 font-mono text-[10px] leading-5 text-muted-foreground">/</kbd>
          )}
        </div>
      </div>

      {showHistory || showResults ? (
        <div
          className="absolute inset-x-0 top-full z-50 overflow-hidden rounded-b-xl border border-t-0 bg-popover text-popover-foreground shadow-lg"
          onMouseDown={(event) => event.preventDefault()}
        >
          <div className="mx-3 h-px bg-border" />
          <CommandPrimitive.List className="max-h-[min(460px,60vh)] overflow-y-auto p-1.5">
            {showHistory && history ? (
              <CommandPrimitive.Group heading="最近搜索" className={GROUP_CLASS}>
                {history.map((entry) => (
                  <HistoryRow
                    key={`${entry.scope}-${entry.query}`}
                    entry={entry}
                    onSelect={() => applyScope(entry.scope as ScopeKey, entry.query)}
                    onRemove={() => appKey && removeHistory(appKey, entry.query, entry.scope)}
                  />
                ))}
              </CommandPrimitive.Group>
            ) : null}

            {showResults ? (
              <>
                {exactHit ? (
                  <CommandPrimitive.Group heading="精确匹配" className={GROUP_CLASS}>
                    <CommandPrimitive.Item
                      value={`exact-${exactHit.user.id}`}
                      onSelect={() => openUser(exactHit.user)}
                      className={cn(ITEM_CLASS, "bg-emerald-500/5 py-2.5")}
                    >
                      <HitRow hit={exactHit} query={trimmed} exact />
                    </CommandPrimitive.Item>
                  </CommandPrimitive.Group>
                ) : null}

                <CommandPrimitive.Group heading="在列表中筛选" className={GROUP_CLASS}>
                  {scopes.map((scope) => {
                    const Icon = scopeIcon(scope, kind);
                    return (
                      <CommandPrimitive.Item
                        key={scope}
                        value={`scope-${scope}`}
                        onSelect={() => applyScope(scope, trimmed)}
                        className={cn(ITEM_CLASS, "py-1.5 text-xs")}
                      >
                        <span className="grid size-6 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground">
                          <Icon className="size-3.5" />
                        </span>
                        <span className="shrink-0 text-muted-foreground">{scopeLabel(scope, kind)}</span>
                        <span className="min-w-0 truncate font-medium">{trimmed}</span>
                        {scope === "keyword" && result ? (
                          <span className="ml-auto shrink-0 text-[11px] text-muted-foreground tabular-nums">
                            {formatCount(result.total)} 位
                          </span>
                        ) : (
                          <CornerDownLeft className="ml-auto size-3 shrink-0 text-muted-foreground/0 [[data-selected=true]_&]:text-muted-foreground/60" />
                        )}
                      </CommandPrimitive.Item>
                    );
                  })}
                </CommandPrimitive.Group>

                {otherHits.length ? (
                  <CommandPrimitive.Group heading={exactHit ? "其他用户" : "用户"} className={GROUP_CLASS}>
                    {otherHits.map((hit) => (
                      <CommandPrimitive.Item
                        key={hit.user.id}
                        value={`user-${hit.user.id}`}
                        onSelect={() => openUser(hit.user)}
                        className={ITEM_CLASS}
                      >
                        <HitRow hit={hit} query={trimmed} />
                      </CommandPrimitive.Item>
                    ))}
                  </CommandPrimitive.Group>
                ) : result && !settling && !exactHit ? (
                  <div className="px-3 py-4 text-center text-xs text-muted-foreground">暂无匹配用户</div>
                ) : null}
              </>
            ) : null}
          </CommandPrimitive.List>

          <div className="flex items-center gap-3 border-t bg-muted/30 px-3 py-1.5 text-[10px] text-muted-foreground">
            <span className="flex items-center gap-1">
              <kbd className="rounded border bg-background px-1 font-mono">↑↓</kbd>选择
            </span>
            <span className="flex items-center gap-1">
              <kbd className="rounded border bg-background px-1 font-mono">Enter</kbd>确认
            </span>
            <span className="flex items-center gap-1">
              <kbd className="rounded border bg-background px-1 font-mono">Esc</kbd>关闭
            </span>
            {showHistory && appKey ? (
              <button type="button" className="ml-auto hover:text-foreground" onClick={() => clearHistory(appKey)}>
                清除记录
              </button>
            ) : result ? (
              <span className="ml-auto tabular-nums">{result.tookMs} ms</span>
            ) : null}
          </div>
        </div>
      ) : null}
    </CommandPrimitive>
  );
}

function HistoryRow({
  entry,
  onSelect,
  onRemove
}: {
  entry: UserSearchHistoryEntry;
  onSelect: () => void;
  onRemove: () => void;
}) {
  const scope = (entry.scope in SCOPE_META ? entry.scope : "keyword") as ScopeKey;
  return (
    <CommandPrimitive.Item value={`history-${entry.scope}-${entry.query}`} onSelect={onSelect} className={cn(ITEM_CLASS, "group/history py-1.5 text-xs")}>
      <Clock3 className="size-3.5 shrink-0 text-muted-foreground" />
      <span className="min-w-0 truncate">{entry.query}</span>
      {scope !== "keyword" ? (
        <span className="shrink-0 rounded bg-muted px-1.5 text-[10px] leading-4 text-muted-foreground">{SCOPE_META[scope].label}</span>
      ) : null}
      <button
        type="button"
        aria-label={`删除搜索记录 ${entry.query}`}
        className="ml-auto grid size-5 shrink-0 place-items-center rounded text-muted-foreground opacity-0 group-hover/history:opacity-100 group-data-[selected=true]/history:opacity-100 hover:bg-background hover:text-foreground"
        onMouseDown={(event) => event.preventDefault()}
        onClick={(event) => {
          event.stopPropagation();
          onRemove();
        }}
      >
        <X className="size-3" />
      </button>
    </CommandPrimitive.Item>
  );
}
