"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { FolderLock } from "lucide-react";
import { StorageEmpty } from "@/components/storage/storage-kit";
import { StorageScopeSwitch } from "@/components/storage/storage-scope-switch";
import { LoadingState } from "@/components/ui/data-state";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppScopeStore } from "@/lib/app-scope-store";

/** 应用存储入口：转到最近打开的应用，`?tab=` 原样带过去。 */
function AppStorageEntry() {
  const router = useRouter();
  const params = useSearchParams();
  const appsQuery = useAdminAppsQuery();
  const lastAppKey = useAppScopeStore((state) => state.lastAppKey);
  const app = appsQuery.data?.find((item) => item.appKey === lastAppKey) ?? appsQuery.data?.[0];
  const search = params.toString();

  useEffect(() => {
    if (!app) return;
    router.replace(`/storage/app/${encodeURIComponent(app.appKey)}${search ? `?${search}` : ""}`);
  }, [app, search, router]);

  if (appsQuery.isLoading || app) return <LoadingState title="加载应用存储" />;
  return (
    <div className="page-stack">
      <div className="flex items-center gap-3">
        <h1 className="text-lg font-semibold tracking-tight">应用存储</h1>
        <StorageScopeSwitch kind="app" />
      </div>
      <StorageEmpty icon={FolderLock} title="暂无应用" />
    </div>
  );
}

export default function AppStorageEntryPage() {
  return (
    <Suspense fallback={<LoadingState title="加载应用存储" />}>
      <AppStorageEntry />
    </Suspense>
  );
}
