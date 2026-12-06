"use client";

/**
 * 用户详情 → 装扮。
 *
 * 版面：顶部一行概况（已佩戴、持有中、已结束或收回、会员与等级，右边「发放装扮」）；
 * 中间左边是客户端预览（照 App「我的」页资料卡，带暂停动画），右边是槽位格；下面是持有记录。
 * 各块在 ./cosmetics/ 下。按钮按 app:cosmetic:grant 显隐。
 */
import { useEffect, useState } from "react";
import NumberFlow from "@number-flow/react";
import { Archive, Crown, Gift, Pause, Play, Shirt, Sparkles } from "lucide-react";

import { ownershipState } from "@/components/apps/cosmetics/cosmetic-shared";
import { useNow } from "@/components/users/ban-form";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import type { CosmeticSlot } from "@/lib/api/cosmetics";
import type { AdminAppUserDetail } from "@/lib/api/types";
import { useAppKeyPermissionChecker } from "@/lib/app-permission-hooks";
import { useCosmeticCatalogQuery, useUserCosmeticsQuery } from "@/lib/cosmetic-hooks";

import { AssetGate, loadoutViews, membershipOf, useDesignUrls, useItemsById, usePlayback } from "./cosmetics/cosmetic-kit";
import { GrantDialog } from "./cosmetics/grant-dialog";
import { OwnershipList } from "./cosmetics/ownership-list";
import { ProfilePreview } from "./cosmetics/profile-preview";
import { SlotGrid } from "./cosmetics/slot-grid";
import { StateBlock, errorMessage } from "./kit";
import { Panel, StatTile } from "./user-detail-shared";

/** 预览卡宽度上限：手机「我的」页资料卡大致的宽度 */
const PREVIEW_MAX = 380;

export function UserCosmeticsTab({ appKey, userId, user }: { appKey: string; userId: number; user: AdminAppUserDetail }) {
  const query = useUserCosmeticsQuery(appKey, userId);
  const catalog = useCosmeticCatalogQuery(appKey).data;
  const { items, byId } = useItemsById(appKey);
  const can = useAppKeyPermissionChecker(appKey);
  const canGrant = can("app:cosmetic:grant");
  const now = useNow();
  const [playing, togglePlaying] = usePlayback();
  const [grant, setGrant] = useState<{ slot?: CosmeticSlot } | null>(null);
  const [previewRef, previewWidth] = useWidth<HTMLDivElement>();
  const data = query.data;
  const urls = useDesignUrls(data ? loadoutViews(data.loadout).map((view) => view.design) : []);

  if (query.isLoading) {
    return (
      <div className="flex flex-col gap-4" aria-busy>
        <Skeleton className="h-28 rounded-xl" />
        <div className="grid gap-4 lg:grid-cols-[minmax(0,420px)_minmax(0,1fr)]">
          <Skeleton className="h-72 rounded-xl" />
          <Skeleton className="h-72 rounded-xl" />
        </div>
        <Skeleton className="h-56 rounded-xl" />
      </div>
    );
  }
  if (query.isError || !data) {
    return (
      <Panel title="装扮" icon={<Shirt className="size-4" />}>
        <StateBlock kind="error" description={errorMessage(query.error)} onRetry={() => void query.refetch()} />
      </Panel>
    );
  }

  const nickname = user.nickname || user.profile?.nickname || user.account || `用户 #${userId}`;
  const avatarUrl = user.avatar || undefined;
  const number = typeof user.number === "string" && user.number ? user.number : undefined;
  const membership = membershipOf(user, data.facts, catalog);
  const badgeSlots = catalog?.settings?.badgeSlots ?? 3;
  const states = data.ownerships.map((row) => ownershipState(row, now));
  const live = states.filter((s) => s === "live").length;
  const revoked = states.filter((s) => s === "revoked").length;
  const ended = states.length - live;
  const permanent = data.ownerships.filter((row, i) => states[i] === "live" && !row.endsAt).length;
  const effective = data.equips.filter((row) => row.effective).length;
  const idle = data.equips.length - effective;
  const openGrant = (slot?: CosmeticSlot) => setGrant({ slot });

  return (
    <div className="flex flex-col gap-4">
      <Card className="gap-0 py-0">
        <div className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:px-5">
          <div className="grid flex-1 grid-cols-2 gap-3 lg:grid-cols-4">
            <StatTile
              label="已佩戴"
              icon={<Shirt className="size-3.5" />}
              tone={idle ? "warning" : "default"}
              value={<NumberFlow value={effective} locales="zh-CN" />}
              hint={idle ? `不生效 ${idle}` : undefined}
            />
            <StatTile
              label="持有中"
              icon={<Sparkles className="size-3.5" />}
              value={<NumberFlow value={live} locales="zh-CN" />}
              hint={permanent ? `永久 ${permanent}` : undefined}
            />
            <StatTile
              label="已结束或收回"
              icon={<Archive className="size-3.5" />}
              value={<NumberFlow value={ended} locales="zh-CN" />}
              hint={revoked ? `收回 ${revoked}` : undefined}
            />
            <StatTile
              label="会员与等级"
              icon={<Crown className="size-3.5" />}
              tone={membership.active ? "success" : "default"}
              value={`Lv.${data.facts.level}`}
              hint={membership.active ? [membership.title, membership.validity].filter(Boolean).join(" · ") : "非会员"}
            />
          </div>
          {canGrant ? (
            <Button className="shrink-0 self-start sm:self-center" onClick={() => openGrant()}>
              <Gift />
              发放装扮
            </Button>
          ) : null}
        </div>
      </Card>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,420px)_minmax(0,1fr)]">
        <Panel
          title="客户端预览"
          action={
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-pressed={!playing}
              aria-label={playing ? "暂停动画" : "播放动画"}
              title={playing ? "暂停动画" : "播放动画"}
              onClick={togglePlaying}
            >
              {playing ? <Pause /> : <Play />}
            </Button>
          }
          bodyClassName="flex justify-center bg-muted/30 py-6"
        >
          <div ref={previewRef} className="flex w-full justify-center">
            {previewWidth > 0 ? (
              <AssetGate urls={urls} rounded="rounded-2xl">
                <ProfilePreview
                  loadout={data.loadout}
                  avatarUrl={avatarUrl}
                  nickname={nickname}
                  number={number}
                  membership={membership}
                  playing={playing}
                  width={Math.min(previewWidth, PREVIEW_MAX)}
                />
              </AssetGate>
            ) : null}
          </div>
        </Panel>
        <SlotGrid
          appKey={appKey}
          userId={userId}
          equips={data.equips}
          loadout={data.loadout}
          byId={byId}
          catalog={catalog}
          badgeSlots={badgeSlots}
          canGrant={canGrant}
          nickname={nickname}
          avatarUrl={avatarUrl}
          number={number}
          membership={membership}
          playing={playing}
          onGrant={openGrant}
        />
      </div>

      <OwnershipList
        appKey={appKey}
        userId={userId}
        rows={data.ownerships}
        byId={byId}
        catalog={catalog}
        canGrant={canGrant}
        onGrant={() => openGrant()}
      />

      {grant ? (
        <GrantDialog
          appKey={appKey}
          userId={userId}
          nickname={nickname}
          avatarUrl={avatarUrl}
          number={number}
          membership={membership}
          loadout={data.loadout}
          badgeSlots={badgeSlots}
          items={items}
          catalog={catalog}
          initialSlot={grant.slot}
          playing={playing}
          onClose={() => setGrant(null)}
        />
      ) : null}
    </div>
  );
}

/** 元素的内容宽度（预览卡按它定尺寸，画布要数值宽度） */
function useWidth<T extends HTMLElement>(): [(el: T | null) => void, number] {
  const [node, setNode] = useState<T | null>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    if (!node) return;
    const observer = new ResizeObserver((entries) => {
      const next = Math.floor(entries[0]?.contentRect.width ?? 0);
      setWidth((prev) => (prev === next ? prev : next));
    });
    observer.observe(node);
    return () => observer.disconnect();
  }, [node]);
  return [setNode, width];
}
