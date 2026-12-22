"use client";

import { Suspense } from "react";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { StorageShell } from "@/components/storage/storage-shell";
import { LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { PLATFORM_STORAGE } from "@/lib/api/storage-center";

/** 平台存储：平台级存储源、存储池，以及全部应用的文件、规则与用量。 */
export default function PlatformStoragePage() {
  return (
    <Suspense fallback={<LoadingState title="加载平台存储" />}>
      <WidgetBoundary title="平台存储加载失败">
        <NuqsAdapter>
          <StorageShell target={PLATFORM_STORAGE} />
        </NuqsAdapter>
      </WidgetBoundary>
    </Suspense>
  );
}
