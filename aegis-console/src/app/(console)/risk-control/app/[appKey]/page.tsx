"use client";

import { Suspense, useEffect } from "react";
import { useParams } from "next/navigation";
import { SearchX } from "lucide-react";
import { CardEmpty } from "@/components/risk/kit/surface";
import { RiskScopeSwitch } from "@/components/risk/risk-scope-switch";
import { RiskShell } from "@/components/risk/risk-shell";
import { LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppScopeStore } from "@/lib/app-scope-store";

/** 单个应用的风控：该应用的决策、复核、账号、名单与应用开关。 */
function AppRisk() {
  const params = useParams<{ appKey: string }>();
  const appKey = decodeURIComponent(params.appKey);
  const appsQuery = useAdminAppsQuery();
  const app = appsQuery.data?.find((item) => item.appKey === appKey);
  const found = !!app;
  const setLastAppKey = useAppScopeStore((state) => state.setLastAppKey);

  useEffect(() => {
    if (found) setLastAppKey(appKey);
  }, [found, appKey, setLastAppKey]);

  if (appsQuery.isLoading) return <LoadingState title="加载应用风控" />;
  if (!app) {
    return (
      <div className="page-stack">
        <div className="flex items-center gap-3">
          <h1 className="text-lg font-semibold tracking-tight">应用风控</h1>
          <RiskScopeSwitch kind="app" />
        </div>
        <div className="rounded-xl border bg-card">
          <CardEmpty icon={SearchX} title="应用不存在，或没有访问权限" />
        </div>
      </div>
    );
  }
  // 换应用时整体重挂载：筛选与选中的条目属于上一个应用
  return <RiskShell key={app.id} app={app} />;
}

export default function AppRiskPage() {
  return (
    <Suspense fallback={<LoadingState title="加载应用风控" />}>
      <WidgetBoundary title="应用风控加载失败">
        <AppRisk />
      </WidgetBoundary>
    </Suspense>
  );
}
