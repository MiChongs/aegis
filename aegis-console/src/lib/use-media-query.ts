"use client";

import { useCallback, useSyncExternalStore } from "react";

/** 媒体查询是否命中。服务端按 `fallback` 渲染，水合后换成真实结果。 */
export function useMediaQuery(query: string, fallback = true): boolean {
  const subscribe = useCallback(
    (notify: () => void) => {
      const media = window.matchMedia(query);
      media.addEventListener("change", notify);
      return () => media.removeEventListener("change", notify);
    },
    [query]
  );
  return useSyncExternalStore(
    subscribe,
    () => window.matchMedia(query).matches,
    () => fallback
  );
}
