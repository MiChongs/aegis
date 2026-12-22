"use client";

import { parseAsInteger, parseAsString, useQueryStates } from "nuqs";
import { Activity } from "lucide-react";

import { CommerceRangePicker } from "@/components/commerce/commerce-range-picker";
import type { OrgActivityLog } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgActivityQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { EmptyState, MemberPicker } from "../org-kit";
import { ClearFilters, FilterSelect, Loadable, LoadError, Pager, Panel, SearchInput, SectionPage, Toolbar, placeholders, useOrgMeta } from "../section-kit";
import { ActivityTimeline } from "./activity-timeline";

const PARAMS = {
  q: parseAsString.withDefault(""),
  action: parseAsString.withDefault(""),
  actor: parseAsInteger,
  from: parseAsString.withDefault(""),
  to: parseAsString.withDefault(""),
  page: parseAsInteger.withDefault(1),
  limit: parseAsInteger.withDefault(20),
};

const PLACEHOLDER: OrgActivityLog[] = placeholders(6, (i) => ({
  id: `p-${i}`, orgId: "", actorId: 1, actorName: "操作人", action: "member.add", summary: "一条操作日志的说明文字", createdAt: "2026-01-01T00:00:00Z",
}));

export function ActivityView() {
  return <SectionPage title="日志"><Content /></SectionPage>;
}

function Content() {
  const { orgId, can } = useOrg();
  const { options } = useOrgMeta();
  const [params, setParams] = useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
  const query = useOrgActivityQuery(orgId, {
    keyword: params.q || undefined, action: params.action || undefined, actorId: params.actor ?? undefined,
    from: params.from || undefined, to: params.to || undefined, page: Math.max(params.page, 1), limit: params.limit,
  });
  const items = query.isLoading ? PLACEHOLDER : query.data?.items ?? [];
  const filtered = Boolean(params.q || params.action || params.actor || params.from || params.to);

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        <SearchInput value={params.q} onChange={(q) => setParams({ q, page: null })} placeholder="搜索日志" className="sm:w-52" />
        <FilterSelect label="动作" all="全部动作" value={params.action} options={options("activityActions")} onChange={(action) => setParams({ action, page: null })} />
        {can("org:member:read") ? (
          <div className="w-full sm:w-52">
            <MemberPicker value={params.actor ? [params.actor] : []} onChange={([actor]) => setParams({ actor: actor ?? null, page: null })} placeholder="全部操作人" />
          </div>
        ) : null}
        <CommerceRangePicker
          value={{ start: params.from || undefined, end: params.to || undefined }}
          onChange={({ start, end }) => setParams({ from: start ?? null, to: end ?? null, page: null })}
        />
        <ClearFilters show={filtered} onClear={() => setParams({ q: null, action: null, actor: null, from: null, to: null, page: null })} />
      </Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : items.length === 0 ? <Panel><EmptyState icon={Activity} title="暂无日志" /></Panel>
          : (
            <Loadable loading={query.isLoading}>
              <Panel className={cn("transition-opacity", query.isPlaceholderData && "opacity-60")}><ActivityTimeline items={items} /></Panel>
            </Loadable>
          )}
      <Pager page={query.data} onPage={(page) => setParams({ page })} onLimit={(limit) => setParams({ limit, page: null })} />
    </div>
  );
}
