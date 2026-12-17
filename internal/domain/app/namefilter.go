package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// 名称敏感词（docs/account-setup.md「名称敏感词」）。
//
// 用户名与昵称里不许出现的词，按应用配置，存在 apps.settings.nameFilter。
// 比较前双方都经 FoldName：NFKC 规范化（全角、兼容字符变成普通字符）→ Unicode 大小写折叠 → 只留字母与数字，
// 所以「Ｖｏｙａｇｅ」「v o y a g e」「Voy_age」都命中「Voyage」。

// NameFilterSettingsKey 应用设置里存放名称敏感词的键。
const NameFilterSettingsKey = "nameFilter"

// 名称敏感词的数量与长度上限。
const (
	NameFilterMaxWords     = 500
	NameFilterMaxWordRunes = 32
)

// NameFilter 应用的名称敏感词。
type NameFilter struct {
	// Words 敏感词，保存时去掉首尾空白并按折叠后的形式去重
	Words []string `json:"words"`
}

var nameFolder = cases.Fold()

// FoldName 名称比较用的形式：NFKC → 大小写折叠 → 只留字母与数字。纯计算。
func FoldName(value string) string {
	folded := nameFolder.String(norm.NFKC.String(value))
	var builder strings.Builder
	builder.Grow(len(folded))
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// NormalizeNameFilter 清洗并校验敏感词表。
func NormalizeNameFilter(filter NameFilter) (NameFilter, error) {
	words := make([]string, 0, len(filter.Words))
	seen := make(map[string]struct{}, len(filter.Words))
	for _, word := range filter.Words {
		word = strings.TrimSpace(word)
		if word == "" {
			continue
		}
		if utf8.RuneCountInString(word) > NameFilterMaxWordRunes {
			return filter, fmt.Errorf("敏感词「%s」超过 %d 个字符", word, NameFilterMaxWordRunes)
		}
		folded := FoldName(word)
		if folded == "" {
			return filter, fmt.Errorf("敏感词「%s」不含字母或数字，无法匹配", word)
		}
		if _, ok := seen[folded]; ok {
			continue
		}
		seen[folded] = struct{}{}
		words = append(words, word)
	}
	if len(words) > NameFilterMaxWords {
		return filter, fmt.Errorf("敏感词最多 %d 个", NameFilterMaxWords)
	}
	return NameFilter{Words: words}, nil
}

// NameFilterFromSettings 从应用设置里读出敏感词表；没有配置或结构不对时为空表。
func NameFilterFromSettings(settings map[string]any) NameFilter {
	raw, ok := settings[NameFilterSettingsKey].(map[string]any)
	if !ok {
		return NameFilter{Words: []string{}}
	}
	var filter NameFilter
	if values, ok := raw["words"].([]any); ok {
		for _, value := range values {
			if text, ok := value.(string); ok {
				filter.Words = append(filter.Words, text)
			}
		}
	}
	normalized, err := NormalizeNameFilter(filter)
	if err != nil {
		// 存进去的都校验过；读出来不对只可能是被手工改坏了，丢掉不合规的词，其余照常生效
		kept := NameFilter{Words: []string{}}
		for _, word := range filter.Words {
			if one, err := NormalizeNameFilter(NameFilter{Words: []string{word}}); err == nil && len(one.Words) == 1 &&
				!slices.ContainsFunc(kept.Words, func(w string) bool { return FoldName(w) == FoldName(word) }) &&
				len(kept.Words) < NameFilterMaxWords {
				kept.Words = append(kept.Words, one.Words[0])
			}
		}
		return kept
	}
	return normalized
}

// ToMap 写回应用设置的形状。
func (f NameFilter) ToMap() map[string]any {
	words := make([]any, 0, len(f.Words))
	for _, word := range f.Words {
		words = append(words, word)
	}
	return map[string]any{"words": words}
}

// Match 名称里含有哪个敏感词；没有命中时返回空串。纯计算。
func (f NameFilter) Match(name string) string {
	if len(f.Words) == 0 {
		return ""
	}
	folded := FoldName(name)
	if folded == "" {
		return ""
	}
	for _, word := range f.Words {
		if w := FoldName(word); w != "" && strings.Contains(folded, w) {
			return word
		}
	}
	return ""
}
