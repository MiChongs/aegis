package service

import (
	"context"
	"strings"

	authdomain "aegis/internal/domain/auth"
	securitydomain "aegis/internal/domain/security"
	userdomain "aegis/internal/domain/user"
	riskevents "aegis/services/risk/events"
)

// 风控接入点的辅助：AuthService 直接持有 *RiskService（不是 riskHook），这里补一层「没接风控就放行」。
// 请求环境（客户端 IP、登录会话的设备与 UA）由 RiskService 从请求上下文自动补齐（fillRiskEnv / fillEventEnv）。

func (s *AuthService) riskCheck(ctx context.Context, req securitydomain.RiskEvalRequest, message string) error {
	if s == nil || s.risk == nil {
		return nil
	}
	_, err := s.risk.Guard(ctx, req, RiskGuardOption{Message: message})
	return err
}

func (s *AuthService) riskEmit(ctx context.Context, e riskevents.Event) {
	if s == nil || s.risk == nil {
		return
	}
	s.risk.Report(ctx, e)
}

// identityProps 第三方身份放进事件的属性：只带摘要，不带原始 openid / unionid。
// 主体取 unionid（同一开放平台下跨应用不变），没有时取 openid——与关系图回灌的取法一致。
func identityProps(p authdomain.ProviderProfile) map[string]any {
	subject := strings.TrimSpace(p.UnionID)
	if subject == "" {
		subject = strings.TrimSpace(p.ProviderUserID)
	}
	if subject == "" || p.Provider == "" {
		return map[string]any{"provider": p.Provider}
	}
	out := map[string]any{
		"provider":                      p.Provider,
		riskevents.PropIdentityProvider: strings.ToLower(p.Provider),
		riskevents.PropIdentityKey:      riskevents.Digest(subject),
	}
	if n := strings.TrimSpace(p.Nickname); n != "" {
		out[riskevents.PropIdentityNickname] = n
	}
	return out
}

// oauthLoginRiskExtra 第三方登录评估的附加信息。
//
// 评估请求不带登录名：已绑定时调用方带上那个用户与用户名；还没绑定时没有登录名，第三方昵称谁都能起
// （成千上万人叫「1」），拿它当登录名会去匹配登录名名单、在关系图里和同名的号码或用户名连成一个点。
// 这里带第三方身份的摘要（关系图把这次登录的设备与 IP 连到这个第三方身份上），昵称只在第三方身份属性里，供展示。
func oauthLoginRiskExtra(p authdomain.ProviderProfile, newUser bool) map[string]any {
	out := identityProps(p)
	out["newUser"] = newUser
	return out
}

// loginRiskAccount 密码登录核对之前的评估用哪个登录名。
//
// 只认出一个账号时用它的用户名：名单按登录名匹配，用号码、邮箱、手机号登录也躲不开用户名上的名单，
// 号码「1」也不会撞上另一个用户名叫「1」的账号。输入的标识放进附加信息（identifier）供决策详情展示。
// 共享邮箱认出几个账号、或一个都没认出时分不出是谁，照旧用输入的标识。
func loginRiskAccount(input string, candidates []*userdomain.User) (string, map[string]any) {
	if len(candidates) != 1 || candidates[0] == nil || candidates[0].Account == "" || strings.EqualFold(candidates[0].Account, input) {
		return input, nil
	}
	return candidates[0].Account, map[string]any{"identifier": input}
}
