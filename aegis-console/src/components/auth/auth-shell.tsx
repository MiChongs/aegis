import type { ReactNode } from "react";
import { connection } from "next/server";
import { copyrightNotice } from "@/components/brand/home/home-content";
import { AuthMotionProvider } from "@/components/auth/auth-motion";
import { AuthStage } from "@/components/auth/auth-stage";
import { LoginRedirectGuard } from "@/components/auth/login-redirect-guard";

/**
 * 登录 / 注册共用外壳：Aegis 主视觉全屏铺底，一张实色卡片只放表单。
 *
 * `connection()` 让两页按请求渲染：页脚的版权年份取请求时间，跨年后不必重新构建才更新。
 * 背景、卡片与入场动效见 `AuthStage`。两页互为跳转目标，外壳完全一致，切换时只有表单在变。
 */
export async function AuthShell({ children }: { children: ReactNode }) {
  await connection();
  return (
    <AuthMotionProvider>
      <LoginRedirectGuard />
      <AuthStage footnote={`© ${new Date().getFullYear()} ${copyrightNotice}`}>{children}</AuthStage>
    </AuthMotionProvider>
  );
}
