package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 定向规则：条件可以「全部 / 任一」组合、可以取反、可以嵌套，也可以存成人群复用。
// 字段目录是唯一事实来源：服务端校验、判定与控制台的规则编辑器都读它。

const (
	ReleaseRuleMatchAll = "all"
	ReleaseRuleMatchAny = "any"

	releaseRuleMaxDepth      = 4
	releaseRuleMaxConditions = 60
	releaseRuleMaxValues     = 500
)

// ReleaseRule 一组条件。空组恒为真。
type ReleaseRule struct {
	Match      string             `json:"match"`
	Not        bool               `json:"not,omitempty"`
	Conditions []ReleaseCondition `json:"conditions"`
	Groups     []ReleaseRule      `json:"groups,omitempty"`
}

// ReleaseCondition 一个条件。取值一律是字符串，按字段类型解释。
type ReleaseCondition struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// ReleaseAudience 可复用的人群。
type ReleaseAudience struct {
	ID          int64       `json:"id"`
	AppID       int64       `json:"-"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Rule        ReleaseRule `json:"rule"`
	// UsedBy 引用它的版本数
	UsedBy    int64     `json:"usedBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ReleaseUserFacts 登录用户的事实，只在有规则用到时才查。
type ReleaseUserFacts struct {
	RegisteredAt time.Time
	Level        int
	IsVip        bool
	VipTierIDs   []int64
}

// 字段的取值类型。
const (
	ReleaseFieldString  = "string"
	ReleaseFieldEnum    = "enum"
	ReleaseFieldNumber  = "number"
	ReleaseFieldVersion = "version"
	ReleaseFieldBool    = "bool"
)

// ReleaseRuleField 字段目录的一项。Source 说明事实从哪来：client 客户端上报、ip 按请求 IP 查、user 登录用户。
type ReleaseRuleField struct {
	Key     string              `json:"key"`
	Title   string              `json:"title"`
	Group   string              `json:"group"`
	Type    string              `json:"type"`
	Source  string              `json:"source"`
	Ops     []string            `json:"ops"`
	Options []ReleaseRuleOption `json:"options,omitempty"`
	// Suggest 控制台给取值建议时查哪一类数据（brand / model / region / tier …）
	Suggest string `json:"suggest,omitempty"`
}

type ReleaseRuleOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ReleaseRuleCatalog 规则编辑器需要的全部目录。
type ReleaseRuleCatalog struct {
	Fields []ReleaseRuleField  `json:"fields"`
	Ops    []ReleaseRuleOption `json:"ops"`
	// AttributePrefix 自定义属性的字段名前缀，如 attr.channel
	AttributePrefix string   `json:"attributePrefix"`
	AttributeOps    []string `json:"attributeOps"`
	MaxDepth        int      `json:"maxDepth"`
	MaxConditions   int      `json:"maxConditions"`
}

const ReleaseAttributePrefix = "attr."

var (
	releaseOpsString  = []string{"in", "not_in", "contains", "not_contains", "prefix", "exists", "not_exists"}
	releaseOpsEnum    = []string{"in", "not_in"}
	releaseOpsNumber  = []string{"eq", "neq", "gt", "gte", "lt", "lte", "between", "in", "not_in"}
	releaseOpsVersion = []string{"eq", "neq", "gt", "gte", "lt", "lte", "between", "in", "not_in"}
	releaseOpsBool    = []string{"is"}
	releaseOpsAttr    = []string{"in", "not_in", "contains", "not_contains", "prefix", "eq", "neq", "gt", "gte", "lt", "lte", "between", "exists", "not_exists"}
)

var releaseRuleFields = []ReleaseRuleField{
	{Key: "platform", Title: "平台", Group: "设备", Type: ReleaseFieldEnum, Source: "client", Ops: releaseOpsEnum, Options: []ReleaseRuleOption{
		{"android", "Android"}, {"android_tv", "Android TV"}, {"ios", "iOS"}, {"harmony", "HarmonyOS"}, {"windows", "Windows"}, {"macos", "macOS"}, {"linux", "Linux"}, {"web", "Web"}}},
	{Key: "osName", Title: "系统名称", Group: "设备", Type: ReleaseFieldString, Source: "client", Ops: releaseOpsString, Suggest: "os"},
	{Key: "osVersion", Title: "系统版本", Group: "设备", Type: ReleaseFieldVersion, Source: "client", Ops: releaseOpsVersion},
	{Key: "osApi", Title: "API Level", Group: "设备", Type: ReleaseFieldNumber, Source: "client", Ops: releaseOpsNumber},
	{Key: "brand", Title: "品牌", Group: "设备", Type: ReleaseFieldString, Source: "client", Ops: releaseOpsString, Suggest: "brand"},
	{Key: "model", Title: "机型", Group: "设备", Type: ReleaseFieldString, Source: "client", Ops: releaseOpsString, Suggest: "model"},
	{Key: "abi", Title: "架构", Group: "设备", Type: ReleaseFieldString, Source: "client", Ops: releaseOpsEnum, Suggest: "abi"},
	{Key: "deviceId", Title: "设备标识", Group: "设备", Type: ReleaseFieldString, Source: "client", Ops: releaseOpsString, Suggest: "device"},
	{Key: "locale", Title: "语言", Group: "设备", Type: ReleaseFieldString, Source: "client", Ops: []string{"in", "not_in", "exists", "not_exists"}, Suggest: "locale"},
	{Key: "versionCode", Title: "当前版本码", Group: "应用", Type: ReleaseFieldNumber, Source: "client", Ops: releaseOpsNumber, Suggest: "versionCode"},
	{Key: "versionName", Title: "当前版本号", Group: "应用", Type: ReleaseFieldVersion, Source: "client", Ops: releaseOpsVersion},
	{Key: "region", Title: "地区码", Group: "地理", Type: ReleaseFieldString, Source: "client", Ops: releaseOpsEnum, Suggest: "region"},
	{Key: "country", Title: "国家（按 IP）", Group: "地理", Type: ReleaseFieldString, Source: "ip", Ops: releaseOpsEnum, Suggest: "region"},
	{Key: "province", Title: "省份（按 IP）", Group: "地理", Type: ReleaseFieldString, Source: "ip", Ops: releaseOpsString, Suggest: "province"},
	{Key: "city", Title: "城市（按 IP）", Group: "地理", Type: ReleaseFieldString, Source: "ip", Ops: releaseOpsString, Suggest: "city"},
	{Key: "isp", Title: "运营商（按 IP）", Group: "地理", Type: ReleaseFieldString, Source: "ip", Ops: releaseOpsString, Suggest: "isp"},
	{Key: "signedIn", Title: "已登录", Group: "用户", Type: ReleaseFieldBool, Source: "client", Ops: releaseOpsBool},
	{Key: "userId", Title: "用户", Group: "用户", Type: ReleaseFieldNumber, Source: "client", Ops: releaseOpsEnum, Suggest: "user"},
	{Key: "vip", Title: "会员", Group: "用户", Type: ReleaseFieldBool, Source: "user", Ops: releaseOpsBool},
	{Key: "vipTier", Title: "会员档位", Group: "用户", Type: ReleaseFieldNumber, Source: "user", Ops: releaseOpsEnum, Suggest: "tier"},
	{Key: "level", Title: "用户等级", Group: "用户", Type: ReleaseFieldNumber, Source: "user", Ops: releaseOpsNumber},
	{Key: "registeredDays", Title: "注册天数", Group: "用户", Type: ReleaseFieldNumber, Source: "user", Ops: releaseOpsNumber},
}

// ReleaseRuleCatalogView 控制台的规则编辑器读这一份。
func ReleaseRuleCatalogView() ReleaseRuleCatalog {
	return ReleaseRuleCatalog{
		Fields: releaseRuleFields, AttributePrefix: ReleaseAttributePrefix, AttributeOps: releaseOpsAttr,
		MaxDepth: releaseRuleMaxDepth, MaxConditions: releaseRuleMaxConditions,
		Ops: []ReleaseRuleOption{
			{"in", "属于"}, {"not_in", "不属于"}, {"contains", "包含"}, {"not_contains", "不包含"}, {"prefix", "开头是"},
			{"eq", "等于"}, {"neq", "不等于"}, {"gt", "大于"}, {"gte", "不低于"}, {"lt", "小于"}, {"lte", "不高于"},
			{"between", "介于"}, {"is", "是"}, {"exists", "有值"}, {"not_exists", "无值"},
		},
	}
}

func releaseRuleField(key string) (ReleaseRuleField, bool) {
	if name, ok := strings.CutPrefix(key, ReleaseAttributePrefix); ok {
		if !ValidReleaseAttributeKey(name) {
			return ReleaseRuleField{}, false
		}
		return ReleaseRuleField{Key: key, Title: name, Type: ReleaseFieldString, Source: "client", Ops: releaseOpsAttr}, true
	}
	for _, field := range releaseRuleFields {
		if field.Key == key {
			return field, true
		}
	}
	return ReleaseRuleField{}, false
}

// ValidReleaseAttributeKey 自定义属性名：字母、数字、下划线、连字符，1–32 位。
func ValidReleaseAttributeKey(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// IsEmpty 一个条件都没有。
func (r *ReleaseRule) IsEmpty() bool {
	if r == nil {
		return true
	}
	if len(r.Conditions) > 0 {
		return false
	}
	for i := range r.Groups {
		if !r.Groups[i].IsEmpty() {
			return false
		}
	}
	return true
}

// NeedsUserFacts 规则是否用到登录用户的会员、等级、注册时间；tiers 表示用到会员档位（要多查一次）。
func (r *ReleaseRule) NeedsUserFacts() (facts, tiers bool) {
	if r == nil {
		return false, false
	}
	for _, cond := range r.Conditions {
		if field, ok := releaseRuleField(cond.Field); ok && field.Source == "user" {
			facts = true
			tiers = tiers || cond.Field == "vipTier"
		}
	}
	for i := range r.Groups {
		f, t := r.Groups[i].NeedsUserFacts()
		facts, tiers = facts || f, tiers || t
	}
	return facts, tiers
}

// NormalizeReleaseRule 去空白、去空组、校验字段与取值；返回给管理员看的原因，空串表示通过。
func NormalizeReleaseRule(rule *ReleaseRule) string {
	total := 0
	return normalizeReleaseRule(rule, 1, &total)
}

func normalizeReleaseRule(rule *ReleaseRule, depth int, total *int) string {
	if rule == nil {
		return ""
	}
	if depth > releaseRuleMaxDepth {
		return fmt.Sprintf("条件组最多嵌套 %d 层", releaseRuleMaxDepth)
	}
	if rule.Match != ReleaseRuleMatchAny {
		rule.Match = ReleaseRuleMatchAll
	}
	if rule.Conditions == nil {
		rule.Conditions = []ReleaseCondition{}
	}
	for i := range rule.Conditions {
		*total++
		if *total > releaseRuleMaxConditions {
			return fmt.Sprintf("条件最多 %d 个", releaseRuleMaxConditions)
		}
		if msg := normalizeReleaseCondition(&rule.Conditions[i]); msg != "" {
			return msg
		}
	}
	groups := rule.Groups[:0]
	for i := range rule.Groups {
		if rule.Groups[i].IsEmpty() {
			continue
		}
		if msg := normalizeReleaseRule(&rule.Groups[i], depth+1, total); msg != "" {
			return msg
		}
		groups = append(groups, rule.Groups[i])
	}
	rule.Groups = groups
	return ""
}

func normalizeReleaseCondition(cond *ReleaseCondition) string {
	cond.Field = strings.TrimSpace(cond.Field)
	field, ok := releaseRuleField(cond.Field)
	if !ok {
		return fmt.Sprintf("未知的条件字段：%s", cond.Field)
	}
	if !slices.Contains(field.Ops, cond.Op) {
		return fmt.Sprintf("「%s」不支持这个比较方式：%s", field.Title, cond.Op)
	}
	values := make([]string, 0, len(cond.Values))
	for _, value := range cond.Values {
		value = strings.TrimSpace(value)
		if value == "" || slices.Contains(values, value) && cond.Op != "between" {
			continue
		}
		if len(value) > 200 {
			return fmt.Sprintf("「%s」的取值过长", field.Title)
		}
		values = append(values, value)
	}
	cond.Values = values
	want := -1
	switch cond.Op {
	case "exists", "not_exists":
		cond.Values = []string{}
		return ""
	case "between":
		want = 2
	case "eq", "neq", "gt", "gte", "lt", "lte", "is", "prefix":
		want = 1
	}
	if cond.Op == "prefix" && len(values) > 1 {
		want = -1
	}
	if want > 0 && len(values) != want || len(values) == 0 {
		return fmt.Sprintf("「%s」的取值不完整", field.Title)
	}
	if len(values) > releaseRuleMaxValues {
		return fmt.Sprintf("「%s」的取值最多 %d 个", field.Title, releaseRuleMaxValues)
	}
	for _, value := range values {
		switch field.Type {
		case ReleaseFieldNumber:
			if _, err := strconv.ParseInt(value, 10, 64); err != nil {
				return fmt.Sprintf("「%s」必须是整数", field.Title)
			}
		case ReleaseFieldVersion:
			if !ValidVersionText(value) {
				return fmt.Sprintf("「%s」的版本格式不正确：%s", field.Title, value)
			}
		case ReleaseFieldBool:
			if value != "true" && value != "false" {
				return fmt.Sprintf("「%s」只能是 true 或 false", field.Title)
			}
		case ReleaseFieldEnum:
			if !slices.ContainsFunc(field.Options, func(o ReleaseRuleOption) bool { return o.Value == value }) {
				return fmt.Sprintf("「%s」没有这个取值：%s", field.Title, value)
			}
		}
	}
	return ""
}

// ValidVersionText 以数字开头的版本号：17、17.4.1、10.0.22631、2.3.0-beta.1。
func ValidVersionText(value string) bool {
	value = strings.TrimPrefix(strings.TrimPrefix(value, "v"), "V")
	return value != "" && len(value) <= 64 && value[0] >= '0' && value[0] <= '9'
}

// CompareVersionText 按段比较版本号：数字段按数值、缺的段补 0；主体相同时带预发布后缀的更小（2.0.0-beta < 2.0.0）。
func CompareVersionText(a, b string) int {
	coreA, preA := splitVersionText(a)
	coreB, preB := splitVersionText(b)
	if c := compareVersionParts(coreA, coreB); c != 0 {
		return c
	}
	switch {
	case preA == "" && preB == "":
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	}
	return comparePrerelease(preA, preB)
}

func splitVersionText(value string) (string, string) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(strings.TrimPrefix(value, "v"), "V")
	value, _, _ = strings.Cut(value, "+")
	core, pre, _ := strings.Cut(value, "-")
	core, _, _ = strings.Cut(core, " ")
	return core, strings.ToLower(pre)
}

func compareVersionParts(a, b string) int {
	partsA, partsB := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(partsA), len(partsB)) {
		var x, y string
		if i < len(partsA) {
			x = partsA[i]
		}
		if i < len(partsB) {
			y = partsB[i]
		}
		if c := compareNumericText(leadingDigits(x), leadingDigits(y)); c != 0 {
			return c
		}
	}
	return 0
}

func comparePrerelease(a, b string) int {
	partsA, partsB := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(partsA), len(partsB)) {
		x, y := partsA[i], partsB[i]
		numX, numY := x != "" && leadingDigits(x) == x, y != "" && leadingDigits(y) == y
		var c int
		switch {
		case numX && numY:
			c = compareNumericText(x, y)
		case numX:
			c = -1
		case numY:
			c = 1
		default:
			c = strings.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	return len(partsA) - len(partsB)
}

func leadingDigits(value string) string {
	end := 0
	for end < len(value) && value[end] >= '0' && value[end] <= '9' {
		end++
	}
	return value[:end]
}

// compareNumericText 不转整数，段再长也不会溢出。
func compareNumericText(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}
