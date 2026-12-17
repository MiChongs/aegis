"use client";

import { Suspense } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import {
  Activity, Boxes, Brain, ClipboardCheck, Globe2, Layers, ListChecks, MapPinned, Network, Scale, ScrollText, Server, UserCog, Workflow,
} from "lucide-react";

import { SectionHeading } from "@/components/ui/section-heading";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AppScopeSelect } from "@/components/risk/kit/app-scope";
import { RiskOverview } from "@/components/risk/overview";
import { RiskScenes } from "@/components/risk/scenes";
import { RiskFeatures } from "@/components/risk/features";
import { RiskLists } from "@/components/risk/lists";
import { RiskGeo } from "@/components/risk/geo/geo-tab";
import { RiskPatterns } from "@/components/risk/patterns";
import { RiskModels } from "@/components/risk/models";
import { RiskDecisions } from "@/components/risk/decisions";
import { RiskCases } from "@/components/risk/cases";
import { RiskGraphExplorer } from "@/components/risk/graph-explorer";
import { RiskSystem } from "@/components/risk/system";
import { RiskAccounts } from "@/components/risk/ops/risk-accounts";
import { BanAppeals } from "@/components/risk/appeals/ban-appeals";
import { PlatformBans } from "@/components/risk/appeals/platform-bans";
import { EmptyState } from "@/components/ui/data-state";
import { usePermissionChecker } from "@/lib/permissions";

/**
 * 风控平台（docs/risk-platform.md）。数据与配置都在独立服务 risk-admin 里，经主服务转发。
 *
 * 页签与应用作用域同步到 `?tab=&app=`，侧边栏三级项与深链都依赖它；每个页签只在激活时挂载。
 * 场景的完整配置（管线、规则、决策流、策略、模拟、发布）在 /risk-control/scenes/[key]。
 */
const TABS = [
  { value: "overview", label: "总览", icon: Activity, scoped: true, permission: "system:risk:read" },
  { value: "scenes", label: "场景", icon: Workflow, scoped: false, permission: "system:risk:read" },
  { value: "features", label: "特征", icon: Layers, scoped: false, permission: "system:risk:read" },
  { value: "lists", label: "名单", icon: ListChecks, scoped: true, permission: "system:risk:read" },
  { value: "geo", label: "地理", icon: MapPinned, scoped: true, permission: "system:risk:read" },
  { value: "patterns", label: "行为模式", icon: Boxes, scoped: false, permission: "system:risk:read" },
  { value: "models", label: "模型", icon: Brain, scoped: false, permission: "system:risk:read" },
  { value: "decisions", label: "决策流水", icon: ScrollText, scoped: true, permission: "system:risk:read" },
  { value: "cases", label: "复核", icon: ClipboardCheck, scoped: true, permission: "system:risk:read" },
  { value: "accounts", label: "账号处置", icon: UserCog, scoped: true, permission: "system:risk_ops:read" },
  { value: "appeals", label: "封禁申诉", icon: Scale, scoped: true, permission: ["app:user:appeal:read", "system:platform_ban:read"] },
  { value: "platform-bans", label: "全站封禁", icon: Globe2, scoped: false, permission: "system:platform_ban:read" },
  { value: "graph", label: "关系图谱", icon: Network, scoped: true, permission: "system:risk:read" },
  { value: "system", label: "系统", icon: Server, scoped: false, permission: "system:risk:read" },
] as const;

type TabValue = (typeof TABS)[number]["value"];

function RiskControlInner() {
  const params = useSearchParams();
  const router = useRouter();
  const can = usePermissionChecker();
  const visible = TABS.filter((t) => can(typeof t.permission === "string" ? t.permission : [...t.permission]));
  const shown = new Set<string>(visible.map((t) => t.value));
  const raw = params.get("tab");
  const tab: TabValue | undefined = raw && shown.has(raw) ? (raw as TabValue) : visible[0]?.value;
  const appRaw = Number(params.get("app"));
  const app = Number.isFinite(appRaw) && appRaw > 0 ? appRaw : undefined;
  const scoped = TABS.find((t) => t.value === tab)?.scoped;

  const go = (next: { tab?: string; app?: number | null }) => {
    const q = new URLSearchParams(params.toString());
    if (next.tab) q.set("tab", next.tab);
    if (next.app !== undefined) {
      if (next.app) q.set("app", String(next.app));
      else q.delete("app");
    }
    router.replace(`/risk-control?${q.toString()}`, { scroll: false });
  };

  if (!tab) {
    return (
      <div className="page-stack">
        <SectionHeading eyebrow="安全" title="风控平台" />
        <EmptyState title="缺少「风控平台：查看」权限" />
      </div>
    );
  }

  return (
    <div className="page-stack">
      <SectionHeading
        eyebrow="安全"
        title="风控平台"
        action={scoped ? <AppScopeSelect value={app} onChange={(v) => go({ app: v ?? null })} /> : undefined}
      />
      <Tabs value={tab} onValueChange={(v) => go({ tab: v })} className="gap-4">
        <TabsList className="w-full justify-start overflow-x-auto sm:w-fit">
          {visible.map((t) => (
            <TabsTrigger key={t.value} value={t.value} className="gap-1.5">
              <t.icon className="size-4" />
              {t.label}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview">{tab === "overview" && <RiskOverview app={app} onNavigate={(t) => go({ tab: t })} />}</TabsContent>
        <TabsContent value="scenes">{tab === "scenes" && <RiskScenes />}</TabsContent>
        <TabsContent value="features">{tab === "features" && <RiskFeatures />}</TabsContent>
        <TabsContent value="lists">{tab === "lists" && <RiskLists app={app} />}</TabsContent>
        <TabsContent value="geo">{tab === "geo" && <RiskGeo app={app} />}</TabsContent>
        <TabsContent value="patterns">{tab === "patterns" && <RiskPatterns />}</TabsContent>
        <TabsContent value="models">{tab === "models" && <RiskModels />}</TabsContent>
        <TabsContent value="decisions">{tab === "decisions" && <RiskDecisions app={app} />}</TabsContent>
        <TabsContent value="cases">{tab === "cases" && <RiskCases app={app} />}</TabsContent>
        <TabsContent value="accounts">{tab === "accounts" && <RiskAccounts app={app} />}</TabsContent>
        <TabsContent value="appeals">{tab === "appeals" && <BanAppeals app={app} />}</TabsContent>
        <TabsContent value="platform-bans">{tab === "platform-bans" && <PlatformBans />}</TabsContent>
        <TabsContent value="graph">{tab === "graph" && <RiskGraphExplorer app={app} />}</TabsContent>
        <TabsContent value="system">{tab === "system" && <RiskSystem />}</TabsContent>
      </Tabs>
    </div>
  );
}

export default function RiskControlPage() {
  return (
    <Suspense>
      <RiskControlInner />
    </Suspense>
  );
}
