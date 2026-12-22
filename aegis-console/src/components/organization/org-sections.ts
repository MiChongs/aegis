import {
  Activity, AppWindow, BadgeCheck, Handshake, LayoutDashboard, Network, Settings2, ShieldCheck, Stamp, UsersRound, type LucideIcon,
} from "lucide-react";

/** 组织详情的分区目录：导航、切换组织时保留分区、越权拦截都读它。key 就是子路由名 */
export type OrgSection = { key: string; title: string; icon: LucideIcon; permission?: string };

export const ORG_SECTIONS: OrgSection[] = [
  { key: "overview", title: "概览", icon: LayoutDashboard },
  { key: "structure", title: "架构", icon: Network, permission: "org:dept:read" },
  { key: "members", title: "成员", icon: UsersRound, permission: "org:member:read" },
  { key: "positions", title: "岗位", icon: BadgeCheck, permission: "org:position:read" },
  { key: "roles", title: "角色", icon: ShieldCheck, permission: "org:role:read" },
  { key: "approvals", title: "审批", icon: Stamp, permission: "org:approval:read" },
  { key: "apps", title: "应用", icon: AppWindow, permission: "org:app:read" },
  { key: "collab", title: "协作组", icon: Handshake, permission: "org:collab:read" },
  { key: "activity", title: "日志", icon: Activity, permission: "org:activity:read" },
  { key: "settings", title: "设置", icon: Settings2 },
];

export const orgHref = (orgId: string, section = "overview") => `/organization/${orgId}/${section}`;

/** 旧书签 `/organization?org=ID&tab=x` 的页签 → 现在的地址 */
const LEGACY_TABS: Record<string, string> = {
  chart: "structure?view=chart",
  resources: "apps",
  data: "settings?section=data",
  invitations: "members?tab=invitations",
};
export function legacyOrgHref(orgId: string, tab: string | null) {
  const target = tab ? (LEGACY_TABS[tab] ?? tab) : "overview";
  const known = ORG_SECTIONS.some((s) => s.key === target.split("?")[0]);
  return orgHref(encodeURIComponent(orgId), known ? target : "overview");
}
