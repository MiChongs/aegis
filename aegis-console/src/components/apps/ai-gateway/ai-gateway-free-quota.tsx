"use client";

import { Gift } from "lucide-react";
import { trimDecimal } from "@/components/apps/ai-gateway/ai-gateway-billing-kit";
import { ModelPicker } from "@/components/apps/ai-gateway/ai-gateway-time-pricing";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Button } from "@/components/ui/button";
import type { AIGatewayFreeQuota, AIGatewayKindMeta, AIGatewayModel } from "@/lib/api/ai-gateway";
import { cn } from "@/lib/utils";

/**
 * 免费额度加价（docs/ai-billing.md「免费额度加价」）：免费与赠送的额度按倍率消耗，
 * 本次价格不变，买来的额度包、永久额度与余额直付按原价。
 */

const PRESETS = ["2", "3", "5"];
const MULTIPLIER_RE = /^\d+(\.\d{1,2})?$/;

const FREE_SOURCES = ["每日免费额度", "会员每日额度", "会员每月额度", "新人礼", "管理员发放的限期额度", "活动发放的限期额度"];
const PAID_SOURCES = ["买来的额度包", "永久额度", "余额直付"];

export function freeQuotaDraft(value?: AIGatewayFreeQuota): AIGatewayFreeQuota {
  return {
    enabled: value?.enabled ?? false,
    multiplier: trimDecimal(value?.multiplier, "1"),
    models: value?.models ?? [],
    kinds: value?.kinds ?? []
  };
}

/** 校验草稿；合法时返回 null。 */
export function validateFreeQuota(value: AIGatewayFreeQuota): string | null {
  const multiplier = Number(value.multiplier);
  if (!MULTIPLIER_RE.test(value.multiplier.trim()) || multiplier < 1 || multiplier > 100) {
    return "免费额度的消耗倍率需在 1–100 之间，最多两位小数";
  }
  return null;
}

function inScope(value: AIGatewayFreeQuota, model: AIGatewayModel) {
  if (value.models.length > 0 && !value.models.includes(model.model)) return false;
  if (value.kinds.length > 0 && !value.kinds.includes(model.kind)) return false;
  return true;
}

/** 模型的主单价与单位：生图按张，其余按每百万 token 的输入价。 */
function headlinePrice(model: AIGatewayModel): { price: number; unit: string } | null {
  const image = Number(model.imagePrice);
  if (image > 0) return { price: image, unit: "点 / 张" };
  const request = Number(model.requestPrice);
  if (request > 0) return { price: request, unit: "点 / 次" };
  const input = Number(model.inputPrice);
  if (input > 0) return { price: input, unit: "点 / 百万输入" };
  return null;
}

function formatPoints(value: number) {
  return Number.isInteger(value) ? String(value) : value.toFixed(2).replace(/\.?0+$/, "");
}

export function FreeQuotaSection({
  value,
  onChange,
  models,
  kinds
}: {
  value: AIGatewayFreeQuota;
  onChange: (next: AIGatewayFreeQuota) => void;
  models: AIGatewayModel[];
  kinds: AIGatewayKindMeta[];
}) {
  const multiplier = Number(value.multiplier) || 1;
  const examples = models
    .filter((model) => model.enabled && !model.free && inScope(value, model))
    .map((model) => ({ model, headline: headlinePrice(model) }))
    .filter((item): item is { model: AIGatewayModel; headline: { price: number; unit: string } } => item.headline !== null)
    .slice(0, 8);
  const active = value.enabled && multiplier > 1;

  return (
    <section className="overflow-hidden rounded-2xl border border-border bg-card" style={{ boxShadow: "var(--shadow-soft)" }}>
      <header className="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3 sm:px-5">
        <div className="flex min-w-0 items-center gap-2">
          <span className="grid size-8 place-items-center rounded-xl bg-amber-500/10 text-amber-600 ring-1 ring-inset ring-amber-500/20 dark:text-amber-400">
            <Gift className="size-4" />
          </span>
          <div className="min-w-0">
            <h3 className="text-sm font-semibold">免费额度加价</h3>
            <p className="text-[11px] text-muted-foreground">用免费或赠送的额度付款时按倍率消耗，本次价格与其他来源不变</p>
          </div>
        </div>
        <label className="ml-auto flex items-center gap-2 text-xs">
          <Switch checked={value.enabled} onCheckedChange={(enabled) => onChange({ ...value, enabled })} />
          {value.enabled ? "已开启" : "未开启"}
        </label>
      </header>

      <div className="space-y-4 p-4 sm:p-5">
        <div className="grid gap-3 md:grid-cols-2">
          <div className="rounded-xl border border-amber-500/30 bg-amber-500/5 px-3 py-2.5">
            <p className="text-[11px] font-medium text-amber-700 dark:text-amber-300">按倍率消耗</p>
            <p className="mt-1 text-[11px] leading-relaxed text-muted-foreground">{FREE_SOURCES.join("、")}</p>
          </div>
          <div className="rounded-xl border border-border bg-muted/40 px-3 py-2.5">
            <p className="text-[11px] font-medium">按原价</p>
            <p className="mt-1 text-[11px] leading-relaxed text-muted-foreground">{PAID_SOURCES.join("、")}</p>
          </div>
        </div>

        <div className="space-y-1.5">
          <div className="flex items-baseline justify-between gap-2">
            <Label className="text-[11px] font-medium">消耗倍率</Label>
            <span className="text-[10px] text-muted-foreground">1–100，最多两位小数；1 表示不加价</span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Input
              className="h-8 w-24 font-mono text-xs"
              inputMode="decimal"
              value={value.multiplier}
              onChange={(event) => onChange({ ...value, multiplier: event.target.value })}
            />
            {PRESETS.map((preset) => (
              <Button
                key={preset}
                size="xs"
                variant={value.multiplier === preset ? "secondary" : "outline"}
                onClick={() => onChange({ ...value, multiplier: preset })}
              >
                ×{preset}
              </Button>
            ))}
          </div>
        </div>

        <div className="grid gap-3 lg:grid-cols-2">
          <div className="min-w-0 space-y-1.5">
            <div className="flex items-baseline justify-between gap-2">
              <Label className="text-[11px] font-medium">限定模型</Label>
              <span className="truncate text-[10px] text-muted-foreground">不选表示全部模型</span>
            </div>
            <ModelPicker models={models} value={value.models} onChange={(next) => onChange({ ...value, models: next })} />
          </div>
          <div className="min-w-0 space-y-1.5">
            <div className="flex items-baseline justify-between gap-2">
              <Label className="text-[11px] font-medium">限定种类</Label>
              <span className="truncate text-[10px] text-muted-foreground">不选表示全部种类；与模型同时填时两者都要满足</span>
            </div>
            <div className="flex flex-wrap gap-1">
              {kinds.map((kind) => {
                const on = value.kinds.includes(kind.key);
                return (
                  <button
                    key={kind.key}
                    type="button"
                    onClick={() =>
                      onChange({ ...value, kinds: on ? value.kinds.filter((item) => item !== kind.key) : [...value.kinds, kind.key] })
                    }
                    className={cn(
                      "h-7 rounded-full border px-2.5 text-[11px] transition-colors",
                      on ? "border-foreground/30 bg-foreground text-background" : "hover:bg-muted"
                    )}
                  >
                    {kind.label}
                  </button>
                );
              })}
            </div>
          </div>
        </div>

        <div className="space-y-1.5">
          <Label className="text-[11px] font-medium">受影响的模型</Label>
          {!active ? (
            <p className="rounded-lg bg-muted/50 px-3 py-2 text-[11px] text-muted-foreground">未开启或倍率为 1，免费额度按原价消耗。</p>
          ) : examples.length === 0 ? (
            <p className="rounded-lg bg-muted/50 px-3 py-2 text-[11px] text-muted-foreground">范围内没有启用的计费模型。</p>
          ) : (
            <div className="overflow-hidden rounded-xl border border-border">
              <table className="w-full text-xs">
                <thead className="bg-muted/50 text-[10px] text-muted-foreground">
                  <tr>
                    <th className="px-3 py-1.5 text-left font-medium">模型</th>
                    <th className="px-3 py-1.5 text-right font-medium">本次价格</th>
                    <th className="px-3 py-1.5 text-right font-medium">用免费额度付</th>
                  </tr>
                </thead>
                <tbody>
                  {examples.map(({ model, headline }) => (
                    <tr key={model.id} className="border-t border-border">
                      <td className="px-3 py-1.5 font-mono">{model.model}</td>
                      <td className="px-3 py-1.5 text-right font-mono text-muted-foreground">
                        {formatPoints(headline.price)} {headline.unit}
                      </td>
                      <td className="px-3 py-1.5 text-right font-mono font-semibold">
                        {formatPoints(headline.price * multiplier)} {headline.unit}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="text-[10px] leading-relaxed text-muted-foreground">
            会员倍率与时段倍率照常作用于本次价格；免费额度不够时按扣费顺序由后面的来源接着付。调用记录里分别记下承担的价格与实际用掉的额度，退款按用掉的额度原样还回。
          </p>
        </div>
      </div>
    </section>
  );
}
