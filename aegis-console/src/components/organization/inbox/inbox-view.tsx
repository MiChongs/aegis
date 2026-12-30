"use client";

import Link from "next/link";
import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import { Building2, ChevronRight, MailPlus, Stamp } from "lucide-react";

import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useOrgSummaryQuery } from "@/lib/org-hooks";
import { SectionPage } from "../section-kit";
import { MyApprovals } from "./my-approvals";
import { MyInvitations } from "./my-invitations";

const PARAMS = {
  tab: parseAsStringLiteral(["approvals", "invitations"] as const).withDefault("approvals"),
  /** 审批：pending / submitted / handled；邀请：received / sent。不认识的值按各自第一项 */
  box: parseAsString.withDefault(""),
  status: parseAsString.withDefault(""),
  page: parseAsInteger.withDefault(1),
};
function useInboxParams() {
  return useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
}
export type InboxParams = ReturnType<typeof useInboxParams>[0];
export type SetInboxParams = ReturnType<typeof useInboxParams>[1];

export function InboxView() {
  return <SectionPage title="我的待办"><Content /></SectionPage>;
}

function Content() {
  const [params, setParams] = useInboxParams();
  const { data: summary } = useOrgSummaryQuery();
  const tabs = [
    { key: "approvals", title: "审批", icon: Stamp, count: summary?.myPendingApprovals ?? 0 },
    { key: "invitations", title: "邀请", icon: MailPlus, count: summary?.myPendingInvitations ?? 0 },
  ] as const;
  return (
    <div className="page-stack">
      <header className="grid gap-2">
        <nav aria-label="上级页面" className="flex items-center gap-1 text-xs text-muted-foreground">
          <Link href="/organization" className="inline-flex items-center gap-1 rounded outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50">
            <Building2 className="size-3.5" />
            组织
          </Link>
          <ChevronRight className="size-3" />
          <span aria-current="page" className="text-foreground">我的待办</span>
        </nav>
        <h1 className="text-lg font-semibold tracking-tight">我的待办</h1>
      </header>
      <Tabs value={params.tab} onValueChange={(tab) => setParams({ tab: tab as InboxParams["tab"], box: null, status: null, page: null })}>
        <div className="border-b">
          <TabsList variant="line" className="h-10 justify-start gap-1 p-0">
            {tabs.map((t) => (
              <TabsTrigger key={t.key} value={t.key} className="h-10 flex-none px-3 group-data-[orientation=horizontal]/tabs:after:bottom-0">
                <t.icon className="size-4" />
                {t.title}
                {t.count > 0 ? (
                  <span className="grid min-w-4 place-items-center rounded-full bg-red-500 px-1 text-[10px] leading-4 font-semibold text-white tabular-nums">{t.count}</span>
                ) : null}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
      </Tabs>
      {params.tab === "approvals"
        ? <MyApprovals params={params} setParams={setParams} />
        : <MyInvitations params={params} setParams={setParams} />}
    </div>
  );
}
