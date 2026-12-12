"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { m, useReducedMotion } from "motion/react";
import { useQueryClient } from "@tanstack/react-query";
import { AegisMark } from "@/components/brand/aegis-mark";
import { metrics, signInPoster } from "@/components/brand/home/home-content";
import { AUTH_EASE } from "@/components/auth/auth-motion";
import { getAdminMe } from "@/lib/api/auth";
import { useAuthStore } from "@/lib/auth-store";
import { beginConsoleEntry, endConsoleEntry, runConsoleEntry } from "@/lib/console-entry";
import { browserZoneLocation } from "@/lib/geo/browser-zone-location";

/** 成功勾号停留多久再让卡片退场，让「登录成功」被看见 */
const SUCCESS_HOLD_MS = 450;

/** 本次会话是否已播过入场。登录 ↔ 注册来回切时直接就位，不重播 */
let entered = false;

type ConsoleEntry = {
  /**
   * 登录成功后进站：`commit` 写入会话（在进站标记之后调用，登录页的跳转守卫因此不抢跳），
   * 随后卡片退场，交给根布局里的 SignInBackdrop 播完整段进站镜头（俯冲 → 归位 → 从地球展开）。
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

/**
 * 登录 / 注册页的舞台：左上是网页字体排的宣传文案（`home-content.ts` 的 `signInPoster` 与 `metrics`），
 * 右侧是白色磨砂玻璃卡片（globals.css 的 `.auth-card`）。星空与地球不在这里，在根布局的
 * `SignInBackdrop`：它跳转后不卸载，进站镜头才能用同一颗地球连续播完。
 * 登录页固定深色、没有主题切换：根节点挂 `.dark`，卡片里的控件一律取深色令牌。
 *
 * 进站（`useConsoleEntry().enter`）：成功勾号停留片刻，卡片、文案、顶部的首页入口与版权退场；
 * 同时预取会话，控制台的会话校验屏不会闪出来；然后交给 SignInBackdrop（`runConsoleEntry`）。
 * 开了「减少动态效果」时直接跳转。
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
  const [replay] = useState(() => !entered);
  const [leaving, setLeaving] = useState(false);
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
      // 卡片退场的同时开始进站镜头；没有 SignInBackdrop（不该发生）就直接跳转
      if (!(await runConsoleEntry(target))) {
        router.replace(target);
        endConsoleEntry();
      }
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
      {/* 固定深色：根节点挂 .dark，卡片里的控件一律取深色令牌，不随全站主题切换。
          不铺底色：星空与地球在下层的 SignInBackdrop（z-0），这里 z-10 叠在上面 */}
      <div className="dark relative isolate z-10 min-h-svh text-foreground">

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
