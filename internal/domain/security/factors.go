package security

import (
	"time"

	oauthdomain "aegis/internal/domain/oauth"
)

// 安全要素：账号上能证明「是本人」的每一样东西。管理端的查看、解除与重置都以这里的键为准。
const (
	FactorTOTP          = "totp"
	FactorRecoveryCodes = "recovery_codes"
	FactorPasskeys      = "passkeys"
	FactorOAuthBindings = "oauth_bindings"
)

// ResettableFactors 管理端「一次重置」能选的要素，顺序即执行顺序。
var ResettableFactors = []string{FactorTOTP, FactorRecoveryCodes, FactorPasskeys, FactorOAuthBindings}

// FactorNames 要素的中文名，通知文案与控制台共用。
var FactorNames = map[string]string{
	FactorTOTP:          "两步验证",
	FactorRecoveryCodes: "恢复码",
	FactorPasskeys:      "Passkey",
	FactorOAuthBindings: "第三方登录",
}

// FactorOverview 某个用户的全部安全要素。恢复码只给数量与提示位，不含明文。
type FactorOverview struct {
	UserID            int64                 `json:"userId"`
	HasPassword       bool                  `json:"hasPassword"`
	PasswordChangedAt *time.Time            `json:"passwordChangedAt,omitempty"`
	TwoFactor         TOTPStatus            `json:"twoFactor"`
	RecoveryCodes     RecoveryCodeSummary   `json:"recoveryCodes"`
	Passkeys          PasskeySummary        `json:"passkeys"`
	OAuthBindings     []oauthdomain.Binding `json:"oauthBindings"`
	Modules           []ModuleStatus        `json:"modules,omitempty"`
}

// FactorProof 用户自助改动安全要素时的身份再验证凭据。
type FactorProof struct {
	Code         string `json:"code,omitempty"`
	RecoveryCode string `json:"recoveryCode,omitempty"`
}

// AdminFactorInput 管理端解除或重置安全要素的一次操作。
//
// Factors 列出要清除的要素；PasskeyID / Provider 非零时只针对那一个 Passkey 或那一个第三方绑定。
type AdminFactorInput struct {
	AppID     int64
	UserID    int64
	Factors   []string
	PasskeyID int64
	Provider  string
	// Force 允许解除最后一个登录方式（账号没有密码时解绑最后一个第三方登录）
	Force  bool
	Reason string
	Notify bool
}

// AdminFactorResult 一次解除或重置实际清除了什么。
type AdminFactorResult struct {
	TOTPDisabled         bool     `json:"totpDisabled"`
	RecoveryCodesRevoked int      `json:"recoveryCodesRevoked"`
	PasskeysRemoved      int      `json:"passkeysRemoved"`
	OAuthUnbound         []string `json:"oauthUnbound"`
	SessionsRevoked      bool     `json:"sessionsRevoked"`
	Notified             bool     `json:"notified"`
}

// Changed 有没有任何一项真的被清除。
func (r AdminFactorResult) Changed() bool {
	return r.TOTPDisabled || r.RecoveryCodesRevoked > 0 || r.PasskeysRemoved > 0 || len(r.OAuthUnbound) > 0
}
