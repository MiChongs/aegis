"use client";

import { Suspense } from "react";
import { useParams, useSearchParams } from "next/navigation";
import { GovernanceWorkspaceView } from "@/components/governance/governance-workspace";
import { RequirePermission } from "@/lib/permissions";

/** 单应用治理工作台（/platform/apps/{appKey}，`?notice=ID` 高亮一份整改通知）。 */
export default function PlatformAppWorkspacePage() {
  return (
    <Suspense>
      <RequirePermission permission="platform:app:read">
        <WorkspaceRoute />
      </RequirePermission>
    </Suspense>
  );
}

function WorkspaceRoute() {
  const params = useParams<{ appKey: string }>();
  const searchParams = useSearchParams();
  const appKey = decodeURIComponent(String(params?.appKey ?? ""));
  const notice = Number(searchParams.get("notice")) || null;
  return <GovernanceWorkspaceView key={appKey} appKey={appKey} highlightNotice={notice} />;
}
