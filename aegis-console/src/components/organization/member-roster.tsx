"use client";

import { useState, type ReactNode } from "react";
import Link from "next/link";
import { ChevronRight, Users } from "lucide-react";

import type { OrgMember } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgMembersQuery } from "@/lib/org-hooks";
import { EmptyState } from "./org-kit";
import { Loadable, LoadError, Pager, Panel, PersonLine, SearchInput, placeholders } from "./section-kit";

const PLACEHOLDER: OrgMember[] = placeholders(5, (i) => ({
  id: `p-${i}`, orgId: "", adminId: -i - 1, account: "account-name", displayName: "成员姓名", email: "", avatar: "", orgRole: "member",
  departments: [], roles: [], employeeNo: "", title: "", status: "active", joinedAt: "",
}));

/** 按岗位或内置角色列出成员，点人跳到成员页并打开详情 */
export function MemberRoster({ filter, empty, trailing }: {
  filter: { positionId?: string; orgRole?: string };
  empty: string;
  trailing?: (member: OrgMember) => ReactNode;
}) {
  const { orgId } = useOrg();
  const [keyword, setKeyword] = useState("");
  const [page, setPage] = useState(1);
  const query = useOrgMembersQuery(orgId, { ...filter, keyword: keyword || undefined, page, limit: 20 });
  if (query.error && !query.data) return <LoadError error={query.error} onRetry={() => query.refetch()} />;
  const items = query.isLoading ? PLACEHOLDER : query.data?.items ?? [];
  return (
    <div className="grid gap-3">
      <SearchInput
        className="sm:w-full" placeholder="姓名、账号、工号" value={keyword}
        onChange={(next) => { setKeyword(next); setPage(1); }}
      />
      {items.length === 0 ? <Panel><EmptyState icon={Users} title={empty} /></Panel> : (
        <Loadable loading={query.isLoading}>
          <Panel>
            <ul className="divide-y">
              {items.map((m) => (
                <li key={m.adminId}>
                  <Link
                    href={`/organization/${orgId}/members?member=${m.adminId}`}
                    className="flex items-center gap-3 px-4 py-2.5 outline-none hover:bg-accent focus-visible:bg-accent"
                  >
                    <PersonLine name={m.displayName || m.account} account={m.account} avatar={m.avatar} />
                    <span className="ml-auto truncate text-xs text-muted-foreground">
                      {trailing ? trailing(m) : m.primaryDept?.name || m.title}
                    </span>
                    <ChevronRight className="size-4 shrink-0 text-muted-foreground" />
                  </Link>
                </li>
              ))}
            </ul>
          </Panel>
        </Loadable>
      )}
      <Pager page={query.data} onPage={setPage} />
    </div>
  );
}
