package usernumber

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	mrand "math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ── 号码规则（会员档位的号码尾数档位） ──
//
// 一条规则 = 匹配器（哪些号码）+ 等级覆盖（这些号算几级）+ 对照（哪类人能自选 / 能摇到、花什么）
// + 是否独占 + 保留策略（失去资格后号码怎么处理）。规则按应用配置，列表顺序就是优先级（排在前面的先判）。
//
// 判定（Settings.Judge）对一个号码、一个人只有一个结论：
//
//  1. 位数：1–4 位是短号，应用没开放这个位数时谁都拿不到（管理员指定除外）。
//  2. 按顺序找第一条**命中且对这个人有对照**的启用规则，它就是这个号对这个人的「所属规则」，
//     能不能自选、能不能摇到、花什么、取得后受哪种保留策略约束都看它。
//  3. 顺序上先遇到一条命中、独占、但对这个人没有对照的规则：拦下（「需要某某档位」）。
//  4. 一条都不命中：走默认的权益规则（改号卡 / 靓号券按等级），与没有规则时完全一样。
//  5. 位数在普通范围（minLength–maxLength）之外的号（短号也算），只有所属规则的匹配器**明确列出**这个位数才放行：
//     一条「尾号 88 给所有人」的规则不会顺手把 2 位的 88 放出去。
//
// 等级覆盖与「这个人能不能拿」无关：号码的等级对所有人一样（Classify），取第一条命中且写了等级的启用规则。

// 规则与对照的上限。
const (
	MaxRules          = 100
	MaxRuleAccess     = 20
	MaxMatcherValues  = 50
	MaxRuleCostAmount = 100
	MaxRulePoints     = 1_000_000_000
	// ShortMaxLength 1–4 位是短号
	ShortMaxLength = 4
	// RegularMinLength 普通号最短 5 位（minLength 的下限）
	RegularMinLength = 5
)

// 匹配器种类。
const (
	MatchLength   = "length"   // 只看位数（lengths）
	MatchPattern  = "pattern"  // 命中内置规律之一（patterns）
	MatchTail     = "tail"     // 以 values 之一结尾
	MatchPrefix   = "prefix"   // 以 values 之一开头
	MatchContains = "contains" // 含 values 之一
	MatchTemplate = "template" // 模板：A–Z 同字母同数字、不同字母不同数字，x 任意数字，0–9 原样
	MatchBirthday = "birthday" // 尾号是一个日期（format：mmdd / yymmdd / yyyymmdd）
	MatchRegex    = "regex"    // 正则（只允许数字类的子集，保证 Go 与 Postgres 两边语义一致）
)

// 模板的锚定位置。
const (
	AnchorTail = "tail"
	AnchorHead = "head"
	AnchorFull = "full"
	AnchorAny  = "any"
)

// 生日格式。
const (
	BirthdayMMDD     = "mmdd"
	BirthdayYYMMDD   = "yymmdd"
	BirthdayYYYYMMDD = "yyyymmdd"
)

// 受众。
const (
	AudienceAll       = "all"       // 所有人
	AudienceNonMember = "nonmember" // 不是会员的人
	AudienceMember    = "member"    // 任意有效会员
	AudienceLifetime  = "lifetime"  // 永久会员
	AudienceTier      = "tier"      // 名下有某个会员档位仍生效的会员期
)

// 花费种类。
const (
	CostDefault = "default" // 按号码等级自动选权益（与没有规则时一样：普通号先用改号卡，其余用最低的够用靓号券）
	CostFree    = "free"    // 免费
	CostRight   = "right"   // 指定权益 × 数量
	CostPoints  = "points"  // 积分
)

// 保留策略。
const (
	RetentionInherit = "inherit" // 规则上：跟随应用的默认策略
	RetentionKeep    = "keep"    // 失去资格后照常持有
	RetentionReclaim = "reclaim" // 失去资格、宽限期过后收回：换成一个默认位数的普通号，旧号冻结给本人
)

// Matcher 一条规则覆盖哪些号码。Lengths 对任何种类都是附加条件（空表示不限位数）。
type Matcher struct {
	Kind     string   `json:"kind"`
	Lengths  []int    `json:"lengths,omitempty"`
	Patterns []string `json:"patterns,omitempty"`
	Values   []string `json:"values,omitempty"`
	Template string   `json:"template,omitempty"`
	Anchor   string   `json:"anchor,omitempty"`
	Format   string   `json:"format,omitempty"`
	Regex    string   `json:"regex,omitempty"`

	re *regexp.Regexp
}

// Cost 取得一个号码要花什么。
type Cost struct {
	Kind string `json:"kind"`
	// Right / Level 指定的权益（change / ticket 1–4 / draw）
	Right string `json:"right,omitempty"`
	Level int    `json:"level,omitempty"`
	// Amount 权益张数或积分数
	Amount int64 `json:"amount,omitempty"`
}

// Access 规则对一类人的对照：能不能自选、能不能摇到、自选花什么。
type Access struct {
	Audience string `json:"audience"`
	TierID   int64  `json:"tierId,omitempty"`
	// Pick 允许自选（花 Cost）
	Pick bool `json:"pick"`
	// Draw 摇号时可以出现：DrawWeight > 0 时按这个权重专门造这条规则的号（与等级权重同一量纲、乘号运）；
	// 为 0 时只是不把这条规则的号从别的来源的候选里剔掉
	Draw       bool    `json:"draw"`
	DrawWeight float64 `json:"drawWeight,omitempty"`
	Cost       Cost    `json:"cost"`
}

// Retention 失去规则资格（会员到期、降档）之后已持有的号码怎么处理。
type Retention struct {
	Mode string `json:"mode"`
	// GraceDays 收回前的宽限天数（0 为下一轮巡检即收回）
	GraceDays int `json:"graceDays,omitempty"`
}

// Rule 一条号码规则。
type Rule struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Enabled bool    `json:"enabled"`
	Match   Matcher `json:"match"`
	// Tier 命中这条规则的号码算几级（空表示按规律判，不覆盖）
	Tier *int `json:"tier,omitempty"`
	// Exclusive 独占：命中这条规则的号码只有对照里的人能拿；不独占时对照之外的人按后面的规则或默认规则走
	Exclusive bool      `json:"exclusive"`
	Access    []Access  `json:"access"`
	Retention Retention `json:"retention"`
	Note      string    `json:"note,omitempty"`
}

// Profile 档位方案：一类人的换号冷却。一个人命中多条时取最短的冷却。
type Profile struct {
	Audience string `json:"audience"`
	TierID   int64  `json:"tierId,omitempty"`
	// CooldownDays 这类人两次换号之间至少隔几天（0 不限）
	CooldownDays int `json:"cooldownDays"`
}

// ShortPolicy 短号（1–4 位）。
type ShortPolicy struct {
	// Enabled 用户能通过规则拿到短号；关闭时只有管理员能指定
	Enabled bool `json:"enabled"`
	// Lengths 开放哪几种位数（1–4）
	Lengths []int `json:"lengths,omitempty"`
	// Grant 物品发放「指定号码」可以发短号
	Grant bool `json:"grant"`
	// Quotas 各位数最多发给用户几个（下标 0 是 1 位，依此类推；0 不限）。在用的号 + 摇号锁定中的候选都占名额，管理员指定不受限
	Quotas [ShortMaxLength]int `json:"quotas"`
	// Apply 短号申请：用户提交、管理员发放（与 Enabled 互相独立，见 apply.go）
	Apply ApplyPolicy `json:"apply"`
}

// LengthOpen 这个位数的短号对用户开放了没有。
func (p ShortPolicy) LengthOpen(length int) bool {
	return p.Enabled && slices.Contains(p.Lengths, length)
}

// Quota 这个位数的配额（0 不限）。
func (p ShortPolicy) Quota(length int) int {
	if length < 1 || length > ShortMaxLength {
		return 0
	}
	return p.Quotas[length-1]
}

// Membership 判定用到的会员事实（由 vip 的持有推出）。
type Membership struct {
	Member   bool    `json:"member"`
	Lifetime bool    `json:"lifetime"`
	Tiers    []int64 `json:"tiers,omitempty"`
}

// Includes 这类人包不包括 m。
func audienceIncludes(audience string, tierID int64, m Membership) bool {
	switch audience {
	case AudienceAll:
		return true
	case AudienceNonMember:
		return !m.Member
	case AudienceMember:
		return m.Member
	case AudienceLifetime:
		return m.Lifetime
	case AudienceTier:
		return tierID > 0 && slices.Contains(m.Tiers, tierID)
	}
	return false
}

// Includes 这条对照覆盖不覆盖 m。
func (a Access) Includes(m Membership) bool { return audienceIncludes(a.Audience, a.TierID, m) }

// Includes 这条方案覆盖不覆盖 m。
func (p Profile) Includes(m Membership) bool { return audienceIncludes(p.Audience, p.TierID, m) }

// AudienceKey 受众的唯一键（tier:12、member……），对照与方案去重、控制台列头都用它。
func AudienceKey(audience string, tierID int64) string {
	if audience == AudienceTier {
		return AudienceTier + ":" + strconv.FormatInt(tierID, 10)
	}
	return audience
}

// AudienceLabel 受众的中文名（档位的名字由调用方给）。
func AudienceLabel(audience string, tierName string) string {
	switch audience {
	case AudienceAll:
		return "所有人"
	case AudienceNonMember:
		return "非会员"
	case AudienceMember:
		return "任意会员"
	case AudienceLifetime:
		return "永久会员"
	case AudienceTier:
		if tierName != "" {
			return tierName
		}
		return "会员档位"
	}
	return audience
}

// ── 匹配 ──

var templatePattern = regexp.MustCompile(`^[A-Zx0-9]{1,12}$`)

// regexAllowed 正则只许出现这些字符：数字、\d、字符类、分组（含 (?: ）、选择、锚点、量词、点。
// 这个子集在 Go（RE2）与 Postgres（ARE）里语义相同，规则编出来的发号排除条件才可信。
var regexAllowed = regexp.MustCompile(`^(?:[0-9\[\]()|^$.{},?*+\-]|\\d|\(\?:)*$`)

// compile 解析正则（只在 kind=regex 时）。
func (m *Matcher) compile() error {
	m.re = nil
	if m.Kind != MatchRegex {
		return nil
	}
	if m.Regex == "" || len(m.Regex) > 200 {
		return fmt.Errorf("正则不能为空且不超过 200 个字符")
	}
	if !regexAllowed.MatchString(m.Regex) {
		return fmt.Errorf("正则只能使用数字、\\d、[]、()、(?:)、|、^、$、.、量词")
	}
	re, err := regexp.Compile(m.Regex)
	if err != nil {
		return fmt.Errorf("正则写错了：%v", err)
	}
	m.re = re
	return nil
}

// Matches 号码（十进制串）命中没有。
func (m *Matcher) Matches(d string) bool {
	if len(m.Lengths) > 0 && !slices.Contains(m.Lengths, len(d)) {
		return false
	}
	switch m.Kind {
	case MatchLength:
		return true
	case MatchPattern:
		for _, key := range m.Patterns {
			if p, ok := FindPattern(key); ok && patternApplies(p, d) {
				return true
			}
		}
		return false
	case MatchTail:
		return slices.ContainsFunc(m.Values, func(v string) bool { return strings.HasSuffix(d, v) })
	case MatchPrefix:
		return slices.ContainsFunc(m.Values, func(v string) bool { return strings.HasPrefix(d, v) })
	case MatchContains:
		return slices.ContainsFunc(m.Values, func(v string) bool { return strings.Contains(d, v) })
	case MatchTemplate:
		return templateMatches(m.Template, m.anchor(), d)
	case MatchBirthday:
		return birthdayTail(d, m.Format)
	case MatchRegex:
		if m.re == nil {
			if m.compile() != nil {
				return false
			}
		}
		return m.re.MatchString(d)
	}
	return false
}

// HasLength 匹配器明确列出了这个位数。
func (m *Matcher) HasLength(length int) bool { return slices.Contains(m.Lengths, length) }

func (m *Matcher) anchor() string {
	switch m.Anchor {
	case AnchorHead, AnchorFull, AnchorAny:
		return m.Anchor
	}
	return AnchorTail
}

func patternApplies(p Pattern, d string) bool {
	if len(p.lengths) > 0 && !slices.Contains(p.lengths, len(d)) {
		return false
	}
	return p.match(d)
}

// templateMatches 模板在锚定位置上能不能套上 d。
func templateMatches(t, anchor, d string) bool {
	if len(t) == 0 || len(t) > len(d) {
		return false
	}
	switch anchor {
	case AnchorHead:
		return templateAt(t, d, 0)
	case AnchorFull:
		return len(t) == len(d) && templateAt(t, d, 0)
	case AnchorAny:
		for start := 0; start+len(t) <= len(d); start++ {
			if templateAt(t, d, start) {
				return true
			}
		}
		return false
	}
	return templateAt(t, d, len(d)-len(t))
}

func templateAt(t, d string, start int) bool {
	var letters [26]byte
	var used [10]bool
	for i := 0; i < len(t); i++ {
		c, digit := t[i], d[start+i]
		switch {
		case c == 'x':
		case c >= '0' && c <= '9':
			if c != digit {
				return false
			}
		case c >= 'A' && c <= 'Z':
			slot := &letters[c-'A']
			if *slot == 0 {
				if used[digit-'0'] {
					return false
				}
				*slot = digit
				used[digit-'0'] = true
			} else if *slot != digit {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// birthdayTail 尾号是一个合法日期。
func birthdayTail(d, format string) bool {
	need := len(format)
	if format != BirthdayMMDD && format != BirthdayYYMMDD && format != BirthdayYYYYMMDD {
		return false
	}
	if len(d) < need {
		return false
	}
	tail := d[len(d)-need:]
	if format == BirthdayYYYYMMDD {
		year, _ := strconv.Atoi(tail[:4])
		if year < 1900 || year > 2099 {
			return false
		}
	}
	md := tail[len(tail)-4:]
	month, _ := strconv.Atoi(md[:2])
	day, _ := strconv.Atoi(md[2:])
	if month < 1 || month > 12 || day < 1 {
		return false
	}
	days := [13]int{0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	return day <= days[month]
}

// ── 判定 ──

// 判定结论里「拿不到」的原因。
const (
	BlockShortClosed = "short_closed" // 这个位数的短号没开放
	BlockLength      = "length"       // 位数不在允许范围，也没有规则明确放开
	BlockRule        = "rule"         // 命中独占规则，但这个人不在对照里
	BlockAdminOnly   = "admin_only"   // 命中独占规则，对照为空（只能由管理员指定）
	BlockLeadingZero = "leading_zero" // 首位为 0，应用没有对用户开放这类号（leadingZero 为 admin 或 deny）
)

// Verdict 一个号码对一个人的判定。
type Verdict struct {
	// Rule / Access 所属规则与对这个人生效的那条对照（走默认规则时为空）
	Rule   *Rule   `json:"-"`
	Access *Access `json:"-"`
	// Blocked 拿不到的原因（能拿时为空）
	Blocked string `json:"blocked,omitempty"`
	// BlockedBy 拦下它的规则（BlockRule / BlockAdminOnly）
	BlockedBy *Rule `json:"-"`
}

// CanPick 能不能自选（应用的 selfPick 开关另判）。
func (v Verdict) CanPick() bool {
	return v.Blocked == "" && (v.Access == nil || v.Access.Pick)
}

// CanDraw 能不能出现在这个人的摇号候选里。
func (v Verdict) CanDraw() bool {
	return v.Blocked == "" && (v.Access == nil || v.Access.Draw)
}

// RuleID 所属规则的 ID（默认规则为空）。
func (v Verdict) RuleID() string {
	if v.Rule == nil {
		return ""
	}
	return v.Rule.ID
}

// Cost 自选这个号要花什么（默认规则为 CostDefault）。
func (v Verdict) Cost() Cost {
	if v.Access == nil || v.Access.Cost.Kind == "" {
		return Cost{Kind: CostDefault}
	}
	return v.Access.Cost
}

// Judge 一个号码对一个人的判定（号码格式由 ParseNumber 管，这里只看首位的 0、位数、短号与规则）。
func (s *Settings) Judge(number string, m Membership) Verdict {
	d := number
	length := len(d)
	if HasLeadingZero(d) && !s.zeroForUsers() {
		return Verdict{Blocked: BlockLeadingZero}
	}
	short := length <= ShortMaxLength
	if short && !s.Short.LengthOpen(length) {
		return Verdict{Blocked: BlockShortClosed}
	}
	var out Verdict
	for i := range s.Rules {
		rule := &s.Rules[i]
		if !rule.Enabled || !rule.Match.Matches(d) {
			continue
		}
		if access := rule.accessFor(m); access != nil {
			out = Verdict{Rule: rule, Access: access}
			break
		}
		if rule.Exclusive {
			if len(rule.Access) == 0 {
				return Verdict{Blocked: BlockAdminOnly, BlockedBy: rule}
			}
			return Verdict{Blocked: BlockRule, BlockedBy: rule}
		}
	}
	inRange := length >= s.MinLength && length <= s.MaxLength
	if !inRange && (out.Rule == nil || !out.Rule.Match.HasLength(length)) {
		return Verdict{Blocked: BlockLength}
	}
	return out
}

// accessFor 第一条覆盖 m 的对照。
func (r *Rule) accessFor(m Membership) *Access {
	for i := range r.Access {
		if r.Access[i].Includes(m) {
			return &r.Access[i]
		}
	}
	return nil
}

// Qualifies 这个人仍在这条规则的对照里（保留策略用）。
func (r *Rule) Qualifies(m Membership) bool { return r.accessFor(m) != nil }

// FindRule 按 ID 找规则（停用的也算）。
func (s *Settings) FindRule(id string) *Rule {
	if id == "" {
		return nil
	}
	for i := range s.Rules {
		if s.Rules[i].ID == id {
			return &s.Rules[i]
		}
	}
	return nil
}

// RetentionOf 一条规则实际生效的保留策略（inherit 跟随应用默认）。
func (s *Settings) RetentionOf(r *Rule) Retention {
	if r == nil || r.Retention.Mode == "" || r.Retention.Mode == RetentionInherit {
		return s.Retention
	}
	return r.Retention
}

// CooldownFor 这个人的换号冷却天数：命中的档位方案里最短的，没有命中时用应用的 cooldownDays。
func (s *Settings) CooldownFor(m Membership) int {
	days, hit := s.CooldownDays, false
	for _, p := range s.Profiles {
		if !p.Includes(m) {
			continue
		}
		if !hit || p.CooldownDays < days {
			days, hit = p.CooldownDays, true
		}
	}
	return days
}

// ForMember 换上这个人的冷却之后的设置副本（冷却判定、nextChangeAt 都拿它算）。
func (s Settings) ForMember(m Membership) Settings {
	s.CooldownDays = s.CooldownFor(m)
	// 短号申请不在受众里的人：对他就是没开放
	s.Short.Apply.Enabled = s.Short.Apply.OpenFor(m)
	return s
}

// tierOverride 第一条命中且写了等级的启用规则。
func (s *Settings) tierOverride(d string) (int, *Rule, bool) {
	if s == nil {
		return 0, nil, false
	}
	for i := range s.Rules {
		rule := &s.Rules[i]
		if rule.Enabled && rule.Tier != nil && rule.Match.Matches(d) {
			return *rule.Tier, rule, true
		}
	}
	return 0, nil, false
}

// ── 造号 ──

// Generate 按规则造一个号码：位数取匹配器列出的（没列时用 fallback），造好后再判一次命中。造不出返回空串。
// zero 为 false 时不造首位为 0 的号（应用没对用户开放这类号）。
func (r *Rule) Generate(fallback int, zero bool, rnd Rand) string {
	lengths := r.Match.Lengths
	if len(lengths) == 0 {
		lengths = []int{fallback}
	}
	for range maxPatternRetries / 4 {
		length := lengths[rnd.IntN(len(lengths))]
		s := r.Match.build(length, rnd)
		if s == "" || len(s) != length || (!zero && HasLeadingZero(s)) {
			continue
		}
		if r.Match.Matches(s) {
			return s
		}
	}
	return ""
}

func (m *Matcher) build(length int, r Rand) string {
	switch m.Kind {
	case MatchPattern:
		var pool []Pattern
		for _, key := range m.Patterns {
			if p, ok := FindPattern(key); ok && (len(p.lengths) == 0 || slices.Contains(p.lengths, length)) {
				pool = append(pool, p)
			}
		}
		if len(pool) == 0 {
			return ""
		}
		return pool[r.IntN(len(pool))].build(length, r)
	case MatchTail:
		if len(m.Values) == 0 {
			return ""
		}
		return withTail(length, m.Values[r.IntN(len(m.Values))], r)
	case MatchPrefix:
		if len(m.Values) == 0 {
			return ""
		}
		v := m.Values[r.IntN(len(m.Values))]
		if len(v) >= length {
			return v[:length]
		}
		b := []byte(v)
		for len(b) < length {
			b = append(b, byte('0'+r.IntN(10)))
		}
		return string(b)
	case MatchContains:
		if len(m.Values) == 0 {
			return ""
		}
		return embed(length, m.Values[r.IntN(len(m.Values))], r)
	case MatchTemplate:
		part := fillTemplate(m.Template, r)
		if part == "" || len(part) > length {
			return ""
		}
		switch m.anchor() {
		case AnchorHead:
			b := []byte(part)
			for len(b) < length {
				b = append(b, byte('0'+r.IntN(10)))
			}
			return string(b)
		case AnchorFull:
			if len(part) != length {
				return ""
			}
			return part
		case AnchorAny:
			return embed(length, part, r)
		}
		return withTail(length, part, r)
	case MatchBirthday:
		var tail string
		month, day := 1+r.IntN(12), 1+r.IntN(28)
		switch m.Format {
		case BirthdayYYYYMMDD:
			tail = fmt.Sprintf("%04d%02d%02d", 1950+r.IntN(80), month, day)
		case BirthdayYYMMDD:
			tail = fmt.Sprintf("%02d%02d%02d", r.IntN(100), month, day)
		default:
			tail = fmt.Sprintf("%02d%02d", month, day)
		}
		return withTail(length, tail, r)
	}
	// length / regex：随机号，交给 Matches 去筛
	return randomDigits(length, r)
}

// fillTemplate 给模板的字母配上互不相同的数字。
func fillTemplate(t string, r Rand) string {
	var letters [26]byte
	digits := []byte("0123456789")
	for i := len(digits) - 1; i > 0; i-- {
		j := r.IntN(i + 1)
		digits[i], digits[j] = digits[j], digits[i]
	}
	next := 0
	out := make([]byte, len(t))
	for i := 0; i < len(t); i++ {
		c := t[i]
		switch {
		case c == 'x':
			out[i] = byte('0' + r.IntN(10))
		case c >= '0' && c <= '9':
			out[i] = c
		case c >= 'A' && c <= 'Z':
			if letters[c-'A'] == 0 {
				if next >= len(digits) {
					return ""
				}
				letters[c-'A'] = digits[next]
				next++
			}
			out[i] = letters[c-'A']
		}
	}
	return string(out)
}

// ── 发号排除（给 Postgres 用） ──

// sqlDeny 这条规则在默认位数下要从「普通号」里排除的号码，写成 Postgres 的正则（超集即可）。
// 只有会让默认号变得不普通的规则需要：独占（对照之外的人拿不到），或者把等级提到普通之上。
// 第二个返回值 false 表示不需要排除。
func (r *Rule) sqlDeny(defaultLength int) (string, bool) {
	if !r.Enabled {
		return "", false
	}
	raises := r.Tier != nil && *r.Tier > TierCommon
	if !r.Exclusive && !raises {
		return "", false
	}
	if len(r.Match.Lengths) > 0 && !slices.Contains(r.Match.Lengths, defaultLength) {
		return "", false
	}
	m := r.Match
	switch m.Kind {
	case MatchLength:
		return ".", true
	case MatchPattern:
		// 内置规律在默认位数下早已被 aegis_user_number_plain 挡住（TestPlainFilterIsSuperset）
		return "", false
	case MatchTail:
		return "(?:" + strings.Join(m.Values, "|") + ")$", len(m.Values) > 0
	case MatchPrefix:
		return "^(?:" + strings.Join(m.Values, "|") + ")", len(m.Values) > 0
	case MatchContains:
		return "(?:" + strings.Join(m.Values, "|") + ")", len(m.Values) > 0
	case MatchTemplate:
		return templateRegex(m.Template, m.anchor())
	case MatchBirthday:
		md := "(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])$"
		switch m.Format {
		case BirthdayYYYYMMDD:
			return "(?:19|20)[0-9][0-9]" + md, true
		case BirthdayYYMMDD:
			return "[0-9][0-9]" + md, true
		}
		return md, true
	case MatchRegex:
		return m.Regex, m.Regex != ""
	}
	return "", false
}

// templateRegex 模板 → 带反向引用的 Postgres 正则（不表达「不同字母不同数字」，所以是超集）。
func templateRegex(t, anchor string) (string, bool) {
	var group [26]int
	n := 0
	var b strings.Builder
	for i := 0; i < len(t); i++ {
		c := t[i]
		switch {
		case c == 'x':
			b.WriteString("[0-9]")
		case c >= '0' && c <= '9':
			b.WriteByte(c)
		case c >= 'A' && c <= 'Z':
			if group[c-'A'] == 0 {
				n++
				group[c-'A'] = n
				b.WriteString("([0-9])")
			} else {
				b.WriteString(`\` + strconv.Itoa(group[c-'A']))
			}
		}
	}
	body := b.String()
	switch anchor {
	case AnchorHead:
		return "^" + body, true
	case AnchorFull:
		return "^" + body + "$", true
	case AnchorAny:
		return body, true
	}
	return body + "$", true
}

// PlainDeny 发默认号时要额外排除的正则（Postgres 语法），由规则推出。Normalize 时重算并随设置一起存，
// 迁移 000187 的 aegis_issue_user_number 读它。
func (s *Settings) plainDeny() []string {
	var out []string
	for i := range s.Rules {
		if re, ok := s.Rules[i].sqlDeny(s.DefaultLength); ok && !slices.Contains(out, re) {
			out = append(out, re)
		}
	}
	return out
}

// IsPlainDefault 一个默认位数的号码能不能当默认号白送：判普通，且不落在任何独占规则里。
// 默认号的首位永远不是 0。
func (s *Settings) IsPlainDefault(n string) bool {
	if HasLeadingZero(n) || Classify(n, s).Tier != TierCommon {
		return false
	}
	d := n
	for i := range s.Rules {
		rule := &s.Rules[i]
		if rule.Enabled && rule.Exclusive && rule.Match.Matches(d) {
			return false
		}
	}
	return true
}

// ── 规范化与校验 ──

// NewRuleID 一个新的规则 ID。
func NewRuleID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "r" + hex.EncodeToString(b[:])
}

var ruleIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func (r *Rule) normalize() {
	r.ID = strings.TrimSpace(r.ID)
	if !ruleIDPattern.MatchString(r.ID) {
		r.ID = NewRuleID()
	}
	r.Name = strings.TrimSpace(r.Name)
	r.Note = strings.TrimSpace(r.Note)
	m := &r.Match
	m.Kind = strings.TrimSpace(m.Kind)
	m.Lengths = uniqueSortedInts(m.Lengths)
	values := m.Values[:0:0]
	for _, v := range m.Values {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	m.Values = values
	m.Template = strings.TrimSpace(m.Template)
	m.Regex = strings.TrimSpace(m.Regex)
	if m.Kind == MatchTemplate && m.Anchor == "" {
		m.Anchor = AnchorTail
	}
	if m.Kind == MatchBirthday && m.Format == "" {
		m.Format = BirthdayMMDD
	}
	_ = m.compile()
	if r.Access == nil {
		r.Access = []Access{}
	}
	for i := range r.Access {
		a := &r.Access[i]
		if a.Audience != AudienceTier {
			a.TierID = 0
		}
		if a.Cost.Kind == "" {
			a.Cost.Kind = CostDefault
		}
		if a.Cost.Kind != CostRight {
			a.Cost.Right, a.Cost.Level = "", 0
		}
		if a.Cost.Kind == CostDefault || a.Cost.Kind == CostFree {
			a.Cost.Amount = 0
		}
		if !a.Draw {
			a.DrawWeight = 0
		}
	}
	if r.Retention.Mode == "" {
		r.Retention.Mode = RetentionInherit
	}
	if r.Retention.Mode != RetentionReclaim {
		r.Retention.GraceDays = 0
	}
}

func uniqueSortedInts(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

// validate 一条规则本身的错误（不看别的规则）。
func (r *Rule) validate() error {
	if r.Name == "" {
		return fmt.Errorf("规则名称不能为空")
	}
	if len([]rune(r.Name)) > 40 || len([]rune(r.Note)) > 200 {
		return fmt.Errorf("规则名称不超过 40 字、备注不超过 200 字")
	}
	if err := r.Match.validate(); err != nil {
		return err
	}
	if r.Tier != nil && !ValidTier(*r.Tier) {
		return fmt.Errorf("等级须为 0–4")
	}
	if len(r.Access) > MaxRuleAccess {
		return fmt.Errorf("一条规则最多 %d 条对照", MaxRuleAccess)
	}
	seen := map[string]bool{}
	for _, a := range r.Access {
		switch a.Audience {
		case AudienceAll, AudienceNonMember, AudienceMember, AudienceLifetime:
		case AudienceTier:
			if a.TierID <= 0 {
				return fmt.Errorf("对照「会员档位」要选一个档位")
			}
		default:
			return fmt.Errorf("不认识的受众：%s", a.Audience)
		}
		key := AudienceKey(a.Audience, a.TierID)
		if seen[key] {
			return fmt.Errorf("同一类人只能有一条对照（%s 重复）", key)
		}
		seen[key] = true
		if a.DrawWeight < 0 || a.DrawWeight > 1000 || math.IsNaN(a.DrawWeight) {
			return fmt.Errorf("摇号权重须在 0–1000 之间")
		}
		if err := a.Cost.validate(); err != nil {
			return err
		}
	}
	switch r.Retention.Mode {
	case RetentionInherit, RetentionKeep:
	case RetentionReclaim:
		if r.Retention.GraceDays < 0 || r.Retention.GraceDays > 3650 {
			return fmt.Errorf("宽限期须在 0–3650 天之间")
		}
	default:
		return fmt.Errorf("不认识的保留策略：%s", r.Retention.Mode)
	}
	return nil
}

func (m *Matcher) validate() error {
	for _, l := range m.Lengths {
		if l < HardMinLength || l > HardMaxLength {
			return fmt.Errorf("位数须在 %d–%d 之间", HardMinLength, HardMaxLength)
		}
	}
	digitsOnly := func(v string) bool {
		for i := 0; i < len(v); i++ {
			if v[i] < '0' || v[i] > '9' {
				return false
			}
		}
		return true
	}
	switch m.Kind {
	case MatchLength:
		if len(m.Lengths) == 0 {
			return fmt.Errorf("「按位数」要至少选一个位数")
		}
	case MatchPattern:
		if len(m.Patterns) == 0 {
			return fmt.Errorf("「内置规律」要至少选一条规律")
		}
		for _, key := range m.Patterns {
			if _, ok := FindPattern(key); !ok {
				return fmt.Errorf("不认识的规律：%s", key)
			}
		}
	case MatchTail, MatchPrefix, MatchContains:
		if len(m.Values) == 0 || len(m.Values) > MaxMatcherValues {
			return fmt.Errorf("号段要填 1–%d 个", MaxMatcherValues)
		}
		for _, v := range m.Values {
			if len(v) > HardMaxLength || !digitsOnly(v) {
				return fmt.Errorf("号段「%s」须为 1–12 位数字", v)
			}
		}
	case MatchTemplate:
		if !templatePattern.MatchString(m.Template) {
			return fmt.Errorf("模板只能用大写字母 A–Z、x（任意数字）与数字，1–12 位")
		}
		letters := map[byte]bool{}
		for i := 0; i < len(m.Template); i++ {
			if c := m.Template[i]; c >= 'A' && c <= 'Z' {
				letters[c] = true
			}
		}
		if len(letters) > 9 {
			return fmt.Errorf("模板里不同的字母最多 9 个")
		}
		if len(letters) == 0 && !strings.ContainsAny(m.Template, "x0123456789") {
			return fmt.Errorf("模板不能为空")
		}
	case MatchBirthday:
		if m.Format != BirthdayMMDD && m.Format != BirthdayYYMMDD && m.Format != BirthdayYYYYMMDD {
			return fmt.Errorf("生日格式须为 mmdd / yymmdd / yyyymmdd")
		}
	case MatchRegex:
		return m.compile()
	default:
		return fmt.Errorf("不认识的匹配方式：%s", m.Kind)
	}
	return nil
}

func (c Cost) validate() error {
	switch c.Kind {
	case CostDefault, CostFree:
	case CostRight:
		if c.Right != RightChange && c.Right != RightTicket && c.Right != RightDraw {
			return fmt.Errorf("花费的权益只能是改号卡、靓号券或摇号次数")
		}
		if !ValidRight(c.Right, c.Level) {
			return fmt.Errorf("花费的权益等级不对（靓号券 1–4，其余 0）")
		}
		if c.Amount < 1 || c.Amount > MaxRuleCostAmount {
			return fmt.Errorf("花费的权益数量须在 1–%d 之间", MaxRuleCostAmount)
		}
	case CostPoints:
		if c.Amount < 1 || c.Amount > MaxRulePoints {
			return fmt.Errorf("花费的积分须在 1–%d 之间", MaxRulePoints)
		}
	default:
		return fmt.Errorf("不认识的花费方式：%s", c.Kind)
	}
	return nil
}

// CostLabel 花费的中文说明。
func CostLabel(c Cost) string {
	switch c.Kind {
	case CostFree:
		return "免费"
	case CostRight:
		return RightName(c.Right, c.Level) + " × " + strconv.FormatInt(c.Amount, 10)
	case CostPoints:
		return strconv.FormatInt(c.Amount, 10) + " 积分"
	}
	return "按等级用改号卡 / 靓号券"
}

// ── 体检：冲突与提示 ──

// 体检结论的级别。
const (
	IssueError   = "error"
	IssueWarning = "warning"
	IssueInfo    = "info"
)

// Issue 一条体检结论。
type Issue struct {
	Level   string `json:"level"`
	RuleID  string `json:"ruleId,omitempty"`
	Message string `json:"message"`
}

// Inspect 体检整份设置：每条规则自身的错误，再加上规则之间的遮挡、等级覆盖的冲突、
// 短号与位数的提示、指向已不存在的档位。knownTiers 为空时不判档位存在性。
// 抽样判定用固定种子，同一份设置每次得到同样的结论。
func (s *Settings) Inspect(knownTiers []int64) []Issue {
	issues := []Issue{}
	add := func(level, ruleID, format string, args ...any) {
		issues = append(issues, Issue{Level: level, RuleID: ruleID, Message: fmt.Sprintf(format, args...)})
	}
	if len(s.Rules) > MaxRules {
		add(IssueError, "", "规则最多 %d 条", MaxRules)
	}
	ids := map[string]bool{}
	for i := range s.Rules {
		r := &s.Rules[i]
		if ids[r.ID] {
			add(IssueError, r.ID, "规则 ID %s 重复", r.ID)
		}
		ids[r.ID] = true
		if err := r.validate(); err != nil {
			add(IssueError, r.ID, "%s：%v", ruleLabel(r, i), err)
		}
	}
	for _, p := range s.Profiles {
		if p.Audience == AudienceTier && len(knownTiers) > 0 && !slices.Contains(knownTiers, p.TierID) {
			add(IssueWarning, "", "档位方案指向的会员档位 #%d 已不存在，这条方案不会生效", p.TierID)
		}
	}
	if hasError(issues) {
		return issues
	}

	rnd := mrand.New(mrand.NewPCG(20261203, 1))
	for i := range s.Rules {
		r := &s.Rules[i]
		label := ruleLabel(r, i)
		if !r.Enabled {
			add(IssueInfo, r.ID, "%s 已停用", label)
			continue
		}
		for _, a := range r.Access {
			if a.Audience == AudienceTier && len(knownTiers) > 0 && !slices.Contains(knownTiers, a.TierID) {
				add(IssueWarning, r.ID, "%s 的对照指向已不存在的会员档位 #%d", label, a.TierID)
			}
			if !a.Pick && !a.Draw {
				add(IssueInfo, r.ID, "%s 对「%s」既不能自选也不能摇到，只用来判定保留资格", label, AudienceLabel(a.Audience, ""))
			}
			if a.Draw && a.DrawWeight == 0 {
				add(IssueInfo, r.ID, "%s 对「%s」可摇到但摇号权重为 0：只会在别的来源恰好造出这类号时出现", label, AudienceLabel(a.Audience, ""))
			}
		}
		if r.Exclusive && len(r.Access) == 0 {
			add(IssueInfo, r.ID, "%s 独占且没有对照：命中的号码只能由管理员指定", label)
		}
		for _, l := range r.Match.Lengths {
			if l <= ShortMaxLength && !s.Short.LengthOpen(l) {
				add(IssueWarning, r.ID, "%s 列出了 %d 位，但短号设置没有开放这个位数，用户拿不到", label, l)
			}
		}
		// 抽样：这条规则造出来的号里，有多少真的归它管
		samples := 0
		governs := 0
		tierConflict := ""
		fallback := s.DefaultLength
		for range 200 {
			d := r.Generate(fallback, s.zeroForUsers(), rnd)
			if d == "" {
				continue
			}
			samples++
			if r.Tier != nil {
				if tier, by, ok := s.tierOverride(d); ok && by != r && tier != *r.Tier && tierConflict == "" {
					tierConflict = by.Name
				}
			}
			if s.governedBy(d, r) {
				governs++
			}
		}
		switch {
		case samples == 0:
			level := IssueWarning
			add(level, r.ID, "%s 造不出号码（位数或条件太苛刻）：摇号时不会出现，自选只能靠用户自己输入", label)
		case governs == 0:
			add(IssueWarning, r.ID, "%s 抽样的号码全被排在前面的独占规则拦下或接管，这条规则实际不起作用", label)
		}
		if tierConflict != "" {
			add(IssueWarning, r.ID, "%s 与排在前面的「%s」都给等级，重叠的号码按「%s」算", label, tierConflict, tierConflict)
		}
	}
	// 发号：默认位数下能白送的普通号不能被规则挤没
	if s.plainShare(rnd) < 0.05 {
		add(IssueError, "", "规则把默认位数（%d 位）的号几乎全部排除了，新用户将发不出号：缩小独占或提等级规则的范围，或给它们限定位数", s.DefaultLength)
	}
	return issues
}

// governedBy 号码 d 是不是有可能归 r 管（排在 r 前面的规则没把它拦下或接走；对照部分重叠时按可能算）。
func (s *Settings) governedBy(d string, r *Rule) bool {
	for i := range s.Rules {
		other := &s.Rules[i]
		if other == r {
			return true
		}
		if !other.Enabled || !other.Match.Matches(d) {
			continue
		}
		// 前面命中的独占规则：对照里的人归它管、其余的人被它拦下，r 都管不到。
		// 不独占的：它的对照覆盖了 r 的全部受众（或所有人）时，这些人都先归它
		if other.Exclusive || hasAudience(other.Access, AudienceAll) || sameAudiences(other.Access, r.Access) {
			return false
		}
	}
	return false
}

func sameAudiences(a, b []Access) bool {
	if len(b) == 0 {
		return false
	}
	for _, x := range b {
		if !slices.ContainsFunc(a, func(y Access) bool { return y.Audience == x.Audience && y.TierID == x.TierID }) {
			return false
		}
	}
	return true
}

func hasAudience(list []Access, audience string) bool {
	return slices.ContainsFunc(list, func(a Access) bool { return a.Audience == audience })
}

// plainShare 默认位数的随机号里，能当默认号白送的比例（内置普通号过滤 + 规则）。
func (s *Settings) plainShare(rnd *mrand.Rand) float64 {
	if len(s.plainDeny()) == 0 {
		return 1
	}
	ok := 0
	const n = 2000
	for range n {
		if s.IsPlainDefault(randomDigits(s.DefaultLength, rnd)) {
			ok++
		}
	}
	return float64(ok) / n
}

func hasError(issues []Issue) bool {
	return slices.ContainsFunc(issues, func(i Issue) bool { return i.Level == IssueError })
}

// FirstError 体检里的第一条错误（没有为 nil）。
func FirstError(issues []Issue) error {
	for _, i := range issues {
		if i.Level == IssueError {
			return fmt.Errorf("%s", i.Message)
		}
	}
	return nil
}

func ruleLabel(r *Rule, index int) string {
	if r.Name != "" {
		return "规则「" + r.Name + "」"
	}
	return "第 " + strconv.Itoa(index+1) + " 条规则"
}
