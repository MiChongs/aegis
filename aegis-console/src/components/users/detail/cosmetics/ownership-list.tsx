"use client";

/**
 * 持有记录：按状态（持有中 / 已结束 / 已收回）与槽位筛选，每行带静态预览图，持有中的可以收回。
 */
import { useState } from "react";
import { Gift, Loader2, Plus, Undo2 } from "lucide-react";
import { toast } from "sonner";

import {
  OWNERSHIP_STATE_META, SLOT_ORDER, ownershipState, rarityOf, slotLabel, sourceLabel, termText, type OwnershipStateKey,
} from "@/components/apps/cosmetics/cosmetic-shared";
import { useNow } from "@/components/users/ban-form";
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { CosmeticCatalog, CosmeticItem, CosmeticOwnership } from "@/lib/api/cosmetics";
import { useRevokeUserCosmeticMutation } from "@/lib/cosmetic-hooks";
import { formatShortDateTime } from "@/lib/datetime";

import { Pager, RecordTable, StateBlock, errorMessage, type Column } from "../kit";
import { QuickChips, Segmented } from "../user-assets-adjust";
import { Panel } from "../user-detail-shared";
import { CosmeticThumb } from "./cosmetic-kit";

const REVOKE_REASONS = ["误操作发放", "违规使用", "活动结束", "退款收回"];
const PAGE_SIZE = 10;
const STATES: OwnershipStateKey[] = ["live", "ended", "revoked"];
const STATE_LABEL: Record<OwnershipStateKey, string> = { live: "持有中", ended: "已结束", revoked: "已收回" };

export function OwnershipList({
  appKey,
  userId,
  rows,
  byId,
  catalog,
  canGrant,
  onGrant
}: {
  appKey: string;
  userId: number;
  rows: CosmeticOwnership[];
  byId: Map<number, CosmeticItem>;
  catalog?: CosmeticCatalog | null;
  canGrant: boolean;
  onGrant: () => void;
}) {
  const now = useNow();
  const revoke = useRevokeUserCosmeticMutation(appKey, userId);
  const [state, setState] = useState<OwnershipStateKey>("live");
  const [slot, setSlot] = useState("all");
  const [page, setPage] = useState(1);
  const [target, setTarget] = useState<CosmeticOwnership | null>(null);
  const [reason, setReason] = useState("");

  const counts = Object.fromEntries(STATES.map((key) => [key, rows.filter((row) => ownershipState(row, now) === key).length])) as Record<
    OwnershipStateKey,
    number
  >;
  const filtered = rows.filter((row) => ownershipState(row, now) === state && (slot === "all" || row.slot === slot));
  const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  const current = Math.min(page, pages);
  const visible = filtered.slice((current - 1) * PAGE_SIZE, current * PAGE_SIZE);
  const slots = SLOT_ORDER.filter((key) => rows.some((row) => row.slot === key));

  const submit = async () => {
    if (!target) return;
    try {
      await revoke.mutateAsync({ ownershipId: target.id, reason: reason.trim() });
      toast.success(`已收回「${target.cosmeticName || `#${target.cosmeticId}`}」`);
      setTarget(null);
    } catch (error) {
      toast.error(errorMessage(error, "收回失败"));
    }
  };

  const columns: Array<Column<CosmeticOwnership>> = [
    {
      id: "cosmetic",
      header: "装扮",
      cell: (row) => {
        const item = byId.get(row.cosmeticId);
        const name = row.cosmeticName || item?.name || `#${row.cosmeticId}`;
        const rarity = rarityOf(row.rarity ?? item?.rarity, catalog);
        return (
          <div className="flex min-w-0 items-center gap-2.5">
            <CosmeticThumb item={item} slot={row.slot} name={name} className="size-10" />
            <div className="flex min-w-0 flex-col">
              <span className="truncate text-sm">{name}</span>
              <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <span className="size-1.5 shrink-0 rounded-full" style={{ backgroundColor: rarity.color }} aria-hidden />
                {rarity.label}
                <span aria-hidden>·</span>
                {slotLabel(row.slot, catalog)}
              </span>
            </div>
          </div>
        );
      }
    },
    {
      id: "source",
      header: "来源",
      hideBelow: "md",
      cell: (row) => (
        <div className="flex min-w-0 flex-col">
          <span className="text-sm">{sourceLabel(row.source, catalog)}</span>
          {row.sourceRef || row.operator ? (
            <span className="max-w-[180px] truncate font-mono text-xs text-muted-foreground" title={row.sourceRef || row.operator}>
              {row.sourceRef || row.operator}
            </span>
          ) : null}
        </div>
      )
    },
    {
      id: "term",
      header: "期限",
      cell: (row) => (
        <div className="flex flex-col text-xs whitespace-nowrap tabular-nums">
          <span>{termText(row.durationDays)}</span>
          <span className="text-muted-foreground">
            {row.endsAt ? `${formatShortDateTime(row.startsAt)} → ${formatShortDateTime(row.endsAt)}` : `${formatShortDateTime(row.startsAt)} 起`}
          </span>
        </div>
      )
    },
    {
      id: "state",
      header: "状态",
      hideBelow: "sm",
      cell: (row) => {
        const meta = OWNERSHIP_STATE_META[ownershipState(row, now)];
        return (
          <div className="flex min-w-0 flex-col gap-0.5">
            <Badge variant={meta.variant} size="sm" className="w-fit">
              {meta.label}
            </Badge>
            {row.revokeReason ? <span className="max-w-[160px] truncate text-xs text-muted-foreground">{row.revokeReason}</span> : null}
          </div>
        );
      }
    },
    {
      id: "actions",
      header: <span className="sr-only">操作</span>,
      align: "right",
      width: "80px",
      cell: (row) =>
        canGrant && ownershipState(row, now) === "live" ? (
          <Button
            size="xs"
            variant="ghost"
            aria-label={`收回${row.cosmeticName || `#${row.cosmeticId}`}`}
            onClick={() => {
              setReason("");
              setTarget(row);
            }}
          >
            <Undo2 />
            收回
          </Button>
        ) : null
    }
  ];

  return (
    <Panel
      title="持有记录"
      bodyClassName="p-0"
      action={
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            value={state}
            onChange={(next) => {
              setState(next);
              setPage(1);
            }}
            options={STATES.map((key) => ({ value: key, label: STATE_LABEL[key], count: counts[key] }))}
            ariaLabel="持有状态"
          />
          <Select
            value={slot}
            onValueChange={(next) => {
              setSlot(next);
              setPage(1);
            }}
          >
            <SelectTrigger size="sm" className="h-8 w-28 text-xs" aria-label="槽位">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部槽位</SelectItem>
              {slots.map((key) => (
                <SelectItem key={key} value={key}>
                  {slotLabel(key, catalog)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      }
    >
      <RecordTable
        columns={columns}
        rows={visible}
        rowKey={(row) => row.id}
        empty={
          <StateBlock
            compact
            icon={Gift}
            title={`暂无${STATE_LABEL[state]}的装扮`}
            action={
              canGrant && state === "live" ? (
                <Button size="sm" variant="outline" onClick={onGrant}>
                  <Plus />
                  发放装扮
                </Button>
              ) : undefined
            }
          />
        }
        minWidth={520}
      />
      {filtered.length > PAGE_SIZE ? (
        <div className="border-t px-4 py-2 sm:px-5">
          <Pager page={current} limit={PAGE_SIZE} total={filtered.length} onPage={setPage} />
        </div>
      ) : null}
      <AlertDialog open={Boolean(target)} onOpenChange={(open) => !open && !revoke.isPending && setTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>收回「{target?.cosmeticName || `#${target?.cosmeticId}`}」？</AlertDialogTitle>
            <AlertDialogDescription>只收回这一条持有。</AlertDialogDescription>
          </AlertDialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor="cosmetic-revoke-reason" className="text-xs text-muted-foreground">
              收回原因
            </Label>
            <Input
              id="cosmetic-revoke-reason"
              value={reason}
              maxLength={128}
              onChange={(event) => setReason(event.target.value)}
              placeholder="选填"
            />
            <QuickChips items={REVOKE_REASONS} value={reason.trim()} onPick={setReason} />
          </div>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={revoke.isPending}>取消</AlertDialogCancel>
            <Button variant="destructive" onClick={() => void submit()} disabled={revoke.isPending}>
              {revoke.isPending ? <Loader2 className="animate-spin" /> : null}
              收回
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  );
}
