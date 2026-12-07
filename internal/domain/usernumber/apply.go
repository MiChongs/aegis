package usernumber

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 短号申请（docs/user-number.md「短号申请」）：用户在号码页填一个 1–4 位短号与选填理由提交，号码立即锁定给他（占用 apply），
// 管理员在意见反馈的「短号申请」页签里发放（等同管理员指定：不扣权益、不看冷却，旧号照常冻结给本人）或不发放（写明原因）。
// 申请走自己的开关与位数，与「短号」的 enabled / lengths（号码规则授权的自选与摇号）互相独立。

// ApplyPolicy 短号申请的设置（Settings.Short.Apply）。
type ApplyPolicy struct {
	// Enabled 用户能提交短号申请
	Enabled bool `json:"enabled"`
	// Lengths 开放申请的位数（1–4）
	Lengths []int `json:"lengths"`
	// HoldDays 提交后号码锁定几天（1–30）：到期没人处理的申请自动过期、号码放出
	HoldDays int `json:"holdDays"`
	// RejectCooldownHours 不发放之后隔几小时才能再申请（0–720，0 不限）；撤回不受限
	RejectCooldownHours int `json:"rejectCooldownHours"`
	// Audience 谁能申请（受众同号码规则：all / nonmember / member / lifetime / tier），缺省所有人；
	// TierID 受众为 tier 时的会员档位。不在受众里的人看不到申请入口，提交也被拒
	Audience string `json:"audience"`
	TierID   int64  `json:"tierId,omitempty"`
}

// OpenFor 这个人能不能申请：开放了、有开放的位数、并且在受众里。
func (p ApplyPolicy) OpenFor(m Membership) bool {
	return p.Enabled && len(p.Lengths) > 0 && audienceIncludes(p.Audience, p.TierID, m)
}

// 申请设置的边界。
const (
	MaxApplyHoldDays       = 30
	MaxApplyRejectCooldown = 720
	// MaxApplyReasonRunes 申请理由最多几个字；MaxApplyDecisionRunes 不发放原因最多几个字
	MaxApplyReasonRunes   = 100
	MaxApplyDecisionRunes = 200
)

// DefaultApplyPolicy 默认关闭；打开后所有人都能申请四种位数，锁 7 天，不发放后隔 24 小时再申请。
func DefaultApplyPolicy() ApplyPolicy {
	return ApplyPolicy{Lengths: []int{1, 2, 3, 4}, HoldDays: 7, RejectCooldownHours: 24, Audience: AudienceAll}
}

func (p *ApplyPolicy) normalize() {
	lengths := []int{}
	for _, l := range uniqueSortedInts(p.Lengths) {
		if l >= HardMinLength && l <= ShortMaxLength {
			lengths = append(lengths, l)
		}
	}
	p.Lengths = lengths
	if p.HoldDays == 0 {
		p.HoldDays = DefaultApplyPolicy().HoldDays
	}
	if p.Audience == "" {
		p.Audience = AudienceAll
	}
	if p.Audience != AudienceTier {
		p.TierID = 0
	}
}

func (p ApplyPolicy) validate() error {
	if p.HoldDays < 1 || p.HoldDays > MaxApplyHoldDays {
		return errors.New("短号申请的锁定天数须在 1–" + strconv.Itoa(MaxApplyHoldDays) + " 天之间")
	}
	if p.RejectCooldownHours < 0 || p.RejectCooldownHours > MaxApplyRejectCooldown {
		return errors.New("不发放后再次申请的间隔须在 0–" + strconv.Itoa(MaxApplyRejectCooldown) + " 小时之间")
	}
	if p.Enabled && len(p.Lengths) == 0 {
		return errors.New("开放短号申请时至少要选一种位数")
	}
	switch p.Audience {
	case AudienceAll, AudienceNonMember, AudienceMember, AudienceLifetime:
	case AudienceTier:
		if p.TierID <= 0 {
			return errors.New("短号申请限定「会员档位」时要选一个档位")
		}
	default:
		return errors.New("短号申请里不认识的受众：" + p.Audience)
	}
	return nil
}

// LengthOpen 这个位数开放申请了没有。
func (p ApplyPolicy) LengthOpen(length int) bool {
	return p.Enabled && slices.Contains(p.Lengths, length)
}

// HoldUntil 现在提交的申请锁定到什么时候。
func (p ApplyPolicy) HoldUntil(now time.Time) time.Time {
	return now.Add(time.Duration(p.HoldDays) * 24 * time.Hour)
}

// RejectCooldownUntil 上一次不发放在 decidedAt，之后什么时候才能再申请；不受限时为 nil。
func (p ApplyPolicy) RejectCooldownUntil(decidedAt *time.Time, now time.Time) *time.Time {
	if p.RejectCooldownHours <= 0 || decidedAt == nil {
		return nil
	}
	until := decidedAt.Add(time.Duration(p.RejectCooldownHours) * time.Hour)
	if !now.Before(until) {
		return nil
	}
	return &until
}

// 申请的状态。
const (
	ApplyPending   = "pending"   // 待审核：号码锁定中
	ApplyApproved  = "approved"  // 已发放
	ApplyRejected  = "rejected"  // 未发放（带原因）
	ApplyWithdrawn = "withdrawn" // 用户撤回
	ApplyExpired   = "expired"   // 锁定期内没人处理
)

// ApplyStatuses 全部状态（列表筛选与计数的顺序）。
func ApplyStatuses() []string {
	return []string{ApplyPending, ApplyApproved, ApplyRejected, ApplyWithdrawn, ApplyExpired}
}

// ValidApplyStatus 是否认识的状态。
func ValidApplyStatus(status string) bool { return slices.Contains(ApplyStatuses(), status) }

var applyStatusLabels = map[string]string{
	ApplyPending:   "待审核",
	ApplyApproved:  "已发放",
	ApplyRejected:  "未发放",
	ApplyWithdrawn: "已撤回",
	ApplyExpired:   "已过期",
}

// ApplyStatusLabel 状态的中文名。
func ApplyStatusLabel(status string) string {
	if label, ok := applyStatusLabels[status]; ok {
		return label
	}
	return status
}

// Application 一条短号申请。
type Application struct {
	ID     int64 `json:"id"`
	AppID  int64 `json:"appid"`
	UserID int64 `json:"userId,omitempty"`
	Number string `json:"number"`
	// Tier / TierName 号码按本应用规律的等级（展示用，取查询时的设置）
	Tier     int    `json:"tier"`
	TierName string `json:"tierName"`
	// FromNumber 提交时的号码
	FromNumber string `json:"fromNumber"`
	Reason     string `json:"reason"`
	Status     string `json:"status"`
	StatusText string `json:"statusText"`
	// DecisionNote 不发放的原因或发放时的备注
	DecisionNote string     `json:"decisionNote,omitempty"`
	DecidedBy    string     `json:"decidedBy,omitempty"`
	DecidedAt    *time.Time `json:"decidedAt,omitempty"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// CleanApplyText 去掉首尾空白，按字（rune）截到 limit：理由与原因都按字数限制，超出时报 tooLong。
func CleanApplyText(raw string, limit int) (string, bool) {
	text := strings.TrimSpace(raw)
	return text, utf8.RuneCountInString(text) <= limit
}

// ApplyNumberAllowed 这个号码能不能申请（只看号码本身：位数开放、首位为 0 的开放方式），占用由仓储判。
// 不能时返回原因：closed（申请未开放或位数没开放）、leading_zero（应用不对用户开放首位为 0 的号）。
func (s *Settings) ApplyNumberAllowed(number string) (bool, string) {
	if !s.Short.Apply.LengthOpen(len(number)) {
		return false, ApplyReasonClosed
	}
	if HasLeadingZero(number) && !s.zeroForUsers() {
		return false, ApplyReasonLeadingZero
	}
	return true, ""
}

// 查号结论（申请页的 /numbers/apply/check）。
const (
	ApplyReasonAvailable   = "available"
	ApplyReasonFormat      = "invalid_format"
	ApplyReasonClosed      = "closed"
	ApplyReasonLeadingZero = "leading_zero"
	ApplyReasonSelf        = "self"
	ApplyReasonTaken       = "taken"
	ApplyReasonReserved    = "reserved"
	ApplyReasonFrozen      = "frozen"
	ApplyReasonLocked      = "locked"
	// ApplyReasonApplied 别人已经申请了这个号，审核中；ApplyReasonMine 是自己待审核的那条
	ApplyReasonApplied = "applied"
	ApplyReasonMine    = "mine"
)

// ── 相关号码 ──

// 相关号码的几类（输入「1」为例）：同位数相近（0、2）、叠号（11、111）、同开头（10–19）、同结尾（01、21）、包含（101、110）。
const (
	RelatedNear     = "near"
	RelatedRepeat   = "repeat"
	RelatedPrefix   = "prefix"
	RelatedSuffix   = "suffix"
	RelatedContains = "contains"
)

// RelatedCandidate 一个相关号码与它属于哪一类。
type RelatedCandidate struct {
	Number string `json:"number"`
	Kind   string `json:"kind"`
}

// relatedPerKind 每一类最多造几个候选（再由仓储筛掉不空闲的）。
const relatedPerKind = 40

// RelatedNumbers 给输入 q 造一批相关号码的候选：只在 lengths（开放申请的位数）里造，zero=false 时不造首位为 0 的号，
// 不含 q 本身。同一个号只出现一次（归在先遇到的那一类）。各类内部先短后长；类与类的先后是上面的顺序。
func RelatedNumbers(q string, lengths []int, zero bool) []RelatedCandidate {
	if !IsNumberText(q) || len(q) > ShortMaxLength {
		return nil
	}
	open := map[int]bool{}
	for _, l := range lengths {
		if l >= HardMinLength && l <= ShortMaxLength {
			open[l] = true
		}
	}
	seen := map[string]bool{q: true}
	var out []RelatedCandidate
	add := func(kind string, list []string) {
		n := 0
		for _, number := range list {
			if n >= relatedPerKind {
				return
			}
			if seen[number] || !open[len(number)] || (!zero && HasLeadingZero(number)) {
				continue
			}
			seen[number] = true
			out = append(out, RelatedCandidate{Number: number, Kind: kind})
			n++
		}
	}
	add(RelatedNear, nearNumbers(q))
	add(RelatedRepeat, repeatNumbers(q))
	add(RelatedPrefix, affixNumbers(q, true))
	add(RelatedSuffix, affixNumbers(q, false))
	add(RelatedContains, containsNumbers(q))
	return out
}

// nearNumbers 同位数、数值相近：q+1、q−1、q+2、q−2……（首位为 0 时按原样补零，「07」的邻居是「06」「08」）。
func nearNumbers(q string) []string {
	value, _ := strconv.Atoi(q)
	limit := 1
	for range len(q) {
		limit *= 10
	}
	var out []string
	for step := 1; step <= relatedPerKind && step < limit; step++ {
		for _, v := range []int{value + step, value - step} {
			if v >= 0 && v < limit {
				out = append(out, padNumber(v, len(q)))
			}
		}
	}
	return out
}

// repeatNumbers 叠号：q 里每个数字叠成 2–4 位，q 本身叠成不超过 4 位（「12」→「1212」）。
func repeatNumbers(q string) []string {
	var out []string
	for l := 1; l <= ShortMaxLength; l++ {
		for i := 0; i < len(q); i++ {
			out = append(out, strings.Repeat(q[i:i+1], l))
		}
	}
	for k := 2; len(q)*k <= ShortMaxLength; k++ {
		out = append(out, strings.Repeat(q, k))
	}
	slices.SortStableFunc(out, func(a, b string) int { return len(a) - len(b) })
	return out
}

// affixNumbers 以 q 开头（prefix=true）或结尾的更长的号，按位数从短到长、同位数按数值。
func affixNumbers(q string, prefix bool) []string {
	var out []string
	for l := len(q) + 1; l <= ShortMaxLength; l++ {
		rest := l - len(q)
		count := 1
		for range rest {
			count *= 10
		}
		for v := range count {
			fill := padNumber(v, rest)
			if prefix {
				out = append(out, q+fill)
			} else {
				out = append(out, fill+q)
			}
			if len(out) > relatedPerKind*4 {
				return out
			}
		}
	}
	return out
}

// containsNumbers q 夹在中间的更长的号（两边都至少一位）。
func containsNumbers(q string) []string {
	var out []string
	for l := len(q) + 2; l <= ShortMaxLength; l++ {
		rest := l - len(q)
		for left := 1; left < rest; left++ {
			right := rest - left
			lc, rc := pow10i(left), pow10i(right)
			for a := range lc {
				for b := range rc {
					out = append(out, padNumber(a, left)+q+padNumber(b, right))
					if len(out) > relatedPerKind*4 {
						return out
					}
				}
			}
		}
	}
	return out
}

func padNumber(v, width int) string {
	s := strconv.Itoa(v)
	if len(s) < width {
		s = strings.Repeat("0", width-len(s)) + s
	}
	return s
}

func pow10i(n int) int {
	out := 1
	for range n {
		out *= 10
	}
	return out
}

// PickRelated 从已筛成空闲的候选里挑 count 个：各类轮流取，保证每一类都有机会出现，最后按位数从短到长排（同位数保持轮流的先后）。
func PickRelated(free []RelatedCandidate, count int) []RelatedCandidate {
	if count <= 0 {
		return nil
	}
	order := []string{RelatedNear, RelatedRepeat, RelatedPrefix, RelatedSuffix, RelatedContains}
	byKind := map[string][]RelatedCandidate{}
	for _, c := range free {
		byKind[c.Kind] = append(byKind[c.Kind], c)
	}
	var out []RelatedCandidate
	for round := 0; len(out) < count; round++ {
		progressed := false
		for _, kind := range order {
			if round < len(byKind[kind]) {
				out = append(out, byKind[kind][round])
				progressed = true
				if len(out) == count {
					break
				}
			}
		}
		if !progressed {
			break
		}
	}
	slices.SortStableFunc(out, func(a, b RelatedCandidate) int { return len(a.Number) - len(b.Number) })
	return out
}

// ShortSpace 某个位数一共有多少个号（zero：首位可以是 0）。
func ShortSpace(length int, zero bool) int {
	if length < 1 || length > ShortMaxLength {
		return 0
	}
	if zero {
		return pow10i(length)
	}
	return 9 * pow10i(length-1)
}
