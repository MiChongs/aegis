import { parseAsBoolean, parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";

// 成员页的地址栏状态。概览与岗位、角色页按这些参数名跳过来，改名会让深链失效。

export const MEMBER_LIMITS = [20, 50, 100];

const PARAMS = {
  tab: parseAsStringLiteral(["members", "invitations"] as const).withDefault("members"),
  q: parseAsString.withDefault(""),
  orgRole: parseAsString.withDefault(""),
  roleId: parseAsString.withDefault(""),
  positionId: parseAsString.withDefault(""),
  status: parseAsString.withDefault(""),
  deptId: parseAsString.withDefault(""),
  /** 部门筛选是否含子部门 */
  sub: parseAsBoolean.withDefault(true),
  unassigned: parseAsBoolean.withDefault(false),
  sort: parseAsString.withDefault(""),
  page: parseAsInteger.withDefault(1),
  limit: parseAsInteger.withDefault(20),
  /** 打开的成员详情 */
  member: parseAsInteger,
};

export const EMPTY_FILTERS = {
  q: null, orgRole: null, roleId: null, positionId: null, status: null, deptId: null, sub: null, unassigned: null, page: null,
};

export function useMemberParams() {
  return useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
}

export type MemberParams = ReturnType<typeof useMemberParams>[0];
export type SetMemberParams = ReturnType<typeof useMemberParams>[1];
