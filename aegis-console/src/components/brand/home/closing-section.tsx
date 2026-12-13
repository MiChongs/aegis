"use client";

import Link from "next/link";
import { ArrowRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { BrandLogo } from "@/components/brand/sponsors/brand-logo";
import { closing, sponsors, sponsorsSection } from "@/components/brand/home/home-content";
import { Reveal, SECTION_CONTAINER } from "@/components/brand/home/section";
import { useAuthStore } from "@/lib/auth-store";

/**
 * 第六幕：收尾。
 *
 * 整页到这里只剩一个动作：大标题、一句说明、两个入口。
 * 下方是一行行居中换行的赞助商标识，默认灰度并压低不透明度，
 * 不与上面的按钮抢视线；悬停时恢复品牌原色。领域与在 Aegis 里承担的角色
 * 放在链接的 `title` 里，读屏软件读到的是标识自带的品牌名。
 */
export function ClosingSection() {
  const hydrated = useAuthStore((state) => state.hydrated);
  const accessToken = useAuthStore((state) => state.accessToken);
  const authenticated = hydrated && Boolean(accessToken);

  return (
    <section className="py-28 md:py-40">
      <div className={`${SECTION_CONTAINER} flex flex-col items-center text-center`}>
        <Reveal className="flex flex-col items-center gap-6">
          <h2 className="text-[clamp(2rem,5vw,3.5rem)] leading-tight font-semibold tracking-[0.02em] text-balance">
            {closing.title}
          </h2>
          <p className="max-w-lg text-base leading-relaxed text-pretty text-muted-foreground md:text-lg">
            {closing.description}
          </p>
          <div className="mt-2 flex flex-wrap justify-center gap-3 max-sm:w-full max-sm:flex-col">
            <Button asChild size="lg" className="rounded-full">
              <Link href={authenticated ? "/overview" : "/login"}>
                {authenticated ? closing.primary.authed : closing.primary.guest}
                <ArrowRight />
              </Link>
            </Button>
            <Button asChild size="lg" variant="outline" className="rounded-full">
              <Link href={closing.secondary.href}>{closing.secondary.label}</Link>
            </Button>
          </div>
        </Reveal>

        <Reveal delay={0.1} className="mt-24 flex w-full flex-col items-center gap-8 md:mt-32">
          <span className="text-xs font-medium tracking-[0.18em] text-muted-foreground">
            {sponsorsSection.title}
          </span>
          <ul className="flex max-w-5xl flex-wrap items-center justify-center gap-x-10 gap-y-7">
            {sponsors.map((sponsor) => (
              <li key={sponsor.slug}>
                <a
                  href={sponsor.href}
                  target="_blank"
                  rel="noreferrer"
                  title={`${sponsor.name} · ${sponsor.role ?? sponsor.category}`}
                  className="block text-foreground opacity-55 grayscale transition-[opacity,filter] duration-300 hover:opacity-100 hover:grayscale-0"
                >
                  <BrandLogo slug={sponsor.slug} className="text-[19px] md:text-[21px]" />
                </a>
              </li>
            ))}
          </ul>
          <p className="text-xs text-muted-foreground">{sponsorsSection.disclaimer}</p>
        </Reveal>
      </div>
    </section>
  );
}
