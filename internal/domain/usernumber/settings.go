package usernumber

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// 位数的硬边界：最短 1 位，最长 12 位。号码是数字串，首位可以是 0（「007」和「7」是两个号，一位的「0」也是号），
// 接口里一律是 JSON 字符串。1–4 位是短号（ShortPolicy 管），5–12 位是普通区（minLength / maxLength 管）。
const (
	HardMinLength = 1
	HardMaxLength = 12
	// 默认号的位数至少 8 位：更短的号本身就是传说 / 至尊级，不能当默认号白送
	MinDefaultLength = 8
)

// Settings 一个应用的号码设置（user_number_settings.config）。
type Settings struct {
	// Enabled 关闭时用户端看不到号码页、不能换号与摇号；号码照常发、照常展示
	Enabled bool `json:"enabled"`
	// MinLength / MaxLength 用户能换到的普通号位数范围（5–12）；范围之外的位数（含短号）只有规则明确列出才放行
	MinLength int `json:"minLength"`
	MaxLength int `json:"maxLength"`
	// DefaultLength 新用户与回填拿到的普通号的位数（8–12）
	DefaultLength int `json:"defaultLength"`
	// SelfPick 允许用改号卡 / 靓号券自选号码；关闭时只能摇号
	SelfPick bool `json:"selfPick"`
	// CooldownDays 两次换号之间至少隔几天（0 不限）；管理员指定不受限
	CooldownDays int `json:"cooldownDays"`
	// BoostHours 一张冷却加速卡缩短几小时冷却：0 表示一张直接结束冷却
	BoostHours int `json:"boostHours"`
	// FreezeDays 换下来的旧号冻结几天才放出（0 立即放出）；冻结期内原主人可以免费换回
	FreezeDays int `json:"freezeDays"`
	// DrawCandidates 一次摇几个候选号（1–12）
	DrawCandidates int `json:"drawCandidates"`
	// DrawHoldMinutes 候选号锁定几分钟（1–120），过期作废、次数不退
	DrawHoldMinutes int `json:"drawHoldMinutes"`
	// DrawWeights 各级在摇号里的基础权重（下标即等级）；非普通级会乘以号运
	DrawWeights [TierCount]float64 `json:"drawWeights"`
	// LuckSpread 号运差异 σ（0 关闭号运；与抽奖的每日运气同一个模型、独立的一份）
	LuckSpread float64 `json:"luckSpread"`
	// LuckSupreme 号运叠加抽奖的至尊加成（应用级设置里的那一份）
	LuckSupreme bool `json:"luckSupreme"`
	// PatternTiers 规律落在哪一级的覆盖（-1 停用）；不写的用默认
	PatternTiers map[string]int `json:"patternTiers,omitempty"`
	// Short 短号（1–4 位）的开放、配额与发放
	Short ShortPolicy `json:"short"`
	// Rules 号码规则（会员档位的号码尾数档位），列表顺序即优先级，见 rules.go
	Rules []Rule `json:"rules"`
	// Profiles 档位方案：按受众覆盖换号冷却
	Profiles []Profile `json:"profiles"`
	// Retention 失去规则资格后已持有号码的默认处理（规则上写 inherit 的跟随它）
	Retention Retention `json:"retention"`
	// LeadingZero 首位为 0 的号码（含一位的「0」）：allow 用户能自选、能摇到（按「零字头」规律的等级与规则），
	// admin 只能由管理员指定，deny 谁都拿不到。默认号的首位永远不是 0
	LeadingZero string `json:"leadingZero"`
	// PlainDeny 由规则推出的发号排除正则（Postgres 语法），Normalize 时重算；只读，发号的数据库函数读它
	PlainDeny []string `json:"plainDeny,omitempty"`

	UpdatedBy string     `json:"updatedBy,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// DefaultSettings 新应用的默认设置。默认开启：号码人人都有，关掉的只是更换入口。
func DefaultSettings() Settings {
	return Settings{
		Enabled:         true,
		MinLength:       RegularMinLength,
		MaxLength:       HardMaxLength,
		DefaultLength:   9,
		SelfPick:        true,
		CooldownDays:    7,
		FreezeDays:      90,
		DrawCandidates:  6,
		DrawHoldMinutes: 15,
		DrawWeights:     [TierCount]float64{70, 20, 7, 2.5, 0.5},
		LuckSpread:      0.3,
		LuckSupreme:     true,
		Rules:           []Rule{},
		Profiles:        []Profile{},
		Retention:       Retention{Mode: RetentionKeep},
		LeadingZero:     LeadingZeroAllow,
		Short:           ShortPolicy{Apply: DefaultApplyPolicy()},
	}
}

// 首位为 0 的号码的开放方式。
const (
	LeadingZeroAllow = "allow" // 用户能自选、能摇到
	LeadingZeroAdmin = "admin" // 只能由管理员指定
	LeadingZeroDeny  = "deny"  // 谁都拿不到
)

// HasLeadingZero 号码首位是 0（含一位的「0」）。
func HasLeadingZero(number string) bool { return number != "" && number[0] == '0' }

// zeroForUsers 用户能不能拿到首位为 0 的号码（造号、联想都按它决定要不要造这类号）。
func (s *Settings) zeroForUsers() bool {
	return s == nil || s.LeadingZero == "" || s.LeadingZero == LeadingZeroAllow
}

// Normalize 填默认值、夹范围、清理不认识的规律键。
func (s *Settings) Normalize() {
	d := DefaultSettings()
	if s.MinLength == 0 {
		s.MinLength = RegularMinLength
	}
	if s.MaxLength == 0 {
		s.MaxLength = d.MaxLength
	}
	if s.DefaultLength == 0 {
		s.DefaultLength = d.DefaultLength
	}
	if s.DrawCandidates == 0 {
		s.DrawCandidates = d.DrawCandidates
	}
	if s.DrawHoldMinutes == 0 {
		s.DrawHoldMinutes = d.DrawHoldMinutes
	}
	allZero := true
	for _, w := range s.DrawWeights {
		if w != 0 {
			allZero = false
		}
	}
	if allZero {
		s.DrawWeights = d.DrawWeights
	}
	for key, tier := range s.PatternTiers {
		if _, ok := FindPattern(key); !ok || (tier != PatternDisabled && !ValidTier(tier)) {
			delete(s.PatternTiers, key)
		}
	}
	if len(s.PatternTiers) == 0 {
		s.PatternTiers = nil
	}
	lengths := []int{}
	for _, l := range uniqueSortedInts(s.Short.Lengths) {
		if l >= HardMinLength && l <= ShortMaxLength {
			lengths = append(lengths, l)
		}
	}
	s.Short.Lengths = lengths
	for i, q := range s.Short.Quotas {
		s.Short.Quotas[i] = max(q, 0)
	}
	s.Short.Apply.normalize()
	if s.Rules == nil {
		s.Rules = []Rule{}
	}
	for i := range s.Rules {
		s.Rules[i].normalize()
	}
	if s.Profiles == nil {
		s.Profiles = []Profile{}
	}
	for i := range s.Profiles {
		if s.Profiles[i].Audience != AudienceTier {
			s.Profiles[i].TierID = 0
		}
	}
	if s.Retention.Mode == "" || s.Retention.Mode == RetentionInherit {
		s.Retention.Mode = RetentionKeep
	}
	if s.Retention.Mode != RetentionReclaim {
		s.Retention.GraceDays = 0
	}
	if s.LeadingZero == "" {
		s.LeadingZero = LeadingZeroAllow
	}
	s.PlainDeny = s.plainDeny()
}

// Validate 校验（先 Normalize）。
func (s *Settings) Validate() error {
	if s.MinLength < RegularMinLength || s.MaxLength > HardMaxLength || s.MinLength > s.MaxLength {
		return fmt.Errorf("普通号位数范围须在 %d–%d 之间且最短不大于最长（1–4 位短号在短号设置里开放）", RegularMinLength, HardMaxLength)
	}
	if s.DefaultLength < MinDefaultLength || s.DefaultLength > HardMaxLength {
		return fmt.Errorf("默认号码位数须在 %d–%d 之间", MinDefaultLength, HardMaxLength)
	}
	if s.CooldownDays < 0 || s.CooldownDays > 365 {
		return errors.New("换号冷却须在 0–365 天之间")
	}
	if s.BoostHours < 0 || s.BoostHours > MaxBoostHours {
		return fmt.Errorf("每张冷却加速卡缩短的时长须在 0–%d 小时之间（0 为直接结束冷却）", MaxBoostHours)
	}
	if s.FreezeDays < 0 || s.FreezeDays > 3650 {
		return errors.New("旧号冻结须在 0–3650 天之间")
	}
	if s.DrawCandidates < 1 || s.DrawCandidates > 12 {
		return errors.New("每次摇号的候选数须在 1–12 之间")
	}
	if s.DrawHoldMinutes < 1 || s.DrawHoldMinutes > 120 {
		return errors.New("候选号锁定时间须在 1–120 分钟之间")
	}
	total := 0.0
	for i, w := range s.DrawWeights {
		if w < 0 || math.IsNaN(w) || math.IsInf(w, 0) {
			return fmt.Errorf("%s的摇号权重不能为负", TierOf(i).Name)
		}
		total += w
	}
	if total <= 0 {
		return errors.New("摇号权重至少要有一级大于 0")
	}
	if s.LuckSpread < 0 || s.LuckSpread > 1 {
		return errors.New("号运差异须在 0–1 之间")
	}
	for _, q := range s.Short.Quotas {
		if q > 100000 {
			return errors.New("短号配额每个位数不超过 100000")
		}
	}
	if err := s.Short.Apply.validate(); err != nil {
		return err
	}
	if len(s.Profiles) > MaxRuleAccess {
		return fmt.Errorf("档位方案最多 %d 条", MaxRuleAccess)
	}
	seen := map[string]bool{}
	for _, p := range s.Profiles {
		switch p.Audience {
		case AudienceAll, AudienceNonMember, AudienceMember, AudienceLifetime:
		case AudienceTier:
			if p.TierID <= 0 {
				return errors.New("档位方案「会员档位」要选一个档位")
			}
		default:
			return fmt.Errorf("档位方案里不认识的受众：%s", p.Audience)
		}
		if p.CooldownDays < 0 || p.CooldownDays > 365 {
			return errors.New("档位方案的换号冷却须在 0–365 天之间")
		}
		key := AudienceKey(p.Audience, p.TierID)
		if seen[key] {
			return fmt.Errorf("档位方案里同一类人只能有一条（%s 重复）", key)
		}
		seen[key] = true
	}
	switch s.LeadingZero {
	case LeadingZeroAllow, LeadingZeroAdmin, LeadingZeroDeny:
	default:
		return errors.New("首位为 0 的号码只能设为 allow（开放）、admin（只能管理员指定）或 deny（不开放）")
	}
	switch s.Retention.Mode {
	case RetentionKeep:
	case RetentionReclaim:
		if s.Retention.GraceDays < 0 || s.Retention.GraceDays > 3650 {
			return errors.New("默认宽限期须在 0–3650 天之间")
		}
	default:
		return fmt.Errorf("默认保留策略只能是 keep 或 reclaim")
	}
	return FirstError(s.Inspect(nil))
}

func (s *Settings) patternTier(key string, fallback int) int {
	if s == nil {
		return fallback
	}
	if tier, ok := s.PatternTiers[key]; ok {
		return tier
	}
	return fallback
}

func (s *Settings) lengthAllowed(length int) bool {
	return length >= s.MinLength && length <= s.MaxLength
}

// ── 冷却 ──

// MaxBoostHours 一张冷却加速卡最多缩短的小时数（与冷却上限 365 天同量级）。
const MaxBoostHours = 365 * 24

// CooldownEnd 冷却结束的时间：上次自己换号 + 冷却天数 − 已加速的秒数。
// 从没自己换过号或冷却为 0 时为 nil。换号、摇号、查号与联想的冷却判定，以及 nextChangeAt，都只认这一处。
func (s *Settings) CooldownEnd(changedAt *time.Time, boostSeconds int64) *time.Time {
	if s.CooldownDays <= 0 || changedAt == nil {
		return nil
	}
	if boostSeconds < 0 {
		boostSeconds = 0
	}
	end := changedAt.Add(time.Duration(s.CooldownDays)*24*time.Hour - time.Duration(boostSeconds)*time.Second)
	return &end
}

// NextChangeAt 冷却中时返回冷却结束的时间，不在冷却中时为 nil。
func (s *Settings) NextChangeAt(changedAt *time.Time, boostSeconds int64, now time.Time) *time.Time {
	end := s.CooldownEnd(changedAt, boostSeconds)
	if end == nil || !now.Before(*end) {
		return nil
	}
	return end
}

// BoostStep 冷却还剩 remaining 时，一张加速卡减掉的秒数：BoostHours 为 0 时是全部剩余（向上取整到秒，
// 用完就不在冷却中），否则是 BoostHours 小时，但不超过剩余。remaining ≤ 0 时为 0。
func (s *Settings) BoostStep(remaining time.Duration) int64 {
	if remaining <= 0 {
		return 0
	}
	left := int64((remaining + time.Second - 1) / time.Second)
	if s.BoostHours <= 0 {
		return left
	}
	return min(int64(s.BoostHours)*3600, left)
}

// BoostTitle 用卡那条流水的说明：结束了冷却写「冷却已结束」，否则写缩短了多少。
func BoostTitle(stepSeconds int64, ended bool) string {
	if ended {
		return "冷却已结束"
	}
	if stepSeconds%3600 == 0 {
		return "冷却缩短 " + strconv.FormatInt(stepSeconds/3600, 10) + " 小时"
	}
	return "冷却缩短 " + strconv.FormatInt((stepSeconds+59)/60, 10) + " 分钟"
}

// 号码不合法的几种情况。
var (
	ErrNumberFormat      = errors.New("号码须为 1–12 位纯数字")
	ErrNumberLength      = errors.New("号码位数不在允许范围内")
	ErrNumberLeadingZero = errors.New("这个应用不开放首位为 0 的号码")
)

// ValidNumber 号码是否落在普通区的位数范围内、首位为 0 时用户能不能拿（造号用；用户能不能拿看 Judge，
// 它还会放行规则明确列出的位数）。
func (s *Settings) ValidNumber(n string) error {
	if !IsNumberText(n) {
		return ErrNumberFormat
	}
	if HasLeadingZero(n) && !s.zeroForUsers() {
		return ErrNumberLeadingZero
	}
	if !s.lengthAllowed(len(n)) {
		return ErrNumberLength
	}
	return nil
}

// AdminAllows 管理员（与物品发放）能不能指定这个号：只有 leadingZero=deny 时首位为 0 的号不行。
func (s *Settings) AdminAllows(n string) error {
	if !IsNumberText(n) {
		return ErrNumberFormat
	}
	if HasLeadingZero(n) && s != nil && s.LeadingZero == LeadingZeroDeny {
		return ErrNumberLeadingZero
	}
	return nil
}

// IsNumberText 1–12 位纯数字（首位可以是 0）。
func IsNumberText(raw string) bool {
	if raw == "" || len(raw) > HardMaxLength {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

// ParseNumber 解析用户输入的号码：去掉首尾空白后须为 1–12 位纯数字，首位的 0 原样保留（「007」不是「7」）。
// 应用开不开放首位为 0 的号由 Judge / AdminAllows 判。
func ParseNumber(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !IsNumberText(raw) {
		return "", ErrNumberFormat
	}
	return raw, nil
}

// ── 权益的选择 ──

// Accepts 这份权益能不能换 tier 级的号码：改号卡只换普通号，靓号券换不高于其等级的号。摇号次数不用于自选。
func Accepts(kind string, level, tier int) bool {
	switch kind {
	case RightChange:
		return tier == TierCommon
	case RightTicket:
		return level >= tier && level >= TierFine
	}
	return false
}

// PickRight 自动选一份能换 tier 级号码的权益：普通号先用改号卡，其余用等级最低的够用的靓号券。
// 没有可用的返回 false。
func PickRight(rights Rights, tier int) (kind string, level int, ok bool) {
	if tier == TierCommon && rights.Change > 0 {
		return RightChange, 0, true
	}
	for _, t := range rights.Tickets {
		if t.Balance > 0 && Accepts(RightTicket, t.Level, tier) {
			return RightTicket, t.Level, true
		}
	}
	return "", 0, false
}

// Requirement 换 tier 级号码最低要什么权益（展示用）。
func Requirement(tier int) (kind string, level int) {
	if tier == TierCommon {
		return RightChange, 0
	}
	return RightTicket, tier
}

// ── 摇号 ──

// LuckWeights 乘上号运之后的各级权重：普通级不变，其余乘 luck。
func (s *Settings) LuckWeights(luck float64) [TierCount]float64 {
	w := s.DrawWeights
	if luck <= 0 || math.IsNaN(luck) {
		luck = 1
	}
	for i := TierFine; i < TierCount; i++ {
		w[i] *= luck
	}
	return w
}

// TierOdds 各级在一次摇号里出现的概率（百分比，和为 100），用户端公示用。
func (s *Settings) TierOdds(luck float64) [TierCount]float64 {
	w := s.LuckWeights(luck)
	total := 0.0
	for _, v := range w {
		total += v
	}
	var out [TierCount]float64
	if total <= 0 {
		return out
	}
	for i, v := range w {
		out[i] = math.Round(v/total*10000) / 100
	}
	return out
}

// Float 随机源（[0,1) 均匀）。
type Float interface {
	Float64() float64
}

// RollTier 按乘过号运的权重抽一级。
func (s *Settings) RollTier(luck float64, r Float) int {
	w := s.LuckWeights(luck)
	total := 0.0
	for _, v := range w {
		total += v
	}
	x := r.Float64() * total
	for i, v := range w {
		if x < v {
			return i
		}
		x -= v
	}
	return TierCommon
}
