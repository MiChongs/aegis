import {
  Activity, Boxes, Brain, ClipboardCheck, Globe2, Layers, ListChecks, MapPinned, Network, Power, Scale, ScrollText, Server, UserCog, Workflow,
  type LucideIcon
} from "lucide-react";
import { RISK_PERMISSIONS, type RiskAction, type RiskScopeKind } from "@/lib/risk-permissions";

/** 风控平台的页签。侧边栏三级项、外壳的分组导航与权限过滤都读这一份；首项是默认页签。 */

export type RiskTab =
  | "overview" | "decisions" | "graph"
  | "cases" | "accounts" | "lists" | "appeals" | "platform-bans"
  | "scenes" | "features" | "geo" | "patterns" | "models"
  | "control" | "system";

export interface RiskTabSpec {
  key: RiskTab;
  title: string;
  icon: LucideIcon;
  group: "态势" | "处置" | "策略" | "运行";
  action: RiskAction;
  /** 平台页里可以按应用筛选 */
  filterApp?: boolean;
}

const TABS: RiskTabSpec[] = [
  { key: "overview", title: "总览", icon: Activity, group: "态势", action: "overview.read", filterApp: true },
  { key: "decisions", title: "决策流水", icon: ScrollText, group: "态势", action: "event.read", filterApp: true },
  { key: "graph", title: "关系图谱", icon: Network, group: "态势", action: "event.read", filterApp: true },
  { key: "cases", title: "复核", icon: ClipboardCheck, group: "处置", action: "case.read", filterApp: true },
  { key: "accounts", title: "账号处置", icon: UserCog, group: "处置", action: "account.read", filterApp: true },
  { key: "lists", title: "名单", icon: ListChecks, group: "处置", action: "list.read", filterApp: true },
  { key: "appeals", title: "封禁申诉", icon: Scale, group: "处置", action: "appeal.read", filterApp: true },
  { key: "platform-bans", title: "全站封禁", icon: Globe2, group: "处置", action: "ban.read" },
  { key: "scenes", title: "场景", icon: Workflow, group: "策略", action: "scene.read" },
  { key: "features", title: "特征", icon: Layers, group: "策略", action: "feature.read" },
  { key: "geo", title: "地理", icon: MapPinned, group: "策略", action: "geo.read", filterApp: true },
  { key: "patterns", title: "行为模式", icon: Boxes, group: "策略", action: "pattern.read" },
  { key: "models", title: "模型", icon: Brain, group: "策略", action: "model.read" },
  { key: "control", title: "开关", icon: Power, group: "运行", action: "control.read" },
  { key: "system", title: "系统", icon: Server, group: "运行", action: "status.read" }
];

export function riskTabs(kind: RiskScopeKind): Array<RiskTabSpec & { permission: string }> {
  return TABS.flatMap((tab) => {
    const permission = RISK_PERMISSIONS[tab.action][kind];
    return permission ? [{ ...tab, permission }] : [];
  });
}
