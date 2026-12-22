"use client";

import { Segmented } from "@/components/traffic/traffic-kit";
import { useOrg } from "@/lib/org-context";
import { SectionPage } from "../section-kit";
import { InvitationsPanel } from "./invitations-panel";
import { EMPTY_FILTERS, useMemberParams } from "./member-params";
import { MembersPanel } from "./members-panel";

export function MembersView() {
  return (
    <SectionPage title="成员">
      <Content />
    </SectionPage>
  );
}

function Content() {
  const { can } = useOrg();
  const [params, setParams] = useMemberParams();
  // 邀请记录与成员列表同一个读权限；两边的筛选不通用，切换时清掉
  const tabs = (
    <Segmented
      ariaLabel="成员与邀请"
      value={params.tab}
      onChange={(tab) => setParams({ ...EMPTY_FILTERS, member: null, tab })}
      options={[
        { value: "members", label: "成员" },
        { value: "invitations", label: "邀请" },
      ]}
    />
  );
  const showTabs = can("org:member:read") || can("org:member:invite");
  return params.tab === "invitations" ? (
    <InvitationsPanel tabs={tabs} params={params} setParams={setParams} />
  ) : (
    <MembersPanel tabs={showTabs ? tabs : null} params={params} setParams={setParams} />
  );
}
