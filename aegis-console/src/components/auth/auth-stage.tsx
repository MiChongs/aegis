"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { m, useReducedMotion } from "motion/react";
import { useQueryClient } from "@tanstack/react-query";
import { AegisMark } from "@/components/brand/aegis-mark";
import { signInPoster } from "@/components/brand/home/home-content";
import { currentGlobeLevel } from "@/components/overview/globe-level-store";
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
 * 登录 / 注册页的舞台：顶部是品牌标识与首页入口，左上是标题（`home-content.ts` 的 `signInPoster`），
 * 右侧是深色玻璃卡片（globals.css 的 `.auth-card`）。星空与地球不在这里，在根布局的
 * `SignInBackdrop`：它跳转后不卸载，进站镜头才能用同一颗地球连续播完。
 * 登录页固定深色、没有主题切换：根节点挂 `.dark`，卡片里的控件一律取深色令牌。
 *
 * 进站（`useConsoleEntry().enter`）：成功勾号停留片刻，卡片、文案、顶部的首页入口与版权退场；
 * 同时预取会话，控制台的会话校验屏不会闪出来；然后交给 SignInBackdrop（`runConsoleEntry`）。
 * 开了「减少动态效果」、没有显卡加速或地球尚未加载时直接跳转。
 */
export function AuthStage({
  footnote,
  children
}: {
  /** 版权声明：宽屏在顶部右侧，窄屏在页面末尾 */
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
    // 空闲时预热时区坐标与概览页代码，点登录时不必再等，俯冲期间主线程也更空
    const idle =
      window.requestIdleCallback?.(() => {
        void browserZoneLocation();
        router.prefetch("/overview");
      }) ?? 0;
    return () => window.cancelIdleCallback?.(idle);
  }, [router]);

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

      // 没有显卡加速（静态档）或地球还没加载出来时，镜头动画只会是一段卡顿，直接进入
      const level = currentGlobeLevel();
      if (reducedRef.current || level === null || level === 3) {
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
          <Leave leaving={leaving}>
            <m.header {...enterMotion(0.05, -8)} className="flex h-10 items-center justify-between text-white">
              <span className="flex items-center gap-2.5">
                <AegisMark className="size-7" />
                <span className="text-lg font-semibold tracking-[0.24em]" style={{ fontFamily: "var(--font-data)" }}>
                  AEGIS
                </span>
              </span>
              <span className="flex items-center gap-4 text-xs text-white/60">
                <p className="hidden sm:block">{footnote}</p>
                <Link href="/" className="transition-colors hover:text-white">
                  返回首页
                </Link>
              </span>
            </m.header>
          </Leave>

          <main className="flex flex-1 flex-col items-center gap-8 py-8 auth-wide:grid auth-wide:grid-cols-[minmax(0,1fr)_auto] auth-wide:items-start auth-wide:gap-16 auth-wide:py-0">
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
              className="relative w-full max-w-[420px] shrink-0 auth-wide:w-[420px] auth-wide:self-center"
            >
              <div className="auth-card relative rounded-3xl p-6 sm:p-9">{children}</div>
            </m.section>
          </main>

          <Leave leaving={leaving} className="sm:hidden">
            <p className="mx-auto w-fit rounded-full bg-[var(--auth-ink)]/60 px-3 py-1 text-[11px] text-white/70">{footnote}</p>
          </Leave>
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
 * 左侧标题与说明。标题逐行从遮罩下升起（外层 overflow-hidden，内层从 105% 升到 0）。
 * 字号同时受视口宽高约束，矮屏上整块文案仍在地平线以上。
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
    <div className="mx-auto w-full max-w-[420px] text-white auth-wide:mx-0 auth-wide:max-w-[680px]">
      <h1 className="text-[28px] leading-[1.2] font-semibold tracking-tight sm:text-[40px] auth-wide:text-[clamp(34px,min(3.7vw,6.4vh),60px)]">
        {[signInPoster.title, signInPoster.accent].map((line, index) => (
          <span key={line} className="block overflow-hidden pb-1">
            <m.span {...rise(0.2 + index * 0.12)} className="block">
              {line}
            </m.span>
          </span>
        ))}
      </h1>

      <m.p
        {...fade(0.5)}
        className="mt-3 text-sm leading-relaxed text-[var(--auth-silver)] auth-wide:mt-5 auth-wide:text-base"
      >
        {signInPoster.description}
      </m.p>
    </div>
  );
}

function delay(ms: number) {
  return new Promise<void>((resolve) => window.setTimeout(resolve, ms));
}
