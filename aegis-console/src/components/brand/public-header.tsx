"use client";

import { useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { ExternalLink, Menu, Moon, Sun } from "lucide-react";
import { AegisMark } from "@/components/brand/aegis-mark";
import { Button } from "@/components/ui/button";
import {
  NavigationMenu,
  NavigationMenuContent,
  NavigationMenuItem,
  NavigationMenuLink,
  NavigationMenuList,
  NavigationMenuTrigger,
} from "@/components/ui/navigation-menu";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet";
import { appConfig } from "@/lib/env";
import { useThemeTransition } from "@/lib/theme-transition";
import { useIsClient } from "@/lib/use-client-value";
import { cn } from "@/lib/utils";

type PublicHeaderProps = {
  /** 当前所在的公开页：首页在抽屉里高亮「首页」，开发者门户高亮「开发者」 */
  current?: "home" | "developers" | "legal";
  navLabel?: string;
  /** 页面自有的操作，排在主题开关左侧（如法律页的语言选择与打印） */
  actions?: React.ReactNode;
  /** 覆盖版心宽度，与页面正文对齐（接口文档是三栏，比首页宽） */
  containerClassName?: string;
};

/**
 * 公开站点顶栏。
 *
 * 左边是产品与开发者两组导航，右边是页面自有操作、主题切换与小屏抽屉。
 * 进入控制台的入口由首屏主按钮承担，顶栏不重复放置。
 *
 * 首页、开发者门户（快速接入与接口文档）与法律页共用这一个顶栏，
 * 页面不要再自写 `<header>`：高度、毛玻璃与导航只在这里定义一次。
 * 顶栏高 48px（≥768px 时 44px），页面里吸顶元素的 top 按这个高度算。
 *
 * 分区锚点一律写成绝对路径（`/#domains`），因为这个顶栏也挂在其他公开页上，
 * 裸 `#domains` 在那里会指向一个不存在的锚点。
 */

const PRODUCT_LINKS = [
  { href: "/#domains", label: "能力域", description: "认证、组织、资产与风控" },
  { href: "/#integration", label: "接入方式", description: "单一命名空间与三档安全等级" },
  { href: "/developers#capabilities", label: "能力清单", description: "按使用场景分组的完整清单" },
  { href: "/developers#architecture", label: "架构分层", description: "请求经过的五层结构" },
] as const;

const DEVELOPER_LINKS = [
  { href: "/developers", label: "接入指南", description: "九步接入流程与多语言示例" },
  { href: "/developers/api", label: "接口文档", description: "支持在线调试的接口参考" },
] as const;

const MOBILE_LINKS = [
  { href: "/", label: "首页" },
  ...PRODUCT_LINKS,
  { href: "/developers", label: "接入指南" },
  { href: "/developers/api", label: "接口文档" },
] as const;

export function PublicHeader({
  current,
  navLabel = "公开导航",
  actions,
  containerClassName = "max-w-7xl",
}: PublicHeaderProps) {
  const [menuOpen, setMenuOpen] = useState(false);
  const pathname = usePathname();

  // 毛玻璃参数取自 apple.com 的 globalnav：高 44px（窄屏 48px），
  // 底色浅色 rgba(250,250,252,.8)、深色 rgba(22,22,23,.8)，
  // backdrop-filter: saturate(180%) blur(20px)，无分隔线。
  // 不支持 backdrop-filter 的浏览器用 .92 的底色保证文字可读。
  return (
    <header
      className={cn(
        "sticky top-0 z-50 w-full",
        "bg-[rgba(250,250,252,0.92)] dark:bg-[rgba(22,22,23,0.92)]",
        "supports-[backdrop-filter]:bg-[rgba(250,250,252,0.8)] supports-[backdrop-filter]:dark:bg-[rgba(22,22,23,0.8)]",
        "backdrop-blur-[20px] backdrop-saturate-[1.8] print:hidden"
      )}
    >
      <div className={cn("mx-auto flex h-12 w-full items-center gap-3 px-5 md:h-11 md:px-8", containerClassName)}>
        <Link href="/" className="flex shrink-0 items-center gap-2.5" aria-label={appConfig.platformName}>
          <AegisMark className="size-6" />
          <span
            className="text-sm font-bold tracking-[0.26em]"
            style={{ fontFamily: "var(--font-data)" }}
          >
            AEGIS
          </span>
        </Link>

        {/* ── 去哪看 ── */}
        <NavigationMenu className="ml-4 max-lg:hidden" aria-label={navLabel} viewport={false}>
          <NavigationMenuList>
            <NavigationMenuItem>
              <NavigationMenuTrigger className="bg-transparent">产品</NavigationMenuTrigger>
              <NavigationMenuContent>
                <ul className="grid w-[22rem] gap-1 p-1.5">
                  {PRODUCT_LINKS.map((link) => (
                    <li key={link.href}>
                      <NavigationMenuLink asChild>
                        <Link href={link.href}>
                          <span className="text-sm font-medium">{link.label}</span>
                          <span className="text-xs text-muted-foreground">
                            {link.description}
                          </span>
                        </Link>
                      </NavigationMenuLink>
                    </li>
                  ))}
                </ul>
              </NavigationMenuContent>
            </NavigationMenuItem>

            <NavigationMenuItem>
              <NavigationMenuTrigger
                className={cn("bg-transparent", current === "developers" && "font-semibold text-foreground")}
                aria-current={current === "developers" ? "page" : undefined}
              >
                开发者
              </NavigationMenuTrigger>
              <NavigationMenuContent>
                <ul className="grid w-[22rem] gap-1 p-1.5">
                  {DEVELOPER_LINKS.map((link) => (
                    <li key={link.href}>
                      <NavigationMenuLink asChild>
                        <Link href={link.href}>
                          <span className="text-sm font-medium">{link.label}</span>
                          <span className="text-xs text-muted-foreground">
                            {link.description}
                          </span>
                        </Link>
                      </NavigationMenuLink>
                    </li>
                  ))}
                  <li>
                    <NavigationMenuLink asChild>
                      <a
                        href={`${appConfig.apiBaseUrl}/openapi.json`}
                        target="_blank"
                        rel="noreferrer"
                      >
                        <span className="flex items-center gap-1.5 text-sm font-medium">
                          OpenAPI 规范
                          <ExternalLink className="size-3" />
                        </span>
                        <span className="text-xs text-muted-foreground">
                          由运行中的路由树实时生成
                        </span>
                      </a>
                    </NavigationMenuLink>
                  </li>
                </ul>
              </NavigationMenuContent>
            </NavigationMenuItem>
          </NavigationMenuList>
        </NavigationMenu>

        {/* ── 要做什么 ── */}
        <div className="ml-auto flex items-center gap-1.5">
          {/* 进入控制台的入口只在首屏主按钮上，顶栏只放导航、页面操作与主题切换 */}
          {actions}
          <ThemeToggle />

          {/* 小屏把导航收进抽屉：并排摆在 375px 宽度里会换行，
              把 logo 顶掉一行，滚动时那一栏还会跟着变高。 */}
          <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
            <SheetTrigger asChild>
              <Button variant="ghost" size="icon-sm" className="lg:hidden" aria-label="打开导航">
                <Menu />
              </Button>
            </SheetTrigger>
            <SheetContent side="right" className="w-72">
              <SheetHeader>
                <SheetTitle>{navLabel}</SheetTitle>
              </SheetHeader>
              <nav className="flex flex-col gap-1 px-4">
                {MOBILE_LINKS.map((item) => {
                  // 只有整页链接会命中当前路径，分区锚点（/#domains）永远不高亮
                  const active = item.href === pathname;
                  return (
                    <Link
                      key={item.href}
                      href={item.href}
                      onClick={() => setMenuOpen(false)}
                      aria-current={active ? "page" : undefined}
                      className={cn(
                        "rounded-md px-3 py-2.5 text-sm transition-colors",
                        active
                          ? "bg-muted font-medium text-foreground"
                          : "text-muted-foreground hover:bg-muted/60 hover:text-foreground"
                      )}
                    >
                      {item.label}
                    </Link>
                  );
                })}
              </nav>
            </SheetContent>
          </Sheet>
        </div>
      </div>
    </header>
  );
}

function ThemeToggle() {
  const { isDark, toggle } = useThemeTransition();
  const isClient = useIsClient();

  // 服务端渲染阶段主题未知，先占位避免水合不一致
  if (!isClient) return <span className="size-8" aria-hidden />;

  return (
    <Button
      variant="ghost"
      size="icon-sm"
      onClick={(event) => toggle(event)}
      aria-label={isDark ? "切换到浅色主题" : "切换到深色主题"}
    >
      {isDark ? <Sun /> : <Moon />}
    </Button>
  );
}
