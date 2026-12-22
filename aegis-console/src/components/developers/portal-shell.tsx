"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { PublicHeader } from "@/components/brand/public-header";
import { appConfig } from "@/lib/env";
import { cn } from "@/lib/utils";

const PORTAL_TABS = [
  { href: "/developers", label: "接入指南" },
  { href: "/developers/api", label: "接口文档" }
] as const;

/**
 * 开发者门户外壳 —— 公开访问，不经过 AuthGate。
 *
 * 与控制台 Shell 刻意区分：没有侧边栏、没有应用选择器，
 * 因为门户面向的是「还没有账号的接入方」。
 * 顶栏与首页共用 `PublicHeader`，下面一条是门户自己的页签（接入指南、接口文档），
 * 不吸顶：两页各有自己的吸顶目录，按顶栏高度定位。
 */
export function PortalShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  // 接口文档是目录、正文、调试台三栏，需要比快速接入页更宽的版心
  const containerWidth = pathname.startsWith("/developers/api") ? "max-w-[1680px]" : "max-w-[1400px]";

  return (
    <div className="flex min-h-screen flex-col bg-background text-foreground">
      {/* 版心与内边距跟正文一致，标识与正文左沿对齐 */}
      <PublicHeader
        current="developers"
        navLabel="开发者门户导航"
        containerClassName={cn(containerWidth, "px-4 md:px-6")}
      />

      <nav aria-label="开发者门户页面" className="border-b">
        <div className={cn("mx-auto flex w-full gap-6 px-4 md:px-6", containerWidth)}>
          {PORTAL_TABS.map((tab) => {
            const active = pathname === tab.href;
            return (
              <Link
                key={tab.href}
                href={tab.href}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "-mb-px border-b-2 py-3 text-sm transition-colors",
                  active
                    ? "border-(--home-accent) font-medium text-foreground"
                    : "border-transparent text-muted-foreground hover:text-foreground"
                )}
              >
                {tab.label}
              </Link>
            );
          })}
        </div>
      </nav>

      <main className="flex-1">{children}</main>

      <footer className="border-t py-6">
        <div className={cn("mx-auto flex w-full flex-wrap items-center justify-between gap-3 px-4 text-xs text-muted-foreground md:px-6", containerWidth)}>
          <span>{appConfig.platformName} 开放接口，App Protocol v1</span>
          <span className="font-mono">{appConfig.environment}</span>
        </div>
      </footer>
    </div>
  );
}
