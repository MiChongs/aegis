package platform

import (
	"fmt"
	"math"
)

// ── 异常信号 ──
//
// 从应用的真实指标里找出值得平台看一眼的异常。信号只提示，不处置：
// 总览列出来，操作者一键立案（案件记下 signal_key，同一信号同时只有一件未结案件）。

const (
	SignalRegisterSurge = "register_surge"
	SignalLoginFailure  = "login_failure"
	SignalBannedRatio   = "banned_ratio"
	SignalRefundRatio   = "refund_ratio"
)

const (
	SignalLevelWarning  = "warning"
	SignalLevelCritical = "critical"
)

// SignalCatalog 信号目录。
func SignalCatalog() []OptionMeta {
	return []OptionMeta{
		{Key: SignalRegisterSurge, Name: "注册突增", Description: "今日注册远超前 7 天日均"},
		{Key: SignalLoginFailure, Name: "登录失败率高", Description: "今日登录失败占比过高"},
		{Key: SignalBannedRatio, Name: "封禁比例高", Description: "被封禁或停用的用户占比过高"},
		{Key: SignalRefundRatio, Name: "退款率高", Description: "近 30 天退款订单占已支付订单比例过高"},
	}
}

// SignalCategory 信号立案时默认的违规类别。
func SignalCategory(kind string) string {
	switch kind {
	case SignalRegisterSurge:
		return CategorySpam
	case SignalLoginFailure:
		return CategorySecurity
	case SignalBannedRatio:
		return CategoryAbuse
	case SignalRefundRatio:
		return CategoryPayment
	default:
		return CategoryOther
	}
}

// AppMetrics 计算信号用的一份应用指标。
type AppMetrics struct {
	AppID             int64  `json:"appid"`
	AppName           string `json:"appName"`
	AppKey            string `json:"appKey"`
	State             string `json:"state"`
	TotalUsers        int64  `json:"totalUsers"`
	BannedUsers       int64  `json:"bannedUsers"`
	NewUsersToday     int64  `json:"newUsersToday"`
	NewUsersPrev7     int64  `json:"newUsersPrev7"`
	LoginSuccessToday int64  `json:"loginSuccessToday"`
	LoginFailureToday int64  `json:"loginFailureToday"`
	PaidOrders30d     int64  `json:"paidOrders30d"`
	RefundedOrders30d int64  `json:"refundedOrders30d"`
}

// Snapshot 立案时存进案件的指标快照。
func (m AppMetrics) Snapshot() map[string]any {
	return map[string]any{
		"totalUsers":        m.TotalUsers,
		"bannedUsers":       m.BannedUsers,
		"newUsersToday":     m.NewUsersToday,
		"newUsersPrev7":     m.NewUsersPrev7,
		"loginSuccessToday": m.LoginSuccessToday,
		"loginFailureToday": m.LoginFailureToday,
		"paidOrders30d":     m.PaidOrders30d,
		"refundedOrders30d": m.RefundedOrders30d,
		"state":             m.State,
	}
}

// Signal 一条异常信号。
type Signal struct {
	Kind      string  `json:"kind"`
	Level     string  `json:"level"`
	AppID     int64   `json:"appid"`
	AppName   string  `json:"appName"`
	AppKey    string  `json:"appKey"`
	State     string  `json:"state"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
	Count     int64   `json:"count"`
	Baseline  float64 `json:"baseline"`
	Message   string  `json:"message"`
	// CaseID 该应用就这个信号已有的未结案件
	CaseID *int64 `json:"caseId,omitempty"`
}

// EvaluateSignals 由一份指标算出该应用当前的异常信号。
func EvaluateSignals(m AppMetrics, p SignalPolicy) []Signal {
	out := make([]Signal, 0, 2)
	base := Signal{AppID: m.AppID, AppName: m.AppName, AppKey: m.AppKey, State: m.State}

	// 注册突增：今日注册 ÷ 前 7 天日均（日均不足 1 按 1 算，冷启动应用也能比）
	if m.NewUsersToday >= int64(p.RegisterSurgeMin) {
		baseline := float64(m.NewUsersPrev7) / 7
		ratio := float64(m.NewUsersToday) / math.Max(baseline, 1)
		if ratio >= p.RegisterSurgeRatio {
			s := base
			s.Kind, s.Value, s.Threshold, s.Count, s.Baseline = SignalRegisterSurge, round2(ratio), p.RegisterSurgeRatio, m.NewUsersToday, round2(baseline)
			s.Level = levelFor(ratio >= p.RegisterSurgeRatio*2)
			s.Message = fmt.Sprintf("今日注册 %d 人，是前 7 天日均 %.1f 人的 %.1f 倍", m.NewUsersToday, baseline, ratio)
			out = append(out, s)
		}
	}

	// 登录失败率
	total := m.LoginSuccessToday + m.LoginFailureToday
	if m.LoginFailureToday >= int64(p.LoginFailureMin) && total > 0 {
		ratio := float64(m.LoginFailureToday) / float64(total)
		if ratio >= p.LoginFailureRatio {
			s := base
			s.Kind, s.Value, s.Threshold, s.Count, s.Baseline = SignalLoginFailure, round2(ratio), p.LoginFailureRatio, m.LoginFailureToday, float64(total)
			s.Level = levelFor(ratio >= (1+p.LoginFailureRatio)/2)
			s.Message = fmt.Sprintf("今日登录 %d 次，失败 %d 次（%.0f%%）", total, m.LoginFailureToday, ratio*100)
			out = append(out, s)
		}
	}

	// 封禁比例
	if m.BannedUsers >= int64(p.BannedMin) && m.TotalUsers > 0 {
		ratio := float64(m.BannedUsers) / float64(m.TotalUsers)
		if ratio >= p.BannedRatio {
			s := base
			s.Kind, s.Value, s.Threshold, s.Count, s.Baseline = SignalBannedRatio, round2(ratio), p.BannedRatio, m.BannedUsers, float64(m.TotalUsers)
			s.Level = levelFor(ratio >= math.Min(1, p.BannedRatio*2))
			s.Message = fmt.Sprintf("%d 名用户中有 %d 名被封禁或停用（%.0f%%）", m.TotalUsers, m.BannedUsers, ratio*100)
			out = append(out, s)
		}
	}

	// 退款率
	if m.RefundedOrders30d >= int64(p.RefundMin) && m.PaidOrders30d > 0 {
		ratio := float64(m.RefundedOrders30d) / float64(m.PaidOrders30d)
		if ratio >= p.RefundRatio {
			s := base
			s.Kind, s.Value, s.Threshold, s.Count, s.Baseline = SignalRefundRatio, round2(ratio), p.RefundRatio, m.RefundedOrders30d, float64(m.PaidOrders30d)
			s.Level = levelFor(ratio >= math.Min(1, p.RefundRatio*2))
			s.Message = fmt.Sprintf("近 30 天已支付 %d 单，退款 %d 单（%.0f%%）", m.PaidOrders30d, m.RefundedOrders30d, ratio*100)
			out = append(out, s)
		}
	}
	return out
}

func levelFor(critical bool) string {
	if critical {
		return SignalLevelCritical
	}
	return SignalLevelWarning
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}
