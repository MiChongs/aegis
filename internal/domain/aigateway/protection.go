package aigateway

import (
	"crypto/sha256"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

type DisconnectGuard struct {
	Enabled         bool `json:"enabled"`
	WindowMinutes   int  `json:"windowMinutes"`
	Threshold       int  `json:"threshold"`
	CooldownMinutes int  `json:"cooldownMinutes"`
}

func (s Settings) validateProtection() error {
	w := s.Welcome
	if w.MinAccountHours < 0 || w.MinAccountHours > 8760 {
		return invalid("注册时长应在 0 到 8760 小时之间")
	}
	for _, limit := range []int{w.IPDailyLimit, w.DeviceDailyLimit, w.AppDailyLimit} {
		if limit < 0 || limit > 1_000_000 {
			return invalid("新人礼每日领取上限应在 0 到 1000000 之间")
		}
	}
	g := s.DisconnectGuard
	if g.WindowMinutes < 0 || g.WindowMinutes > 1440 || g.Threshold < 0 || g.Threshold > 10000 || g.CooldownMinutes < 0 || g.CooldownMinutes > 10080 {
		return invalid("中断统计窗口最多 1440 分钟，次数最多 10000 次，冷却时间最多 10080 分钟")
	}
	if g.Enabled && (g.WindowMinutes == 0 || g.Threshold == 0 || g.CooldownMinutes == 0) {
		return invalid("开启中断保护时，统计窗口、次数和冷却时间都应大于 0")
	}
	return nil
}

// WelcomeIdentity 仅保存领取时按应用区分的摘要。设备编号取自已登录会话。
type WelcomeIdentity struct{ IPHash, DeviceHash []byte }

func NewWelcomeIdentity(appID int64, ip, device string) WelcomeIdentity {
	digest := func(kind, value string) []byte {
		if value == "" {
			return nil
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("ai-welcome/%d/%s/%s", appID, kind, value)))
		return sum[:]
	}
	var addr string
	if parsed, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil && !parsed.IsUnspecified() {
		addr = parsed.Unmap().WithZone("").String()
	}
	return WelcomeIdentity{IPHash: digest("ip", addr), DeviceHash: digest("device", strings.TrimSpace(device))}
}

type WelcomeFacts struct {
	CreatedAt                         time.Time
	HasOAuth                          bool
	IPClaims, DeviceClaims, AppClaims int
}

// WelcomeRestriction 总览与发放使用同一份条件。只向用户解释可以采取的操作。
func (w WelcomeGift) WelcomeRestriction(now time.Time, id WelcomeIdentity, f WelcomeFacts) string {
	switch {
	case w.MinAccountHours > 0 && now.Before(f.CreatedAt.Add(time.Duration(w.MinAccountHours)*time.Hour)):
		return fmt.Sprintf("注册满 %d 小时后可以领取新人礼", w.MinAccountHours)
	case w.RequireOAuth && !f.HasOAuth:
		return "请先绑定第三方账号再领取新人礼"
	case w.AppDailyLimit > 0 && f.AppClaims >= w.AppDailyLimit:
		return "今日新人礼已领完，请明天再试"
	case w.IPDailyLimit > 0 && len(id.IPHash) == 0 || w.DeviceDailyLimit > 0 && len(id.DeviceHash) == 0:
		return "暂时无法核实领取条件，请重新登录后再试"
	case w.IPDailyLimit > 0 && f.IPClaims >= w.IPDailyLimit || w.DeviceDailyLimit > 0 && f.DeviceClaims >= w.DeviceDailyLimit:
		return "今天已达到新人礼领取上限，请明天再试"
	}
	return ""
}
