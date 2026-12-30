// 分片调度：缺口计算、413 与断线时缩小、重试、取消。
//
//   bun run test

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire, registerHooks } from "node:module";
import { describe, it } from "node:test";

const ts = createRequire(import.meta.url)("typescript");
registerHooks({
  load(url, context, next) {
    if (!url.endsWith("/src/lib/chunk-upload.ts")) return next(url, context);
    const { outputText } = ts.transpileModule(readFileSync(new URL(url), "utf8"), { compilerOptions: { target: "ES2022", module: "ESNext" } });
    return { format: "module", source: outputText, shortCircuit: true };
  }
});
const { missingRanges, uploadChunks } = await import("../src/lib/chunk-upload.ts");

const KB = 1024;
const MB = 1024 * KB;
const sleep = () => Promise.resolve();

/** 收下分片的假服务端：limit 是网关的请求体上限 */
function gateway(limit, { reject = { status: 413 }, before } = {}) {
  const accepted = [];
  let calls = 0;
  const send = async (range, onProgress) => {
    calls += 1;
    await new Promise((resolve) => setImmediate(resolve));
    const early = before?.(calls, range);
    if (early) return early;
    if (range.size > limit) return reject;
    onProgress(range.size);
    accepted.push(range);
    return { status: 200 };
  };
  return { accepted, send, calls: () => calls };
}

const covered = (size, parts) => missingRanges(size, parts).length === 0;
const total = (parts) => parts.reduce((sum, part) => sum + part.size, 0);

describe("missingRanges", () => {
  it("无序与重叠的区间都算得对", () => {
    assert.deepEqual(missingRanges(100, []), [{ offset: 0, size: 100 }]);
    assert.deepEqual(missingRanges(100, [{ offset: 40, size: 20 }, { offset: 0, size: 10 }, { offset: 50, size: 20 }]), [
      { offset: 10, size: 30 },
      { offset: 70, size: 30 }
    ]);
    assert.deepEqual(missingRanges(100, [{ offset: 0, size: 100 }]), []);
  });
});

describe("uploadChunks", () => {
  it("网关只收 1 MB 时自动缩小，每个字节只传一次", async () => {
    const size = 223_353_247;
    const server = gateway(MB);
    const learned = [];
    const progress = [];
    await uploadChunks({ fileSize: size, received: [], partSize: 8 * MB, sleep, send: server.send, onPartSize: (n) => learned.push(n), onProgress: (n) => progress.push(n) });
    assert.ok(covered(size, server.accepted));
    assert.equal(total(server.accepted), size);
    assert.equal(learned.at(-1), MB);
    assert.equal(progress.at(-1), 1);
    assert.ok(progress.every((value, i) => i === 0 || value >= progress[i - 1]), "进度不倒退");
  });

  it("网关拒绝时直接断线，也会缩小", async () => {
    const server = gateway(2 * MB, { reject: { status: 0 } });
    await uploadChunks({ fileSize: 20 * MB, received: [], partSize: 8 * MB, sleep, send: server.send });
    assert.ok(covered(20 * MB, server.accepted));
  });

  it("只补缺的部分", async () => {
    const server = gateway(Infinity);
    const received = [{ offset: 0, size: 8 * MB }, { offset: 12 * MB, size: 4 * MB }];
    await uploadChunks({ fileSize: 20 * MB, received, partSize: 8 * MB, sleep, send: server.send });
    assert.equal(total(server.accepted), 8 * MB);
    assert.ok(covered(20 * MB, [...received, ...server.accepted]));
  });

  it("网关暂时不可用与限流时重试，限流按服务端给的时间等", async () => {
    const waits = [];
    const server = gateway(Infinity, {
      before: (n) => (n === 1 ? { status: 502 } : n === 2 ? { status: 429, retryAfterMs: 7000 } : undefined)
    });
    await uploadChunks({ fileSize: MB, received: [], partSize: MB, concurrency: 1, sleep: async (ms) => void waits.push(ms), send: server.send });
    assert.deepEqual(waits, [1000, 7000]);
  });

  it("额度快用完时先歇到下个窗口，最后一片之后不等", async () => {
    const waits = [];
    const server = gateway(Infinity, { before: (n) => (n >= 2 ? { status: 200, pauseMs: 5000 } : undefined) });
    await uploadChunks({ fileSize: 3 * MB, received: [], partSize: MB, concurrency: 1, sleep: async (ms) => void waits.push(ms), send: server.send });
    assert.deepEqual(waits, [5000]);
  });

  it("权限或参数错误立即失败，不重试", async () => {
    const server = gateway(Infinity, { before: () => ({ status: 403, message: "无权操作" }) });
    await assert.rejects(uploadChunks({ fileSize: MB, received: [], partSize: MB, concurrency: 1, sleep, send: server.send }), /无权操作/);
    assert.equal(server.calls(), 1);
  });

  it("缩到最小仍被拒绝时报错而不是一直试", async () => {
    const server = gateway(1);
    await assert.rejects(uploadChunks({ fileSize: 4 * MB, received: [], partSize: MB, sleep, send: server.send }), { name: "PartRejected" });
    assert.ok(server.calls() < 20);
  });

  it("取消后不再发新的分片", async () => {
    const abort = new AbortController();
    const server = gateway(Infinity, { before: (n) => void (n === 3 && abort.abort()) });
    await assert.rejects(uploadChunks({ fileSize: 64 * MB, received: [], partSize: MB, sleep, signal: abort.signal, send: server.send }));
    assert.ok(server.calls() <= 6);
  });
});
