package app

import (
	"strings"
	"testing"
)

func TestNameFilterMatch(t *testing.T) {
	filter, err := NormalizeNameFilter(NameFilter{Words: []string{" Voyage ", "官方"}})
	if err != nil {
		t.Fatal(err)
	}
	hits := []string{
		"Voyage", "voyage", "VOYAGE", "傻逼Voyage趁早倒闭", "Ｖｏｙａｇｅ", "v o y a g e", "Voy_age", "voy.age-fan", "我是官方",
	}
	for _, name := range hits {
		if filter.Match(name) == "" {
			t.Errorf("%q 应命中敏感词", name)
		}
	}
	misses := []string{"voyger", "Voya", "travel", "官网", "", "___"}
	for _, name := range misses {
		if word := filter.Match(name); word != "" {
			t.Errorf("%q 不应命中，得到 %q", name, word)
		}
	}
	if (NameFilter{}).Match("Voyage") != "" {
		t.Error("空表不拦任何名字")
	}
}

func TestNormalizeNameFilter(t *testing.T) {
	got, err := NormalizeNameFilter(NameFilter{Words: []string{"Voyage", " ", "VOYAGE", "Ｖｏｙａｇｅ", "官方"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.Words, ",") != "Voyage,官方" {
		t.Fatalf("应去掉空白并按折叠后的形式去重：%v", got.Words)
	}
	if _, err := NormalizeNameFilter(NameFilter{Words: []string{"_-."}}); err == nil {
		t.Error("不含字母数字的词无法匹配，应拒绝")
	}
	if _, err := NormalizeNameFilter(NameFilter{Words: []string{strings.Repeat("长", NameFilterMaxWordRunes+1)}}); err == nil {
		t.Error("超长的词应拒绝")
	}
	many := make([]string, NameFilterMaxWords+1)
	for i := range many {
		many[i] = "w" + strings.Repeat("x", i%30) + string(rune('a'+i%26)) + string(rune('a'+i/26%26))
	}
	if _, err := NormalizeNameFilter(NameFilter{Words: many}); err == nil {
		t.Error("超过数量上限应拒绝")
	}
}

func TestNameFilterSettingsRoundTrip(t *testing.T) {
	if got := NameFilterFromSettings(nil); got.Words == nil || len(got.Words) != 0 {
		t.Fatalf("没配置时是空表：%#v", got)
	}
	filter, _ := NormalizeNameFilter(NameFilter{Words: []string{"Voyage"}})
	settings := map[string]any{NameFilterSettingsKey: map[string]any{"words": []any{"Voyage"}}}
	if got := NameFilterFromSettings(settings); strings.Join(got.Words, ",") != strings.Join(filter.Words, ",") {
		t.Fatalf("读回不一致：%v", got.Words)
	}
	if got := filter.ToMap()["words"].([]any); len(got) != 1 || got[0] != "Voyage" {
		t.Fatalf("写回形状不对：%v", got)
	}
	broken := map[string]any{NameFilterSettingsKey: map[string]any{"words": []any{"Voyage", "_-.", 7, "voyage"}}}
	if got := NameFilterFromSettings(broken); strings.Join(got.Words, ",") != "Voyage" {
		t.Fatalf("手工改坏的词表应只保留合规的词：%v", got.Words)
	}
}
