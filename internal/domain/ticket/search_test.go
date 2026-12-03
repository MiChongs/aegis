package ticket

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var searchTestLoc = time.FixedZone("UTC+8", 8*3600)

// 2026-12-03 周四 15:30（东八区）
var searchTestNow = time.Date(2026, 12, 3, 15, 30, 0, 0, searchTestLoc)

func parseForTest(input string) *SearchQuery {
	return ParseSearch(input, searchTestNow, searchTestLoc)
}

func TestParseSearchTermsAndPhrases(t *testing.T) {
	q := parseForTest(`闪退  "无法 登录" -广告 “中文 引号”`)
	if len(q.Filters) != 0 || len(q.Warnings) != 0 {
		t.Fatalf("不该有条件或提示：%+v", q)
	}
	want := []SearchTerm{
		{Text: "闪退", Raw: "闪退"},
		{Text: "无法 登录", Phrase: true, Raw: `"无法 登录"`},
		{Text: "广告", Negate: true, Raw: "-广告"},
		{Text: "中文 引号", Phrase: true, Raw: "“中文 引号”"},
	}
	if !reflect.DeepEqual(q.Terms, want) {
		t.Fatalf("关键词不对：\n got %+v\nwant %+v", q.Terms, want)
	}
	if got := q.HighlightTerms(); !reflect.DeepEqual(got, []string{"无法 登录", "中文 引号", "闪退"}) {
		t.Fatalf("高亮词不对：%v", got)
	}
}

func TestParseSearchNumbers(t *testing.T) {
	q := parseForTest("#476")
	if len(q.Terms) != 1 || q.Terms[0].ID != 476 || !q.Terms[0].IDOnly || q.Terms[0].Text != "" {
		t.Fatalf("#476 应只按编号找：%+v", q.Terms)
	}
	if !q.ExactLookup() || !q.Info().StatusFromQuery {
		t.Fatal("#476 是按编号找单，应不受视图状态限制")
	}
	q = parseForTest("476")
	if q.Terms[0].ID != 476 || q.Terms[0].IDOnly || q.Terms[0].Text != "476" {
		t.Fatalf("476 应同时按编号与文字找：%+v", q.Terms)
	}
	q = parseForTest("tk20261129000476")
	if !q.Terms[0].TicketNo || q.Terms[0].Text != "TK20261129000476" || !q.ExactLookup() {
		t.Fatalf("单号应认出来并转大写：%+v", q.Terms)
	}
	if parseForTest("476 闪退").ExactLookup() {
		t.Fatal("编号加关键词不算按编号找单")
	}
	if parseForTest("476 优先级:高").ExactLookup() {
		t.Fatal("编号加条件不算按编号找单")
	}
}

func TestParseSearchEnumAliases(t *testing.T) {
	q := parseForTest("状态:待受理,处理中 priority:P0 -优先级：低 时效:将到期")
	if len(q.Warnings) != 0 {
		t.Fatalf("不该有提示：%v", q.Warnings)
	}
	if len(q.Filters) != 4 {
		t.Fatalf("应有 4 个条件：%+v", q.Filters)
	}
	assertFilter(t, q.Filters[0], SearchKeyStatus, false, []string{StatusOpen, StatusProcessing})
	assertFilter(t, q.Filters[1], SearchKeyPriority, false, []string{PriorityUrgent})
	assertFilter(t, q.Filters[2], SearchKeyPriority, true, []string{PriorityLow})
	assertFilter(t, q.Filters[3], SearchKeySLA, false, []string{SLAWarning})
	if q.Filters[0].Label != "状态：待受理、处理中" || q.Filters[2].Label != "排除 优先级：低" {
		t.Fatalf("标签不对：%q / %q", q.Filters[0].Label, q.Filters[2].Label)
	}
	if q.Filters[2].Raw != "-优先级：低" {
		t.Fatalf("原文应原样保留（含全角冒号）：%q", q.Filters[2].Raw)
	}
	if !q.HasStatus() {
		t.Fatal("写了状态条件")
	}
}

func TestParseSearchStatusGroups(t *testing.T) {
	q := parseForTest("status:进行中 is:done")
	assertFilter(t, q.Filters[0], SearchKeyStatus, false, []string{StatusOpen, StatusProcessing, StatusPending})
	assertFilter(t, q.Filters[1], SearchKeyStatus, false, []string{StatusResolved, StatusRejected, StatusClosed, StatusCancelled})
}

func TestParseSearchIsSplitsByMeaning(t *testing.T) {
	q := parseForTest("is:待受理,overdue,mine,未指派")
	if len(q.Filters) != 3 {
		t.Fatalf("is: 应按含义分成状态、受理人、其余三条：%+v", q.Filters)
	}
	assertFilter(t, q.Filters[0], SearchKeyStatus, false, []string{StatusOpen})
	if q.Filters[1].Key != SearchKeyAssignee || !q.Filters[1].Me || !q.Filters[1].None {
		t.Fatalf("mine 与未指派应并入受理人：%+v", q.Filters[1])
	}
	assertFilter(t, q.Filters[2], SearchKeyIs, false, []string{"overdue"})
	for _, f := range q.Filters {
		if f.Raw != "is:待受理,overdue,mine,未指派" {
			t.Fatalf("拆开的几条共用同一段原文：%q", f.Raw)
		}
	}
}

func TestParseSearchPeopleAndEntities(t *testing.T) {
	q := parseForTest(`受理人:我 提单人:"张 三",alice 应用:无 标签:已回访 分类:12 -处理组:客服一组`)
	if len(q.Filters) != 6 {
		t.Fatalf("应有 6 个条件：%+v", q.Filters)
	}
	if f := q.Filters[0]; f.Key != SearchKeyAssignee || !f.Me || len(f.Values) != 0 {
		t.Fatalf("受理人:我：%+v", f)
	}
	assertFilter(t, q.Filters[1], SearchKeyRequester, false, []string{"张 三", "alice"})
	if f := q.Filters[2]; f.Key != SearchKeyApp || !f.None {
		t.Fatalf("应用:无：%+v", f)
	}
	assertFilter(t, q.Filters[3], SearchKeyTag, false, []string{"已回访"})
	assertFilter(t, q.Filters[4], SearchKeyCategory, false, []string{"12"})
	assertFilter(t, q.Filters[5], SearchKeyGroup, true, []string{"客服一组"})
}

func TestParseSearchUnknownKeyIsText(t *testing.T) {
	q := parseForTest("https://example.com/a 12:30")
	if len(q.Filters) != 0 || len(q.Terms) != 2 {
		t.Fatalf("不认识的键按关键词处理：%+v", q)
	}
	if q.Terms[0].Text != "https://example.com/a" || q.Terms[1].Text != "12:30" {
		t.Fatalf("原文应完整保留：%+v", q.Terms)
	}
}

func TestParseSearchInvalidValuesWarn(t *testing.T) {
	q := parseForTest("状态:不存在 创建:明年 评分:很多 优先级:")
	if len(q.Filters) != 0 {
		t.Fatalf("值不合法的条件应被忽略：%+v", q.Filters)
	}
	if len(q.Warnings) != 4 {
		t.Fatalf("每条都要提示：%v", q.Warnings)
	}
	for _, w := range q.Warnings {
		if !strings.Contains(w, "「") {
			t.Fatalf("提示应点出是哪一项：%q", w)
		}
	}
}

func TestParseSearchFields(t *testing.T) {
	q := parseForTest("in:标题,备注 闪退")
	if !reflect.DeepEqual(q.Fields, []string{SearchFieldNote, SearchFieldTitle}) {
		t.Fatalf("in: 范围不对：%v", q.Fields)
	}
	if !q.SearchesField(SearchFieldTitle) || q.SearchesField(SearchFieldContent) || !q.RestrictedFields() {
		t.Fatal("只搜标题与备注")
	}
	if !parseForTest("闪退").SearchesField(SearchFieldContent) {
		t.Fatal("没写 in: 时全部都搜")
	}
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, searchTestLoc)
}

func TestParseSearchTimeRanges(t *testing.T) {
	cases := []struct {
		in       string
		from, to *time.Time
	}{
		{"2026-11-01", ptrTime(day(2026, 11, 1)), ptrTime(day(2026, 11, 2))},
		{">2026-11-01", ptrTime(day(2026, 11, 2)), nil},
		{">=2026-11-01", ptrTime(day(2026, 11, 1)), nil},
		{"<2026-11-01", nil, ptrTime(day(2026, 11, 1))},
		{"<=2026/11/01", nil, ptrTime(day(2026, 11, 2))},
		{"2026-11", ptrTime(day(2026, 11, 1)), ptrTime(day(2026, 12, 1))},
		{"2026-11-01..2026-11-30", ptrTime(day(2026, 11, 1)), ptrTime(day(2026, 12, 1))},
		{"2026-11-20..", ptrTime(day(2026, 11, 20)), nil},
		{"今天", ptrTime(day(2026, 12, 3)), ptrTime(day(2026, 12, 4))},
		{"昨天", ptrTime(day(2026, 12, 2)), ptrTime(day(2026, 12, 3))},
		{"本周", ptrTime(day(2026, 11, 30)), ptrTime(day(2026, 12, 7))},
		{"上月", ptrTime(day(2026, 11, 1)), ptrTime(day(2026, 12, 1))},
		{"7d", ptrTime(searchTestNow.AddDate(0, 0, -7)), nil},
		{"<7天", ptrTime(searchTestNow.AddDate(0, 0, -7)), nil},
		{">30d", nil, ptrTime(searchTestNow.AddDate(0, 0, -30))},
		{"24h", ptrTime(searchTestNow.Add(-24 * time.Hour)), nil},
		{"7d..30d", ptrTime(searchTestNow.AddDate(0, 0, -30)), ptrTime(searchTestNow.AddDate(0, 0, -7))},
	}
	for _, c := range cases {
		q := parseForTest("创建:" + c.in)
		if len(q.Filters) != 1 || len(q.Filters[0].Times) != 1 {
			t.Fatalf("%s 应解析成一个区间：%+v %v", c.in, q.Filters, q.Warnings)
		}
		got := q.Filters[0].Times[0]
		if !sameTime(got.From, c.from) || !sameTime(got.To, c.to) {
			t.Errorf("%s = [%v, %v)，应为 [%v, %v)", c.in, fmtTime(got.From), fmtTime(got.To), fmtTime(c.from), fmtTime(c.to))
		}
	}
}

func TestParseSearchNumberRanges(t *testing.T) {
	cases := []struct {
		in       string
		min, max *int64
	}{
		{"3", ptrInt(3), ptrInt(3)},
		{">3", ptrInt(4), nil},
		{">=3", ptrInt(3), nil},
		{"<3", nil, ptrInt(2)},
		{"<=3", nil, ptrInt(3)},
		{"4..5", ptrInt(4), ptrInt(5)},
		{"5..4", ptrInt(4), ptrInt(5)},
		{"..2", nil, ptrInt(2)},
	}
	for _, c := range cases {
		q := parseForTest("评分:" + c.in)
		if len(q.Filters) != 1 || len(q.Filters[0].Numbers) != 1 {
			t.Fatalf("%s 应解析成一个区间：%+v %v", c.in, q.Filters, q.Warnings)
		}
		got := q.Filters[0].Numbers[0]
		if !sameInt(got.Min, c.min) || !sameInt(got.Max, c.max) {
			t.Errorf("%s = [%v, %v]", c.in, got.Min, got.Max)
		}
	}
	if q := parseForTest("评分:无"); !q.Filters[0].None {
		t.Fatal("评分:无 = 没评价")
	}
}

func TestParseSearchTokenLimit(t *testing.T) {
	q := parseForTest(strings.Repeat("a ", searchMaxTokens+5))
	if len(q.Terms) != searchMaxTokens || len(q.Warnings) != 1 {
		t.Fatalf("超出的词应忽略并提示：%d %v", len(q.Terms), q.Warnings)
	}
}

func TestSearchSnippet(t *testing.T) {
	long := strings.Repeat("前文", 80) + "打开就闪退了" + strings.Repeat("后文", 80)
	got := SearchSnippet(long, []string{"闪退"}, 40)
	if !strings.Contains(got, "闪退") || !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("片段应围绕命中词并标出截断：%q", got)
	}
	if SearchSnippet("短句\n\n换行", []string{"x"}, 40) != "短句 换行" {
		t.Fatal("短内容原样返回，空白合并")
	}
	if got := SearchSnippet(strings.Repeat("字", 100), []string{"无"}, 10); got != strings.Repeat("字", 10)+"…" {
		t.Fatalf("没命中时取开头：%q", got)
	}
}

func TestSearchCatalogAliasesUnique(t *testing.T) {
	seen := map[string]string{}
	for _, key := range SearchSyntax() {
		for _, name := range append([]string{key.Key}, key.Aliases...) {
			lower := strings.ToLower(name)
			if other, ok := seen[lower]; ok {
				t.Fatalf("键名「%s」同时属于 %s 与 %s", name, other, key.Key)
			}
			seen[lower] = key.Key
		}
	}
}

func assertFilter(t *testing.T, f SearchFilter, key string, negate bool, values []string) {
	t.Helper()
	if f.Key != key || f.Negate != negate || !reflect.DeepEqual(f.Values, values) {
		t.Fatalf("条件应为 %s negate=%v %v，得到 %+v", key, negate, values, f)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
func ptrInt(n int64) *int64          { return &n }

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func sameInt(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func fmtTime(t *time.Time) string {
	if t == nil {
		return "∞"
	}
	return t.Format(time.RFC3339)
}
