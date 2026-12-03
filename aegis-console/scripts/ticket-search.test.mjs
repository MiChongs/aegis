// 服务台搜索框的输入侧逻辑：切词要和后端一致（否则「去掉这个条件」删错地方、补全写坏前后文），
// 光标上下文决定补全列表给什么，写入补全不能吞掉后面的词。
//
//   bun run test

import assert from "node:assert/strict";
import { describe, it } from "node:test";

import {
  appendSearchToken,
  containsTerm,
  findSearchKey,
  formatSearchValue,
  hasSearchText,
  keyCompletionText,
  matchSearchKeys,
  matchSearchOptions,
  removeSearchToken,
  replaceRange,
  searchContextAt,
  splitHighlight,
  tokenizeSearch
} from "../src/lib/ticket-search.ts";

const catalog = [
  {
    key: "status",
    label: "状态",
    aliases: ["状态", "st"],
    type: "enum",
    hint: "",
    example: "",
    options: [
      { value: "open", label: "待受理", aliases: ["new"] },
      { value: "processing", label: "处理中" },
      { value: "resolved", label: "已解决", aliases: ["solved"] }
    ]
  },
  { key: "assignee", label: "受理人", aliases: ["受理人", "处理人"], type: "person", hint: "", example: "", suggest: true, me: true, none: true },
  { key: "created", label: "提交时间", aliases: ["创建", "提交"], type: "date", hint: "", example: "" },
  { key: "is", label: "是", aliases: ["是"], type: "enum", hint: "", example: "", options: [{ value: "overdue", label: "超时" }] }
];

describe("tokenizeSearch", () => {
  it("与后端同一套切词：引号、取反、键值、逗号、全角冒号", () => {
    const tokens = tokenizeSearch(`闪退 "无法 登录" -广告 状态：待受理,处理中 受理人:"张 三"`);
    assert.deepEqual(
      tokens.map((t) => [t.raw, t.key ?? null, t.negate, t.text]),
      [
        ["闪退", null, false, "闪退"],
        ['"无法 登录"', null, false, "无法 登录"],
        ["-广告", null, true, "广告"],
        ["状态：待受理,处理中", "状态", false, ""],
        ['受理人:"张 三"', "受理人", false, ""]
      ]
    );
  });

  it("位置可直接用于选区", () => {
    const input = "a  状态:open";
    const [, status] = tokenizeSearch(input);
    assert.equal(input.slice(status.start, status.end), "状态:open");
    assert.equal(status.valueStart, 6);
  });
});

describe("searchContextAt", () => {
  it("空白处是新词", () => {
    assert.deepEqual(searchContextAt("闪退 ", 3, catalog), { mode: "blank", from: 3, to: 3 });
  });

  it("普通词：给出已写的部分，-开头不算在内", () => {
    const ctx = searchContextAt("-受理", 3, catalog);
    assert.equal(ctx.mode, "word");
    assert.equal(ctx.text, "受理");
    assert.equal(ctx.negate, true);
    assert.equal(ctx.from, 1);
  });

  it("值：只取光标所在的那一个（逗号分开）", () => {
    const input = "状态:待受理,处 闪退";
    const ctx = searchContextAt(input, 8, catalog);
    assert.equal(ctx.mode, "value");
    assert.equal(ctx.key.key, "status");
    assert.equal(ctx.partial, "处");
    assert.equal(input.slice(ctx.from, ctx.to), "处");
  });

  it("引号里的值去掉引号", () => {
    const ctx = searchContextAt('受理人:"张', 6, catalog);
    assert.equal(ctx.mode, "value");
    assert.equal(ctx.partial, "张");
  });

  it("不认识的键按普通词处理", () => {
    const ctx = searchContextAt("https://x", 5, catalog);
    assert.equal(ctx.mode, "word");
  });
});

describe("补全与编辑", () => {
  it("写入值后补空格，后面的词不被吞掉", () => {
    const input = "状态:处 闪退";
    const ctx = searchContextAt(input, 4, catalog);
    const next = replaceRange(input, ctx.from, ctx.to, "处理中", true);
    assert.equal(next.value, "状态:处理中 闪退");
    assert.equal(next.cursor, 7);
  });

  it("值带空白或逗号时加引号", () => {
    assert.equal(formatSearchValue("张 三"), '"张 三"');
    assert.equal(formatSearchValue("a,b"), '"a,b"');
    assert.equal(formatSearchValue('说"好"'), "「说\"好\"」");
    assert.equal(formatSearchValue("alice"), "alice");
  });

  it("键名：英文输入补英文名，中文输入补中文名", () => {
    const key = findSearchKey(catalog, "处理人");
    assert.equal(key.key, "assignee");
    assert.equal(keyCompletionText(key, "ass"), "assignee");
    assert.equal(keyCompletionText(key, "受"), "受理人");
    assert.equal(keyCompletionText(key, ""), "受理人");
  });

  it("键名与选项匹配", () => {
    assert.deepEqual(matchSearchKeys(catalog, "st").map((k) => k.key), ["status"]);
    assert.deepEqual(matchSearchKeys(catalog, "提").map((k) => k.key), ["created"]);
    assert.deepEqual(matchSearchOptions(catalog[0], "solv").map((o) => o.value), ["resolved"]);
    assert.equal(matchSearchOptions(catalog[0], "").length, 3);
  });

  it("去掉条件按原文整词删，不误删包含它的词", () => {
    assert.equal(removeSearchToken("状态:open 闪退 -状态:open", "-状态:open"), "状态:open 闪退");
    assert.equal(removeSearchToken("a 状态:待受理,处理中 b", "状态:待受理,处理中"), "a b");
    assert.equal(removeSearchToken("a b", "c"), "a b");
  });

  it("追加条件不重复", () => {
    assert.equal(appendSearchToken("闪退 ", "受理人:我"), "闪退 受理人:我");
    assert.equal(appendSearchToken("受理人:我", "受理人:我"), "受理人:我");
    assert.equal(appendSearchToken("", "is:overdue"), "is:overdue");
  });

  it("有没有普通关键词", () => {
    assert.equal(hasSearchText("状态:open 受理人:我", catalog), false);
    assert.equal(hasSearchText("状态:open 闪退", catalog), true);
    assert.equal(hasSearchText("https://x", catalog), true);
  });
});

describe("高亮", () => {
  it("不区分大小写、长词优先、正则字符按字面", () => {
    assert.deepEqual(splitHighlight("Crash 闪退了 crash", ["crash", "闪退"]), [
      { text: "Crash", match: true },
      { text: " ", match: false },
      { text: "闪退", match: true },
      { text: "了 ", match: false },
      { text: "crash", match: true }
    ]);
    assert.deepEqual(splitHighlight("a+b", ["a+b"]), [{ text: "a+b", match: true }]);
    assert.deepEqual(splitHighlight("abc", []), [{ text: "abc", match: false }]);
    assert.equal(containsTerm("Hello", ["hell"]), true);
  });
});
