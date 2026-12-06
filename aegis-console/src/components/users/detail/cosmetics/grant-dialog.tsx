"use client";

/**
 * 发放装扮：左边按槽位筛选、可搜索的缩略图网格（上架中的装扮，用静态预览图，不下素材），
 * 右边是戴上之后的客户端预览（只取选中那一件的设计稿）、期限与「发放时佩戴」。
 */
import { useMemo, useState } from "react";
import { Gift, Loader2, Search } from "lucide-react";
import { toast } from "sonner";

import { SLOT_ORDER, rarityOf, slotLabel, termText } from "@/components/apps/cosmetics/cosmetic-shared";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import type { CosmeticCatalog, CosmeticItem, CosmeticLoadout, CosmeticSlot, CosmeticView } from "@/lib/api/cosmetics";
import { useCosmeticItemQuery, useGrantUserCosmeticMutation } from "@/lib/cosmetic-hooks";
import { cn } from "@/lib/utils";

import { errorMessage } from "../kit";
import { Segmented, type SegmentOption } from "../user-assets-adjust";
import { AssetGate, CosmeticThumb, loadoutViews, useDesignUrls, wearInto, type Membership } from "./cosmetic-kit";
import { ProfilePreview } from "./profile-preview";

type Term = "7" | "30" | "90" | "365" | "permanent" | "custom";
const TERMS: Array<SegmentOption<Term>> = [
  { value: "7", label: "7 天" },
  { value: "30", label: "30 天" },
  { value: "90", label: "90 天" },
  { value: "365", label: "1 年" },
  { value: "permanent", label: "永久" },
  { value: "custom", label: "自定义" }
];
const PREVIEW_WIDTH = 300;

export function GrantDialog({
  appKey,
  userId,
  nickname,
  avatarUrl,
  number,
  membership,
  loadout,
  badgeSlots,
  items,
  catalog,
  initialSlot,
  playing,
  onClose
}: {
  appKey: string;
  userId: number;
  nickname: string;
  avatarUrl?: string;
  number?: string;
  membership: Membership;
  loadout: CosmeticLoadout;
  badgeSlots: number;
  items: CosmeticItem[];
  catalog?: CosmeticCatalog | null;
  initialSlot?: CosmeticSlot;
  playing: boolean;
  onClose: () => void;
}) {
  const grant = useGrantUserCosmeticMutation(appKey, userId);
  const maxDays = catalog?.vocabulary?.limits?.maxGrantDays ?? 3650;
  const [slot, setSlot] = useState<CosmeticSlot | "all">(initialSlot ?? "all");
  const [keyword, setKeyword] = useState("");
  const [selectedId, setSelectedId] = useState(0);
  const [term, setTerm] = useState<Term>("30");
  const [days, setDays] = useState("30");
  const [equip, setEquip] = useState(Boolean(initialSlot));
  const count = Number(days);
  const daysValid = days !== "" && Number.isInteger(count) && count >= 0 && count <= maxDays;

  const active = useMemo(
    () =>
      items
        .filter((item) => item.status === "active")
        .sort((a, b) => SLOT_ORDER.indexOf(a.slot) - SLOT_ORDER.indexOf(b.slot) || a.sortOrder - b.sortOrder || a.id - b.id),
    [items]
  );
  const word = keyword.trim().toLowerCase();
  const visible = active.filter(
    (item) =>
      (slot === "all" || item.slot === slot) &&
      (!word || item.name.toLowerCase().includes(word) || item.code.toLowerCase().includes(word) || String(item.id) === word)
  );
  const slotOptions: Array<SegmentOption<CosmeticSlot | "all">> = [
    { value: "all", label: "全部", count: active.length },
    ...SLOT_ORDER.filter((key) => active.some((item) => item.slot === key)).map((key) => ({
      value: key,
      label: slotLabel(key, catalog),
      count: active.filter((item) => item.slot === key).length
    }))
  ];

  const selected = active.find((item) => item.id === selectedId);
  const detail = useCosmeticItemQuery(appKey, selected?.id ?? null, Boolean(selected));
  const view: CosmeticView | undefined =
    selected && detail.data?.design
      ? {
          id: selected.id,
          slot: selected.slot,
          code: selected.code,
          name: selected.name,
          rarity: selected.rarity,
          revision: selected.revision,
          preview: selected.preview,
          design: detail.data.design
        }
      : undefined;
  const worn = view ? wearInto(loadout, view, badgeSlots) : loadout;
  const urls = useDesignUrls(loadoutViews(worn).map((v) => v.design));
  const ready = Boolean(selected) && daysValid;

  const submit = async () => {
    if (!selected || !ready) return;
    try {
      const result = await grant.mutateAsync({ cosmeticId: selected.id, days: count, equip });
      const wornText = result.equipped ? "，已戴上" : equip ? "，没有空位或暂不能佩戴，未戴上" : "";
      if (result.alreadyPermanent) toast.info(`${nickname} 已永久持有「${result.cosmeticName}」${wornText}`);
      else toast.success(`已发放「${result.cosmeticName}」${termText(count)}${wornText}`);
      onClose();
    } catch (error) {
      toast.error(errorMessage(error, "发放失败"));
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && !grant.isPending && onClose()}>
      <DialogContent className="sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>发放装扮</DialogTitle>
          <DialogDescription>{nickname}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-5 md:grid-cols-[minmax(0,1fr)_auto]">
          <div className="flex min-w-0 flex-col gap-3">
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input
                value={keyword}
                onChange={(event) => setKeyword(event.target.value)}
                placeholder="搜索名称、编码或编号"
                aria-label="搜索装扮"
                className="pl-8"
              />
            </div>
            <Segmented value={slot} onChange={setSlot} options={slotOptions} ariaLabel="槽位" />
            <div
              role="radiogroup"
              aria-label="装扮"
              className="grid max-h-[22rem] grid-cols-3 content-start gap-2 overflow-y-auto pr-1 sm:grid-cols-4"
            >
              {visible.length === 0 ? (
                <p className="col-span-full py-10 text-center text-sm text-muted-foreground">暂无上架中的装扮</p>
              ) : (
                visible.map((item) => {
                  const rarity = rarityOf(item.rarity, catalog);
                  const checked = item.id === selectedId;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      role="radio"
                      aria-checked={checked}
                      onClick={() => setSelectedId(item.id)}
                      className={cn(
                        "flex min-w-0 flex-col gap-1.5 rounded-xl border p-2 text-left transition-colors outline-none",
                        "hover:bg-muted/50 focus-visible:ring-[3px] focus-visible:ring-ring/50",
                        checked && "border-primary bg-primary/5 ring-1 ring-primary"
                      )}
                    >
                      <CosmeticThumb item={item} slot={item.slot} className="h-16 w-full" />
                      <span className="truncate text-xs font-medium" title={item.name}>{item.name}</span>
                      <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
                        <span className="size-1.5 shrink-0 rounded-full" style={{ backgroundColor: rarity.color }} aria-hidden />
                        <span className="truncate">{rarity.label} · {slotLabel(item.slot, catalog)}</span>
                      </span>
                    </button>
                  );
                })
              )}
            </div>
          </div>

          <div className="flex flex-col gap-4" style={{ width: PREVIEW_WIDTH }}>
            <AssetGate urls={urls} rounded="rounded-2xl">
              <ProfilePreview
                loadout={worn}
                avatarUrl={avatarUrl}
                nickname={nickname}
                number={number}
                membership={membership}
                playing={playing}
                width={PREVIEW_WIDTH}
              />
            </AssetGate>
            {selected && detail.isLoading ? (
              <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Loader2 className="size-3 animate-spin" aria-hidden />
                读取设计稿
              </span>
            ) : null}
            <div className="flex flex-col gap-2">
              <Label className="text-xs text-muted-foreground">期限</Label>
              <Segmented
                value={term}
                onChange={(value) => {
                  setTerm(value);
                  if (value !== "custom") setDays(value === "permanent" ? "0" : value);
                }}
                options={TERMS}
                ariaLabel="期限"
              />
              {term === "custom" ? (
                <Input
                  autoFocus
                  value={days}
                  inputMode="numeric"
                  aria-label="天数"
                  placeholder="天数，0 为永久"
                  aria-invalid={!daysValid || undefined}
                  onChange={(event) => setDays(event.target.value.replace(/\D/g, ""))}
                />
              ) : null}
              {!daysValid ? <p className="text-xs text-amber-600 dark:text-amber-400">0 到 {maxDays} 天</p> : null}
            </div>
            <label className="flex items-center justify-between gap-3">
              <span className="text-sm">发放时佩戴</span>
              <Switch checked={equip} onCheckedChange={setEquip} aria-label="发放时佩戴" />
            </label>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={grant.isPending}>
            取消
          </Button>
          <Button onClick={() => void submit()} disabled={!ready || grant.isPending}>
            {grant.isPending ? <Loader2 className="animate-spin" /> : <Gift />}
            {ready ? `发放 ${termText(count)}` : "发放"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
