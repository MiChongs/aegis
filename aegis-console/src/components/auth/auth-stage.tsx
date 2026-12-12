"use client";

import Image from "next/image";
import Link from "next/link";
import dynamic from "next/dynamic";
import { useRouter } from "next/navigation";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode
} from "react";
import { m, useReducedMotion } from "motion/react";
import { useQueryClient } from "@tanstack/react-query";
import { AegisMark } from "@/components/brand/aegis-mark";
import { metrics, signInPoster } from "@/components/brand/home/home-content";
import { AUTH_EASE } from "@/components/auth/auth-motion";
import type { GlobeController, GlobeFraming } from "@/components/overview/hero-globe";
import { getAdminMe } from "@/lib/api/auth";
import { useAuthStore } from "@/lib/auth-store";
import { beginConsoleEntry, endConsoleEntry, waitForEntryGlobe, type EntryGlobe } from "@/lib/console-entry";
import { browserZoneLocation } from "@/lib/geo/browser-zone-location";
import { cn } from "@/lib/utils";

// three.js 只在浏览器里加载，也不进登录页首屏主包：表单先可用，地球随后浮现
const HeroGlobe = dynamic(() => import("@/components/overview/hero-globe").then((mod) => mod.HeroGlobe), {
  ssr: false
});

/** 与 globals.css 里 `auth-wide` 变体同一条媒体查询：宽屏左右分栏，其余上下排列 */
const WIDE_QUERY = "(min-width: 64rem) and (min-aspect-ratio: 5/4)";

/**
 * 地球取景。宽屏：球心在左侧 30%、略低于画面底边，半径约为视口高度的一半，
 * 露出的上半球像从左下升起的地平线，上方留给宣传文案。镜头距离由「投影半径 ≈ 0.52 倍视口高」反推（视场角 26°）。
 * 竖屏：球心在底边中央，卡片压在地球上方。
 */
const WIDE_FRAMING: GlobeFraming = { centerX: 0.3, centerY: 1.02, distance: 4.28 };
const PORTRAIT_FRAMING: GlobeFraming = { centerX: 0.5, centerY: 0.98, distance: 3.9 };

/** 俯冲降落时长；前段转向，后段下降，见 HeroGlobe 的 flyTo */
const FLIGHT_MS = 2600;
/** 成功勾号停留多久再让卡片退场，让「登录成功」被看见 */
const SUCCESS_HOLD_MS = 450;
/** 控制台从概览地球处展开的时长 */
const REVEAL_MS = 1100;

/** 本次会话是否已播过入场。登录 ↔ 注册来回切时直接就位，不重播 */
let entered = false;

type ConsoleEntry = {
  /**
   * 登录成功后进站：`commit` 写入会话（在进站标记之后调用，登录页的跳转守卫因此不抢跳），
   * 随后卡片退场、地球转向浏览器时区所在地并俯冲降落，最后在 View Transition 里跳到 `target`，
   * 新页面从概览页地球的位置以圆形展开。
   */
  enter: (options: { target: string; commit: () => void }) => Promise<void>;
};

const ConsoleEntryContext = createContext<ConsoleEntry | null>(null);

/** 登录 / 注册表单取进站入口；只能在 AuthStage 里用 */
export function useConsoleEntry() {
  const entry = useContext(ConsoleEntryContext);
  if (!entry) throw new Error("useConsoleEntry 必须在 AuthStage 内使用");
  return entry;
}

function subscribeWide(onChange: () => void) {
  const query = window.matchMedia(WIDE_QUERY);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
}

/**
 * 登录 / 注册页的舞台。
 *
 * 画面：NASA 全天星图（Deep Star Maps 2020，public/cosmos/sky-4k.webp）做深空底，左下是写实地球
 * （复用概览首屏的 HeroGlobe：NASA 公有领域贴图，按真实太阳位置照明，夜半球亮起城市灯光），
 * 左上是网页字体排的宣传文案（`home-content.ts` 的 `signInPoster` 与 `metrics`），右侧是毛玻璃卡片。
 * 登录页固定深色、没有主题切换：根节点挂 `.dark`，宣传文案是浅色字，卡片是白色磨砂玻璃（globals.css 的 `.auth-card`）。
 * 地球用棚拍光（光源在镜头左上前方），任何时刻打开都是受光的正面，不随真实昼夜变成一颗黑球。
 *
 * 进站（`useConsoleEntry().enter`）：
 *   1. 成功勾号停留片刻，卡片、文案、顶部的首页入口与版权退场；同时预取会话，控制台的会话校验屏不会闪出来；
 *   2. 地球转到浏览器时区的代表城市（`lib/geo`），球心移回画面中央，镜头从太空俯冲到城市上空；
 *   3. `document.startViewTransition` 里跳转：旧画面（降落后的地表）继续放大，
 *      新页面以概览页地球为圆心、从地球半径开始以圆形展开到铺满全屏（`lib/console-entry` 传递地球位置）。
 * 不支持 View Transitions 或开了「减少动态效果」时直接跳转。
 */
export function AuthStage({
  footnote,
  children
}: {
  /** 顶部右侧的版权声明 */
  footnote: string;
  children: ReactNode;
}) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const reduced = useReducedMotion();
  const wide = useSyncExternalStore(subscribeWide, () => window.matchMedia(WIDE_QUERY).matches, () => true);
  const [replay] = useState(() => !entered);
  const [leaving, setLeaving] = useState(false);
  const [diving, setDiving] = useState(false);
  const globeRef = useRef<GlobeController | null>(null);
  const reducedRef = useRef(reduced);

  useEffect(() => {
    entered = true;
    // 空闲时预热时区坐标，点登录时不必再等这一下
    const idle = window.requestIdleCallback?.(() => void browserZoneLocation()) ?? 0;
    return () => window.cancelIdleCallback?.(idle);
  }, []);

  useEffect(() => {
    reducedRef.current = reduced;
  }, [reduced]);

  const enter = useCallback<ConsoleEntry["enter"]>(
    async ({ target, commit }) => {
      beginConsoleEntry();
      commit();
      const token = useAuthStore.getState().accessToken;
      if (token) {
        void queryClient.prefetchQuery({ queryKey: ["admin-session", token], queryFn: () => getAdminMe(token) });
      }

      if (reducedRef.current) {
        router.replace(target);
        endConsoleEntry();
        return;
      }

      await delay(SUCCESS_HOLD_MS);
      setLeaving(true);
      const location = await browserZoneLocation();
      setDiving(true);
      const flight = globeRef.current?.flyTo(location, FLIGHT_MS) ?? delay(FLIGHT_MS);
      // 标签页在后台时帧循环暂停，俯冲不会走完：最多再多等一秒就照常跳转
      await Promise.race([flight, delay(FLIGHT_MS + 1000)]);
      await navigateWithReveal(target, router.replace);
    },
    [queryClient, router]
  );

  const entry = useMemo<ConsoleEntry>(() => ({ enter }), [enter]);

  const enterMotion = (delayS: number, offset = 16) => {
    if (!replay) return { initial: false as const };
    return reduced
      ? { initial: { opacity: 0 }, animate: { opacity: 1 }, transition: { duration: 0.3, delay: delayS } }
      : {
          initial: { opacity: 0, y: offset },
          animate: { opacity: 1, y: 0 },
          transition: { duration: 0.8, delay: delayS, ease: AUTH_EASE }
        };
  };

  return (
    <ConsoleEntryContext.Provider value={entry}>
      {/* 固定深色：根节点挂 .dark，卡片里的控件一律取深色令牌，不随全站主题切换 */}
      <div className="dark relative isolate min-h-svh bg-[var(--auth-ink)] text-foreground">

        {/* 固定在视口：竖屏下卡片会超出一屏，滚动时画面不跟着走 */}
        <div aria-hidden className="fixed inset-0 -z-10 overflow-hidden select-none">
          <div
            className={cn(
              "absolute inset-0 transition-[transform,opacity] duration-[2600ms] ease-in",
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
              className="object-cover opacity-80"
            />
          </div>
          {/* 墨蓝压暗：上浅下深，左上的文案与右侧卡片都落在深色上 */}
          <div className="absolute inset-0 bg-linear-to-b from-[var(--auth-ink)]/30 via-[var(--auth-ink)]/10 to-[var(--auth-ink)]/60" />
          <HeroGlobe
            theme="dark"
            reducedMotion={Boolean(reduced)}
            framing={wide ? WIDE_FRAMING : PORTRAIT_FRAMING}
            lighting="studio"
            orbit={false}
            controllerRef={globeRef}
            className="absolute inset-0"
          />
        </div>

        <div
          inert={leaving}
          className="relative z-10 flex min-h-svh flex-col px-5 pt-[max(1.25rem,env(safe-area-inset-top))] pb-[max(1.25rem,env(safe-area-inset-bottom))] sm:px-8 auth-wide:px-[6vw]"
        >
          {/* 首页入口与版权放在顶部右侧的深空里：左下是地球，压在地球上的小字读不清 */}
          <Leave leaving={leaving}>
            <m.header
              {...enterMotion(0.6, -8)}
              className="flex h-8 items-center justify-center gap-3 text-[11px] text-white/60 auth-wide:justify-end"
            >
              <Link href="/" className="transition-colors hover:text-white">
                Aegis 首页
              </Link>
              <span aria-hidden className="h-3 w-px bg-white/20" />
              <p>{footnote}</p>
            </m.header>
          </Leave>

          <main className="flex flex-1 flex-col items-center gap-10 py-8 auth-wide:grid auth-wide:grid-cols-[minmax(0,1fr)_auto] auth-wide:items-start auth-wide:gap-16 auth-wide:py-0">
            <Leave leaving={leaving} className="w-full auth-wide:pt-[6vh]">
              <Poster replay={replay} reduced={reduced} />
            </Leave>

            {/* 宽屏的卡片在按内容定宽的网格列里，w-full 没有参照会被压窄，所以宽屏直接给定 420px */}
            <m.section
              {...(replay
                ? {
                    initial: reduced ? { opacity: 0 } : { opacity: 0, y: 28, scale: 0.97 },
                    transition: reduced ? { duration: 0.3 } : { duration: 0.9, delay: 0.35, ease: AUTH_EASE }
                  }
                : { initial: false as const })}
              animate={
                leaving
                  ? { opacity: 0, y: -12, scale: 0.96, transition: { duration: 0.5, ease: AUTH_EASE } }
                  : { opacity: 1, y: 0, scale: 1 }
              }
              className="relative w-full max-w-[420px] shrink-0 rounded-[28px] auth-wide:w-[420px] auth-wide:self-center"
            >
              <span aria-hidden className="auth-card-beam">
                <span />
              </span>
              <div className="auth-card relative rounded-[28px] p-7 sm:p-10">{children}</div>
            </m.section>
          </main>
        </div>
      </div>
    </ConsoleEntryContext.Provider>
  );
}

/** 进站时退场的外壳：淡出并略微上移，与卡片同一条曲线 */
function Leave({ leaving, className, children }: { leaving: boolean; className?: string; children: ReactNode }) {
  return (
    <m.div
      initial={false}
      animate={leaving ? { opacity: 0, y: -10 } : { opacity: 1, y: 0 }}
      transition={{ duration: 0.5, ease: AUTH_EASE }}
      className={className}
    >
      {children}
    </m.div>
  );
}

/**
 * 左侧宣传文案：品牌标识、定位语、两行标题、副标题、四项数字。
 * 标题逐行从遮罩下升起（外层 overflow-hidden，内层从 105% 升到 0），看起来是被印出来的，不是在飘。
 * 字号同时受视口宽高约束，矮屏上整块文案仍在地平线以上；数字在矮屏与手机上不显示。
 */
function Poster({ replay, reduced }: { replay: boolean; reduced: boolean | null }) {
  const rise = (delayS: number) =>
    !replay
      ? { initial: false as const }
      : reduced
        ? { initial: { opacity: 0 }, animate: { opacity: 1 }, transition: { duration: 0.3, delay: delayS } }
        : {
            initial: { y: "105%" },
            animate: { y: "0%" },
            transition: { duration: 0.9, delay: delayS, ease: AUTH_EASE }
          };
  const fade = (delayS: number) =>
    !replay
      ? { initial: false as const }
      : {
          initial: { opacity: 0 },
          animate: { opacity: 1 },
          transition: { duration: reduced ? 0.3 : 0.8, delay: delayS, ease: AUTH_EASE }
        };

  return (
    <div className="w-full max-w-[420px] text-white auth-wide:max-w-[620px]">
      <m.div {...fade(0.05)} className="flex items-center gap-3">
        {/* 与首页顶栏同一个品牌标识：带扫描动画的盾徽 + 数据字体字标 */}
        <AegisMark className="size-10 auth-wide:size-12" />
        <span
          className="text-2xl font-bold tracking-[0.26em] auth-wide:text-[30px]"
          style={{ fontFamily: "var(--font-data)" }}
        >
          AEGIS
        </span>
      </m.div>

      <m.p {...fade(0.15)} className="mt-6 text-[13px] tracking-[0.18em] text-[var(--auth-silver)]/80 auth-wide:mt-8 auth-wide:text-sm">
        {signInPoster.eyebrow}
      </m.p>

      <h1 className="mt-3 text-[34px] leading-[1.15] font-bold tracking-tight sm:text-[44px] auth-wide:text-[clamp(36px,min(4vw,6vh),60px)]">
        <span className="block overflow-hidden pb-1">
          <m.span {...rise(0.2)} className="block">
            {signInPoster.title}
          </m.span>
        </span>
        <span className="block overflow-hidden pb-1">
          <m.span {...rise(0.32)} className="block text-[var(--auth-accent)]">
            {signInPoster.accent}
          </m.span>
        </span>
      </h1>

      <m.p
        {...fade(0.5)}
        className="mt-4 text-sm leading-relaxed text-[var(--auth-silver)] auth-wide:mt-5 auth-wide:text-base"
      >
        {signInPoster.description}
      </m.p>

      <m.dl
        {...fade(0.65)}
        className="mt-8 hidden grid-cols-4 border-t border-white/15 pt-5 [@media(min-height:56rem)]:auth-wide:grid"
      >
        {metrics.map((metric, index) => (
          <div
            key={metric.label}
            className={index === 0 ? "flex flex-col pr-4" : "flex flex-col border-l border-white/15 px-4"}
          >
            {/* dt 写在前面符合 dl 语义，视觉上用 order 把数字放到标签上方 */}
            <dt className="order-2 mt-1.5 text-[12px] text-[var(--auth-silver)]/70">{metric.label}</dt>
            <dd className="font-data text-[28px] leading-none font-semibold tabular-nums">{metric.value}</dd>
          </div>
        ))}
      </m.dl>
    </div>
  );
}

function delay(ms: number) {
  return new Promise<void>((resolve) => window.setTimeout(resolve, ms));
}

type ViewTransitionDocument = Document & {
  startViewTransition?: (callback: () => Promise<void>) => { ready: Promise<void>; finished: Promise<void> };
};

/**
 * 等地址栏换成目标路径，再留 50ms 给新页面完成首次提交。
 * 用定时器轮询：View Transition 的 DOM 更新回调执行期间浏览器会暂停出帧，requestAnimationFrame 可能一直不来。
 */
async function waitForPath(path: string, timeoutMs: number) {
  const deadline = performance.now() + timeoutMs;
  while (window.location.pathname !== path && performance.now() < deadline) {
    await delay(16);
  }
  await delay(50);
}

/**
 * 在 View Transition 里跳转并从概览地球处展开新页面。
 *
 * 旧快照是降落后的地表，继续放大并稍稍变暗，像还在往下落；新页面是实时画面，按圆形裁剪展开：
 * 圆心与起始半径取概览地球（`waitForEntryGlobe`），所以展开的第一帧恰好是那颗地球本身。
 * 跳转目标不是概览页、或地球迟迟没就位，则从视口中心、半径 0 展开。
 * 动画只能用 WAAPI 驱动伪元素（motion 的 animate 没有 pseudoElement），曲线与主题切换一致。
 */
async function navigateWithReveal(target: string, replace: (href: string) => void) {
  const doc = document as ViewTransitionDocument;
  if (typeof doc.startViewTransition !== "function") {
    replace(target);
    endConsoleEntry();
    return;
  }

  const path = target.split(/[?#]/)[0] || "/";
  // 回调里拿到的地球位置放进对象：闭包里对 let 的赋值，外面的类型收窄看不见。
  // 两段等待合计不超过 3.4 秒：Chrome 对 DOM 更新回调约 4 秒超时，超时会中止整个过渡
  const found: { globe: EntryGlobe | null } = { globe: null };
  const transition = doc.startViewTransition(async () => {
    replace(target);
    await waitForPath(path, 1500);
    found.globe = path === "/overview" ? await waitForEntryGlobe(1800) : null;
  });

  try {
    await transition.ready;
  } catch {
    endConsoleEntry();
    return;
  }

  const from: EntryGlobe = found.globe ?? { x: window.innerWidth / 2, y: window.innerHeight / 2, radius: 0 };
  const cover = Math.hypot(Math.max(from.x, window.innerWidth - from.x), Math.max(from.y, window.innerHeight - from.y));
  const easing = `cubic-bezier(${AUTH_EASE.join(",")})`;
  const root = document.documentElement;
  root.animate(
    {
      clipPath: [
        `circle(${from.radius}px at ${from.x}px ${from.y}px)`,
        `circle(${cover}px at ${from.x}px ${from.y}px)`
      ]
    },
    { duration: REVEAL_MS, easing, fill: "forwards", pseudoElement: "::view-transition-new(root)" }
  );
  root.animate(
    { transform: ["scale(1)", "scale(1.6)"], opacity: [1, 0.35] },
    { duration: REVEAL_MS, easing: "cubic-bezier(0.4, 0, 1, 1)", fill: "forwards", pseudoElement: "::view-transition-old(root)" }
  );
  void transition.finished.finally(endConsoleEntry);
}
