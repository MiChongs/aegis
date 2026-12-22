import { parseAsBoolean, parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";

import type { Organization, OrganizationNode } from "@/lib/api/organization";

// 目录页的地址栏状态与树视图用的本地筛选（树一次取齐，不走服务端筛选）。

export const DIRECTORY_VIEWS = ["cards", "table", "tree"] as const;

const PARAMS = {
  view: parseAsStringLiteral(DIRECTORY_VIEWS).withDefault("cards"),
  q: parseAsString.withDefault(""),
  status: parseAsString.withDefault(""),
  kind: parseAsString.withDefault(""),
  mine: parseAsBoolean.withDefault(false),
  sort: parseAsString.withDefault(""),
  page: parseAsInteger.withDefault(1),
  limit: parseAsInteger.withDefault(20),
};

export function useDirectoryParams() {
  return useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
}
export type DirectoryParams = ReturnType<typeof useDirectoryParams>[0];
export type SetDirectoryParams = ReturnType<typeof useDirectoryParams>[1];

export const EXPIRING_DAYS = 30;

export function expiresWithin(org: Pick<Organization, "expiresAt" | "effectiveStatus">, now: number, days = EXPIRING_DAYS) {
  if (!org.expiresAt || org.effectiveStatus === "expired") return false;
  const left = new Date(org.expiresAt).getTime() - now;
  return left > 0 && left <= days * 86_400_000;
}

/** 成员用掉配额的九成，与后端 near_quota 筛选同一口径 */
export const nearQuota = (org: Pick<Organization, "quota" | "stats">) =>
  org.quota.memberLimit > 0 && org.stats.memberCount * 10 >= org.quota.memberLimit * 9;

export function filterOrgTree(
  nodes: OrganizationNode[],
  { q, status, kind, mine }: Pick<DirectoryParams, "q" | "status" | "kind" | "mine">,
  now: number,
): { tree: OrganizationNode[]; hits: number } {
  const text = q.trim().toLowerCase();
  let hits = 0;
  const match = (org: OrganizationNode) =>
    (!text || org.name.toLowerCase().includes(text) || org.code.toLowerCase().includes(text)) &&
    (!status || (status === "near_quota" ? nearQuota(org) : status === "expiring" ? expiresWithin(org, now) : org.effectiveStatus === status)) &&
    (!kind || org.kind === kind) &&
    (!mine || Boolean(org.viewerRole));
  const walk = (list: OrganizationNode[]): OrganizationNode[] =>
    list.flatMap((node) => {
      const children = walk(node.children);
      const hit = match(node);
      if (hit) hits += 1;
      return hit || children.length > 0 ? [{ ...node, children }] : [];
    });
  return { tree: walk(nodes), hits };
}

/** 骨架用的占位组织 */
export function placeholderOrg(index: number): Organization {
  return {
    id: `placeholder-${index}`,
    depth: 0,
    name: "组织名称占位",
    code: "ORG-000000",
    kind: "",
    description: "",
    logoURL: "",
    status: "active",
    effectiveStatus: "active",
    ownerName: "所有者",
    contact: { name: "", email: "", phone: "" },
    industry: "",
    region: "",
    quota: { memberLimit: 100, deptLimit: 0, appLimit: 0 },
    rules: {
      employeeNo: { auto: false, prefix: "", digits: 4 },
      leaderManage: false,
      inviteExpireDays: 7,
      allowSelfLeave: false,
      memberVisibility: "all",
    },
    stats: { memberCount: 24, deptCount: 8, appCount: 2, childCount: 0 },
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
    viewerRole: "member",
  };
}
