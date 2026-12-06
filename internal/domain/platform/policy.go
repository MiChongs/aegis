package platform

import (
	"math"
	"time"
)

// PolicySettingKey 治理策略在 platform_settings 里的键。
const PolicySettingKey = "governance.policy"

// Policy 平台治理策略。每一项都有执行点：
//
//	appeal.minLength / maxLength      PlatformGovernanceService.SubmitAppeal / EscalateAppeal / AppealMessage
//	appeal.maxPerEpisode / cooldown   EvaluateAppealEligibility（提交前判定，列表上「为什么不能申诉」同一判据）
//	appeal.slaHours                   申诉提交、补充材料后重设 due_at；巡检发超时提醒
//	appeal.secondLevel*               EvaluateAppealEligibility 的复审资格
//	strike.*                          结案记分、手动记分的到期时间、信用分与建议档位
//	notice.defaultDays / maxItems     CreateNotice
//	notice.remindBeforeHours          巡检在截止前提醒应用管理员
//	signals.*                         ComputeSignals
type Policy struct {
	Appeal  AppealPolicy  `json:"appeal"`
	Strike  StrikePolicy  `json:"strike"`
	Notice  NoticePolicy  `json:"notice"`
	Signals SignalPolicy  `json:"signals"`
	Meta    *PolicyRecord `json:"meta,omitempty"`
}

// PolicyRecord 策略的修改记录（读取时附带）。
type PolicyRecord struct {
	UpdatedBy *int64    `json:"updatedBy,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AppealPolicy 申诉策略。
type AppealPolicy struct {
	MinLength int `json:"minLength"`
	MaxLength int `json:"maxLength"`
	// MaxPerEpisode 同一段治理（从进入当前治理状态起）最多提交几次初审申诉
	MaxPerEpisode int `json:"maxPerEpisode"`
	// CooldownHours 上一次申诉被驳回后多久才能再提交
	CooldownHours int `json:"cooldownHours"`
	// SLAHours 处理时限（小时）
	SLAHours int `json:"slaHours"`
	// SecondLevel 允许初审驳回后申请复审
	SecondLevel bool `json:"secondLevel"`
	// SecondLevelWindowDays 初审驳回后几天内可申请复审
	SecondLevelWindowDays int `json:"secondLevelWindowDays"`
}

// StrikePolicy 违规记分策略。
type StrikePolicy struct {
	// ValidityDays 记分有效期，到期不再计入信用分
	ValidityDays int            `json:"validityDays"`
	Points       SeverityPoints `json:"points"`
	// Thresholds 信用分低于等于这些值时建议对应档位
	Thresholds CreditThresholds `json:"thresholds"`
}

// SeverityPoints 各严重度的默认记分。
type SeverityPoints struct {
	Low      int `json:"low"`
	Medium   int `json:"medium"`
	High     int `json:"high"`
	Critical int `json:"critical"`
}

// For 取某个严重度的默认记分。
func (p SeverityPoints) For(severity string) int {
	switch severity {
	case SeverityLow:
		return p.Low
	case SeverityHigh:
		return p.High
	case SeverityCritical:
		return p.Critical
	default:
		return p.Medium
	}
}

// CreditThresholds 信用分阈值，必须严格递减：restrict > freeze > suspend > ban。
type CreditThresholds struct {
	Restrict int `json:"restrict"`
	Freeze   int `json:"freeze"`
	Suspend  int `json:"suspend"`
	Ban      int `json:"ban"`
}

// NoticePolicy 整改通知策略。
type NoticePolicy struct {
	DefaultDays       int `json:"defaultDays"`
	MaxItems          int `json:"maxItems"`
	RemindBeforeHours int `json:"remindBeforeHours"`
}

// SignalPolicy 异常信号阈值。每种信号都要同时满足「比例」与「最小基数」，
// 只看比例的话，一个只有三个用户的测试应用会天天报警。
type SignalPolicy struct {
	// RegisterSurgeRatio 今日注册 ÷ 前 7 天日均
	RegisterSurgeRatio float64 `json:"registerSurgeRatio"`
	RegisterSurgeMin   int     `json:"registerSurgeMin"`
	// LoginFailureRatio 今日登录失败 ÷ 今日登录总数
	LoginFailureRatio float64 `json:"loginFailureRatio"`
	LoginFailureMin   int     `json:"loginFailureMin"`
	// BannedRatio 被封禁 / 停用用户 ÷ 用户总数
	BannedRatio float64 `json:"bannedRatio"`
	BannedMin   int     `json:"bannedMin"`
	// RefundRatio 近 30 天退款成功的订单 ÷ 近 30 天已支付订单
	RefundRatio float64 `json:"refundRatio"`
	RefundMin   int     `json:"refundMin"`
}

// DefaultPolicy 未配置时的策略。
func DefaultPolicy() Policy {
	return Policy{
		Appeal: AppealPolicy{
			MinLength: 10, MaxLength: 4000, MaxPerEpisode: 3, CooldownHours: 24, SLAHours: 72,
			SecondLevel: true, SecondLevelWindowDays: 7,
		},
		Strike: StrikePolicy{
			ValidityDays: 365,
			Points:       SeverityPoints{Low: 5, Medium: 10, High: 20, Critical: 40},
			Thresholds:   CreditThresholds{Restrict: 80, Freeze: 60, Suspend: 40, Ban: 20},
		},
		Notice:  NoticePolicy{DefaultDays: 7, MaxItems: 20, RemindBeforeHours: 24},
		Signals: SignalPolicy{RegisterSurgeRatio: 5, RegisterSurgeMin: 50, LoginFailureRatio: 0.5, LoginFailureMin: 100, BannedRatio: 0.2, BannedMin: 20, RefundRatio: 0.3, RefundMin: 5},
	}
}

// Normalize 把越界值拉回合理范围，缺省值补默认。
// 读取与保存都过一遍：库里残留的旧值或手写的 JSON 不会让执行点读到 0 或负数。
func (p Policy) Normalize() Policy {
	def := DefaultPolicy()
	out := p
	out.Appeal.MinLength = clampInt(out.Appeal.MinLength, def.Appeal.MinLength, 1, 500)
	out.Appeal.MaxLength = clampInt(out.Appeal.MaxLength, def.Appeal.MaxLength, 100, 20000)
	if out.Appeal.MaxLength < out.Appeal.MinLength {
		out.Appeal.MaxLength = out.Appeal.MinLength
	}
	out.Appeal.MaxPerEpisode = clampInt(out.Appeal.MaxPerEpisode, def.Appeal.MaxPerEpisode, 1, 20)
	out.Appeal.CooldownHours = clampIntAllowZero(out.Appeal.CooldownHours, 0, 720)
	out.Appeal.SLAHours = clampInt(out.Appeal.SLAHours, def.Appeal.SLAHours, 1, 720)
	out.Appeal.SecondLevelWindowDays = clampInt(out.Appeal.SecondLevelWindowDays, def.Appeal.SecondLevelWindowDays, 1, 90)

	out.Strike.ValidityDays = clampInt(out.Strike.ValidityDays, def.Strike.ValidityDays, 1, 3650)
	out.Strike.Points.Low = clampInt(out.Strike.Points.Low, def.Strike.Points.Low, 1, 100)
	out.Strike.Points.Medium = clampInt(out.Strike.Points.Medium, def.Strike.Points.Medium, 1, 100)
	out.Strike.Points.High = clampInt(out.Strike.Points.High, def.Strike.Points.High, 1, 100)
	out.Strike.Points.Critical = clampInt(out.Strike.Points.Critical, def.Strike.Points.Critical, 1, 100)
	t := out.Strike.Thresholds
	if !(t.Restrict > t.Freeze && t.Freeze > t.Suspend && t.Suspend > t.Ban && t.Ban >= 0 && t.Restrict <= 100) {
		out.Strike.Thresholds = def.Strike.Thresholds
	}

	out.Notice.DefaultDays = clampInt(out.Notice.DefaultDays, def.Notice.DefaultDays, 1, 90)
	out.Notice.MaxItems = clampInt(out.Notice.MaxItems, def.Notice.MaxItems, 1, 50)
	out.Notice.RemindBeforeHours = clampIntAllowZero(out.Notice.RemindBeforeHours, 0, 168)

	out.Signals.RegisterSurgeRatio = clampFloat(out.Signals.RegisterSurgeRatio, def.Signals.RegisterSurgeRatio, 1.5, 100)
	out.Signals.RegisterSurgeMin = clampInt(out.Signals.RegisterSurgeMin, def.Signals.RegisterSurgeMin, 1, 1_000_000)
	out.Signals.LoginFailureRatio = clampFloat(out.Signals.LoginFailureRatio, def.Signals.LoginFailureRatio, 0.05, 1)
	out.Signals.LoginFailureMin = clampInt(out.Signals.LoginFailureMin, def.Signals.LoginFailureMin, 1, 1_000_000)
	out.Signals.BannedRatio = clampFloat(out.Signals.BannedRatio, def.Signals.BannedRatio, 0.01, 1)
	out.Signals.BannedMin = clampInt(out.Signals.BannedMin, def.Signals.BannedMin, 1, 1_000_000)
	out.Signals.RefundRatio = clampFloat(out.Signals.RefundRatio, def.Signals.RefundRatio, 0.01, 1)
	out.Signals.RefundMin = clampInt(out.Signals.RefundMin, def.Signals.RefundMin, 1, 1_000_000)
	return out
}

// clampInt 0 或负数取默认值，其余夹到 [min, max]。
func clampInt(value, fallback, min, max int) int {
	if value <= 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// clampIntAllowZero 0 是有效值（如不设冷却），负数归 0。
func clampIntAllowZero(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func clampFloat(value, fallback, min, max float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
