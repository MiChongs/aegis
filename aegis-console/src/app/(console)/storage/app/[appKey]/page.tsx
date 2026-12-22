"use client";

import { Suspense, useEffect, useMemo } from "react";
import { useParams } from "next/navigation";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { SearchX } from "lucide-react";
import { StorageEmpty } from "@/components/storage/storage-kit";
import { StorageScopeSwitch } from "@/components/storage/storage-scope-switch";
import { StorageShell } from "@/components/storage/storage-shell";
import { LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import type { StorageTarget } from "@/lib/api/storage-center";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppScopeStore } from "@/lib/app-scope-store";

/** 单个应用的存储：自有存储源，以及该应用的文件、规则与用量。 */
function AppStorage() {
  const params = useParams<{ appKey: string }>();
  const appKey = decodeURIComponent(params.appKey);
  const appsQuery = useAdminAppsQuery();
  const app = appsQuery.data?.find((item) => item.appKey === appKey);
  const appId = app?.id;
  const setLastAppKey = useAppScopeStore((state) => state.setLastAppKey);
  const target = useMemo<StorageTarget | null>(() => (appId ? { kind: "app", appId, appKey } : null), [appId, appKey]);

  useEffect(() => {
    if (appId) setLastAppKey(appKey);
  }, [appId, appKey, setLastAppKey]);

  if (appsQuery.isLoading) return <LoadingState title="加载应用存储" />;
  if (!app || !target) {
    return (
      <div className="page-stack">
        <div className="flex items-center gap-3">
          <h1 className="text-lg font-semibold tracking-tight">应用存储</h1>
          <StorageScopeSwitch kind="app" />
        </div>
        <StorageEmpty icon={SearchX} title="应用不存在，或没有访问权限" />
      </div>
    );
  }
  // 换应用时整体重挂载：选中的文件、筛选与表单草稿都属于上一个应用
  return <StorageShell key={app.id} target={target} app={app} />;
}

export default function AppStoragePage() {
  return (
    <Suspense fallback={<LoadingState title="加载应用存储" />}>
      <WidgetBoundary title="应用存储加载失败">
        <NuqsAdapter>
          <AppStorage />
        </NuqsAdapter>
      </WidgetBoundary>
    </Suspense>
  );
}
