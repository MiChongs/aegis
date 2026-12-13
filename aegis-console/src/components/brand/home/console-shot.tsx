import Image from "next/image";
import { cn } from "@/lib/utils";

/**
 * 控制台真实页面的截图（`public/home/{name}-light|dark.webp`）。
 *
 * 截图取自控制台本身：本地起控制台、灌入示意数据后用无头 Chrome 按 1600×1000、
 * 1.5 倍像素截取，浅色深色各一张。两张都输出，由 `dark:` 切换显隐 ——
 * 主题在服务端未知，按 JS 取主题再选图会在水合那一帧闪成另一套颜色。
 * 控制台界面改版后按 CLAUDE.md「首页截图」一节重新截取。
 */
export type ConsoleShotName = "overview" | "identity" | "organization" | "commerce" | "risk";

const WIDTH = 2400;
const HEIGHT = 1500;

export function ConsoleShot({
  name,
  alt,
  className,
  priority = false,
  sizes = "(min-width: 1280px) 72rem, 92vw",
}: {
  name: ConsoleShotName;
  alt: string;
  className?: string;
  priority?: boolean;
  sizes?: string;
}) {
  const shared = {
    width: WIDTH,
    height: HEIGHT,
    sizes,
    quality: 90,
    priority,
    draggable: false,
    className: "size-full object-cover object-top",
  } as const;

  return (
    <figure
      className={cn(
        "relative overflow-hidden rounded-2xl border bg-card select-none",
        "shadow-[0_40px_120px_-40px_rgb(0_0_0/0.35)] dark:shadow-[0_40px_120px_-40px_rgb(0_0_0/0.8)]",
        className
      )}
    >
      <Image {...shared} src={`/home/${name}-light.webp`} alt={alt} className={cn(shared.className, "dark:hidden")} />
      <Image
        {...shared}
        src={`/home/${name}-dark.webp`}
        alt=""
        aria-hidden
        className={cn(shared.className, "hidden dark:block")}
      />
    </figure>
  );
}
