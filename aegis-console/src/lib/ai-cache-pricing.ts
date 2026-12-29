import type { AIGatewayInputUsage, AIGatewayPrice, AIGatewayPriceKey } from "@/lib/api/ai-gateway";

export const ALL_PRICES: AIGatewayPriceKey[] = [
  "inputPrice", "cacheReadPrice", "cacheWritePrice", "outputPrice", "requestPrice", "imagePrice", "charPrice", "minutePrice"
];

export function cacheField(key: AIGatewayPriceKey): key is "cacheReadPrice" | "cacheWritePrice" {
  return key === "cacheReadPrice" || key === "cacheWritePrice";
}

export function cachePriceInput(value?: string | null) {
  if (value == null) return "";
  return value.includes(".") ? value.replace(/0+$/, "").replace(/\.$/, "") : value;
}

export function cachePriceValue(raw: string) {
  return raw.trim() || null;
}

export function effectivePrice(price: AIGatewayPrice, key: AIGatewayPriceKey) {
  return Number(price[key] ?? (cacheField(key) ? price.inputPrice : 0));
}

export function formatInputPrice(value?: string | number | null) {
  if (value == null) return "沿用输入价";
  return Number(value).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
}

export function inputRows(usage: AIGatewayInputUsage) {
  const { inputTokens, cacheReadTokens: read, cacheWriteTokens: write, inputCosts } = usage;
  return [
    { key: "inputPrice", tokens: Math.max(0, inputTokens - read - write), cost: inputCosts.ordinary },
    { key: "cacheReadPrice", tokens: read, cost: inputCosts.read },
    { key: "cacheWritePrice", tokens: write, cost: inputCosts.write }
  ] as const;
}
