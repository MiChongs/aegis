"use client";

import Image from "next/image";
import dynamic from "next/dynamic";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { useReducedMotion } from "motion/react";
import { useTheme } from "next-themes";
import { AUTH_EASE } from "@/components/auth/auth-motion";
import { currentGlobeLevel } from "@/components/overview/globe-level-store";
import type { GlobeController, GlobeFraming } from "@/components/overview/hero-globe";
import {
  endConsoleEntry,
  isConsoleEntryActive,
  registerEntryRunner,
  subscribeConsoleEntry,
  waitForEntryGlobe,
  type EntryGlobe
} from "@/lib/console-entry";
import { browserZoneLocation } from "@/lib/geo/browser-zone-location";
import { cn } from "@/lib/utils";

// three.js 只在登录 / 注册页与进站期间加载，不进其他页面
const HeroGlobe = dynamic(() => import("@/components/overview/hero-globe").then((mod) => mod.HeroGlobe), {
  ssr: false
});

/** 与 globals.css 里 `auth-wide` 变体同一条媒体查询：宽屏左右分栏，其余上下排列 */
const WIDE_QUERY = "(min-width: 64rem) and (min-aspect-ratio: 5/4)";

/**
 * 地球取景。宽屏：球心在画面底边以下，只露出顶部的一段弧，像从轨道上看到的地平线横贯画面，
 * 上方深空留给标题，卡片压在地平线右侧。`tilt` 为 0 时露出的正好是北纬 20 到 65 度一带。
 * 投影半径（以半个画面高为 1）= 1 / (√(distance² − 1) · tan 13°)，2.42 对应约 0.98 倍画面高。
 * 竖屏：球心在底边中央偏下，卡片压在地球上方。
 */
const WIDE_FRAMING: GlobeFraming = { centerX: 0.42, centerY: 1.5, distance: 2.42, tilt: 0, lift: 0 };
const PORTRAIT_FRAMING: GlobeFraming = { centerX: 0.5, centerY: 1.08, distance: 2.8, tilt: 0.1, lift: 0 };

/** 俯冲：转向本地城市、移到画面中央并下降 */
const FLIGHT_MS = 2400;
/** 低画质档的俯冲：短一些，并且落地后才跳转，控制台的加载不与镜头抢主线程 */
const LIGHT_FLIGHT_MS = 1600;
/** 俯冲开始多久后在下面跳转：星空已盖到最上层，控制台在下面加载，等地球落地时概览地球多半已就位 */
const NAVIGATE_AFTER_MS = 300;
/** 归位：从地表缩小并移到概览地球所在处 */
const SETTLE_MS = 1500;
/** 展开：星空以地球为圆心开洞，露出控制台 */
const REVEAL_MS = 1200;

function subscribeWide(onChange: () => void) {
  const query = window.matchMedia(WIDE_QUERY);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
}

function delay(ms: number) {
  return new Promise<void>((resolve) => window.setTimeout(resolve, ms));
}

/**
 * 登录 / 注册页的星空与地球，挂在根布局里（`lib/providers.tsx`），不随页面卸载。
 *
 * 平时铺在登录页内容下面；进站时提到最上层，同一颗地球连续完成整段镜头，中间没有截图拼接：
 *   1. 俯冲：地球转到浏览器时区的代表城市，球心移到画面中央，镜头下降（HeroGlobe.flyTo）；
 *      俯冲开始后就在下面跳到控制台，概览页在星空后面加载；
 *   2. 归位：概览地球入场完成后报告球心与半径，过渡地球从地表缩小、移到那里，姿态与光照（固定打光 → 真实太阳位置）同时
 *      过渡成概览地球的样子（HeroGlobe.settleTo），两颗地球在同一位置叠合；
 *   3. 展开：星空以地球为圆心开出一个逐渐扩大的洞（`--entry-hole`，globals.css 的 `.auth-entry-sky`），
 *      露出下面的控制台；过渡地球同时淡出，交接给下面真正的概览地球。
 * 跳转目标不是概览页（带 next 参数）时没有可叠合的地球：在画面中央归位成小地球，再从那里展开。
 */
export function SignInBackdrop() {
  const pathname = usePathname();
  const entering = useSyncExternalStore(subscribeConsoleEntry, isConsoleEntryActive, () => false);
  const onAuthPage = pathname === "/login" || pathname === "/register";
  if (!onAuthPage && !entering) return null;
  return <BackdropStage />;
}

type Stage = "backdrop" | "overlay" | "revealing";

function BackdropStage() {
  const router = useRouter();
  const reduced = useReducedMotion();
  const { resolvedTheme } = useTheme();
  const wide = useSyncExternalStore(subscribeWide, () => window.matchMedia(WIDE_QUERY).matches, () => true);
  const [stage, setStage] = useState<Stage>("backdrop");
  const [diving, setDiving] = useState(false);
  const [globeTheme, setGlobeTheme] = useState<"dark" | "light">("dark");
  const globeRef = useRef<GlobeController | null>(null);
  const skyRef = useRef<HTMLDivElement>(null);
  const globeLayerRef = useRef<HTMLDivElement>(null);
  const themeRef = useRef(resolvedTheme);
  // 表单先可用，地球等主线程空下来再加载
  const [globeMounted, setGlobeMounted] = useState(false);

  useEffect(() => {
    const mount = () => setGlobeMounted(true);
    if (typeof window.requestIdleCallback !== "function") {
      const timer = window.setTimeout(mount, 200);
      return () => window.clearTimeout(timer);
    }
    const idle = window.requestIdleCallback(mount, { timeout: 1200 });
    return () => window.cancelIdleCallback(idle);
  }, []);

  useEffect(() => {
    themeRef.current = resolvedTheme;
  }, [resolvedTheme]);

  useEffect(
    () =>
      registerEntryRunner(async (target) => {
        const path = target.split(/[?#]/)[0] || "/";
        // 进站标记：滚动条位置预留墨蓝空槽、隐藏顶部加载进度条（globals.css）
        const root = document.documentElement;
        root.dataset.consoleEntry = "1";
        setStage("overlay");
        setDiving(true);

        const light = (currentGlobeLevel() ?? 0) >= 2;
        const flightMs = light ? LIGHT_FLIGHT_MS : FLIGHT_MS;
        const location = await browserZoneLocation();
        const flight = globeRef.current?.flyTo(location, flightMs) ?? delay(flightMs);
        // 标签页在后台时帧循环暂停，俯冲不会走完：最多再多等一秒
        const landed = Promise.race([flight, delay(flightMs + 1000)]);
        await (light ? landed : delay(NAVIGATE_AFTER_MS));
        router.replace(target);
        await landed;

        const found = path === "/overview" ? await waitForEntryGlobe(light ? 2500 : 4000) : null;
        const shortSide = Math.min(window.innerWidth, window.innerHeight);
        const origin: EntryGlobe = found ?? {
          x: window.innerWidth / 2,
          y: window.innerHeight / 2,
          radius: shortSide * 0.16
        };

        // 归位时换成控制台的主题，辉光与下面的概览地球一致
        setGlobeTheme(themeRef.current === "light" ? "light" : "dark");
        const settle = globeRef.current?.settleTo(origin, SETTLE_MS) ?? delay(SETTLE_MS);
        await Promise.race([settle, delay(SETTLE_MS + 1000)]);

        setStage("revealing");
        await reveal(skyRef.current, globeLayerRef.current, origin, light);
        delete root.dataset.consoleEntry;
        endConsoleEntry();
      }),
    [router]
  );

  return (
    <div
      aria-hidden
      className={cn("pointer-events-none fixed inset-0 overflow-hidden select-none", stage === "backdrop" ? "z-0" : "z-[200]")}
    >
      <div ref={skyRef} className="absolute inset-0 bg-[var(--auth-ink)]">
        <div
          className={cn(
            "absolute inset-0 transition-[transform,opacity] duration-[2400ms] ease-in",
            diving && "scale-125 opacity-40"
          )}
        >
          <Image
            src="/cosmos/sky-4k.webp"
            alt=""
            fill
            preload
            sizes="100vw"
            quality={78}
            className="object-cover opacity-70"
          />
        </div>
      </div>
      <div ref={globeLayerRef} className="absolute inset-0">
        {globeMounted ? (
          <HeroGlobe
            theme={globeTheme}
            reducedMotion={Boolean(reduced)}
            framing={wide ? WIDE_FRAMING : PORTRAIT_FRAMING}
            lighting="cinematic"
            orbit={false}
            controllerRef={globeRef}
            className="absolute inset-0"
          />
        ) : null}
      </div>
    </div>
  );
}

/**
 * 展开：星空的遮罩洞从地球半径扩到盖满全屏（洞边缘留 48px 羽化），过渡地球在前 45% 时间里淡出。
 * 遮罩只在这一步挂上，平时星空层没有逐帧遮罩开销；低画质档整体淡出，不做逐帧重绘的遮罩。
 * `--entry-hole` 在 globals.css 里用 @property 注册为 <length>，WAAPI 才能对它做连续插值。
 */
async function reveal(sky: HTMLDivElement | null, globeLayer: HTMLDivElement | null, origin: EntryGlobe, light: boolean) {
  if (!sky) return;
  if (light) {
    const fade = { duration: REVEAL_MS / 2, easing: "ease-out", fill: "forwards" } as const;
    globeLayer?.animate([{ opacity: 1 }, { opacity: 0 }], fade);
    await sky.animate([{ opacity: 1 }, { opacity: 0 }], fade).finished.catch(() => undefined);
    return;
  }
  sky.classList.add("auth-entry-sky");
  const cover =
    Math.hypot(Math.max(origin.x, window.innerWidth - origin.x), Math.max(origin.y, window.innerHeight - origin.y)) + 64;
  sky.style.setProperty("--entry-x", `${origin.x}px`);
  sky.style.setProperty("--entry-y", `${origin.y}px`);
  const easing = `cubic-bezier(${AUTH_EASE.join(",")})`;
  const opening = sky.animate(
    [{ "--entry-hole": `${origin.radius}px` }, { "--entry-hole": `${cover}px` }] as Keyframe[],
    { duration: REVEAL_MS, easing, fill: "forwards" }
  );
  globeLayer?.animate([{ opacity: 1 }, { opacity: 0 }], {
    duration: REVEAL_MS * 0.45,
    easing: "ease-out",
    fill: "forwards"
  });
  try {
    await opening.finished;
  } catch {
    // 动画被取消（组件卸载）时照常结束
  }
}
