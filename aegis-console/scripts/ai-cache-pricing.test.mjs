import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { cachePriceInput, cachePriceValue, effectivePrice, formatInputPrice, inputRows } from "../src/lib/ai-cache-pricing.ts";

describe("AI 模型缓存价格", () => {
  it("继承输入价、显式免费和六位小数分别保存", () => {
    for (const [value, expected] of [[null, null], ["0.000000", "0"], ["0.000001", "0.000001"], ["20.100000", "20.1"], ["100", "100"]]) {
      assert.equal(cachePriceValue(cachePriceInput(value)), expected);
    }
    const price = { inputPrice: "3", cacheReadPrice: "0", cacheWritePrice: null };
    assert.equal(effectivePrice(price, "cacheReadPrice"), 0);
    assert.equal(effectivePrice(price, "cacheWritePrice"), 3);
    assert.equal(formatInputPrice(null), "沿用输入价");
    assert.equal(formatInputPrice("0.000001"), "0.000001");
  });

  it("输入用量与服务端返回的三项费用一一对应", () => {
    const rows = inputRows({ inputTokens: 1000, cacheReadTokens: 600, cacheWriteTokens: 100,
      inputCosts: { ordinary: "0.6", read: "0.12", write: "0.25" } });
    assert.deepEqual(rows.map(({ tokens, cost }) => [tokens, cost]), [[300, "0.6"], [600, "0.12"], [100, "0.25"]]);
  });
});
