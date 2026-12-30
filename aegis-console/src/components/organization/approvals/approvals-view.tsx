"use client";

import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";

import { Segmented } from "@/components/traffic/traffic-kit";
import { SectionPage } from "../section-kit";
import { ApprovalRecords } from "./approval-records";
import { FlowsPanel } from "./flows-panel";

const PARAMS = {
  tab: parseAsStringLiteral(["records", "flows"] as const).withDefault("records"),
  status: parseAsString.withDefault(""),
  trigger: parseAsString.withDefault(""),
  page: parseAsInteger.withDefault(1),
  limit: parseAsInteger.withDefault(20),
};
export type ApprovalParams = ReturnType<typeof useApprovalParams>[0];
export type SetApprovalParams = ReturnType<typeof useApprovalParams>[1];

function useApprovalParams() {
  return useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
}

export function ApprovalsView() {
  return <SectionPage title="审批"><Content /></SectionPage>;
}

function Content() {
  const [params, setParams] = useApprovalParams();
  const tabs = (
    <Segmented
      ariaLabel="审批"
      value={params.tab}
      onChange={(tab) => setParams({ tab, status: null, trigger: null, page: null })}
      options={[{ value: "records", label: "审批记录" }, { value: "flows", label: "流程配置" }]}
    />
  );
  return params.tab === "flows" ? (
    <FlowsPanel tabs={tabs} onRecords={(trigger) => setParams({ tab: "records", trigger, status: null, page: null })} />
  ) : (
    <ApprovalRecords tabs={tabs} params={params} setParams={setParams} />
  );
}
