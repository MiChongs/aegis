package remote

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Config 应用的远控配置（app_remote_configs.settings）。控制台 /apps/{appKey} 的「远程控制」里配，
// 每一项都有执行点（docs/remote-control.md#应用配置）。
type Config struct {
	// Enabled 应用开通远控；关着时应用接口一律回 REMOTE_DISABLED，节点仍可心跳。
	Enabled bool `json:"enabled"`
	// AllowAnonymousDevices 允许未登录登记被控设备（没有主人，只能凭设备码 + 密码连）。
	AllowAnonymousDevices bool `json:"allowAnonymousDevices"`
	// TicketTTLSeconds 连接票据有效期，30–300 秒。
	TicketTTLSeconds int `json:"ticketTtlSeconds"`
	// AllowRelay 应用级允许中继；关掉时只签 route=p2p 的票据。
	AllowRelay bool `json:"allowRelay"`
	// TURN 是否下发 TURN 临时凭据（关掉时中继只走 TCP / WebSocket）。
	TURN bool `json:"turn"`
	// Permissions 连接票据最多给哪些权限（再与被控端本机设置取交集）。
	Permissions []string `json:"permissions"`
	// RateLimit 发起连接的限频。
	RateLimit RateLimit `json:"rateLimit"`
	// Relay 中继限速与配对。
	Relay RelayPolicy `json:"relay"`
	// Abuse 举报后的临时禁令。
	Abuse AbusePolicy `json:"abuse"`
}

// RateLimit 发起连接的限频（设备码与远航号码共用；查不到目标也计数，防枚举）。
type RateLimit struct {
	// PerMinute 每人每分钟最多发起几次。
	PerMinute int `json:"perMinute"`
	// DistinctTargetsPerHour 每人每小时最多连几个不同的目标。
	DistinctTargetsPerHour int `json:"distinctTargetsPerHour"`
	// AuthFailuresPerHour 对同一目标一小时内密码错误累计超过这么多次，暂停给这个人签发。
	AuthFailuresPerHour int `json:"authFailuresPerHour"`
	// AnonymousKeyChangesPerDay 无主设备每天最多换几次公钥。
	AnonymousKeyChangesPerDay int `json:"anonymousKeyChangesPerDay"`
}

// TierKbps 一个会员档位的中继限速。
type TierKbps struct {
	TierID int64 `json:"tierId"`
	Kbps   int64 `json:"kbps"`
}

// RelayPolicy 中继限速（protocol.md 第 7 节）。
type RelayPolicy struct {
	// DefaultKbps 没命中任何档位时的每方向限速，kbit/s；0 = 不限。
	DefaultKbps int64 `json:"defaultKbps"`
	// Tiers 按优先级排列：用户持有的会员档位里，排在最前面的那一档生效。
	Tiers []TierKbps `json:"tiers"`
	// MaxPairsPerGrant 一张放行凭证最多配对几次（心跳回复带给中继节点）。
	MaxPairsPerGrant int `json:"maxPairsPerGrant"`
	// PairTimeoutSec 同一 uuid 的两条连接要在多少秒内到齐（心跳回复带给中继节点），5–300。
	PairTimeoutSec int `json:"pairTimeoutSec"`
}

// AbusePolicy 举报处置。
type AbusePolicy struct {
	// BlockHours 举报后禁止该控制者再连这台设备多少小时。
	BlockHours int `json:"blockHours"`
}

// 配置边界。
const (
	DefaultTicketTTLSeconds  = 60
	MinTicketTTLSeconds      = 30
	MaxTicketTTLSeconds      = 300
	DefaultPerMinute         = 20
	DefaultDistinctPerHour   = 30
	DefaultAuthFailures      = 20
	DefaultKeyChangesPerDay  = 3
	DefaultMaxPairsPerGrant  = 8
	DefaultPairTimeoutSec    = 30
	MinPairTimeoutSec        = 5
	MaxPairTimeoutSec        = 300
	DefaultAbuseBlockHours   = 168
	MaxKbps                  = 10_000_000
	MaxRelayTiers            = 32
	MaxPairsPerGrantCap      = 64
	MaxAbuseBlockHours       = 8760
	maxPerMinute             = 600
	maxDistinctTargets       = 1000
	maxAuthFailures          = 1000
	maxAnonymousKeyChanges   = 100
	defaultAssumedCapacityKb = 1_000_000
)

// DefaultConfig 新应用的默认配置：关着，打开后其余项即可用。
func DefaultConfig() Config {
	return Config{
		Enabled: false, AllowAnonymousDevices: true, TicketTTLSeconds: DefaultTicketTTLSeconds, AllowRelay: true, TURN: true,
		Permissions: append([]string(nil), KnownPermissions...),
		RateLimit: RateLimit{PerMinute: DefaultPerMinute, DistinctTargetsPerHour: DefaultDistinctPerHour,
			AuthFailuresPerHour: DefaultAuthFailures, AnonymousKeyChangesPerDay: DefaultKeyChangesPerDay},
		Relay: RelayPolicy{Tiers: []TierKbps{}, MaxPairsPerGrant: DefaultMaxPairsPerGrant, PairTimeoutSec: DefaultPairTimeoutSec},
		Abuse: AbusePolicy{BlockHours: DefaultAbuseBlockHours},
	}
}

// TicketTTL 连接票据有效期。
func (c Config) TicketTTL() time.Duration { return time.Duration(c.TicketTTLSeconds) * time.Second }

// FillDefaults 库里存的旧配置缺了后来加的项时补默认值（零值即「没配过」的那些项）。
func (c *Config) FillDefaults() {
	d := DefaultConfig()
	if c.TicketTTLSeconds == 0 {
		c.TicketTTLSeconds = d.TicketTTLSeconds
	}
	if c.Permissions == nil {
		c.Permissions = d.Permissions
	}
	if c.RateLimit.PerMinute == 0 {
		c.RateLimit.PerMinute = d.RateLimit.PerMinute
	}
	if c.RateLimit.DistinctTargetsPerHour == 0 {
		c.RateLimit.DistinctTargetsPerHour = d.RateLimit.DistinctTargetsPerHour
	}
	if c.RateLimit.AuthFailuresPerHour == 0 {
		c.RateLimit.AuthFailuresPerHour = d.RateLimit.AuthFailuresPerHour
	}
	if c.RateLimit.AnonymousKeyChangesPerDay == 0 {
		c.RateLimit.AnonymousKeyChangesPerDay = d.RateLimit.AnonymousKeyChangesPerDay
	}
	if c.Relay.Tiers == nil {
		c.Relay.Tiers = []TierKbps{}
	}
	if c.Relay.MaxPairsPerGrant == 0 {
		c.Relay.MaxPairsPerGrant = d.Relay.MaxPairsPerGrant
	}
	if c.Relay.PairTimeoutSec == 0 {
		c.Relay.PairTimeoutSec = d.Relay.PairTimeoutSec
	}
	if c.Abuse.BlockHours == 0 {
		c.Abuse.BlockHours = d.Abuse.BlockHours
	}
}

// ErrInvalidConfig 配置不合法（错误信息说明是哪一项）。
var ErrInvalidConfig = errors.New("invalid remote config")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidConfig, fmt.Sprintf(format, args...))
}

// Validate 校验并规整（权限按目录顺序去重，档位去重）。超出范围报错而不是悄悄夹住：管理员要知道哪一项没生效。
func (c *Config) Validate() error {
	if c.TicketTTLSeconds < MinTicketTTLSeconds || c.TicketTTLSeconds > MaxTicketTTLSeconds {
		return invalid("票据有效期须在 %d–%d 秒之间", MinTicketTTLSeconds, MaxTicketTTLSeconds)
	}
	for _, p := range c.Permissions {
		if !KnownPermission(strings.TrimSpace(p)) {
			return invalid("不认识的权限 %q", p)
		}
	}
	c.Permissions = CleanPermissions(c.Permissions)
	r := c.RateLimit
	switch {
	case r.PerMinute < 1 || r.PerMinute > maxPerMinute:
		return invalid("每分钟发起次数须在 1–%d 之间", maxPerMinute)
	case r.DistinctTargetsPerHour < 1 || r.DistinctTargetsPerHour > maxDistinctTargets:
		return invalid("每小时不同目标数须在 1–%d 之间", maxDistinctTargets)
	case r.AuthFailuresPerHour < 1 || r.AuthFailuresPerHour > maxAuthFailures:
		return invalid("每小时密码错误上限须在 1–%d 之间", maxAuthFailures)
	case r.AnonymousKeyChangesPerDay < 1 || r.AnonymousKeyChangesPerDay > maxAnonymousKeyChanges:
		return invalid("无主设备每天换钥次数须在 1–%d 之间", maxAnonymousKeyChanges)
	}
	if c.Relay.DefaultKbps < 0 || c.Relay.DefaultKbps > MaxKbps {
		return invalid("默认限速须在 0–%d kbit/s 之间", MaxKbps)
	}
	if len(c.Relay.Tiers) > MaxRelayTiers {
		return invalid("档位限速最多 %d 条", MaxRelayTiers)
	}
	seen := map[int64]bool{}
	tiers := make([]TierKbps, 0, len(c.Relay.Tiers))
	for _, tier := range c.Relay.Tiers {
		if tier.TierID <= 0 {
			return invalid("档位限速的 tierId 必须是会员档位 ID")
		}
		if tier.Kbps < 0 || tier.Kbps > MaxKbps {
			return invalid("档位 %d 的限速须在 0–%d kbit/s 之间", tier.TierID, MaxKbps)
		}
		if seen[tier.TierID] {
			return invalid("档位 %d 重复", tier.TierID)
		}
		seen[tier.TierID] = true
		tiers = append(tiers, tier)
	}
	c.Relay.Tiers = tiers
	if c.Relay.MaxPairsPerGrant < 1 || c.Relay.MaxPairsPerGrant > MaxPairsPerGrantCap {
		return invalid("每张放行凭证的配对次数须在 1–%d 之间", MaxPairsPerGrantCap)
	}
	if c.Relay.PairTimeoutSec < MinPairTimeoutSec || c.Relay.PairTimeoutSec > MaxPairTimeoutSec {
		return invalid("中继配对等待时间须在 %d–%d 秒之间", MinPairTimeoutSec, MaxPairTimeoutSec)
	}
	if c.Abuse.BlockHours < 1 || c.Abuse.BlockHours > MaxAbuseBlockHours {
		return invalid("举报禁令时长须在 1–%d 小时之间", MaxAbuseBlockHours)
	}
	return nil
}

// KbpsFor 用户持有的会员档位 → 中继限速：档位表里排在最前面、且用户持有的那一档；都没有时用默认值。0 = 不限。
func (p RelayPolicy) KbpsFor(heldTierIDs []int64) int64 {
	held := make(map[int64]bool, len(heldTierIDs))
	for _, id := range heldTierIDs {
		held[id] = true
	}
	for _, tier := range p.Tiers {
		if held[tier.TierID] {
			return tier.Kbps
		}
	}
	return p.DefaultKbps
}

// ConfigPatch 管理端 PUT：没带的字段保留原值（旧控制台不认识的新项不会被清掉）。
type ConfigPatch struct {
	Enabled               *bool             `json:"enabled"`
	AllowAnonymousDevices *bool             `json:"allowAnonymousDevices"`
	TicketTTLSeconds      *int              `json:"ticketTtlSeconds"`
	AllowRelay            *bool             `json:"allowRelay"`
	TURN                  *bool             `json:"turn"`
	Permissions           *[]string         `json:"permissions"`
	RateLimit             *RateLimitPatch   `json:"rateLimit"`
	Relay                 *RelayPolicyPatch `json:"relay"`
	Abuse                 *AbusePolicyPatch `json:"abuse"`
}

// RateLimitPatch 限频的部分更新。
type RateLimitPatch struct {
	PerMinute                 *int `json:"perMinute"`
	DistinctTargetsPerHour    *int `json:"distinctTargetsPerHour"`
	AuthFailuresPerHour       *int `json:"authFailuresPerHour"`
	AnonymousKeyChangesPerDay *int `json:"anonymousKeyChangesPerDay"`
}

// RelayPolicyPatch 中继策略的部分更新（tiers 给了就整表替换）。
type RelayPolicyPatch struct {
	DefaultKbps      *int64      `json:"defaultKbps"`
	Tiers            *[]TierKbps `json:"tiers"`
	MaxPairsPerGrant *int        `json:"maxPairsPerGrant"`
	PairTimeoutSec   *int        `json:"pairTimeoutSec"`
}

// AbusePolicyPatch 举报处置的部分更新。
type AbusePolicyPatch struct {
	BlockHours *int `json:"blockHours"`
}

// Apply 套到 base 上（不校验，调用方再 Validate）。
func (p ConfigPatch) Apply(base Config) Config {
	b := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	i := func(dst *int, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	b(&base.Enabled, p.Enabled)
	b(&base.AllowAnonymousDevices, p.AllowAnonymousDevices)
	i(&base.TicketTTLSeconds, p.TicketTTLSeconds)
	b(&base.AllowRelay, p.AllowRelay)
	b(&base.TURN, p.TURN)
	if p.Permissions != nil {
		base.Permissions = append([]string{}, (*p.Permissions)...)
	}
	if r := p.RateLimit; r != nil {
		i(&base.RateLimit.PerMinute, r.PerMinute)
		i(&base.RateLimit.DistinctTargetsPerHour, r.DistinctTargetsPerHour)
		i(&base.RateLimit.AuthFailuresPerHour, r.AuthFailuresPerHour)
		i(&base.RateLimit.AnonymousKeyChangesPerDay, r.AnonymousKeyChangesPerDay)
	}
	if r := p.Relay; r != nil {
		if r.DefaultKbps != nil {
			base.Relay.DefaultKbps = *r.DefaultKbps
		}
		if r.Tiers != nil {
			base.Relay.Tiers = append([]TierKbps{}, (*r.Tiers)...)
		}
		i(&base.Relay.MaxPairsPerGrant, r.MaxPairsPerGrant)
		i(&base.Relay.PairTimeoutSec, r.PairTimeoutSec)
	}
	if a := p.Abuse; a != nil {
		i(&base.Abuse.BlockHours, a.BlockHours)
	}
	return base
}
