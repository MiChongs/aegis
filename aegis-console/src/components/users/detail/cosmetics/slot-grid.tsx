"use client";

/**
 * 槽位格：头像框、资料卡、昵称样式、号码铭牌、会员铭牌各一格，勋章按位置各一格。
 *
 * 生效的佩戴直接用 Loadout 里的设计稿实时渲染；戴着但不生效的（会员过期、下架等）Loadout 里没有，
 * 用装扮列表里的静态预览图并标出原因。空格可点，打开发放并预选这个槽位。
 */
import { useState } from "react";
import { Loader2, Plus, X } from "lucide-react";
import { toast } from "sonner";

import { AvatarFrameCanvas, DesignCanvas, NameStyleCanvas } from "@/components/apps/cosmetics/cosmetic-canvas";
import { RarityBadge, SLOT_META, reasonLabel, slotLabel } from "@/components/apps/cosmetics/cosmetic-shared";
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import type { CosmeticCatalog, CosmeticEquipRow, CosmeticItem, CosmeticLoadout, CosmeticSlot, CosmeticView } from "@/lib/api/cosmetics";
import { useUnequipUserCosmeticMutation } from "@/lib/cosmetic-hooks";
import { cn } from "@/lib/utils";

import { errorMessage } from "../kit";
import { Panel } from "../user-detail-shared";
import { AssetGate, CosmeticThumb, LOADOUT_KEY, useDesignUrls, type Membership, type SingleSlot } from "./cosmetic-kit";
import { Plate } from "./profile-preview";

const SINGLE_SLOTS: SingleSlot[] = ["avatar_frame", "profile_card", "name_style", "id_plate", "vip_plate"];

type Tile = { slot: CosmeticSlot; position: number; row?: CosmeticEquipRow; view?: CosmeticView };

function buildTiles(equips: CosmeticEquipRow[], loadout: CosmeticLoadout, badgeSlots: number): Tile[] {
  const singles = SINGLE_SLOTS.map((slot) => {
    const row = equips.find((r) => r.slot === slot);
    const view = loadout[LOADOUT_KEY[slot]];
    return { slot, position: 0, row, view: row && view?.id === row.cosmeticId ? view : undefined };
  });
  const badgeRows = equips.filter((r) => r.slot === "badge");
  const count = Math.max(badgeSlots, ...badgeRows.map((r) => r.position + 1), 0);
  const badges = Array.from({ length: count }, (_, position) => {
    const row = badgeRows.find((r) => r.position === position);
    const view = row ? (loadout.badges ?? []).find((b) => b.id === row.cosmeticId) : undefined;
    return { slot: "badge" as const, position, row, view };
  });
  return [...singles, ...badges];
}

/** 工坊作品服务端会在名字后缀「（工坊作品）」 */
function equipName(row: CosmeticEquipRow) {
  if (!row.name) return `#${row.cosmeticId}`;
  return row.workshop ? row.name.replace(/（工坊作品）$/, "") : row.name;
}

export function SlotGrid({
  appKey,
  userId,
  equips,
  loadout,
  byId,
  catalog,
  badgeSlots,
  canGrant,
  nickname,
  avatarUrl,
  number,
  membership,
  playing,
  onGrant,
  className
}: {
  appKey: string;
  userId: number;
  equips: CosmeticEquipRow[];
  loadout: CosmeticLoadout;
  byId: Map<number, CosmeticItem>;
  catalog?: CosmeticCatalog | null;
  badgeSlots: number;
  canGrant: boolean;
  nickname: string;
  avatarUrl?: string;
  number?: string;
  membership: Membership;
  playing: boolean;
  onGrant: (slot: CosmeticSlot) => void;
  className?: string;
}) {
  const unequip = useUnequipUserCosmeticMutation(appKey, userId);
  const [target, setTarget] = useState<{ slot: CosmeticSlot; position: number; label: string } | null>(null);
  const tiles = buildTiles(equips, loadout, badgeSlots);
  const badgeCount = equips.filter((r) => r.slot === "badge").length;

  const submit = async () => {
    if (!target) return;
    try {
      await unequip.mutateAsync({ slot: target.slot, position: target.position });
      toast.success(`已摘下${target.label}`);
      setTarget(null);
    } catch (error) {
      toast.error(errorMessage(error, "摘下失败"));
    }
  };

  return (
    <Panel
      title="佩戴"
      className={className}
      action={
        canGrant && badgeCount > 1 ? (
          <Button size="xs" variant="outline" onClick={() => setTarget({ slot: "badge", position: -1, label: "全部勋章" })}>
            摘下全部勋章
          </Button>
        ) : null
      }
      bodyClassName="p-4 sm:p-5"
    >
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 2xl:grid-cols-4" aria-label="佩戴">
        {tiles.map((tile) => {
          const label = tile.slot === "badge" ? `${slotLabel("badge", catalog)} ${tile.position + 1}` : slotLabel(tile.slot, catalog);
          return (
            <li key={`${tile.slot}-${tile.position}`} className="min-w-0">
              {tile.row ? (
                <FilledTile
                  tile={tile as Tile & { row: CosmeticEquipRow }}
                  label={label}
                  item={byId.get(tile.row.cosmeticId)}
                  catalog={catalog}
                  canGrant={canGrant}
                  nickname={nickname}
                  avatarUrl={avatarUrl}
                  number={number}
                  membership={membership}
                  playing={playing}
                  onUnequip={() => setTarget({ slot: tile.slot, position: tile.position, label: `「${equipName(tile.row!)}」` })}
                />
              ) : (
                <EmptyTile slot={tile.slot} label={label} onGrant={canGrant ? () => onGrant(tile.slot) : undefined} />
              )}
            </li>
          );
        })}
      </ul>
      <AlertDialog open={Boolean(target)} onOpenChange={(open) => !open && !unequip.isPending && setTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>摘下{target?.label}？</AlertDialogTitle>
            <AlertDialogDescription>持有记录不变，用户可以重新戴上。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={unequip.isPending}>取消</AlertDialogCancel>
            <Button onClick={() => void submit()} disabled={unequip.isPending}>
              {unequip.isPending ? <Loader2 className="animate-spin" /> : null}
              摘下
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  );
}

function FilledTile({
  tile,
  label,
  item,
  catalog,
  canGrant,
  nickname,
  avatarUrl,
  number,
  membership,
  playing,
  onUnequip
}: {
  tile: Tile & { row: CosmeticEquipRow };
  label: string;
  item?: CosmeticItem;
  catalog?: CosmeticCatalog | null;
  canGrant: boolean;
  nickname: string;
  avatarUrl?: string;
  number?: string;
  membership: Membership;
  playing: boolean;
  onUnequip: () => void;
}) {
  const { row, view } = tile;
  const name = equipName(row);
  const urls = useDesignUrls([view?.design]);
  const rarity = view?.rarity ?? item?.rarity;
  return (
    <div className={cn("relative flex h-full flex-col overflow-hidden rounded-xl border bg-card", !row.effective && "border-dashed")}>
      <AssetGate urls={urls} rounded="rounded-none" className="flex h-24 items-center justify-center overflow-hidden bg-muted/40">
        {view?.design ? (
          <LiveThumb view={view} nickname={nickname} avatarUrl={avatarUrl} number={number} membership={membership} playing={playing} />
        ) : (
          <CosmeticThumb item={item} slot={tile.slot} name={name} className="size-16 bg-transparent opacity-60" />
        )}
      </AssetGate>
      <div className="flex min-w-0 flex-1 flex-col gap-1 px-3 py-2">
        <span className="text-[11px] text-muted-foreground">{label}</span>
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-sm font-medium" title={name}>{name}</span>
          {rarity ? <RarityBadge rarity={rarity} catalog={catalog} className="shrink-0" /> : null}
        </span>
        {!row.effective ? (
          <span className="text-[11px] text-amber-600 dark:text-amber-400">{reasonLabel(row.reason) || "不生效"}</span>
        ) : row.workshop ? (
          <span className="text-[11px] text-muted-foreground">工坊作品</span>
        ) : null}
      </div>
      {canGrant ? (
        <Button
          type="button"
          size="icon-xs"
          variant="secondary"
          className="absolute top-1.5 right-1.5 z-20"
          aria-label={`摘下${name}`}
          title="摘下"
          onClick={onUnequip}
        >
          <X />
        </Button>
      ) : null}
    </div>
  );
}

function LiveThumb({
  view,
  nickname,
  avatarUrl,
  number,
  membership,
  playing
}: {
  view: CosmeticView;
  nickname: string;
  avatarUrl?: string;
  number?: string;
  membership: Membership;
  playing: boolean;
}) {
  const design = view.design!;
  switch (view.slot) {
    case "avatar_frame":
      return <AvatarFrameCanvas design={design} size={48} avatarUrl={avatarUrl} playing={playing} label={view.name} />;
    case "profile_card":
      return <DesignCanvas design={design} width={240} height={96} cover playing={playing} label={view.name} className="shrink-0" />;
    case "name_style":
      return design.nameStyle ? (
        <NameStyleCanvas style={design.nameStyle} text={nickname} fontSize={16} playing={playing} />
      ) : null;
    case "id_plate":
      return <Plate view={view} value={number || "66666"} playing={playing} label={view.name} />;
    case "vip_plate":
      return <Plate view={view} value={membership.validity || "永久有效"} tier={membership.title} playing={playing} label={view.name} />;
    default:
      return <DesignCanvas design={design} width={48} playing={playing} label={view.name} />;
  }
}

function EmptyTile({ slot, label, onGrant }: { slot: CosmeticSlot; label: string; onGrant?: () => void }) {
  const Icon = SLOT_META[slot].icon;
  const body = (
    <>
      <span className="flex h-24 w-full items-center justify-center text-muted-foreground/70">
        <Icon className="size-6" aria-hidden />
      </span>
      <span className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left">
        <span className="flex flex-col gap-1">
          <span className="text-[11px] text-muted-foreground">{label}</span>
          <span className="text-sm text-muted-foreground">空</span>
        </span>
        {onGrant ? <Plus className="size-4 text-muted-foreground" aria-hidden /> : null}
      </span>
    </>
  );
  const base = "flex h-full w-full flex-col overflow-hidden rounded-xl border border-dashed bg-muted/20";
  return onGrant ? (
    <button
      type="button"
      onClick={onGrant}
      aria-label={`给${label}发放装扮`}
      className={cn(base, "transition-colors outline-none hover:bg-muted/50 focus-visible:ring-[3px] focus-visible:ring-ring/50")}
    >
      {body}
    </button>
  ) : (
    <div className={base}>{body}</div>
  );
}
