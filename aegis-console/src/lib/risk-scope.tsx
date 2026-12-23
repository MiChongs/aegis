"use client";

import { createContext, useContext, useMemo, type ReactNode } from "react";
import { useQuery, type QueryKey, type UseQueryOptions } from "@tanstack/react-query";
import { useAdminToken } from "@/lib/admin-hooks";
import type { RiskClient } from "@/lib/api/risk";
import { useAppPermissionChecker, useGlobalPermissionChecker } from "@/lib/permissions";
import { RISK_PERMISSIONS, type RiskAction, type RiskScopeKind } from "@/lib/risk-permissions";

/**
 * 风控的作用域：平台与应用是两组接口、两组权限点，共用同一套面板。
 * 面板只问「能做什么」，不自己拼路径，也不自己写权限代码。没有 Provider 时按平台处理。
 */

interface RiskScopeValue {
  kind: RiskScopeKind;
  /** 应用作用域才有 */
  appId?: number;
  isPlatform: boolean;
  can: (action: RiskAction) => boolean;
}

const RiskScopeContext = createContext<number | null>(null);

export function RiskScopeProvider({ appId, children }: { appId: number | null; children: ReactNode }) {
  return <RiskScopeContext.Provider value={appId}>{children}</RiskScopeContext.Provider>;
}

export function useRiskScope(): RiskScopeValue {
  const appId = useContext(RiskScopeContext);
  const canGlobal = useGlobalPermissionChecker();
  const canApp = useAppPermissionChecker(appId);
  return useMemo<RiskScopeValue>(() => {
    const kind: RiskScopeKind = appId ? "app" : "platform";
    return {
      kind,
      appId: appId ?? undefined,
      isPlatform: !appId,
      can: (action) => {
        const code = RISK_PERMISSIONS[action][kind];
        return code !== null && (appId ? canApp(code) : canGlobal(code));
      }
    };
  }, [appId, canGlobal, canApp]);
}

/** 当前作用域的接口入口 */
export function useRiskClient(): RiskClient {
  const appId = useContext(RiskScopeContext);
  const token = useAdminToken() as string;
  return useMemo(() => ({ token, base: appId ? `/api/admin/apps/${appId}` : "/api/admin/system" }), [token, appId]);
}

/** 查询键末尾带上作用域：同一个查询在平台与应用里是两份数据。失效按前缀匹配，不受影响。 */
export function useScopedQuery<T, K extends QueryKey>(client: RiskClient, options: UseQueryOptions<T, Error, T, QueryKey> & { queryKey: K }) {
  return useQuery<T, Error, T, QueryKey>({ ...options, queryKey: [...options.queryKey, client.base] });
}
