// 地球画质分级：起始档位判定、贴图档位与帧率调节。
//
// 判错不会报错，只表现为低端机卡顿或高端机画面变糊，所以逐条盯着。

import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { FrameGovernor, initialLevel, pixelRatioFor, textureTierFor } from "../src/components/overview/globe-quality.ts";

const desktop = { memory: 8, cores: 16, mobile: false, saveData: false };

describe("initialLevel", () => {
  const cases = [
    ["ANGLE (NVIDIA, NVIDIA GeForce RTX 4060 Laptop GPU Direct3D11 vs_5_0 ps_5_0, D3D11)", 0],
    ["ANGLE (Apple, ANGLE Metal Renderer: Apple M2, Unspecified Version)", 0],
    ["ANGLE (AMD, AMD Radeon RX 6600 Direct3D11 vs_5_0 ps_5_0, D3D11)", 0],
    ["ANGLE (Intel, Intel(R) Iris(R) Xe Graphics Direct3D11 vs_5_0 ps_5_0, D3D11)", 1],
    ["ANGLE (AMD, AMD Radeon(TM) Graphics Direct3D11 vs_5_0 ps_5_0, D3D11)", 1],
    ["ANGLE (Intel, Intel(R) UHD Graphics 770 Direct3D11 vs_5_0 ps_5_0, D3D11)", 1],
    ["ANGLE (Intel, Intel(R) HD Graphics 520 Direct3D11 vs_5_0 ps_5_0, D3D11)", 2],
    ["ANGLE (Intel, Intel(R) HD Graphics 4000 Direct3D11 vs_5_0 ps_5_0, D3D11)", 2],
    ["Adreno (TM) 506", 2],
    ["Adreno (TM) 740", 1],
    ["Mali-T830", 2],
    ["Mali-G78", 1],
    ["nvidia lovelace", 0],
    ["apple metal-3", 0],
    ["intel gen-12lp", 1],
    ["qualcomm adreno-7xx", 1],
    ["arm valhall", 1],
    ["google swiftshader", 3],
    ["ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero)), SwiftShader driver)", 3],
    ["ANGLE (Microsoft, Microsoft Basic Render Driver Direct3D11 vs_5_0 ps_5_0, D3D11)", 3]
  ];
  for (const [gpu, level] of cases) it(`${gpu} → ${level}`, () => assert.equal(initialLevel({ ...desktop, gpu }), level));

  it("内存、核心数与省流量会压低档位", () => {
    assert.equal(initialLevel({ ...desktop, gpu: "", memory: 4 }), 1);
    assert.equal(initialLevel({ ...desktop, gpu: "", cores: 2 }), 2);
    assert.equal(initialLevel({ ...desktop, gpu: "", saveData: true }), 2);
    assert.equal(initialLevel({ ...desktop, gpu: "", memory: undefined, cores: undefined }), 0);
  });
});

describe("分辨率与贴图", () => {
  it("大屏幕按像素总数收分辨率", () => {
    assert.equal(pixelRatioFor(0, 1440, 900, 2), 1.5);
    const ratio = pixelRatioFor(2, 1920, 1080, 1);
    assert.ok(ratio * ratio * 1920 * 1080 <= 800_001);
  });
  it("概览的小地球用 2K，只有高档的大地球用 8K", () => {
    assert.equal(textureTierFor(0, 200, 16384), "2k");
    assert.equal(textureTierFor(0, 2400, 16384), "8k");
    assert.equal(textureTierFor(0, 2400, 4096), "4k");
    assert.equal(textureTierFor(1, 2400, 16384), "4k");
    assert.equal(textureTierFor(2, 2400, 16384), "2k");
  });
});

/** 按「当前档位 → 帧间隔」喂样本，返回经过的档位 */
function run(governor, intervalAt, seconds = 12) {
  const path = [governor.level];
  for (let clock = 0; clock < seconds * 1000; ) {
    const delta = intervalAt(governor.level);
    clock += delta;
    const next = governor.sample(delta);
    if (next !== null) path.push(next);
  }
  return path;
}

describe("FrameGovernor", () => {
  it("帧率正常时不动", () => assert.deepEqual(run(new FrameGovernor(0), () => 16.7), [0]));
  it("降档有效时停在能跑顺的那一档", () => assert.deepEqual(run(new FrameGovernor(0), (l) => [45, 30, 16.7][l]), [0, 1, 2]));
  it("非常慢时一次降两档", () => assert.deepEqual(run(new FrameGovernor(0), (l) => [120, 70, 20][l]), [0, 2]));
  it("被限到 30 帧时退回原档位并停止调节", () => assert.deepEqual(run(new FrameGovernor(0), () => 33.3), [0, 1, 0]));
  it("整机性能不足时一路降到静态", () => assert.deepEqual(run(new FrameGovernor(0), () => 100), [0, 2, 3]));
  it("低档仍然很慢才改为静态", () => {
    assert.deepEqual(run(new FrameGovernor(2), () => 90), [2, 3]);
    assert.deepEqual(run(new FrameGovernor(2), () => 40), [2]);
  });
  it("偶发长帧不触发降档", () => {
    let i = 0;
    assert.deepEqual(run(new FrameGovernor(0), () => (++i % 6 === 0 ? 200 : 16.7)), [0]);
  });
});
