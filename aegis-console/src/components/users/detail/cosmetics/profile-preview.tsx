"use client";

/**
 * 客户端预览：照 App「我的」页资料卡（MineProfileCard.kt）还原一个用户此刻的样子。
 *
 * - 戴资料卡时：资料卡铺满 196 高的整块并居中裁切 → 压一层 12% 的黑 → 右上号码标签或号码铭牌 →
 *   左下头像（64，头像框溢出到外面）、昵称样式加勋章（22）、会员标签或会员铭牌、有效期。
 * - 不戴资料卡时：一行头像加右侧三行（昵称加勋章 20、会员标签与号码、有效期）。
 * - 叠放顺序全部显式写 z：画布在最下，压暗层在中间，头像与文字在最上。头像框画在头像盒子之外，
 *   靠的是外层不裁切、同一层里后画；资料卡整块按圆角裁切，与客户端卡片一致。
 * - 会员铭牌只在有效会员时出现，并替换会员标签与有效期那一行；号码铭牌只在用户有号码时出现。
 */
import { Crown } from "lucide-react";

import { AvatarFrameCanvas, DesignCanvas, NameStyleCanvas } from "@/components/apps/cosmetics/cosmetic-canvas";
import { designDisplaySize } from "@/components/apps/cosmetics/renderer";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import type { CosmeticLoadout, CosmeticView } from "@/lib/api/cosmetics";
import { cn } from "@/lib/utils";

import type { Membership } from "./cosmetic-kit";

const CARD_HEIGHT = 196;
const AVATAR = 64;
const PLATE_HEIGHT = 26;
const NAME_SIZE = 18;
/** 资料卡上的文字阴影，与客户端 ON_ART_SHADOW 一致 */
const ON_ART_SHADOW = "0 1.5px 8px rgb(0 0 0 / 0.5)";

export function ProfilePreview({
  loadout,
  avatarUrl,
  nickname,
  number,
  membership,
  playing,
  width
}: {
  loadout: CosmeticLoadout;
  avatarUrl?: string;
  nickname: string;
  number?: string;
  membership: Membership;
  playing: boolean;
  width: number;
}) {
  const card = loadout.profileCard?.design ? loadout.profileCard : undefined;
  const onArt = Boolean(card);
  const vipPlate = membership.active && membership.validity && loadout.vipPlate?.design ? loadout.vipPlate : undefined;
  const idPlate = number && loadout.idPlate?.design ? loadout.idPlate : undefined;

  const avatar = (
    <PreviewAvatar frame={loadout.avatarFrame} avatarUrl={avatarUrl} nickname={nickname} onArt={onArt} playing={playing} />
  );
  const name = (
    <div className="flex min-w-0 items-center gap-1.5">
      {loadout.nameStyle?.design?.nameStyle ? (
        <NameStyleCanvas style={loadout.nameStyle.design.nameStyle} text={nickname} fontSize={NAME_SIZE} playing={playing} />
      ) : (
        <span
          className={cn("truncate font-semibold", onArt ? "text-white" : "text-foreground")}
          style={{ fontSize: NAME_SIZE, textShadow: onArt ? ON_ART_SHADOW : undefined }}
        >
          {nickname}
        </span>
      )}
      {(loadout.badges ?? []).map((badge) =>
        badge.design ? (
          <DesignCanvas key={badge.id} design={badge.design} width={onArt ? 22 : 20} playing={playing} label={badge.name} className="shrink-0" />
        ) : null
      )}
    </div>
  );
  const membershipTag = vipPlate ? (
    <Plate view={vipPlate} value={membership.validity ?? ""} tier={membership.title} playing={playing} />
  ) : (
    <Tag onArt={onArt} accent>
      <Crown className="size-3" aria-hidden />
      {membership.title}
    </Tag>
  );
  const numberTag = number ? (
    idPlate ? <Plate view={idPlate} value={number} playing={playing} label={`ID ${number}`} /> : <Tag onArt={onArt}>ID {number}</Tag>
  ) : null;
  const validity = !vipPlate && membership.validity ? membership.validity : null;

  return (
    <div className="overflow-hidden rounded-2xl border bg-card" style={{ width }}>
      {card ? (
        <div className="relative isolate" style={{ height: CARD_HEIGHT }}>
          <DesignCanvas
            design={card.design}
            width={width}
            height={CARD_HEIGHT}
            cover
            playing={playing}
            label={card.name}
            className="absolute inset-0 z-0"
          />
          <div className="absolute inset-0 z-[1] bg-black/12" aria-hidden />
          {numberTag ? <div className="absolute top-3.5 right-3.5 z-[2]">{numberTag}</div> : null}
          <div className="absolute inset-x-4 bottom-5 z-[2] flex items-center gap-3.5">
            {avatar}
            <div className="flex min-w-0 flex-1 flex-col gap-2">
              {name}
              <div className="flex min-w-0 items-center gap-2">
                {membershipTag}
                {validity ? (
                  <span className="truncate text-xs text-white/90" style={{ textShadow: ON_ART_SHADOW }}>
                    {validity}
                  </span>
                ) : null}
              </div>
            </div>
          </div>
        </div>
      ) : (
        <div className="flex items-center gap-3.5 px-4 pt-[18px] pb-4">
          {avatar}
          <div className="flex min-w-0 flex-1 flex-col gap-1.5">
            {name}
            <div className="flex flex-wrap items-center gap-1.5">
              {membershipTag}
              {numberTag}
            </div>
            {validity ? <span className="truncate text-xs text-muted-foreground">{validity}</span> : null}
          </div>
        </div>
      )}
    </div>
  );
}

function PreviewAvatar({
  frame,
  avatarUrl,
  nickname,
  onArt,
  playing
}: {
  frame?: CosmeticView;
  avatarUrl?: string;
  nickname: string;
  onArt: boolean;
  playing: boolean;
}) {
  if (frame?.design?.avatar) {
    return <AvatarFrameCanvas design={frame.design} size={AVATAR} avatarUrl={avatarUrl} playing={playing} label={`${nickname}的头像，${frame.name}`} />;
  }
  return (
    <Avatar
      className={cn(
        "shrink-0 ring-2 ring-offset-2 ring-offset-transparent",
        onArt ? "ring-white/70" : "ring-primary/25"
      )}
      style={{ width: AVATAR, height: AVATAR }}
    >
      <AvatarImage src={avatarUrl} alt={`${nickname}的头像`} />
      <AvatarFallback className="text-lg">{nickname.slice(0, 1)}</AvatarFallback>
    </Avatar>
  );
}

/** 铭牌：按高度定尺寸，宽度随文字伸缩（docs/cosmetics.md「铭牌」） */
export function Plate({ view, value, tier, playing, label }: { view: CosmeticView; value: string; tier?: string; playing: boolean; label?: string }) {
  const design = view.design!;
  const size = designDisplaySize(design, value, tier);
  const ratio = (size.width || 1) / (size.height || 1);
  return (
    <DesignCanvas
      design={design}
      width={PLATE_HEIGHT * ratio}
      height={PLATE_HEIGHT}
      plateValue={value}
      plateTier={tier}
      playing={playing}
      label={label ?? (tier ? `${tier} ${value}` : value)}
      className="shrink-0"
    />
  );
}

function Tag({ children, onArt, accent }: { children: React.ReactNode; onArt: boolean; accent?: boolean }) {
  return (
    <span
      className={cn(
        "inline-flex h-[22px] shrink-0 items-center gap-1 rounded-full px-2 text-[11px] font-medium",
        onArt ? "bg-black/35 text-white" : accent ? "bg-primary/10 text-primary" : "bg-muted text-muted-foreground"
      )}
    >
      {children}
    </span>
  );
}
