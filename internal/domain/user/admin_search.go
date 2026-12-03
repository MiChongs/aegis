package user

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// 管理端用户搜索：输入识别、命中字段判定与排序。
//
// 三件事都是纯函数：搜索框的联想接口、单元测试与控制台的提示文案共用同一套判据，
// 「为什么这个人排在第一」只有一个答案。

// PublicIDMin 对外用户 ID 号段的下界（迁移 000112）：16 位且不小于它的数字只可能是对外 ID。
const PublicIDMin int64 = 1_000_000_000_000_000

// AdminUserSummary 应用用户按账号状态与会员状态的分布，控制台筛选分段上的计数。
type AdminUserSummary struct {
	Total    int64 `json:"total"`
	Enabled  int64 `json:"enabled"`
	Disabled int64 `json:"disabled"`
	Member   int64 `json:"member"`
	Timed    int64 `json:"timed"`
	Lifetime int64 `json:"lifetime"`
	Expired  int64 `json:"expired"`
	NoVIP    int64 `json:"none"`
}

// AdminUserSearchKind 搜索框输入的形态。
type AdminUserSearchKind string

const (
	SearchKindPublicID AdminUserSearchKind = "publicId"
	SearchKindUserID   AdminUserSearchKind = "userId"
	SearchKindNumber   AdminUserSearchKind = "number"
	SearchKindEmail    AdminUserSearchKind = "email"
	SearchKindPhone    AdminUserSearchKind = "phone"
	SearchKindIP       AdminUserSearchKind = "ip"
	SearchKindText     AdminUserSearchKind = "text"
)

// 会员状态筛选取值。member = 当前是会员（限时在期或永久），timed = 限时在期，
// lifetime = 永久，expired = 曾开通限时会员且已到期、也不是永久，none = 从未开通。
const (
	VIPFilterMember   = "member"
	VIPFilterTimed    = "timed"
	VIPFilterLifetime = "lifetime"
	VIPFilterExpired  = "expired"
	VIPFilterNone     = "none"
)

// AdminUserVIPFilters 全部合法的会员状态筛选值。
var AdminUserVIPFilters = []string{VIPFilterMember, VIPFilterTimed, VIPFilterLifetime, VIPFilterExpired, VIPFilterNone}

// NormalizeVIPFilter 不认识的值一律当作不限：一个拼错的参数不该让列表打不开。
func NormalizeVIPFilter(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, item := range AdminUserVIPFilters {
		if value == item {
			return item
		}
	}
	return ""
}

// ClassifyAdminUserSearch 识别输入形态。顺序即优先级：形态越明确越靠前。
func ClassifyAdminUserSearch(raw string) AdminUserSearchKind {
	value := strings.TrimSpace(raw)
	if value == "" {
		return SearchKindText
	}
	if strings.HasPrefix(value, "#") {
		digits := strings.TrimSpace(value[1:])
		if id, err := strconv.ParseInt(digits, 10, 64); err == nil && id > 0 {
			if len(digits) == 16 && id >= PublicIDMin {
				return SearchKindPublicID
			}
			return SearchKindUserID
		}
		return SearchKindText
	}
	if isAllDigits(value) {
		switch {
		case len(value) == 16:
			if id, err := strconv.ParseInt(value, 10, 64); err == nil && id >= PublicIDMin {
				return SearchKindPublicID
			}
		case len(value) <= 12:
			// 1–12 位纯数字首先是号码（docs/user-number.md）；11 位同时可能是手机号，
			// 两者都会参与匹配，形态只决定提示文案与默认检索方式
			return SearchKindNumber
		}
		return SearchKindPhone
	}
	if strings.HasPrefix(value, "+") && isAllDigits(strings.TrimPrefix(value, "+")) {
		return SearchKindPhone
	}
	if strings.Contains(value, "@") {
		return SearchKindEmail
	}
	if looksLikeIP(value) {
		return SearchKindIP
	}
	return SearchKindText
}

// AdminUserSearchMatch 一个命中字段。Level：3 完全相同，2 开头相同，1 包含，0 拼音或首字母命中。
type AdminUserSearchMatch struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Value string `json:"value"`
	Level int    `json:"level"`
}

const (
	MatchLevelPinyin   = 0
	MatchLevelContains = 1
	MatchLevelPrefix   = 2
	MatchLevelExact    = 3
)

// AdminUserSearchHit 联想结果里的一位用户。
type AdminUserSearchHit struct {
	User    AdminUserView          `json:"user"`
	Score   int                    `json:"score"`
	Matches []AdminUserSearchMatch `json:"matches"`
}

// AdminUserSearchResult 联想接口的返回。Total 是同一关键字在列表里的命中总数。
type AdminUserSearchResult struct {
	Query  string               `json:"query"`
	Kind   AdminUserSearchKind  `json:"kind"`
	Total  int64                `json:"total"`
	Items  []AdminUserSearchHit `json:"items"`
	TookMs int64                `json:"tookMs"`
}

type searchField struct {
	field string
	label string
	value string
	// digits 为真时按纯数字比较（号码、手机号里的空格与连字符不算）
	digits bool
}

// MatchAdminUserFields 判定输入命中了这位用户的哪些字段，按命中程度从高到低排列。
//
// 检索本身可能走拼音索引：「zhangsan」能找到昵称「张三」，但任何字段的原文都不含它。
// 这种情况返回一条 Level 0 的「读音」命中，让界面说得出这个人为什么在结果里。
func MatchAdminUserFields(view AdminUserView, raw string) []AdminUserSearchMatch {
	query := strings.TrimSpace(raw)
	if query == "" {
		return nil
	}
	needle := strings.ToLower(query)
	idNeedle := ""
	if strings.HasPrefix(needle, "#") {
		idNeedle = strings.TrimSpace(needle[1:])
		needle = idNeedle
	}
	digitNeedle := digitsOnly(needle)

	fields := []searchField{
		{field: "number", label: "号码", value: view.Number, digits: true},
		{field: "publicId", label: "对外 ID", value: formatID(view.PublicID), digits: true},
		{field: "id", label: "用户 ID", value: formatID(view.ID), digits: true},
		{field: "account", label: "账号", value: view.Account},
		{field: "nickname", label: "昵称", value: view.Nickname},
		{field: "email", label: "邮箱", value: view.Email},
		{field: "phone", label: "手机", value: view.Phone, digits: true},
		{field: "inviteCode", label: "邀请码", value: view.InviteCode},
		{field: "registerIp", label: "注册 IP", value: view.RegisterIP},
		{field: "markcode", label: "标识码", value: view.MarkCode},
	}

	matches := make([]AdminUserSearchMatch, 0, 2)
	for _, item := range fields {
		value := strings.TrimSpace(item.value)
		if value == "" {
			continue
		}
		// `#123` 只认 ID 类字段：带井号的意图就是按 ID 直达
		if idNeedle != "" && item.field != "id" && item.field != "publicId" {
			continue
		}
		level := -1
		if item.digits {
			if digitNeedle != "" && len(digitNeedle) == len(strings.TrimPrefix(needle, "+")) {
				level = compareLevel(digitsOnly(value), digitNeedle)
			}
			// 号码是数字串但手机号可能带国家码：原文也比一次，取高的那个
			if textLevel := compareLevel(strings.ToLower(value), needle); textLevel > level {
				level = textLevel
			}
		} else {
			level = compareLevel(strings.ToLower(value), needle)
		}
		if level < MatchLevelContains {
			continue
		}
		matches = append(matches, AdminUserSearchMatch{Field: item.field, Label: item.label, Value: value, Level: level})
	}

	if len(matches) == 0 && idNeedle == "" && (view.Nickname != "" || view.Account != "") {
		value := view.Nickname
		if value == "" {
			value = view.Account
		}
		matches = append(matches, AdminUserSearchMatch{Field: "pinyin", Label: "读音", Value: value, Level: MatchLevelPinyin})
	}

	sort.SliceStable(matches, func(i, j int) bool { return matches[i].Level > matches[j].Level })
	return matches
}

// RankAdminUserSearchHits 给候选人打分并排序：命中程度高的在前，同分保持检索引擎给出的顺序。
func RankAdminUserSearchHits(items []AdminUserView, raw string, limit int) []AdminUserSearchHit {
	hits := make([]AdminUserSearchHit, 0, len(items))
	for _, item := range items {
		matches := MatchAdminUserFields(item, raw)
		score := MatchLevelPinyin
		if len(matches) > 0 {
			score = matches[0].Level
		}
		hits = append(hits, AdminUserSearchHit{User: item, Score: score, Matches: matches})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func compareLevel(value string, needle string) int {
	if value == "" || needle == "" {
		return -1
	}
	switch {
	case value == needle:
		return MatchLevelExact
	case strings.HasPrefix(value, needle):
		return MatchLevelPrefix
	case strings.Contains(value, needle):
		return MatchLevelContains
	}
	return -1
}

func formatID(id int64) string {
	if id <= 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func isAllDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func digitsOnly(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// looksLikeIP 输入到一半的地址也算（「192.168.」），检索走包含匹配。
func looksLikeIP(value string) bool {
	if strings.Count(value, ".") >= 1 {
		parts := strings.Split(value, ".")
		if len(parts) > 4 {
			return false
		}
		for index, part := range parts {
			if part == "" && index == len(parts)-1 {
				continue
			}
			if !isAllDigits(part) || len(part) > 3 {
				return false
			}
		}
		return len(parts) >= 2
	}
	if strings.Count(value, ":") >= 2 {
		for _, r := range value {
			if r != ':' && !unicode.Is(unicode.ASCII_Hex_Digit, r) {
				return false
			}
		}
		return true
	}
	return false
}
