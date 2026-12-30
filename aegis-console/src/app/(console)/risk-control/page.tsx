"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { LoadingState } from "@/components/ui/data-state";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useGlobalPermissionChecker, usePermissionsLoading } from "@/lib/permissions";
import { riskReadCodes } from "@/lib/risk-permissions";

/**
 * 风控入口：有平台权限进平台风控，否则进应用风控。
 * 站内深链统一写成 `/risk-control?tab=&app=<应用 ID>&…`，这里按权限落到对应作用域，其余参数原样带过去。
 */
function RiskEntry() {
  const router = useRouter();
  const params = useSearchParams();
  const loading = usePermissionsLoading();
  const platform = useGlobalPermissionChecker()(riskReadCodes("platform"));
  const apps = useAdminAppsQuery();
  const search = params.toString();

  useEffect(() => {
    if (loading) return;
    const next = new URLSearchParams(search);
    if (platform) {
      router.replace(`/risk-control/platform?${next}`);
      return;
    }
    if (apps.isLoading) return;
    const app = apps.data?.find((item) => String(item.id) === next.get("app"));
    next.delete("app");
    router.replace(`/risk-control/app${app ? `/${encodeURIComponent(app.appKey)}` : ""}?${next}`);
  }, [loading, platform, search, apps.isLoading, apps.data, router]);

  return <LoadingState title="加载风控平台" />;
}

export default function RiskControlPage() {
  return (
    <Suspense fallback={<LoadingState title="加载风控平台" />}>
      <RiskEntry />
    </Suspense>
  );
}
