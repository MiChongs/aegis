"use client";

import { LazyMotion, domAnimation } from "motion/react";
import { PublicHeader } from "@/components/brand/public-header";
import { SiteFooter } from "@/components/brand/site-footer";
import { ClosingSection } from "@/components/brand/home/closing-section";
import { DomainsSection } from "@/components/brand/home/domains-section";
import { HeroSection } from "@/components/brand/home/hero-section";
import { IntegrationSection } from "@/components/brand/home/integration-section";
import { ManifestoSection } from "@/components/brand/home/manifesto-section";
import { MetricsSection } from "@/components/brand/home/metrics-section";
import { SmoothScroll } from "@/components/brand/home/scroll";

/**
 * 首页：六幕滚动叙事。
 *
 * 首屏（控制台截图从倾斜放平铺满）→ 宣言（逐字点亮）→ 能力域（横向轨道）→
 * 接入（三张代码卡逐层叠加）→ 数字（计数与背景视差）→ 收尾（入口与赞助商标识）。
 * 每一幕只有一个标题与一句话，细节交给开发者门户：架构分层、能力清单与
 * 常见问题都在 `/developers`。
 *
 * 前四幕是钉住的舞台，滚动进度直接驱动 transform 与 opacity；
 * 平滑滚动由 Lenis 只在首页提供，原理与约束见 `home/scroll.tsx`。
 * 首页额外有一层强调色与底纹，令牌在 globals.css 的 `--home-*` 命名空间下，
 * 只在这棵子树里取值，不会渗进控制台。
 */
export function BrandHome() {
  return (
    <SmoothScroll>
      <LazyMotion features={domAnimation}>
        <div className="flex min-h-screen flex-col bg-background text-foreground">
          <PublicHeader current="home" navLabel="主页导航" />

          <main className="flex-1">
            <HeroSection />
            <ManifestoSection />
            <DomainsSection />
            <IntegrationSection />
            <MetricsSection />
            <ClosingSection />
          </main>

          <SiteFooter />
        </div>
      </LazyMotion>
    </SmoothScroll>
  );
}
