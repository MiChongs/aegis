"use client";

import { Suspense } from "react";
import { RiskShell } from "@/components/risk/risk-shell";
import { LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";

/** 平台风控：全部应用的态势、处置、策略配置与平台开关（docs/risk-platform.md） */
export default function PlatformRiskPage() {
  return (
    <Suspense fallback={<LoadingState title="加载平台风控" />}>
      <WidgetBoundary title="平台风控加载失败">
        <RiskShell />
      </WidgetBoundary>
    </Suspense>
  );
}
