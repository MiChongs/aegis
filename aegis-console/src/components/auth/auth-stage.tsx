"use client";

import Image, { type StaticImageData } from "next/image";
import Link from "next/link";
import { useCallback, useEffect, useState, type PointerEvent, type ReactNode } from "react";
import { m, useMotionValue, useReducedMotion, useSpring } from "motion/react";
import darkLandscape from "@/assets/auth/aegis-sign-in-dark-landscape.jpg";
import darkPortrait from "@/assets/auth/aegis-sign-in-dark-portrait.jpg";
import lightLandscape from "@/assets/auth/aegis-sign-in-light-landscape.jpg";
import lightPortrait from "@/assets/auth/aegis-sign-in-light-portrait.jpg";
import { AegisMark } from "@/components/brand/aegis-mark";
import { AUTH_EASE } from "@/components/auth/auth-motion";
import { LoginThemeToggle } from "@/components/auth/login-theme-toggle";
import { cn } from "@/lib/utils";

/** 指针视差的最大位移（像素）。背景层四周各多铺出这么多（`auth-wide:-inset-[18px]`，改这里要同步改那里），平移时不会露边 */
const PARALLAX = 18;

/** 本次会话是否已播过入场。登录 ↔ 注册来回切时直接就位，不重播 */
let entered = false;

/**
 * 登录 / 注册页的舞台：Aegis 产品宣传图铺满全屏，实色卡片承载表单。
 *
 * 宣传图由 Codex 生成，四张：深浅两色 × 横竖两版。画面是等距视角的微缩城市：每栋玻璃楼代表一个
 * 应用租户，盾形琥珀玻璃穹顶罩住全城，用户光轨经发光大门进城，边上是雷达塔与金库（风控与资产）。
 * 文案取自首页 `home-content.ts`（定位、标题、副标题、四项可核对的数字）。
 * 横版文案与城市在左、右侧留白给卡片；竖版文案与城市在上、下半部留白给卡片。
 *
 * 选图与版式按同一个断点 `auth-wide`（≥1024px 且宽高比 ≥5:4，定义在 globals.css）：
 * 宽屏用横版、卡片靠右；手机与竖放的平板用竖版、卡片排在文案下方，背景固定不随页面滚动。
 * 四张同时挂载、全部 `loading="lazy"`，`display: none` 的那三张不会下载
 * （Next 文档 Image「Theme detection」一节的写法，多加了一维横竖）。
 *
 * 动效分三层，全部只动 transform：
 *   - 对焦：图片到位前显示 next/image 的模糊占位，到位后从 1.06 倍收拢到原尺寸；
 *   - 呼吸：CSS keyframes 让画面极慢地放大平移（`.auth-art-drift`）；
 *   - 视差：鼠标指针移动时整层轻微反向平移，弹簧插值，零 re-render。
 * 卡片边框上有两段暖铜流光（`.auth-card-frame`）。表单不等图片：首屏即入场。
 * `prefers-reduced-motion` 下只保留淡入。
 */
export function AuthStage({
  footnote,
  children
}: {
  /** 左下角的版权声明 */
  footnote: string;
  children: ReactNode;
}) {
  const reduced = useReducedMotion();
  const [replay] = useState(() => !entered);
  useEffect(() => {
    entered = true;
  }, []);
  const pointerX = useMotionValue(0);
  const pointerY = useMotionValue(0);
  const x = useSpring(pointerX, { stiffness: 60, damping: 20, mass: 0.6 });
  const y = useSpring(pointerY, { stiffness: 60, damping: 20, mass: 0.6 });

  const handlePointerMove = useCallback(
    (event: PointerEvent<HTMLDivElement>) => {
      if (reduced || event.pointerType !== "mouse") return;
      const { innerWidth, innerHeight } = window;
      pointerX.set(((event.clientX / innerWidth) * 2 - 1) * -PARALLAX);
      pointerY.set(((event.clientY / innerHeight) * 2 - 1) * -PARALLAX);
    },
    [pointerX, pointerY, reduced]
  );

  const enter = (delay: number, offset = 16) => {
    if (!replay) return { initial: false as const };
    return reduced
      ? { initial: { opacity: 0 }, animate: { opacity: 1 }, transition: { duration: 0.3, delay } }
      : {
          initial: { opacity: 0, y: offset },
          animate: { opacity: 1, y: 0 },
          transition: { duration: 0.8, delay, ease: AUTH_EASE }
        };
  };

  return (
    <div onPointerMove={handlePointerMove} className="relative isolate min-h-svh bg-background">
      {/* 固定在视口：竖版下卡片可能超出一屏，滚动时宣传图不跟着走 */}
      <div aria-hidden className="fixed inset-0 -z-10 overflow-hidden select-none">
        {/* 宽屏四周外扩 PARALLAX，视差平移时不露边；竖版没有指针视差，不外扩，左侧文案的边距不被吃掉 */}
        <m.div style={reduced ? undefined : { x, y }} className="absolute inset-0 auth-wide:-inset-[18px]">
          <div className="absolute inset-0 dark:hidden">
            <Art src={lightLandscape} orientation="landscape" reduced={reduced} />
            <Art src={lightPortrait} orientation="portrait" reduced={reduced} />
          </div>
          <div className="absolute inset-0 hidden dark:block">
            <Art src={darkLandscape} orientation="landscape" reduced={reduced} />
            <Art src={darkPortrait} orientation="portrait" reduced={reduced} />
          </div>
        </m.div>
      </div>

      <div className="relative z-10 flex min-h-svh flex-col px-5 pt-[max(1.25rem,env(safe-area-inset-top))] pb-[max(1.25rem,env(safe-area-inset-bottom))] sm:px-8 auth-wide:px-12">
        {/* 品牌标识由宣传图左上角承担，页眉只放主题切换；回首页的入口在页脚 */}
        <m.header {...enter(0.1, -10)} className="flex h-12 items-center justify-end">
          <LoginThemeToggle className="bg-card text-foreground/80 shadow-sm ring-1 ring-border hover:bg-card hover:text-foreground" />
        </m.header>

        {/*
          竖版：卡片排在宣传图文案下方。竖版图 941×1672，数字栏底边在图高 43% 处、城市底座在 53% 处，
          卡片从两者之间开始（压住底座下沿）；object-cover 的缩放取宽高两者的大值，
          图高 50% 的位置离视口顶 max(50svh, 88.8vw)，再减去页眉占的 5.5rem。
          手机上卡片会超出一屏，背景固定，滚动时只有卡片在动。
          宽屏：卡片垂直居中靠右，落在横版右侧留白里（横版文案只占左侧 35%，城市模型到 62%）。
        */}
        <main className="flex flex-1 items-start justify-center pt-[calc(max(50svh,88.8vw)-5.5rem)] pb-8 auth-wide:items-center auth-wide:justify-end auth-wide:py-10 auth-wide:pr-[4vw] auth-wide:xl:pr-[7vw]">
          <m.section
            {...(replay
              ? {
                  initial: reduced ? { opacity: 0 } : { opacity: 0, y: 28, scale: 0.97 },
                  animate: reduced ? { opacity: 1 } : { opacity: 1, y: 0, scale: 1 },
                  transition: reduced ? { duration: 0.3 } : { duration: 0.9, delay: 0.2, ease: AUTH_EASE }
                }
              : { initial: false as const })}
            className="auth-card-frame w-full max-w-[420px] rounded-[28px] p-px shadow-[0_40px_120px_-30px_rgba(0,0,0,0.55)] dark:shadow-[0_40px_120px_-30px_rgba(0,0,0,0.9)]"
          >
            <div className="auth-card relative rounded-[27px] bg-card p-7 sm:p-10">{children}</div>
          </m.section>
        </main>

        <m.footer
          {...enter(0.45, 10)}
          className="flex items-center justify-center gap-3 text-[11px] text-foreground/60 auth-wide:justify-start"
        >
          <Link href="/" className="inline-flex items-center gap-1.5 transition-colors hover:text-foreground">
            <AegisMark static className="size-3.5 text-[var(--home-accent)]" />
            Aegis 首页
          </Link>
          <span aria-hidden className="h-3 w-px bg-foreground/20" />
          <p>{footnote}</p>
        </m.footer>
      </div>
    </div>
  );
}

/**
 * 一张宣传图。外层决定横竖哪一版显示，`display: none` 的懒加载图片不发请求。
 * 对焦：next/image 的模糊占位先垫着，`onLoad` 之后从 1.06 倍收拢到原尺寸；
 * 收拢与呼吸分在两层，各自的 transform 互不覆盖。
 * 横版靠左裁切（文案在左，裁掉的是右侧留白）；竖版靠左上裁切（文案在左上）。
 * 缩放原点放在文案那一侧，放大时文案不会被推出视口。
 */
function Art({
  src,
  orientation,
  reduced
}: {
  src: StaticImageData;
  orientation: "landscape" | "portrait";
  reduced: boolean | null;
}) {
  const [loaded, setLoaded] = useState(false);
  const landscape = orientation === "landscape";
  return (
    <m.div
      initial={false}
      animate={reduced ? undefined : { scale: loaded ? 1 : 1.06 }}
      transition={{ duration: 2.4, ease: AUTH_EASE }}
      style={{ transformOrigin: landscape ? "0% 50%" : "0% 0%" }}
      className={cn("absolute inset-0", landscape ? "hidden auth-wide:block" : "auth-wide:hidden")}
    >
      <div
        className={cn(
          "absolute inset-0",
          landscape ? "origin-left" : "origin-top-left",
          reduced ? undefined : "auth-art-drift"
        )}
      >
        <Image
          src={src}
          alt=""
          fill
          sizes="100vw"
          quality={85}
          placeholder="blur"
          fetchPriority="high"
          onLoad={() => setLoaded(true)}
          className={cn("object-cover", landscape ? "object-left" : "object-[0%_0%]")}
        />
      </div>
    </m.div>
  );
}
