// 浏览器时区 → 代表城市坐标（登录进站时地球降落的目标）。
//
// 判错不会报错，只会让地球落到另一个大洲：别名没解析会掉进「按偏移推算」那条路，
// 纬度变成赤道；偏移的正负号反了会落到地球另一面。所以用真实数据逐条盯着。
//
//   bun run test（node --test，不是 bun 自带的测试运行器）

import assert from "node:assert/strict";
import { describe, it } from "node:test";

import meta from "moment-timezone/data/meta/latest.json" with { type: "json" };
import { getTimezone } from "countries-and-timezones";

import { locateZone } from "../src/lib/geo/zone-location.ts";

const alias = (name) => getTimezone(name)?.aliasOf ?? null;
const locate = (zone, offset) => locateZone(zone, offset, meta.zones, alias);

describe("locateZone", () => {
  it("规范时区命中代表城市", () => {
    const tokyo = locate("Asia/Tokyo", -540);
    assert.equal(tokyo.exact, true);
    assert.ok(Math.abs(tokyo.lat - 35.65) < 0.1);
    assert.ok(Math.abs(tokyo.lng - 139.74) < 0.1);

    const shanghai = locate("Asia/Shanghai", -480);
    assert.equal(shanghai.exact, true);
    assert.ok(Math.abs(shanghai.lat - 31.23) < 0.1);
    assert.ok(Math.abs(shanghai.lng - 121.47) < 0.1);

    const newYork = locate("America/New_York", 300);
    assert.ok(newYork.lng < -70 && newYork.lng > -80, "西经为负");
  });

  it("废弃别名先解析成规范名", () => {
    const calcutta = locate("Asia/Calcutta", -330);
    const kolkata = locate("Asia/Kolkata", -330);
    assert.equal(calcutta.exact, true);
    assert.deepEqual([calcutta.lat, calcutta.lng], [kolkata.lat, kolkata.lng]);

    const saigon = locate("Asia/Saigon", -420);
    assert.equal(saigon.exact, true);
    assert.ok(saigon.lng > 100 && saigon.lng < 110);
  });

  it("没有城市的时区按偏移推算经度，纬度取赤道", () => {
    const utc = locate("Etc/UTC", 0);
    assert.deepEqual(utc, { zone: "Etc/UTC", lat: 0, lng: 0, exact: false });

    const east8 = locate("Etc/GMT-8", -480);
    assert.equal(east8.exact, false);
    assert.equal(east8.lng, 120);

    const west5 = locate("", 300);
    assert.equal(west5.lng, -75);
  });

  it("经度夹在 ±180 之内", () => {
    assert.equal(locate("Etc/GMT-14", -840).lng, 180);
    assert.equal(locate("Etc/GMT+12", 720).lng, -180);
  });
});
