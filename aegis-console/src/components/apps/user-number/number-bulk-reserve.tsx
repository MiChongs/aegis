"use client";

import { useState } from "react";
import { toast } from "sonner";
import { ConfirmActionDialog } from "@/components/users/detail/records/records-shared";
import { formatInt } from "@/components/users/detail/kit";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ApiError } from "@/lib/api-client";
import { NUMBER_LIMITS, type NumberRule } from "@/lib/api/user-number";
import { fromLocalInputValue } from "@/lib/datetime";
import { useBulkReserveNumbersMutation } from "@/lib/user-number-hooks";
import { ChipMultiSelect } from "./number-rule-shared";

const ALL_RULES = "__all__";

/**
 * 按位数批量保留短号（POST /holds/bulk）：选 1–4 位里的几种位数，可再按一条已保存的规则筛，
 * 这些位数里没人在用的号一次设为保留号。规则只认已保存的设置（后端按已保存的规则判命中）。
 */
export function BulkReserveDialog({
  appKey,
  rules,
  shortMax = NUMBER_LIMITS.shortMaxLength,
  open,
  onOpenChange
}: {
  appKey: string;
  rules?: NumberRule[] | null;
  shortMax?: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [lengths, setLengths] = useState<number[]>([]);
  const [rule, setRule] = useState(ALL_RULES);
  const [note, setNote] = useState("");
  const [expiresAt, setExpiresAt] = useState("");
  const reserve = useBulkReserveNumbersMutation(appKey);
  // 每种位数的号码总数（9 × 10^(n-1)），按规则筛之前的上限
  const upper = lengths.reduce((sum, length) => sum + 9 * 10 ** (length - 1), 0);

  const submit = async () => {
    try {
      const result = await reserve.mutateAsync({
        lengths,
        ...(rule !== ALL_RULES ? { rule } : {}),
        note: note.trim() || undefined,
        expiresAt: fromLocalInputValue(expiresAt) ?? null
      });
      const reserved = result.reserved?.length ?? 0;
      const skipped = result.skipped?.join("，");
      if (reserved) toast.success(`已保留 ${formatInt(reserved)} 个${skipped ? `，跳过 ${skipped}` : ""}`);
      else toast.error(skipped ? `没有保留新的号码（${skipped}）` : "没有可保留的号码");
      onOpenChange(false);
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "保留失败");
    }
  };

  return (
    <ConfirmActionDialog
      open={open}
      onOpenChange={onOpenChange}
      title="按位数保留短号"
      confirmLabel="保留"
      pending={reserve.isPending}
      disabled={!lengths.length}
      onConfirm={submit}
    >
      <div className="space-y-3">
        <div className="space-y-1.5">
          <div className="flex items-baseline justify-between">
            <Label className="text-xs">位数</Label>
            {lengths.length ? (
              <span className="text-[11px] text-muted-foreground">
                最多 {formatInt(upper)} 个{rule !== ALL_RULES ? "（再按规则筛）" : ""}
              </span>
            ) : null}
          </div>
          <ChipMultiSelect
            options={Array.from({ length: shortMax }, (_, i) => ({ value: i + 1, label: `${i + 1} 位` }))}
            value={lengths}
            onChange={setLengths}
          />
        </div>
        <div className="space-y-1.5">
          <Label className="text-xs">规则</Label>
          <Select value={rule} onValueChange={setRule}>
            <SelectTrigger size="sm" className="h-9 w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_RULES} className="text-xs">
                全部空闲号
              </SelectItem>
              {(rules ?? []).map((item) => (
                <SelectItem key={item.id} value={item.id} className="text-xs">
                  {item.name || item.id}
                  {!item.enabled ? <span className="ml-1 text-[10px] text-muted-foreground">已停用</span> : null}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label className="text-xs">备注</Label>
            <Input value={note} maxLength={200} placeholder="例如：短号统一预留" onChange={(event) => setNote(event.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label className="text-xs">到期时间</Label>
            <Input type="datetime-local" value={expiresAt} onChange={(event) => setExpiresAt(event.target.value)} />
          </div>
        </div>
      </div>
    </ConfirmActionDialog>
  );
}
