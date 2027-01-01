import assert from "node:assert/strict";
import { test } from "node:test";
import { numberApplicationApps, selectedNumberApp } from "../src/lib/number-application-apps.ts";

test("短号申请按号码查看权限合并应用，保留创建者分组和应用链接", () => {
  const summaries = [0, 1, 2, 3].map(appid => ({ appid, appName: String(appid), owned: appid === 1 }));
  const apps = [1, 3, 4, 5].map(id => ({ id, appKey: "key" + id, name: String(id) }));
  const result = numberApplicationApps(summaries, apps, id => id !== 3 && id !== 5);
  assert.deepEqual(result.map(item => item.appid), [1, 2, 4]);
  assert.equal(result[0].owned, true);
  assert.equal(result[0].appKey, "key1");
  assert.equal(result[2].owned, false);
  assert.deepEqual(numberApplicationApps(summaries, apps, () => false), []);
});

test("只有号码权限时可以选择其他管理员创建的应用，指定范围失效时不显示首个应用的数据", () => {
  const rows = [7, 8, 9].map(appid => ({ appid, appKey: "app" + appid, appName: String(appid), owned: appid === 7 }));
  const choices = numberApplicationApps(rows, [], id => id !== 9);
  assert.equal(selectedNumberApp(choices)?.appid, 7);
  assert.equal(selectedNumberApp(choices, 8)?.appKey, "app8");
  assert.equal(selectedNumberApp(choices, 9), undefined);
  assert.equal(selectedNumberApp([], 8), undefined);
});
