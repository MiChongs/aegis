"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { useAuthStore } from "@/lib/auth-store";
import { isConsoleEntryActive } from "@/lib/console-entry";

/**
 * 已登录的人打开登录 / 注册页时直接送进控制台。
 * 进站动画进行中（刚在本页登录成功）时不抢跳：跳转由 AuthStage 在地球降落之后接手。
 */
export function LoginRedirectGuard() {
  const router = useRouter();
  const hydrated = useAuthStore((state) => state.hydrated);
  const accessToken = useAuthStore((state) => state.accessToken);

  useEffect(() => {
    if (!hydrated || !accessToken || isConsoleEntryActive()) {
      return;
    }
    router.replace("/overview");
  }, [accessToken, hydrated, router]);

  return null;
}
