"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { LoadingState } from "@/components/ui/data-state";
import { useGlobalPermissionChecker, usePermissionsLoading } from "@/lib/permissions";
import { storageReadCodes } from "@/lib/storage-permissions";
import { LEGACY_STORAGE_TABS } from "@/lib/storage-tabs";

/**
 * 存储中心入口：按权限转到平台存储或应用存储。
 *
 * 书签里的旧地址继续可用：`?app=<appKey>` 转到该应用，`?tab=` 换成现在的键带过去。
 */
function StorageEntry() {
  const router = useRouter();
  const params = useSearchParams();
  const loading = usePermissionsLoading();
  const can = useGlobalPermissionChecker();
  const platform = can(storageReadCodes("platform"));
  const tab = params.get("tab");
  const appKey = params.get("app");

  useEffect(() => {
    if (loading) return;
    // `tab=app` 是旧的「应用存储」页签，它的内容就是现在的应用存储页
    const next = tab && tab !== "app" ? (LEGACY_STORAGE_TABS[tab] ?? tab) : null;
    const search = next ? `?tab=${encodeURIComponent(next)}` : "";
    if (appKey) {
      router.replace(`/storage/app/${encodeURIComponent(appKey)}${search}`);
      return;
    }
    router.replace(tab === "app" || !platform ? `/storage/app${search}` : `/storage/platform${search}`);
  }, [loading, platform, tab, appKey, router]);

  return <LoadingState title="加载存储中心" />;
}

export default function StoragePage() {
  return (
    <Suspense fallback={<LoadingState title="加载存储中心" />}>
      <StorageEntry />
    </Suspense>
  );
}
