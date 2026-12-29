import assert from "node:assert/strict";
import { test } from "node:test";
import { numberApplicationApps } from "../src/lib/number-application-apps.ts";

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
