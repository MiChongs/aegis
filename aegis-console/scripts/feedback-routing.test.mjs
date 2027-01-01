import assert from "node:assert/strict";
import { describe, it } from "node:test";
import {
  deskAppChange,
  sameDeskScope,
  deskKindChange,
  feedbackDeskHref,
  feedbackSettingsScope,
  feedbackTabHref,
  feedbackTabs,
  legacyTicketsHref
} from "../src/lib/feedback-routing.ts";

const url = (path) => new URL(path, "https://console.example.com");

describe("意见反馈", () => {
  it("切换应用同时清除旧详情和页码，保留提议阶段、排序和短号筛选", () => {
    const start = { app: 10001, own: true, id: 7, category: 1, pid: 8, ppage: 3, npage: 4, phase: "planned", psort: "want", nq: "123", nstatus: "pending" };
    const next = { ...start, ...deskAppChange(10002) };
    assert.deepEqual(next, {
      app: 10002, own: null, id: null, category: null, pid: null, ppage: null, npage: null,
      phase: "planned", psort: "want", nq: "123", nstatus: "pending"
    });
    assert.equal(deskAppChange(null).own, null);
    assert.equal(deskAppChange(null, true).own, true);
    assert.equal(deskAppChange(0).app, 0);
    assert.equal(deskAppChange(10002, true).own, null);
  });

  it("只有同一应用范围内的列表可以沿用上一页", () => {
    assert.equal(sameDeskScope({ appid: 2, page: 3 }, { appid: 2 }), true);
    assert.equal(sameDeskScope({ appid: 1 }, { appid: 2 }), false);
    assert.equal(sameDeskScope({ appid: 1 }, {}), false);
    assert.equal(sameDeskScope({ appid: 1, kind: "ticket" }, { appid: 1, kind: "feedback" }), false);
    assert.equal(sameDeskScope({ owned: true }, {}), false);
    assert.equal(sameDeskScope({}, { appid: 0 }), false);
  });

  it("侧栏和页面共用五个页签", () => {
    assert.deepEqual(feedbackTabs.map(({ tab }) => tab), ["desk", "proposals", "numbers", "analytics", "settings"]);
  });

  it("反馈、内部工单及排队链接各自打开对应记录", () => {
    assert.equal(feedbackDeskHref("feedback", { id: 42 }), "/feedback?id=42");
    assert.equal(feedbackDeskHref("ticket", { id: 42 }), "/feedback?kind=ticket&id=42");
    assert.equal(feedbackDeskHref("ticket", { app: 10000, queue: "true" }), "/feedback?kind=ticket&app=10000&queue=true");
  });

  it("切换类型保留应用，清除详情和上一类型的筛选条件", () => {
    const state = { app: 10000, own: false, id: 77, q: "问题", category: 44, queue: true, view: "open", assignee: "me" };
    for (const kind of ["feedback", "ticket"]) {
      const next = { ...state, ...deskKindChange(kind) };
      assert.equal(next.kind, kind);
      assert.equal(next.app, 10000);
      assert.equal(next.own, false);
      for (const key of ["id", "category", "q", "queue", "view", "assignee", "priority", "sort"]) assert.equal(next[key], null);
    }
  });

  it("设置优先使用明确选择的范围，进入时沿用当前应用，平台级保持独立", () => {
    assert.equal(feedbackSettingsScope(null, "10000"), 10000);
    assert.equal(feedbackSettingsScope("10001", "10000"), 10001);
    assert.equal(feedbackSettingsScope("0", "10000"), 0);
    assert.equal(feedbackSettingsScope(null, "0"), 0);
    for (const raw of [null, "", "-1", "1.1", "1e3", "99999999999999999"]) assert.equal(feedbackSettingsScope(null, raw), null);
  });

  it("导航保留应用和记录类型，平台级范围仅用于设置", () => {
    const search = new URLSearchParams("kind=ticket&app=10000&scope=0&id=9");
    assert.equal(feedbackTabHref("settings", search), "/feedback?tab=settings&app=10000&kind=ticket&scope=0");
    assert.equal(feedbackTabHref("analytics", search), "/feedback?tab=analytics&app=10000&kind=ticket");
  });
});

describe("历史工单链接", () => {
  it("旧收件箱、工单详情、待办、筛选和统计进入内部工单", () => {
    for (const tab of [undefined, "inbox", "desk", "mine", "analytics", "invalid"]) {
      const { pathname, searchParams } = url(legacyTicketsHref({ tab, id: "42", app: "10000", q: "a&b", view: "open", kind: "feedback" }));
      assert.equal(pathname, "/feedback");
      assert.equal(searchParams.get("kind"), "ticket");
      assert.equal(searchParams.get("tab"), tab === "analytics" ? "analytics" : null);
      assert.equal(searchParams.get("assignee"), tab === "mine" ? "me" : null);
      assert.equal(searchParams.get("id"), "42");
      assert.equal(searchParams.get("app"), "10000");
      assert.equal(searchParams.get("q"), "a&b");
      assert.equal(searchParams.get("view"), "open");
    }
  });

  it("工单配置链接保留应用、分节与重复查询参数", () => {
    const { searchParams } = url(legacyTicketsHref({ tab: "settings", section: "queue", scope: "10000", tag: ["a", "b"] }));
    assert.equal(searchParams.get("tab"), "settings");
    assert.equal(searchParams.get("section"), "queue");
    assert.equal(searchParams.get("scope"), "10000");
    assert.deepEqual(searchParams.getAll("tag"), ["a", "b"]);
  });

  it("通知子页面与设置分节分别保存", () => {
    for (const section of [undefined, "channels", "subscriptions", "templates", "deliveries"]) {
      const { searchParams } = url(legacyTicketsHref({ tab: "notify", section }));
      assert.equal(searchParams.get("tab"), "settings");
      assert.equal(searchParams.get("section"), "notify");
      assert.equal(searchParams.get("notify"), section ?? null);
    }
  });
});
