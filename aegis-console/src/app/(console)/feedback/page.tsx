"use client";

import { Suspense } from "react";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { DeskPage } from "@/components/service-desk/desk-page";

export default function FeedbackPage() {
  return (
    <Suspense fallback={<LoadingState title="加载意见反馈" />}>
      <WidgetBoundary title="意见反馈加载失败">
        <NuqsAdapter>
          <DeskPage />
        </NuqsAdapter>
      </WidgetBoundary>
    </Suspense>
  );
}
