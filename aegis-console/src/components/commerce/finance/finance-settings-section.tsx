"use client";

import { useState } from "react";
import { Loader2, RotateCcw, Save } from "lucide-react";
import { toast } from "sonner";
import { AmountInput } from "@/components/commerce/wallet-config-fields";
import { errorText } from "@/components/releases/release-shared";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { FinanceSettings, FinanceSettingsView } from "@/lib/api/finance";
import { useFinanceSettingsQuery, useUpdateFinanceSettingsMutation } from "@/lib/finance-hooks";
import { Blank, Panel } from "./finance-kit";

/** 手续费、税率与月度目标：只影响报表怎么算，不影响实际收款 */
export function FinanceSettingsSection({ appKey, canEdit }: { appKey: string; canEdit: boolean }) {
  const query = useFinanceSettingsQuery(appKey);
  if (query.isPending) {
    return (
      <Panel title="财务设置">
        <Skeleton className="h-48 w-full" />
      </Panel>
    );
  }
  if (!query.data) {
    return (
      <Panel title="财务设置">
        <div className="flex h-40 flex-col items-center justify-center gap-3">
          <p className="text-sm text-muted-foreground">加载失败</p>
          <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
            重试
          </Button>
        </div>
      </Panel>
    );
  }
  // 保存或换应用后以服务端的值重挂
  return <SettingsForm key={`${appKey}:${JSON.stringify(query.data.settings)}`} appKey={appKey} view={query.data} canEdit={canEdit} />;
}

type FeeDraft = { rate: string; fixed: string; refundReturnsFee: boolean };
type Draft = { fees: Record<string, FeeDraft>; taxRate: string; monthlyTarget: string };

const text = (value?: number) => (value ? String(value) : "");

function draftOf({ settings, methods }: FinanceSettingsView): Draft {
  return {
    fees: Object.fromEntries(
      methods.map(({ method }) => {
        const rule = settings.fees?.[method];
        return [method, { rate: text(rule?.rate), fixed: text(rule?.fixed), refundReturnsFee: rule?.refundReturnsFee ?? false }];
      })
    ),
    taxRate: text(settings.taxRate),
    monthlyTarget: text(settings.monthlyTarget)
  };
}

const percentOk = (value: string) => value === "" || (Number.isFinite(Number(value)) && Number(value) <= 100);
const amountOk = (value: string) => value === "" || Number.isFinite(Number(value));

function SettingsForm({ appKey, view, canEdit }: { appKey: string; view: FinanceSettingsView; canEdit: boolean }) {
  const saved = draftOf(view);
  const [draft, setDraft] = useState(saved);
  const mutation = useUpdateFinanceSettingsMutation(appKey);
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved);
  const valid =
    percentOk(draft.taxRate) &&
    amountOk(draft.monthlyTarget) &&
    Object.values(draft.fees).every((fee) => percentOk(fee.rate) && amountOk(fee.fixed));
  const locked = !canEdit || mutation.isPending;

  const setFee = (method: string, patch: Partial<FeeDraft>) =>
    setDraft((current) => ({ ...current, fees: { ...current.fees, [method]: { ...current.fees[method]!, ...patch } } }));

  async function save() {
    const payload: FinanceSettings = {
      // 目录里已经没有的渠道也带回去，历史订单仍按原费率算
      fees: {
        ...(view.settings.fees ?? {}),
        ...Object.fromEntries(
          Object.entries(draft.fees).map(([method, fee]) => [
            method,
            { rate: Number(fee.rate) || 0, fixed: Number(fee.fixed) || 0, refundReturnsFee: fee.refundReturnsFee }
          ])
        )
      },
      taxRate: Number(draft.taxRate) || 0,
      monthlyTarget: Number(draft.monthlyTarget) || 0
    };
    try {
      await mutation.mutateAsync(payload);
      toast.success("已保存");
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
    }
  }

  return (
    <Panel
      title="财务设置"
      flush
      action={
        canEdit ? (
          <div className="flex items-center gap-2">
            <Button variant="ghost" size="sm" disabled={!dirty || mutation.isPending} onClick={() => setDraft(saved)}>
              <RotateCcw className="size-3.5" />
              还原
            </Button>
            <Button size="sm" disabled={!dirty || !valid || mutation.isPending} onClick={() => void save()}>
              {mutation.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
              保存
            </Button>
          </div>
        ) : null
      }
    >
      <div className="border-t px-5 py-4">
        <div className="grid gap-4 sm:max-w-xl sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label className="text-xs">月度净收入目标</Label>
          <AmountInput
            value={draft.monthlyTarget}
            placeholder="不设"
            disabled={locked}
            invalid={!amountOk(draft.monthlyTarget)}
            onChange={(monthlyTarget) => setDraft((current) => ({ ...current, monthlyTarget }))}
          />
        </div>
        <div className="space-y-1.5">
          <Label className="text-xs">综合税率（价内）</Label>
          <AmountInput
            value={draft.taxRate}
            suffix="%"
            placeholder="0"
            disabled={locked}
            invalid={!percentOk(draft.taxRate)}
            onChange={(taxRate) => setDraft((current) => ({ ...current, taxRate }))}
          />
        </div>
        </div>
      </div>
      <div className="border-t">
        {view.methods.length ? (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="h-10 pl-5 text-xs font-medium text-muted-foreground">渠道手续费</TableHead>
                <TableHead className="h-10 text-xs font-medium text-muted-foreground">费率</TableHead>
                <TableHead className="h-10 text-xs font-medium text-muted-foreground">每笔固定</TableHead>
                <TableHead className="h-10 pr-5 text-right text-xs font-medium text-muted-foreground">退款退还手续费</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {view.methods.map(({ method, name }) => {
                const fee = draft.fees[method]!;
                return (
                  <TableRow key={method} className="hover:bg-transparent">
                    <TableCell className="pl-5 font-medium whitespace-nowrap">{name}</TableCell>
                    <TableCell className="min-w-32">
                      <AmountInput value={fee.rate} suffix="%" placeholder="0" disabled={locked} invalid={!percentOk(fee.rate)} onChange={(rate) => setFee(method, { rate })} />
                    </TableCell>
                    <TableCell className="min-w-32">
                      <AmountInput value={fee.fixed} disabled={locked} invalid={!amountOk(fee.fixed)} onChange={(fixed) => setFee(method, { fixed })} />
                    </TableCell>
                    <TableCell className="pr-5 text-right">
                      <Switch
                        aria-label={`${name}退款退还手续费`}
                        checked={fee.refundReturnsFee}
                        disabled={locked}
                        onCheckedChange={(refundReturnsFee) => setFee(method, { refundReturnsFee })}
                      />
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        ) : (
          <Blank>暂无支付渠道</Blank>
        )}
      </div>
    </Panel>
  );
}
