"use client";

/**
 * 用户详情「装扮」页签的公共件：会员文案（与 App「我的」页同一套口径）、动画开关、素材加载状态、静态缩略图。
 */
import { useMemo, useState } from "react";
import { useReducedMotion } from "motion/react";
import { RotateCw } from "lucide-react";

import { useImagesStatus } from "@/components/apps/cosmetics/cosmetic-canvas";
import { SLOT_META } from "@/components/apps/cosmetics/cosmetic-shared";
import { designAssetUrls, resolveAssetUrl, retryImages } from "@/components/apps/cosmetics/renderer";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { CosmeticCatalog, CosmeticItem, CosmeticLoadout, CosmeticSlot, CosmeticUserProfile, CosmeticView } from "@/lib/api/cosmetics";
import type { AdminAppUserDetail } from "@/lib/api/types";
import { useCosmeticItemsQuery } from "@/lib/cosmetic-hooks";
import { formatDate } from "@/lib/datetime";
import { cn } from "@/lib/utils";

export type SingleSlot = Exclude<CosmeticSlot, "badge">;

/** 单戴槽位在 Loadout 里的键 */
export const LOADOUT_KEY: Record<SingleSlot, Exclude<keyof CosmeticLoadout, "badges">> = {
  avatar_frame: "avatarFrame",
  profile_card: "profileCard",
  name_style: "nameStyle",
  id_plate: "idPlate",
  vip_plate: "vipPlate"
};

export function loadoutViews(loadout: CosmeticLoadout): CosmeticView[] {
  const singles = Object.values(LOADOUT_KEY).map((key) => loadout[key]);
  return [...singles, ...(loadout.badges ?? [])].filter((view): view is CosmeticView => Boolean(view));
}

/** 戴上一件装扮之后的 Loadout（发放弹窗的预览）；勋章放进第一个空位，满了替换最后一位 */
export function wearInto(loadout: CosmeticLoadout, view: CosmeticView, badgeSlots: number): CosmeticLoadout {
  if (view.slot !== "badge") return { ...loadout, [LOADOUT_KEY[view.slot]]: view };
  const badges = (loadout.badges ?? []).filter((badge) => badge.id !== view.id);
  const limit = Math.max(1, badgeSlots);
  return { ...loadout, badges: badges.length < limit ? [...badges, view] : [...badges.slice(0, limit - 1), view] };
}

/** 会员标签与有效期：文字与 App「我的」页一致（开通会员 / 会员 / 永久会员；永久有效 / 有效期至 / 长期有效） */
export type Membership = { active: boolean; title: string; validity: string | null };

export function membershipOf(user: AdminAppUserDetail, facts: CosmeticUserProfile["facts"], catalog?: CosmeticCatalog | null): Membership {
  const lifetime = Boolean(user.vipLifetimeAt);
  const active = facts.isVip;
  const tier = catalog?.tiers.find((spec) => facts.tierIds?.includes(spec.id))?.name;
  const title = active ? tier || (lifetime ? "永久会员" : "会员") : "开通会员";
  if (!active) return { active, title, validity: null };
  if (lifetime) return { active, title, validity: "永久有效" };
  if (user.vipExpireAt) return { active, title, validity: `有效期至 ${formatDate(user.vipExpireAt)}` };
  return { active, title, validity: "长期有效" };
}

/** 动画播放：系统开了减少动态时默认暂停，管理员可以手动切换 */
export function usePlayback(): [boolean, () => void] {
  const reduced = useReducedMotion();
  const [choice, setChoice] = useState<boolean | null>(null);
  const playing = choice ?? !reduced;
  return [playing, () => setChoice(!playing)];
}

/** 一组设计稿要用到的素材地址 */
export function useDesignUrls(designs: Array<CosmeticView["design"]>) {
  const key = designs.flatMap((design) => designAssetUrls(design)).join("\n");
  return useMemo(() => (key ? [...new Set(key.split("\n"))] : []), [key]);
}

/**
 * 素材加载状态罩在内容上：加载中盖一层同形的占位，失败时角上一个「重试」。
 * 内容始终渲染，素材到了渲染器自己会重画，罩层随状态撤掉。
 */
export function AssetGate({
  urls,
  children,
  className,
  rounded = "rounded-xl"
}: {
  urls: string[];
  children: React.ReactNode;
  className?: string;
  rounded?: string;
}) {
  const status = useImagesStatus(urls);
  return (
    <div className={cn("relative isolate", className)} aria-busy={status === "loading" || undefined}>
      {children}
      {status === "loading" ? <Skeleton className={cn("absolute inset-0 z-10", rounded)} /> : null}
      {status === "error" ? (
        <Button
          type="button"
          size="xs"
          variant="secondary"
          className="absolute right-2 bottom-2 z-10"
          onClick={() => retryImages(urls)}
        >
          <RotateCw />
          重试
        </Button>
      ) : null}
    </div>
  );
}

/** 全部装扮（含未上架），按编号查名字、稀有度与静态预览图 */
export function useItemsById(appKey: string) {
  const query = useCosmeticItemsQuery(appKey);
  const items = query.data;
  const byId = useMemo(() => new Map((items ?? []).map((item) => [item.id, item])), [items]);
  return { items: items ?? [], byId, loading: query.isLoading };
}

/** 静态预览图缩略图（列表与网格用，不取设计稿、不下素材）；没有预览图或加载失败时显示槽位图标 */
export function CosmeticThumb({
  item,
  slot,
  name,
  className
}: {
  item?: Pick<CosmeticItem, "preview" | "name"> | null;
  slot?: string;
  name?: string;
  className?: string;
}) {
  const src = item?.preview ? resolveAssetUrl(item.preview) : "";
  const [failed, setFailed] = useState("");
  const Icon = SLOT_META[slot as CosmeticSlot]?.icon ?? SLOT_META.badge.icon;
  return (
    <span className={cn("flex shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted/60", className)}>
      {src && failed !== src ? (
        // eslint-disable-next-line @next/next/no-img-element -- 存储代理地址，不经 next/image 优化
        <img
          src={src}
          alt={name ?? item?.name ?? ""}
          loading="lazy"
          decoding="async"
          className="max-h-full max-w-full object-contain"
          onError={() => setFailed(src)}
        />
      ) : (
        <Icon className="size-4 text-muted-foreground" aria-hidden />
      )}
    </span>
  );
}
