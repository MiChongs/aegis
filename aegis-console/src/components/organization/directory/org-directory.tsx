"use client";

import { useState } from "react";
import Link from "next/link";
import { Archive, Building2, Inbox, LayoutGrid, ListTree, Pause, Play, Plus, Table2, UserRound, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { Organization, OrgStatus } from "@/lib/api/organization";
import { useOrganizationsQuery, useOrganizationTreeQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { useOrgListAccess } from "../lifecycle/org-access";
import { OrgActionHost, type OrgAction } from "../lifecycle/org-dialogs";
import { flattenOrgs } from "../lifecycle/org-picker";
import { EmptyState } from "../org-kit-base";
import { ClearFilters, FilterSelect, Loadable, LoadError, Pager, Panel, placeholders, SearchInput, Toolbar, useOrgMeta } from "../section-kit";
import { CreateOrgDialog } from "./create-org-dialog";
import { DirectoryCards } from "./directory-cards";
import { DIRECTORY_VIEWS, filterOrgTree, placeholderOrg, useDirectoryParams } from "./directory-params";
import { DirectorySummary } from "./directory-summary";
import { DirectoryTable } from "./directory-table";
import { DirectoryTree } from "./directory-tree";

const VIEW_META = {
  cards: { icon: LayoutGrid, label: "卡片" },
  table: { icon: Table2, label: "表格" },
  tree: { icon: ListTree, label: "层级" },
};

const SORTS = [
  { value: "name", label: "名称" },
  { value: "members", label: "成员数" },
  { value: "expires", label: "有效期" },
  { value: "created", label: "创建时间" },
];

const STATUS_FILTERS = [{ value: "expiring", label: "即将到期" }, { value: "expired", label: "已到期" }, { value: "near_quota", label: "配额将满" }];

export function OrgDirectory() {
  const [params, setParams] = useDirectoryParams();
  const { options } = useOrgMeta();
  const { summary, canOn } = useOrgListAccess();
  const [creating, setCreating] = useState(false);
  const [action, setAction] = useState<OrgAction | null>(null);
  const [selected, setSelected] = useState<ReadonlyMap<string, Organization>>(new Map());

  const isTree = params.view === "tree";
  const list = useOrganizationsQuery(
    {
      keyword: params.q || undefined,
      status: params.status || undefined,
      kind: params.kind || undefined,
      onlyMine: params.mine || undefined,
      sort: params.sort || undefined,
      page: params.page,
      limit: params.limit,
    },
    { enabled: !isTree },
  );
  // 不能建顶级组织的人，只有在某个组织里能建下级时才看得到「新建」
  const tree = useOrganizationTreeQuery({ enabled: isTree || summary?.canCreateRoot === false });
  const canCreate = Boolean(
    summary?.canCreateRoot || flattenOrgs(tree.data ?? []).some(({ node }) => canOn(node, "org:suborg:write")),
  );

  const filtered = Boolean(params.q || params.status || params.kind || params.mine);
  const clear = () => void setParams({ q: null, status: null, kind: null, mine: null, page: null });
  const query = isTree ? tree : list;
  const loading = query.isPending;
  const items = loading ? placeholders(8, placeholderOrg) : (list.data?.items ?? []);
  const { tree: shownTree, hits } = filterOrgTree(tree.data ?? [], params, tree.dataUpdatedAt);
  const empty = !loading && (isTree ? hits === 0 : items.length === 0);
  const inbox = (summary?.myPendingApprovals ?? 0) + (summary?.myPendingInvitations ?? 0);
  const inboxTab = summary && summary.myPendingApprovals === 0 && summary.myPendingInvitations > 0 ? "invitations" : "approvals";

  const onSelect = (orgs: Organization[], on: boolean) =>
    setSelected((prev) => {
      const next = new Map(prev);
      for (const org of orgs) {
        if (on) next.set(org.id, org);
        else next.delete(org.id);
      }
      return next;
    });

  return (
    <div className="page-stack">
      <header className="flex flex-wrap items-center gap-2">
        <h1 className="text-lg font-semibold tracking-tight">组织</h1>
        <div className="ml-auto flex items-center gap-2">
          <Button asChild size="sm" variant="outline">
            <Link href={`/organization/inbox?tab=${inboxTab}`}>
              <Inbox />
              我的待办
              {inbox > 0 ? (
                <span className="grid min-w-5 place-items-center rounded-full bg-red-600 px-1.5 text-[11px] leading-5 font-semibold text-white tabular-nums">
                  {inbox > 99 ? "99+" : inbox}
                </span>
              ) : null}
            </Link>
          </Button>
          {canCreate ? (
            <Button size="sm" onClick={() => setCreating(true)}>
              <Plus />
              新建组织
            </Button>
          ) : null}
        </div>
      </header>

      <DirectorySummary summary={summary} params={params} setParams={setParams} />

      <Toolbar>
        <SearchInput value={params.q} onChange={(q) => void setParams({ q: q || null, page: null })} placeholder="搜索名称或代码" />
        <FilterSelect
          label="状态"
          all="全部状态"
          value={params.status}
          options={[...options("orgStatuses").filter((o) => o.value !== "expired"), ...STATUS_FILTERS]}
          onChange={(status) => void setParams({ status: status || null, page: null })}
        />
        <FilterSelect
          label="类型"
          all="全部类型"
          value={params.kind}
          options={options("orgKinds")}
          onChange={(kind) => void setParams({ kind: kind || null, page: null })}
        />
        <Button
          size="sm"
          variant="outline"
          aria-pressed={params.mine}
          className={cn("bg-card text-xs", params.mine && "border-foreground/40")}
          onClick={() => void setParams({ mine: params.mine ? null : true, page: null })}
        >
          <UserRound />
          只看我的
        </Button>
        <ClearFilters show={filtered} onClear={clear} />
        <div className="ml-auto flex items-center gap-2">
          {isTree ? null : (
            <Select value={params.sort || "default"} onValueChange={(v) => void setParams({ sort: v === "default" ? null : v, page: null })}>
              <SelectTrigger size="sm" aria-label="排序" className="bg-card text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="default">按层级</SelectItem>
                {SORTS.map((s) => <SelectItem key={s.value} value={s.value}>{s.label}</SelectItem>)}
              </SelectContent>
            </Select>
          )}
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label="视图"
            className="bg-card"
            value={params.view}
            onValueChange={(view) => {
              if (view) void setParams({ view: view as (typeof DIRECTORY_VIEWS)[number], page: null });
            }}
          >
            {DIRECTORY_VIEWS.map((view) => {
              const { icon: Icon, label } = VIEW_META[view];
              return (
                <ToggleGroupItem key={view} value={view} aria-label={label} title={label}>
                  <Icon />
                </ToggleGroupItem>
              );
            })}
          </ToggleGroup>
        </div>
      </Toolbar>

      {selected.size > 0 && params.view === "table" ? (
        <BulkBar selected={[...selected.values()]} onClear={() => setSelected(new Map())} onAction={setAction} />
      ) : null}

      {query.isError ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : empty ? (
        <Panel>
          <EmptyState
            icon={Building2}
            title={filtered ? "暂无匹配的组织" : "暂无组织"}
            action={filtered ? (
              <Button size="sm" variant="outline" onClick={clear}>清除筛选</Button>
            ) : canCreate ? (
              <Button size="sm" onClick={() => setCreating(true)}>
                <Plus />
                新建组织
              </Button>
            ) : undefined}
          />
        </Panel>
      ) : (
        <>
          <div className={cn("transition-opacity", query.isPlaceholderData && "opacity-60")}>
            <Loadable loading={loading}>
              {params.view === "cards" || (isTree && loading) ? (
                <DirectoryCards items={items} now={list.dataUpdatedAt} canOn={canOn} onAction={setAction} />
              ) : isTree ? (
                <DirectoryTree tree={shownTree} hits={hits} searching={filtered} canOn={canOn} onAction={setAction} />
              ) : (
                <DirectoryTable
                  items={items}
                  now={list.dataUpdatedAt}
                  canOn={canOn}
                  onAction={setAction}
                  sort={params.sort}
                  onSort={(sort) => void setParams({ sort: sort || null, page: null })}
                  selected={selected}
                  onSelect={onSelect}
                />
              )}
            </Loadable>
          </div>
          {isTree ? null : (
            <Pager
              page={list.data}
              onPage={(page) => void setParams({ page })}
              onLimit={(limit) => void setParams({ limit, page: null })}
            />
          )}
        </>
      )}

      {creating ? <CreateOrgDialog onClose={() => setCreating(false)} /> : null}
      <OrgActionHost
        action={action}
        onClose={() => setAction(null)}
        onDone={() => setSelected(new Map())}
      />
    </div>
  );
}

const BULK: { status: OrgStatus; label: string; icon: typeof Play }[] = [
  { status: "active", label: "恢复", icon: Play },
  { status: "suspended", label: "停用", icon: Pause },
  { status: "archived", label: "归档", icon: Archive },
];

function BulkBar({ selected, onClear, onAction }: {
  selected: Organization[];
  onClear: () => void;
  onAction: (action: OrgAction) => void;
}) {
  return (
    <div role="region" aria-label="批量操作" className="sticky top-16 z-20 flex flex-wrap items-center gap-2 rounded-xl border bg-card px-3 py-2 shadow-sm">
      <span className="text-sm font-medium tabular-nums">已选 {selected.length}</span>
      <Button size="icon-sm" variant="ghost" aria-label="取消选择" onClick={onClear}>
        <X />
      </Button>
      <div className="ml-auto flex items-center gap-2">
        {BULK.map(({ status, label, icon: Icon }) => {
          // 已经是目标状态的不再提交
          const orgs = selected.filter((org) => org.status !== status);
          return (
            <Button key={status} size="sm" variant="outline" disabled={orgs.length === 0} onClick={() => onAction({ kind: "status", status, orgs })}>
              <Icon />
              {label}
              <span className="text-muted-foreground tabular-nums">{orgs.length}</span>
            </Button>
          );
        })}
      </div>
    </div>
  );
}
