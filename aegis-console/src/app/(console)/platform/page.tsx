"use client";

import { Suspense } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { ClipboardList, FolderSearch, Gauge, History, LayoutDashboard, LayoutGrid, MessageSquareWarning, Settings2 } from "lucide-react";
import { GovernanceActionsPanel } from "@/components/governance/governance-actions-panel";
import { GovernanceAppealsDesk } from "@/components/governance/governance-appeals-desk";
import { GovernanceAppsPanel } from "@/components/governance/governance-apps-panel";
import { GovernanceCasesPanel } from "@/components/governance/governance-cases-panel";
import { GovernanceDashboardPanel } from "@/components/governance/governance-dashboard";
import { GovernanceNoticesPanel } from "@/components/governance/governance-notices-panel";
import { GovernanceRecordsPanel } from "@/components/governance/governance-records-panel";
import { GovernanceSettingsPanel } from "@/components/governance/governance-settings-panel";
import { SectionHeading } from "@/components/ui/section-heading";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { RequirePermission, usePermissionChecker } from "@/lib/permissions";
import { useGovernanceCatalogQuery, useGovernanceDashboardQuery } from "@/lib/platform-governance-hooks";

/**
 * 平台治理台（全局作用域：这里没有顶部应用选择器，一次面对全站所有应用）。
 *
 * 与 /apps 的分工是「谁说了算」：/apps 是应用自治的配置，这里是平台强制的结论，应用管理员改不动。
 * 单个应用的全部治理记录在 /platform/apps/{appKey} 工作台，一件案件的卷宗在 /platform/cases/{id}。
 *
 * 页签同步到 URL（侧边栏三级子项与站内信链接都是 /platform?tab=xxx）：
 * overview 总览 / apps 应用 / cases 案件 / appeals 申诉（&appeal=ID 直接打开）/ notices 整改 /
 * records 记分与计划 / actions 治理流水 / settings 策略。
 */
const TABS = ["overview", "apps", "cases", "appeals", "notices", "records", "actions", "settings"] as const;
type Tab = (typeof TABS)[number];

export default function PlatformGovernancePage() {
  // useSearchParams 必须包在 Suspense 内，否则 next build 报错、整页退化为客户端渲染
  return (
    <Suspense>
      <RequirePermission permission="platform:app:read">
        <PlatformGovernanceContent />
      </RequirePermission>
    </Suspense>
  );
}

function PlatformGovernanceContent() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const raw = searchParams.get("tab");
  const tab: Tab = TABS.includes(raw as Tab) ? (raw as Tab) : "overview";
  const appealId = Number(searchParams.get("appeal")) || null;

  const check = usePermissionChecker();
  const canGovern = check("platform:app:govern");
  const canDanger = check("platform:app:danger");
  const catalog = useGovernanceCatalogQuery().data;
  const dashboard = useGovernanceDashboardQuery().data;
  const appealsOpen = (dashboard?.appeals.pending ?? 0) + (dashboard?.appeals.reviewing ?? 0);
  const noticesWaiting = dashboard?.notices.submitted ?? 0;

  const go = (next: Tab, extra?: Record<string, string>) => {
    const params = new URLSearchParams({ tab: next, ...extra });
    router.replace(`/platform?${params.toString()}`, { scroll: false });
  };

  return (
    <div className="page-stack">
      <SectionHeading eyebrow="平台治理" title="治理台" />

      <Tabs value={tab} onValueChange={(value) => go(value as Tab)}>
        <TabsList className="h-auto flex-wrap">
          <TabsTrigger value="overview">
            <LayoutDashboard className="size-3.5" />
            总览
          </TabsTrigger>
          <TabsTrigger value="apps">
            <LayoutGrid className="size-3.5" />
            应用
          </TabsTrigger>
          <TabsTrigger value="cases">
            <FolderSearch className="size-3.5" />
            案件
            <Count value={(dashboard?.cases.open ?? 0) + (dashboard?.cases.rectifying ?? 0) + (dashboard?.cases.enforced ?? 0)} />
          </TabsTrigger>
          <TabsTrigger value="appeals">
            <MessageSquareWarning className="size-3.5" />
            申诉
            <Count value={appealsOpen} tone="warn" />
          </TabsTrigger>
          <TabsTrigger value="notices">
            <ClipboardList className="size-3.5" />
            整改
            <Count value={noticesWaiting} tone="warn" />
          </TabsTrigger>
          <TabsTrigger value="records">
            <Gauge className="size-3.5" />
            记分与计划
          </TabsTrigger>
          <TabsTrigger value="actions">
            <History className="size-3.5" />
            治理流水
          </TabsTrigger>
          <TabsTrigger value="settings">
            <Settings2 className="size-3.5" />
            策略
          </TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="pt-4">
          <GovernanceDashboardPanel />
        </TabsContent>
        <TabsContent value="apps" className="pt-4">
          <GovernanceAppsPanel
            key={`${searchParams.get("state") ?? ""}-${searchParams.get("focus") ?? ""}`}
            catalog={catalog}
            canGovern={canGovern}
            canDanger={canDanger}
            initialState={searchParams.get("state") ?? undefined}
            initialFocus={searchParams.get("focus") ?? undefined}
          />
        </TabsContent>
        <TabsContent value="cases" className="pt-4">
          <GovernanceCasesPanel canGovern={canGovern} />
        </TabsContent>
        <TabsContent value="appeals" className="pt-4">
          <GovernanceAppealsDesk selectedId={appealId} onSelect={(id) => go("appeals", id ? { appeal: String(id) } : undefined)} />
        </TabsContent>
        <TabsContent value="notices" className="pt-4">
          <GovernanceNoticesPanel canGovern={canGovern} />
        </TabsContent>
        <TabsContent value="records" className="pt-4">
          <GovernanceRecordsPanel canGovern={canGovern} />
        </TabsContent>
        <TabsContent value="actions" className="pt-4">
          <GovernanceActionsPanel />
        </TabsContent>
        <TabsContent value="settings" className="pt-4">
          <GovernanceSettingsPanel canEdit={canDanger} />
        </TabsContent>
      </Tabs>
    </div>
  );
}

function Count({ value, tone }: { value: number; tone?: "warn" }) {
  if (!value) return null;
  return (
    <span
      className={
        tone === "warn"
          ? "ml-0.5 rounded-full bg-amber-500/15 px-1.5 text-[10px] leading-4 font-semibold text-amber-700 tabular-nums dark:text-amber-300"
          : "ml-0.5 rounded-full bg-muted px-1.5 text-[10px] leading-4 font-semibold text-muted-foreground tabular-nums"
      }
    >
      {value}
    </span>
  );
}
