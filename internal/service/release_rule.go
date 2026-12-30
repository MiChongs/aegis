package service

import (
	"slices"
	"strconv"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
)

// 定向规则的编译与求值。规则在写入时已经过 NormalizeReleaseRule 校验，这里把它编译成闭包：
// 取值预先解析成集合与整数，检测热路径上不再解析字符串。

type releaseMatcher func(viewer *releaseViewer, now time.Time) bool

func compileReleaseRule(rule appdomain.ReleaseRule) releaseMatcher {
	parts := make([]releaseMatcher, 0, len(rule.Conditions)+len(rule.Groups))
	for _, cond := range rule.Conditions {
		parts = append(parts, compileReleaseCondition(cond))
	}
	for _, group := range rule.Groups {
		if !group.IsEmpty() {
			parts = append(parts, compileReleaseRule(group))
		}
	}
	matchAny, not := rule.Match == appdomain.ReleaseRuleMatchAny, rule.Not
	return func(viewer *releaseViewer, now time.Time) bool {
		if len(parts) == 0 {
			return true
		}
		result := !matchAny
		for _, part := range parts {
			if part(viewer, now) == matchAny {
				result = matchAny
				break
			}
		}
		return result != not
	}
}

// compileReleaseCondition 取不到值时：肯定式（属于、大于……）判不符合，否定式（不属于、不包含、无值）判符合。
func compileReleaseCondition(cond appdomain.ReleaseCondition) releaseMatcher {
	switch cond.Field {
	case "signedIn", "vip":
		want := len(cond.Values) > 0 && cond.Values[0] == "true"
		field := cond.Field
		return func(v *releaseViewer, _ time.Time) bool {
			if field == "signedIn" {
				return (v.Client.UserID > 0) == want
			}
			return (v.Facts != nil && v.Facts.IsVip) == want
		}
	case "vipTier":
		return anyOf(cond.Op, textSet(cond.Values, foldKey), func(v *releaseViewer) []string {
			if v.Facts == nil {
				return nil
			}
			out := make([]string, len(v.Facts.VipTierIDs))
			for i, id := range v.Facts.VipTierIDs {
				out[i] = strconv.FormatInt(id, 10)
			}
			return out
		})
	case "abi":
		return anyOf(cond.Op, textSet(cond.Values, foldKey), func(v *releaseViewer) []string { return v.Client.Abis })
	case "locale":
		prefixes := localePrefixes(cond.Values)
		return func(v *releaseViewer, _ time.Time) bool {
			switch cond.Op {
			case "exists":
				return strings.TrimSpace(v.Client.Locale) != ""
			case "not_exists":
				return strings.TrimSpace(v.Client.Locale) == ""
			}
			return localeHasPrefix(prefixes, v.Client.Locale) == (cond.Op == "in")
		}
	case "versionCode":
		return numberMatcher(cond, func(v *releaseViewer, _ time.Time) (int64, bool) {
			return v.Client.VersionCode, v.Client.VersionCode > 0
		})
	case "osApi":
		return numberMatcher(cond, func(v *releaseViewer, _ time.Time) (int64, bool) {
			return int64(v.Client.OSVersion), v.Client.OSVersion > 0
		})
	case "userId":
		return numberMatcher(cond, func(v *releaseViewer, _ time.Time) (int64, bool) {
			return v.Client.UserID, v.Client.UserID > 0
		})
	case "level":
		return numberMatcher(cond, func(v *releaseViewer, _ time.Time) (int64, bool) {
			if v.Facts == nil {
				return 0, false
			}
			return int64(v.Facts.Level), true
		})
	case "registeredDays":
		return numberMatcher(cond, func(v *releaseViewer, now time.Time) (int64, bool) {
			if v.Facts == nil || v.Facts.RegisteredAt.IsZero() {
				return 0, false
			}
			return int64(now.Sub(v.Facts.RegisteredAt) / (24 * time.Hour)), true
		})
	case "osVersion":
		return versionMatcher(cond, func(v *releaseViewer) string { return clientOSVersion(&v.Client) })
	case "versionName":
		return versionMatcher(cond, func(v *releaseViewer) string { return v.Client.VersionName })
	}
	if name, ok := strings.CutPrefix(cond.Field, appdomain.ReleaseAttributePrefix); ok {
		get := func(v *releaseViewer) string { return v.Client.Attributes[name] }
		switch cond.Op {
		case "eq", "neq", "gt", "gte", "lt", "lte", "between":
			return attributeMatcher(cond, get)
		}
		return textMatcher(cond, get)
	}
	if get := releaseTextField(cond.Field); get != nil {
		return textMatcher(cond, get)
	}
	// 目录里有而这里没有的字段：测试 TestReleaseRuleFieldsHaveMatcher 会拦下，运行时按不符合处理
	return func(*releaseViewer, time.Time) bool { return false }
}

func releaseTextField(field string) func(*releaseViewer) string {
	switch field {
	case "platform":
		return func(v *releaseViewer) string { return v.Client.Platform }
	case "osName":
		return func(v *releaseViewer) string { return v.Client.OSName }
	case "brand":
		return func(v *releaseViewer) string { return v.Client.Brand }
	case "model":
		return func(v *releaseViewer) string { return v.Client.DeviceModel }
	case "deviceId":
		return func(v *releaseViewer) string { return v.Client.DeviceID }
	case "region":
		return func(v *releaseViewer) string { return v.Client.Region }
	case "country":
		return func(v *releaseViewer) string { return v.Client.Country }
	case "province":
		return func(v *releaseViewer) string { return v.Client.Province }
	case "city":
		return func(v *releaseViewer) string { return v.Client.City }
	case "isp":
		return func(v *releaseViewer) string { return v.Client.ISP }
	}
	return nil
}

func textMatcher(cond appdomain.ReleaseCondition, get func(*releaseViewer) string) releaseMatcher {
	set := textSet(cond.Values, foldKey)
	list := make([]string, 0, len(set))
	for value := range set {
		list = append(list, value)
	}
	op := cond.Op
	return func(v *releaseViewer, _ time.Time) bool {
		value := foldKey(get(v))
		switch op {
		case "in":
			return value != "" && has(set, value)
		case "not_in":
			return !has(set, value)
		case "contains":
			return containsAny(value, list)
		case "not_contains":
			return !containsAny(value, list)
		case "prefix":
			return value != "" && slices.ContainsFunc(list, func(p string) bool { return strings.HasPrefix(value, p) })
		case "exists":
			return value != ""
		case "not_exists":
			return value == ""
		}
		return false
	}
}

func numberMatcher(cond appdomain.ReleaseCondition, get func(*releaseViewer, time.Time) (int64, bool)) releaseMatcher {
	values := make([]int64, 0, len(cond.Values))
	for _, raw := range cond.Values {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
			values = append(values, n)
		}
	}
	set := idSet(values)
	op := cond.Op
	return func(v *releaseViewer, now time.Time) bool {
		value, ok := get(v, now)
		switch op {
		case "in":
			return ok && has(set, value)
		case "not_in":
			return !ok || !has(set, value)
		}
		if !ok || len(values) == 0 {
			return op == "neq"
		}
		return compareOp(op, func(i int) int {
			switch {
			case value < values[i]:
				return -1
			case value > values[i]:
				return 1
			}
			return 0
		}, len(values))
	}
}

func versionMatcher(cond appdomain.ReleaseCondition, get func(*releaseViewer) string) releaseMatcher {
	values, op := cond.Values, cond.Op
	return func(v *releaseViewer, _ time.Time) bool {
		value := strings.TrimSpace(get(v))
		if !appdomain.ValidVersionText(value) || len(values) == 0 {
			return op == "neq" || op == "not_in"
		}
		cmp := func(i int) int { return appdomain.CompareVersionText(value, values[i]) }
		switch op {
		case "in", "not_in":
			for i := range values {
				if cmp(i) == 0 {
					return op == "in"
				}
			}
			return op == "not_in"
		}
		return compareOp(op, cmp, len(values))
	}
}

// attributeMatcher 自定义属性的大小比较：两边都是数字时按数值，否则按版本号，再不行按文本。
func attributeMatcher(cond appdomain.ReleaseCondition, get func(*releaseViewer) string) releaseMatcher {
	values, op := cond.Values, cond.Op
	return func(v *releaseViewer, _ time.Time) bool {
		value := strings.TrimSpace(get(v))
		if value == "" || len(values) == 0 {
			return op == "neq"
		}
		return compareOp(op, func(i int) int { return compareAttribute(value, values[i]) }, len(values))
	}
}

func compareAttribute(a, b string) int {
	if x, err := strconv.ParseFloat(a, 64); err == nil {
		if y, err := strconv.ParseFloat(b, 64); err == nil {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	if appdomain.ValidVersionText(a) && appdomain.ValidVersionText(b) {
		return appdomain.CompareVersionText(a, b)
	}
	return strings.Compare(foldKey(a), foldKey(b))
}

func compareOp(op string, cmp func(int) int, count int) bool {
	switch op {
	case "eq":
		return cmp(0) == 0
	case "neq":
		return cmp(0) != 0
	case "gt":
		return cmp(0) > 0
	case "gte":
		return cmp(0) >= 0
	case "lt":
		return cmp(0) < 0
	case "lte":
		return cmp(0) <= 0
	case "between":
		return count == 2 && cmp(0) >= 0 && cmp(1) <= 0
	}
	return false
}

func anyOf(op string, set map[string]struct{}, get func(*releaseViewer) []string) releaseMatcher {
	return func(v *releaseViewer, _ time.Time) bool {
		hit := slices.ContainsFunc(get(v), func(item string) bool { return has(set, foldKey(item)) })
		return hit == (op == "in")
	}
}

/* ───────────────────── 小工具 ───────────────────── */

func has[K comparable](set map[K]struct{}, key K) bool {
	_, ok := set[key]
	return ok
}

func idSet(ids []int64) map[int64]struct{} {
	if len(ids) == 0 {
		return nil
	}
	out := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

func textSet(values []string, normalize func(string) string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		if key := normalize(value); key != "" {
			out[key] = struct{}{}
		}
	}
	return out
}

func foldKey(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func containsAny(value string, keywords []string) bool {
	return value != "" && slices.ContainsFunc(keywords, func(k string) bool { return strings.Contains(value, k) })
}

func releaseLocaleKey(value string) string { return strings.ReplaceAll(foldKey(value), "_", "-") }

func localePrefixes(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if key := releaseLocaleKey(value); key != "" {
			out = append(out, key)
		}
	}
	return out
}

func localeHasPrefix(prefixes []string, locale string) bool {
	locale = releaseLocaleKey(locale)
	return locale != "" && slices.ContainsFunc(prefixes, func(p string) bool {
		return locale == p || strings.HasPrefix(locale, p+"-")
	})
}

// clientOSVersion 语义化系统版本；老客户端只报整数。
func clientOSVersion(client *appdomain.ReleaseClient) string {
	if name := strings.TrimSpace(client.OSVersionName); name != "" {
		return name
	}
	if client.OSVersion > 0 {
		return strconv.Itoa(client.OSVersion)
	}
	return ""
}
