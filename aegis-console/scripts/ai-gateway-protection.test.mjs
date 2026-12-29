import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { protectionDraft, protectionError, settlementBasis } from "../src/lib/ai-gateway-protection.ts";

describe("AI 中转费用保护", () => {
  it("读取旧设置的默认值并保留显式关闭和零上限", () => {
    const draft = protectionDraft({ welcome: { deviceDailyLimit: 0 }, disconnectGuard: { enabled: false } });
    assert.equal(draft.deviceDailyLimit, "0");
    assert.equal(draft.ipDailyLimit, "3");
    assert.equal(draft.guardEnabled, false);
    assert.equal(protectionError(draft), undefined);
  });

  it("校验整数、范围和中断保护的必填值", () => {
    const draft = protectionDraft();
    assert.equal(protectionError(draft), undefined);
    for (const invalid of [
      { minAccountHours: "8761" }, { ipDailyLimit: "-1" }, { appDailyLimit: "1.1" },
      { threshold: "0" }, { windowMinutes: "" }, { cooldownMinutes: "10081" }
    ]) assert.ok(protectionError({ ...draft, ...invalid }));
  });

  it("区分额度放回、部分输出估算和通道限额", () => {
    assert.match(settlementBasis({ status: "failed", errorCode: "client_closed" }), /放回/);
    assert.match(settlementBasis({ status: "aborted" }), /已生成内容/);
    assert.match(settlementBasis({ status: "failed", errorCode: "40519" }), /通道达到上限/);
    assert.match(settlementBasis({ status: "succeeded", usageEstimated: true }), /估算/);
    assert.match(settlementBasis({ status: "succeeded", usageEstimated: false }), /实际/);
  });
});
