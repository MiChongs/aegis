"use client";

import { Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import type { QueryClient } from "@tanstack/react-query";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { CircleAlert, CircleCheck, Hourglass, RotateCcw, Search, TriangleAlert, X } from "lucide-react";

import { AutoSkeleton } from "@/components/ui/auto-skeleton";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { pageWindow } from "@/components/users/app-users/pagination";
import type { OrgBatchResult, OrgMember, OrgMetadata, OrgOption, OrgPage } from "@/lib/api/organization";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { useOrg } from "@/lib/org-context";
import { useOrgMetadataQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { EmptyState, PersonAvatar } from "./org-kit";

// 成员、岗位、角色、审批、应用、协作组、日志与收件箱共用的小件。

/** 分区页外壳：地址栏状态要 nuqs 适配器，useSearchParams 要 Suspense 边界 */
export function SectionPage({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Suspense fallback={null}>
      <WidgetBoundary title={`${title}加载失败`}>
        <NuqsAdapter>{children}</NuqsAdapter>
      </WidgetBoundary>
    </Suspense>
  );
}

// ── 元数据 ──

type OptionKey = {
  [K in keyof OrgMetadata]: OrgMetadata[K] extends OrgOption[] ? K : never;
}[keyof OrgMetadata];

const NO_OPTIONS: OrgOption[] = [];

export function useOrgMeta() {
  const { data } = useOrgMetadataQuery();
  const options = (key: OptionKey) => data?.[key] ?? NO_OPTIONS;
  return {
    meta: data,
    options,
    label: (key: OptionKey, value: string) => options(key).find((o) => o.value === value)?.label ?? value,
    roleName: (key: string) => data?.builtinRoles.find((r) => r.key === key)?.name ?? key,
  };
}

/** 当前管理员可以指派的内置角色：所有者只能靠转让产生，组织内的人不能指派比自己高的 */
export function useAssignableRoles() {
  const { access } = useOrg();
  const { meta } = useOrgMeta();
  const roles = (meta?.builtinRoles ?? []).filter((r) => r.key !== "owner");
  if (access.isSuperAdmin || access.isPlatformAdmin) return roles;
  const mine = meta?.builtinRoles.find((r) => r.key === access.orgRole)?.level ?? 0;
  return roles.filter((r) => r.level <= mine);
}

/** 对某个成员能不能做某个动作：全组织持有，或他所在的某个部门落在自己的范围里 */
export function useMemberGate() {
  const { access, canWide, canInDept, writable } = useOrg();
  const reach = (member: OrgMember, permission: string) =>
    writable && (canWide(permission) || member.departments.some((d) => canInDept(permission, d.id)));
  const isSelf = (member: OrgMember) => member.adminId === access.adminId;
  return {
    reach,
    isSelf,
    /** 角色、状态与移除：所有者与自己都不能动 */
    manage: (member: OrgMember, permission: string) =>
      member.orgRole !== "owner" && member.status !== "left" && !isSelf(member) && reach(member, permission),
  };
}

// ── 工具条 ──

export function Toolbar({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("flex flex-wrap items-center gap-2", className)}>{children}</div>;
}

/** 输入停 300ms 后提交；地址栏从别处改了值时跟着变。拼音组字期间不提交 */
export function SearchInput({ value, onChange, placeholder = "搜索", className }: {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  className?: string;
}) {
  const [draft, setDraft] = useState(value);
  const [seen, setSeen] = useState(value);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  if (value !== seen) {
    setSeen(value);
    if (value !== draft.trim()) setDraft(value);
  }
  useEffect(() => () => {
    if (timer.current) clearTimeout(timer.current);
  }, []);
  const commit = (next: string, delay: number) => {
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => onChange(next.trim()), delay);
  };
  return (
    <div className={cn("relative w-full sm:w-60", className)}>
      <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <Input
        value={draft}
        placeholder={placeholder}
        aria-label={placeholder}
        className="h-8 bg-card pr-8 pl-8 text-xs md:text-xs"
        onChange={(e) => {
          setDraft(e.target.value);
          if (!(e.nativeEvent as InputEvent).isComposing) commit(e.target.value, 300);
        }}
        onCompositionEnd={(e) => commit(e.currentTarget.value, 300)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.nativeEvent.isComposing) commit(draft, 0);
        }}
      />
      {draft ? (
        <button
          type="button"
          aria-label="清空搜索"
          onClick={() => {
            setDraft("");
            commit("", 0);
          }}
          className="absolute top-1/2 right-2 grid size-5 -translate-y-1/2 place-items-center rounded-md text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          <X className="size-3.5" />
        </button>
      ) : null}
    </div>
  );
}

const ALL = "__all__";

/** 筛选下拉：空串 = 全部 */
export function FilterSelect({ value, onChange, options, all, label, className }: {
  value: string;
  onChange: (value: string) => void;
  options: OrgOption[];
  /** 「全部」一项的文字 */
  all: string;
  label: string;
  className?: string;
}) {
  return (
    <Select value={value || ALL} onValueChange={(next) => onChange(next === ALL ? "" : next)}>
      <SelectTrigger size="sm" aria-label={label} className={cn("w-auto min-w-28 bg-card text-xs", value && "border-foreground/40", className)}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL}>{all}</SelectItem>
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function ClearFilters({ show, onClear }: { show: boolean; onClear: () => void }) {
  if (!show) return null;
  return (
    <Button size="sm" variant="ghost" className="text-xs text-muted-foreground" onClick={onClear}>
      <X />
      清除筛选
    </Button>
  );
}

const PAGE_SIZES = [20, 50, 100];

export function Pager({ page, onPage, onLimit }: {
  page?: Pick<OrgPage<unknown>, "page" | "limit" | "total" | "totalPages">;
  onPage: (page: number) => void;
  onLimit?: (limit: number) => void;
}) {
  if (!page || page.total === 0) return null;
  const pages = Math.max(page.totalPages, 1);
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 text-xs text-muted-foreground">
      <div className="flex items-center gap-3">
        <span className="tabular-nums">共 {page.total}</span>
        {onLimit && page.total > PAGE_SIZES[0]! ? (
          <Select value={String(page.limit)} onValueChange={(value) => onLimit(Number(value))}>
            <SelectTrigger size="sm" className="bg-card text-xs data-[size=sm]:h-7" aria-label="每页条数">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {PAGE_SIZES.map((size) => (
                <SelectItem key={size} value={String(size)}>{size} 条/页</SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
      </div>
      {pages > 1 ? (
        <nav className="flex items-center gap-1" aria-label="分页">
          <Button size="xs" variant="ghost" disabled={page.page <= 1} onClick={() => onPage(page.page - 1)}>上一页</Button>
          {pageWindow(page.page, pages).map((value, index) =>
            value === "gap" ? (
              <span key={`gap-${index}`} className="w-4 text-center">…</span>
            ) : (
              <Button
                key={value}
                size="xs"
                variant={value === page.page ? "default" : "ghost"}
                aria-current={value === page.page ? "page" : undefined}
                className="min-w-6 tabular-nums"
                onClick={() => onPage(value)}
              >
                {value}
              </Button>
            ),
          )}
          <Button size="xs" variant="ghost" disabled={page.page >= pages} onClick={() => onPage(page.page + 1)}>下一页</Button>
        </nav>
      ) : null}
    </div>
  );
}

// ── 状态 ──

export function Panel({ children, className }: { children: ReactNode; className?: string }) {
  return <section className={cn("min-w-0 overflow-hidden rounded-2xl border bg-card", className)}>{children}</section>;
}

export function LoadError({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  return (
    <Panel>
      <EmptyState
        icon={TriangleAlert}
        title={error instanceof Error && error.message ? error.message : "加载失败"}
        action={onRetry ? (
          <Button size="sm" variant="outline" onClick={onRetry}>
            <RotateCcw />
            重试
          </Button>
        ) : undefined}
      />
    </Panel>
  );
}

/** 加载期间把占位数据画出来量骨架，加载完直接渲染，不留包装层 */
export function Loadable({ loading, children }: { loading: boolean; children: ReactNode }) {
  return loading ? <AutoSkeleton loading>{children}</AutoSkeleton> : children;
}

export function placeholders<T>(count: number, make: (index: number) => T): T[] {
  return Array.from({ length: count }, (_, index) => make(index));
}

export function TimeText({ value, className }: { value?: string | null; className?: string }) {
  if (!value) return <span className={cn("text-muted-foreground", className)}>—</span>;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <time dateTime={value} className={cn("whitespace-nowrap tabular-nums", className)}>{formatRelative(value)}</time>
      </TooltipTrigger>
      <TooltipContent>{formatDateTime(value)}</TooltipContent>
    </Tooltip>
  );
}

// ── 表单 ──

export function Field({ label, htmlFor, children, aside, className }: {
  label: string;
  htmlFor?: string;
  children: ReactNode;
  aside?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("grid min-w-0 gap-1.5", className)}>
      <div className="flex min-h-5 items-center justify-between gap-2">
        <Label htmlFor={htmlFor} className="text-xs text-muted-foreground">{label}</Label>
        {aside}
      </div>
      {children}
    </div>
  );
}

export function RoleSelect({ value, onChange, id, disabled }: {
  value: string;
  onChange: (role: string) => void;
  id?: string;
  disabled?: boolean;
}) {
  const roles = useAssignableRoles();
  const { roleName } = useOrgMeta();
  // 当前值可能不在可指派范围里（例如比自己高的角色），仍要显示出来
  const options = roles.some((r) => r.key === value) || !value ? roles : [{ key: value, name: roleName(value) }, ...roles];
  return (
    <Select value={value} onValueChange={onChange} disabled={disabled}>
      <SelectTrigger id={id} className="w-full" aria-label="组织角色">
        <SelectValue placeholder="选择角色" />
      </SelectTrigger>
      <SelectContent>
        {options.map((r) => (
          <SelectItem key={r.key} value={r.key}>{r.name}</SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

// ── 人 ──

export function PersonLine({ name, account, avatar, size = "sm", children }: {
  name: string;
  account?: string;
  avatar?: string;
  size?: "sm" | "md";
  children?: ReactNode;
}) {
  return (
    <span className="flex min-w-0 items-center gap-2.5">
      <PersonAvatar name={name || account || "?"} avatar={avatar} size={size} />
      <span className="grid min-w-0 text-left">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-sm font-medium">{name || account}</span>
          {children}
        </span>
        {account && account !== name ? <span className="truncate text-xs text-muted-foreground">{account}</span> : null}
      </span>
    </span>
  );
}

export type PersonInfo = { name: string; account: string; avatar: string };

/**
 * 从查询缓存里收集人名。批量接口只回 ID，而这些人刚在选择器或列表里显示过，
 * 名字已经在缓存中；要在写操作之前取，写完缓存会重取。
 */
export function collectPeople(client: QueryClient, orgId: string): Map<number, PersonInfo> {
  const people = new Map<number, PersonInfo>();
  const add = (m: OrgMember) => people.set(m.adminId, { name: m.displayName || m.account, account: m.account, avatar: m.avatar });
  for (const [, data] of client.getQueriesData<OrgMember[]>({ queryKey: ["org", orgId, "assignable"] })) data?.forEach(add);
  for (const [, data] of client.getQueriesData<OrgPage<OrgMember>>({ queryKey: ["org", orgId, "members"] })) data?.items?.forEach(add);
  return people;
}

// ── 批量结果 ──

export type BatchOutcome = { title: string; result: OrgBatchResult; people: Map<number, PersonInfo> };

export function BatchResultDialog({ outcome, onClose }: { outcome: BatchOutcome | null; onClose: () => void }) {
  return (
    <Dialog open={Boolean(outcome)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg" aria-describedby={undefined}>
        {outcome ? (
          <>
            <DialogHeader>
              <DialogTitle>{outcome.title}</DialogTitle>
            </DialogHeader>
            <div className="grid grid-cols-3 gap-2">
              <ResultCount label="成功" value={outcome.result.succeeded.length} className="text-emerald-600 dark:text-emerald-400" />
              <ResultCount label="待审批" value={outcome.result.pending.length} className="text-sky-600 dark:text-sky-400" />
              <ResultCount label="失败" value={outcome.result.failed.length} className="text-red-600 dark:text-red-400" />
            </div>
            <ul className="max-h-80 divide-y overflow-y-auto rounded-xl border">
              {/* 失败的排最前，它们才需要处理 */}
              {outcome.result.failed.map((f) => (
                <ResultRow key={`f-${f.adminId}`} id={f.adminId} people={outcome.people} tone="failed" message={f.message} />
              ))}
              {outcome.result.pending.map((id) => <ResultRow key={`p-${id}`} id={id} people={outcome.people} tone="pending" />)}
              {outcome.result.succeeded.map((id) => <ResultRow key={`s-${id}`} id={id} people={outcome.people} tone="done" />)}
            </ul>
            <DialogFooter>
              <Button onClick={onClose}>完成</Button>
            </DialogFooter>
          </>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function ResultCount({ label, value, className }: { label: string; value: number; className: string }) {
  return (
    <div className="rounded-xl border bg-card px-3 py-2">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className={cn("text-xl font-semibold tabular-nums", value > 0 ? className : "text-muted-foreground")}>{value}</div>
    </div>
  );
}

const RESULT_TONE = {
  done: { icon: CircleCheck, label: "成功", className: "text-emerald-600 dark:text-emerald-400" },
  pending: { icon: Hourglass, label: "待审批", className: "text-sky-600 dark:text-sky-400" },
  failed: { icon: CircleAlert, label: "失败", className: "text-red-600 dark:text-red-400" },
};

function ResultRow({ id, people, tone, message }: {
  id: number;
  people: Map<number, PersonInfo>;
  tone: keyof typeof RESULT_TONE;
  message?: string;
}) {
  const person = people.get(id);
  const { icon: Icon, label, className } = RESULT_TONE[tone];
  return (
    <li className="flex items-center gap-3 px-3 py-2">
      <PersonLine name={person?.name ?? `#${id}`} account={person?.account} avatar={person?.avatar} />
      <span className={cn("ml-auto flex min-w-0 items-center gap-1.5 text-xs", className)}>
        <Icon className="size-3.5 shrink-0" />
        <span className="break-words">{message || label}</span>
      </span>
    </li>
  );
}
