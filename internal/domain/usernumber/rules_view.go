package usernumber

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ── 摇号来源 ──

// DrawSource 摇号的一个来源：一级（按规律造号）或一条规则（按规则造号）。
type DrawSource struct {
	Tier   int
	Rule   *Rule
	Weight float64
}

// DrawSources 这个人摇号时的来源与权重：各级的基础权重（非普通级乘号运），加上对他开了摇号、
// 权重大于 0 的规则（同样乘号运）。一条规则只取对他生效的那条对照的权重。
func (s *Settings) DrawSources(m Membership, luck float64) []DrawSource {
	out := []DrawSource{}
	for tier, w := range s.LuckWeights(luck) {
		if w > 0 {
			out = append(out, DrawSource{Tier: tier, Weight: w})
		}
	}
	if luck <= 0 {
		luck = 1
	}
	for i := range s.Rules {
		rule := &s.Rules[i]
		if !rule.Enabled {
			continue
		}
		if a := rule.accessFor(m); a != nil && a.Draw && a.DrawWeight > 0 {
			out = append(out, DrawSource{Tier: -1, Rule: rule, Weight: a.DrawWeight * luck})
		}
	}
	return out
}

// RollSource 按权重抽一个来源。
func RollSource(sources []DrawSource, r Float) DrawSource {
	total := 0.0
	for _, s := range sources {
		total += s.Weight
	}
	if total <= 0 || len(sources) == 0 {
		return DrawSource{Tier: TierCommon}
	}
	x := r.Float64() * total
	for _, s := range sources {
		if x < s.Weight {
			return s
		}
		x -= s.Weight
	}
	return sources[len(sources)-1]
}

// ── 展示 ──

var matcherKindNames = map[string]string{
	MatchLength:   "按位数",
	MatchPattern:  "内置规律",
	MatchTail:     "尾号",
	MatchPrefix:   "开头",
	MatchContains: "包含",
	MatchTemplate: "模板",
	MatchBirthday: "生日",
	MatchRegex:    "正则",
}

var anchorNames = map[string]string{AnchorTail: "尾部", AnchorHead: "开头", AnchorFull: "整号", AnchorAny: "任意位置"}

// MatcherKinds 匹配方式目录（键与中文名）。
func MatcherKinds() []KeyLabel {
	keys := []string{MatchLength, MatchPattern, MatchTail, MatchPrefix, MatchContains, MatchTemplate, MatchBirthday, MatchRegex}
	out := make([]KeyLabel, 0, len(keys))
	for _, k := range keys {
		out = append(out, KeyLabel{Key: k, Label: matcherKindNames[k]})
	}
	return out
}

// KeyLabel 目录里的一项。
type KeyLabel struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// DescribeMatcher 匹配器的一句话说明（规则列表、用户端「我的档位能拿什么」用）。
func DescribeMatcher(m Matcher) string {
	var parts []string
	switch m.Kind {
	case MatchLength:
	case MatchPattern:
		names := make([]string, 0, len(m.Patterns))
		for _, k := range m.Patterns {
			names = append(names, PatternName(k))
		}
		parts = append(parts, strings.Join(names, " / "))
	case MatchTail:
		parts = append(parts, "尾号 "+strings.Join(m.Values, " / "))
	case MatchPrefix:
		parts = append(parts, "开头 "+strings.Join(m.Values, " / "))
	case MatchContains:
		parts = append(parts, "含 "+strings.Join(m.Values, " / "))
	case MatchTemplate:
		parts = append(parts, "模板 "+m.Template+"（"+anchorNames[m.anchor()]+"）")
	case MatchBirthday:
		parts = append(parts, "生日尾号（"+m.Format+"）")
	case MatchRegex:
		parts = append(parts, "正则 "+m.Regex)
	}
	if len(m.Lengths) > 0 {
		ls := make([]string, 0, len(m.Lengths))
		for _, l := range m.Lengths {
			ls = append(ls, strconv.Itoa(l))
		}
		parts = append(parts, strings.Join(ls, " / ")+" 位")
	}
	if len(parts) == 0 {
		return "全部号码"
	}
	return strings.Join(parts, "，")
}

// ── 改动摘要（写进设置改动日志） ──

// DiffSettings 两份设置之间改了什么，一行一项（中文）。没有改动返回空。
func DiffSettings(before, after Settings) []string {
	out := []string{}
	field := func(label string, a, b any) {
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if string(ja) != string(jb) {
			out = append(out, fmt.Sprintf("%s：%s → %s", label, ja, jb))
		}
	}
	field("开放换号", before.Enabled, after.Enabled)
	field("允许自选", before.SelfPick, after.SelfPick)
	field("普通号位数", []int{before.MinLength, before.MaxLength}, []int{after.MinLength, after.MaxLength})
	field("默认位数", before.DefaultLength, after.DefaultLength)
	field("换号冷却（天）", before.CooldownDays, after.CooldownDays)
	field("加速卡每张（小时）", before.BoostHours, after.BoostHours)
	field("旧号冻结（天）", before.FreezeDays, after.FreezeDays)
	field("摇号候选数", before.DrawCandidates, after.DrawCandidates)
	field("候选锁定（分钟）", before.DrawHoldMinutes, after.DrawHoldMinutes)
	field("摇号权重", before.DrawWeights, after.DrawWeights)
	field("号运差异", before.LuckSpread, after.LuckSpread)
	field("号运至尊加成", before.LuckSupreme, after.LuckSupreme)
	field("规律等级", before.PatternTiers, after.PatternTiers)
	field("短号", before.Short, after.Short)
	field("首位为 0 的号码", before.LeadingZero, after.LeadingZero)
	field("档位方案", before.Profiles, after.Profiles)
	field("默认保留策略", before.Retention, after.Retention)

	index := func(rules []Rule) map[string]Rule {
		m := make(map[string]Rule, len(rules))
		for _, r := range rules {
			m[r.ID] = r
		}
		return m
	}
	old, cur := index(before.Rules), index(after.Rules)
	for _, r := range after.Rules {
		prev, ok := old[r.ID]
		if !ok {
			out = append(out, "新增规则「"+r.Name+"」")
			continue
		}
		pa, _ := json.Marshal(prev)
		pb, _ := json.Marshal(r)
		if string(pa) != string(pb) {
			out = append(out, "修改规则「"+r.Name+"」"+ruleDelta(prev, r))
		}
	}
	for _, r := range before.Rules {
		if _, ok := cur[r.ID]; !ok {
			out = append(out, "删除规则「"+r.Name+"」")
		}
	}
	ids := func(rules []Rule) []string {
		out := make([]string, 0, len(rules))
		for _, r := range rules {
			if _, ok := old[r.ID]; ok {
				if _, ok := cur[r.ID]; ok {
					out = append(out, r.ID)
				}
			}
		}
		return out
	}
	if !slices.Equal(ids(before.Rules), ids(after.Rules)) {
		out = append(out, "调整了规则顺序（优先级）")
	}
	return out
}

func ruleDelta(a, b Rule) string {
	var parts []string
	if a.Enabled != b.Enabled {
		if b.Enabled {
			parts = append(parts, "启用")
		} else {
			parts = append(parts, "停用")
		}
	}
	if a.Name != b.Name {
		parts = append(parts, "改名（原「"+a.Name+"」）")
	}
	ja, _ := json.Marshal(a.Match)
	jb, _ := json.Marshal(b.Match)
	if string(ja) != string(jb) {
		parts = append(parts, "匹配："+DescribeMatcher(b.Match))
	}
	ja, _ = json.Marshal(a.Access)
	jb, _ = json.Marshal(b.Access)
	if string(ja) != string(jb) {
		parts = append(parts, "对照")
	}
	if (a.Tier == nil) != (b.Tier == nil) || (a.Tier != nil && b.Tier != nil && *a.Tier != *b.Tier) {
		parts = append(parts, "等级")
	}
	if a.Exclusive != b.Exclusive {
		parts = append(parts, "独占")
	}
	if a.Retention != b.Retention {
		parts = append(parts, "保留策略")
	}
	if len(parts) == 0 {
		return ""
	}
	return "：" + strings.Join(parts, "、")
}
