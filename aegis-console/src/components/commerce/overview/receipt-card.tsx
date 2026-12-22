"use client";

import { FileText, Languages, Star, Type } from "lucide-react";
import { Item, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle } from "@/components/ui/item";
import { OverviewCard } from "@/components/overview/overview-kit";
import type { PaymentReceiptCapability } from "@/lib/api/types";

/** 凭证能力自述：可选语言与默认语言。中日韩字体随服务端内嵌，不存在缺字体的状态。 */
export function ReceiptCard({ receipt, className }: { receipt: PaymentReceiptCapability; className?: string }) {
  const locales = receipt.locales ?? [];
  const defaultLocale = locales.find((item) => item.tag === receipt.defaultLocale);

  return (
    <OverviewCard
      icon={FileText}
      tone="emerald"
      title="凭证能力"
      description="订单与流水凭证 PDF"
      className={className}
    >
      <ItemGroup className="-mx-2">
        <Item size="sm" className="px-2 py-1.5">
          <ItemMedia variant="icon">
            <Languages />
          </ItemMedia>
          <ItemContent className="min-w-0">
            <ItemTitle className="text-xs">可选语言</ItemTitle>
            <ItemDescription className="text-[11px]">
              {locales.length} 种
            </ItemDescription>
          </ItemContent>
        </Item>
        <Item size="sm" className="px-2 py-1.5">
          <ItemMedia variant="icon">
            <Star />
          </ItemMedia>
          <ItemContent className="min-w-0">
            <ItemTitle className="text-xs">默认语言</ItemTitle>
            <ItemDescription className="text-[11px]">
              {defaultLocale ? `${defaultLocale.nativeName}（${defaultLocale.tag}）` : receipt.defaultLocale || "en"}
            </ItemDescription>
          </ItemContent>
        </Item>
        <Item size="sm" className="px-2 py-1.5">
          <ItemMedia variant="icon">
            <Type />
          </ItemMedia>
          <ItemContent className="min-w-0">
            <ItemTitle className="text-xs">字体</ItemTitle>
            <ItemDescription className="truncate font-data text-[11px]" title={receipt.fontStatus}>
              {receipt.fontStatus || "—"}
            </ItemDescription>
          </ItemContent>
        </Item>
      </ItemGroup>
    </OverviewCard>
  );
}
