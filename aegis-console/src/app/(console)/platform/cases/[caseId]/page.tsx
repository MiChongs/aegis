"use client";

import { Suspense } from "react";
import { useParams } from "next/navigation";
import { GovernanceCaseView } from "@/components/governance/governance-case-view";
import { RequirePermission } from "@/lib/permissions";

/** 治理案件卷宗（/platform/cases/{caseId}）。 */
export default function PlatformCasePage() {
  return (
    <Suspense>
      <RequirePermission permission="platform:app:read">
        <CaseRoute />
      </RequirePermission>
    </Suspense>
  );
}

function CaseRoute() {
  const params = useParams<{ caseId: string }>();
  const caseId = Number(params?.caseId) || 0;
  return <GovernanceCaseView key={caseId} caseId={caseId} />;
}
