package httptransport

import "encoding/json"

type SecondFactorVerifyRequest struct {
	ChallengeID  string `json:"challengeId" form:"challengeId" binding:"required"`
	Code         string `json:"code" form:"code"`
	RecoveryCode string `json:"recoveryCode" form:"recoveryCode"`
}

type TOTPEnableRequest struct {
	EnrollmentID string `json:"enrollmentId" form:"enrollmentId" binding:"required"`
	Code         string `json:"code" form:"code" binding:"required"`
}

type TOTPDisableRequest struct {
	Code         string `json:"code" form:"code"`
	RecoveryCode string `json:"recoveryCode" form:"recoveryCode"`
}

type RecoveryCodesRegenerateRequest struct {
	Code         string `json:"code" form:"code"`
	RecoveryCode string `json:"recoveryCode" form:"recoveryCode"`
}

type PasskeyRegistrationFinishRequest struct {
	ChallengeID    string          `json:"challengeId" form:"challengeId" binding:"required"`
	Credential     json.RawMessage `json:"credential"`
	Payload        json.RawMessage `json:"payload"`
	CredentialName string          `json:"credentialName" form:"credentialName"`
}

type PasskeyLoginBeginRequest struct {
	AppID    int64  `json:"appid" form:"appid" binding:"required"`
	DeviceID string `json:"deviceId" form:"deviceId"`
	Device   string `json:"device" form:"device"`
	MarkCode string `json:"markcode" form:"markcode"` // Deprecated
}

type PasskeyLoginVerifyRequest struct {
	AppID       int64  `json:"appid" form:"appid" binding:"required"`
	ChallengeID string `json:"challengeId" form:"challengeId"`
	// SessionID 与 ChallengeID 同义：options 返回的是 session.challengeId，
	// 网关文档与 SDK 一直叫它 sessionId。两个都收，免得一边改名另一边全挂。
	SessionID  string          `json:"sessionId" form:"sessionId"`
	Credential json.RawMessage `json:"credential"`
	Payload    json.RawMessage `json:"payload"`
	DeviceID   string          `json:"deviceId" form:"deviceId"`
	Device     string          `json:"device" form:"device"`
	MarkCode   string          `json:"markcode" form:"markcode"` // Deprecated
}

// FactorProofRequest 用户自助改动安全要素时的身份再验证：账号开启了两步验证时带动态码或恢复码之一。
type FactorProofRequest struct {
	Code         string `json:"code" form:"code"`
	RecoveryCode string `json:"recoveryCode" form:"recoveryCode"`
}

// TOTPResetRequest 重新绑定两步验证：用当前的动态码或恢复码证明身份。
type TOTPResetRequest struct {
	Code         string `json:"code" form:"code"`
	RecoveryCode string `json:"recoveryCode" form:"recoveryCode"`
}

// AdminSecurityFactorRequest 管理端解除一项安全要素。
type AdminSecurityFactorRequest struct {
	// Reason 写进给用户的站内信
	Reason string `json:"reason" binding:"max=200"`
	// RevokeSessions 为真时同时下线该用户的全部会话
	RevokeSessions bool `json:"revokeSessions"`
	// Notify 是否给用户发站内信，缺省为发
	Notify *bool `json:"notify"`
	// Force 仅解绑第三方登录时有效：允许解除没有密码的账号的最后一个登录方式
	Force bool `json:"force"`
}

// AdminSecurityResetRequest 管理端一次重置多项安全要素。
type AdminSecurityResetRequest struct {
	// Factors 取值：totp / recovery_codes / passkeys / oauth_bindings
	Factors        []string `json:"factors" binding:"required,min=1,dive,oneof=totp recovery_codes passkeys oauth_bindings"`
	Reason         string   `json:"reason" binding:"max=200"`
	RevokeSessions bool     `json:"revokeSessions"`
	Notify         *bool    `json:"notify"`
	Force          bool     `json:"force"`
}
