"use client";

import { useState } from "react";
import Link from "next/link";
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
import { useAuthStore } from "@/lib/auth-store";
import { appConfig } from "@/lib/env";
import { useThemeTransition } from "@/lib/theme-transition";
import { useIsClient } from "@/lib/use-client-value";
import { cn } from "@/lib/utils";

type PublicHeaderProps = {
  current?: "home" | "developers" | "login" | "console";
  navLabel?: string;
};

/**
 * 公开站点顶栏。
 *
 * 导航与操作分成两组，中间不再混为一排。旧版把「首页 / 状态 / 开发者 /
 * 登录 / 控制台」五个词并排摆着、字重字色完全一样，于是这个页面最想让人
 * 做的那件事（进控制台）和「状态页在哪」一样重 —— 结果就是没有主操作。
 * 左边一组回答**去哪看**，右边一组回答**要做什么**。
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
  { href: "/developers", label: "快速接入", description: "协议规格与多语言示例" },
  { href: "/developers/api", label: "接口文档", description: "支持在线调试的接口参考" },
] as const;

const MOBILE_LINKS = [
  { href: "/", label: "首页" },
  ...PRODUCT_LINKS,
  { href: "/developers", label: "快速接入" },
  { href: "/developers/api", label: "接口文档" },
] as const;

export function PublicHeader({ current, navLabel = "公开导航" }: PublicHeaderProps) {
  const hydrated = useAuthStore((state) => state.hydrated);
  const accessToken = useAuthStore((state) => state.accessToken);
  const authenticated = hydrated && Boolean(accessToken);
  const [menuOpen, setMenuOpen] = useState(false);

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
        "backdrop-blur-[20px] backdrop-saturate-[1.8]"
      )}
    >
      <div className="mx-auto flex h-12 w-full max-w-7xl items-center gap-3 px-5 md:h-11 md:px-8">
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
              <NavigationMenuTrigger className="bg-transparent">开发者</NavigationMenuTrigger>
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
          <ThemeToggle />
          {/*已登录时只写「控制台」：首屏主按钮上已经有一个「进入控制台」，
              两个一模一样的词并排出现，看起来像是渲染重复了。
              栏上这个是导航，首屏那个才是这一页的主操作。 */}
          <Button asChild size="sm">
            <Link href={authenticated ? "/overview" : "/login"}>
              {authenticated ? "控制台" : "登录控制台"}
            </Link>
          </Button>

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
                {MOBILE_LINKS.map((item) => (
                  <Link
                    key={item.href}
                    href={item.href}
                    onClick={() => setMenuOpen(false)}
                    aria-current={item.href === "/" && current === "home" ? "page" : undefined}
                    className={cn(
                      "rounded-md px-3 py-2.5 text-sm transition-colors",
                      item.href === "/" && current === "home"
                        ? "bg-muted font-medium text-foreground"
                        : "text-muted-foreground hover:bg-muted/60 hover:text-foreground"
                    )}
                  >
                    {item.label}
                  </Link>
                ))}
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
