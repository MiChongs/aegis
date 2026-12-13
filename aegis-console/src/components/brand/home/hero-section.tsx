"use client";

import { useMemo, useRef, useSyncExternalStore } from "react";
import Link from "next/link";
import { GrainGradient } from "@paper-design/shaders-react";
import { ArrowRight } from "lucide-react";
import { m, useReducedMotion, useScroll, useTransform } from "motion/react";
import { Button } from "@/components/ui/button";
import { ConsoleShot } from "@/components/brand/home/console-shot";
import { hero } from "@/components/brand/home/home-content";
import { usePinned, useWillChange } from "@/components/brand/home/scroll";
import { MaskLine, TEXT_EASE } from "@/components/brand/home/visuals";
import { useAuthStore } from "@/lib/auth-store";

/* ── 首屏着色器取色 ──
   淡紫双色 GrainGradient 静帧（speed=0，本身不动画），底部再以一层渐变融回
   页面背景。色值全部来自 globals.css 的令牌，深浅两套各给一份：浅色是浅底上
   的淡紫，深色是近黑底上的深紫。深色若沿用浅色那两档，贴角色块会亮过前景字，
   标题、说明与顶栏右侧的按钮一起糊掉。 */
const HERO_SHADER_TOKENS = ["--background", "--home-hero-ring", "--home-hero-core"] as const;

/**
 * 盯 `<html>` 的 class，主题一换就重新取色。
 *
 * 不用 next-themes 的 `resolvedTheme` 驱动：它把 class 写到 DOM 是在
 * Provider 自己的 effect 里，而子组件的 effect 先于父组件执行 ——
 * 在 effect 里读到的永远是切换**前**那套颜色（表现为切到深色后首屏
 * 还是浅底，白字压在浅底上整段消失）。MutationObserver 回调发生在
 * class 真正落到 DOM 之后，不依赖 React 的执行顺序。
 */
function subscribeRootClass(onChange: () => void) {
  const observer = new MutationObserver(onChange);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
  return () => observer.disconnect();
}

const shaderColorCache = new Map<string, string>();

/**
 * 任意 CSS 颜色 → `rgba(r, g, b, a)`。
 *
 * 着色器只解析 #hex / rgb() / hsl()，而令牌哪天换成 oklch()（shadcn 新版的
 * 默认写法）它会静默退回黑色。画一个像素再读回来，浏览器认得的写法就都能用。
 */
function toShaderColor(value: string) {
  const cached = shaderColorCache.get(value);
  if (cached) return cached;
  const context = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  if (!context) return value;
  context.fillStyle = value;
  context.fillRect(0, 0, 1, 1);
  const [r, g, b, a] = context.getImageData(0, 0, 1, 1).data;
  const color = `rgba(${r}, ${g}, ${b}, ${Math.round((a / 255) * 1000) / 1000})`;
  shaderColorCache.set(value, color);
  return color;
}

/** 快照是拼接后的字符串：值不变时引用也不变，useSyncExternalStore 才不会反复重渲 */
function readHeroPalette() {
  const computed = getComputedStyle(document.documentElement);
  return HERO_SHADER_TOKENS.map((token) =>
    toShaderColor(computed.getPropertyValue(token).trim())
  ).join("|");
}

/** 服务端与水合那一帧返回 null：着色器只在浏览器里挂载，挂上之后再淡入 */
function useHeroPalette() {
  const snapshot = useSyncExternalStore(subscribeRootClass, readHeroPalette, () => null);
  return useMemo(() => {
    if (!snapshot) return null;
    const [back, ring, core] = snapshot.split("|");
    return { back, colors: [ring, core] };
  }, [snapshot]);
}

function HeroBackdrop() {
  const palette = useHeroPalette();
  return (
    <>
      {/* 着色器底层：取到主题色再挂载，SSR 输出与首帧一致，挂载后淡入 */}
      {palette ? (
        <GrainGradient
          aria-hidden
          className="pointer-events-none absolute inset-0 animate-in fade-in duration-1000"
          colors={palette.colors}
          colorBack={palette.back}
          softness={0.51}
          intensity={0.5}
          noise={0.25}
          shape="corners"
          speed={0}
          scale={1.04}
          rotation={184}
        />
      ) : null}
      {/* 底部融回页面背景：首屏与下一幕之间不留硬边 */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-x-0 bottom-0 h-1/2 bg-gradient-to-t from-background via-background/80 to-transparent"
      />
    </>
  );
}

/** 标题、说明与两个入口。页面载入时自下而上入场一次 */
function HeroCopy() {
  const reduced = useReducedMotion();
  const hydrated = useAuthStore((state) => state.hydrated);
  const accessToken = useAuthStore((state) => state.accessToken);
  const authenticated = hydrated && Boolean(accessToken);

  const rise = (delay: number) =>
    reduced
      ? {}
      : {
          initial: { opacity: 0, y: 24 },
          animate: { opacity: 1, y: 0 },
          transition: { duration: 0.9, ease: TEXT_EASE, delay },
        };

  return (
    <div className="mx-auto flex max-w-3xl flex-col items-center px-5 text-center">
      {/* 中文大标题不收紧字距：tracking-tight 是给拉丁字形留的，
          汉字方块字挤在一起只会糊成一版，这里给一点正字距透气。 */}
      <h1 className="text-[clamp(2.25rem,6vw,4.75rem)] leading-[1.15] font-semibold tracking-[0.02em]">
        <MaskLine delay={0.1}>{hero.title}</MaskLine>
        <MaskLine delay={0.22} className="text-(--home-hero-ink)">
          {hero.titleAccent}
        </MaskLine>
      </h1>

      <m.p
        {...rise(0.45)}
        className="mt-5 max-w-xl text-sm leading-relaxed text-pretty text-(--home-hero-muted) md:text-lg"
      >
        {hero.description}
      </m.p>

      <m.div {...rise(0.6)} className="mt-8 flex flex-wrap justify-center gap-3 max-sm:w-full max-sm:flex-col">
        <Button asChild size="lg" className="rounded-full">
          <Link href={authenticated ? "/overview" : "/login"}>
            {authenticated ? hero.primary.authed : hero.primary.guest}
            <ArrowRight />
          </Link>
        </Button>
        <Button asChild size="lg" variant="outline" className="rounded-full bg-background/60">
          <Link href={hero.secondary.href}>{hero.secondary.label}</Link>
        </Button>
      </m.div>
    </div>
  );
}

/**
 * 截图的尺寸：宽度取视口宽、版心上限与「视口高度换算出的宽度」三者最小，
 * 放平铺满时上下都留得出顶栏与呼吸空间。比例与截图本身（1600×1000）一致。
 */
const PREVIEW_SIZE = "aspect-[16/10] w-[min(92vw,72rem,calc((100svh-7rem)*1.6))]";

/**
 * 第一幕：首屏。
 *
 * 舞台钉住期间（宽屏 230vh、窄屏 170vh 的滚动距离）：
 * - 进度 0 → 0.3：标题组上移、略微缩小并淡出；
 * - 进度 0 → 0.65：控制台概览截图从视口下半部升到正中，倾角 24° 转平，0.84 倍放大到原尺寸；
 * - 进度 0.65 → 1：画面停在正中，留给访客看清。
 *
 * 顶栏是透明玻璃，首屏用负外边距拉到顶栏底下，着色器从页面最上沿开始。
 * 「减少动态效果」下不钉住，标题与放平的画面上下排列。
 */
export function HeroSection() {
  const pinned = usePinned();
  const ref = useRef<HTMLElement>(null);
  const willChange = useWillChange(ref);
  const { scrollYProgress } = useScroll({ target: ref, offset: ["start start", "end end"] });

  const copyOpacity = useTransform(scrollYProgress, [0, 0.3], [1, 0]);
  const copyY = useTransform(scrollYProgress, [0, 0.3], [0, -80]);
  const copyScale = useTransform(scrollYProgress, [0, 0.3], [1, 0.96]);
  // 标题层叠在画面之上，按钮才点得到；淡出后不再接收点击，免得透明按钮挡住画面
  const copyPointer = useTransform(copyOpacity, (value) => (value < 0.1 ? "none" : "auto"));
  const previewY = useTransform(scrollYProgress, [0, 0.65], ["46svh", "0svh"]);
  const previewRotate = useTransform(scrollYProgress, [0, 0.65], [24, 0]);
  const previewScale = useTransform(scrollYProgress, [0, 0.65], [0.84, 1]);

  if (!pinned) {
    return (
      <section ref={ref} className="relative -mt-12 overflow-hidden md:-mt-11">
        <HeroBackdrop />
        <div className="relative flex flex-col items-center gap-14 pt-36 pb-20 md:pt-44">
          <HeroCopy />
          <ConsoleShot name="overview" alt={hero.shotAlt} priority className={PREVIEW_SIZE} />
        </div>
      </section>
    );
  }

  return (
    <section ref={ref} className="relative -mt-12 h-[170vh] md:-mt-11 md:h-[230vh]">
      <div className="sticky top-0 h-svh overflow-hidden">
        <HeroBackdrop />

        <m.div
          className="absolute inset-x-0 top-[15svh] z-10 md:top-[17svh]"
          style={{ opacity: copyOpacity, y: copyY, scale: copyScale, pointerEvents: copyPointer }}
        >
          <HeroCopy />
        </m.div>

        <div className="absolute top-[calc(50%+1.5rem)] left-1/2 -translate-x-1/2 -translate-y-1/2">
          <m.div
            className={PREVIEW_SIZE}
            style={{
              willChange,
              y: previewY,
              rotateX: previewRotate,
              scale: previewScale,
              transformPerspective: 1600,
            }}
          >
            <ConsoleShot name="overview" alt={hero.shotAlt} priority className="size-full" />
          </m.div>
        </div>
      </div>
    </section>
  );
}
