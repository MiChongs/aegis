"use client";

import { createContext, useContext, useMemo, type ReactNode } from "react";
import type { StorageTarget } from "@/lib/api/storage-center";
import { useAppPermissionChecker, useGlobalPermissionChecker } from "@/lib/permissions";
import { STORAGE_PERMISSIONS, type StorageAction } from "@/lib/storage-permissions";

/**
 * 存储中心的作用域。
 *
 * 平台存储与应用存储是两个页面、两组接口、两组权限点，共用同一套面板：
 * 面板只问「我在哪个作用域、能做什么」，不自己拼路径，也不自己写权限代码。
 */

type StorageScopeValue = {
  target: StorageTarget;
  isPlatform: boolean;
  can: (action: StorageAction) => boolean;
};

const StorageScopeContext = createContext<StorageScopeValue | null>(null);

export function StorageScopeProvider({ target, children }: { target: StorageTarget; children: ReactNode }) {
  const canGlobal = useGlobalPermissionChecker();
  const canApp = useAppPermissionChecker(target.kind === "app" ? target.appId : null);
  const value = useMemo<StorageScopeValue>(
    () => ({
      target,
      isPlatform: target.kind === "platform",
      can: (action) => {
        const code = STORAGE_PERMISSIONS[action][target.kind];
        if (!code) return false;
        return target.kind === "platform" ? canGlobal(code) : canApp(code);
      }
    }),
    [target, canGlobal, canApp]
  );
  return <StorageScopeContext.Provider value={value}>{children}</StorageScopeContext.Provider>;
}

export function useStorageScope(): StorageScopeValue {
  const value = useContext(StorageScopeContext);
  if (!value) throw new Error("useStorageScope 必须在 StorageScopeProvider 内使用");
  return value;
}
