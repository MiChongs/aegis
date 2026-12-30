"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { LayoutGrid } from "lucide-react";
import { CardEmpty } from "@/components/risk/kit/surface";
import { RiskScopeSwitch } from "@/components/risk/risk-scope-switch";
import { LoadingState } from "@/components/ui/data-state";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppScopeStore } from "@/lib/app-scope-store";

/** 应用风控入口：转到最近打开的应用，参数原样带过去。 */
function AppRiskEntry() {
  const router = useRouter();
  const search = useSearchParams().toString();
  const appsQuery = useAdminAppsQuery();
  const lastAppKey = useAppScopeStore((state) => state.lastAppKey);
  const app = appsQuery.data?.find((item) => item.appKey === lastAppKey) ?? appsQuery.data?.[0];

  useEffect(() => {
    if (app) router.replace(`/risk-control/app/${encodeURIComponent(app.appKey)}${search ? `?${search}` : ""}`);
  }, [app, search, router]);

  if (appsQuery.isLoading || app) return <LoadingState title="加载应用风控" />;
  return (
    <div className="page-stack">
      <div className="flex items-center gap-3">
        <h1 className="text-lg font-semibold tracking-tight">应用风控</h1>
        <RiskScopeSwitch kind="app" />
      </div>
      <div className="rounded-xl border bg-card">
        <CardEmpty icon={LayoutGrid} title="暂无应用" />
      </div>
    </div>
  );
}

export default function AppRiskEntryPage() {
  return (
    <Suspense fallback={<LoadingState title="加载应用风控" />}>
      <AppRiskEntry />
    </Suspense>
  );
}
