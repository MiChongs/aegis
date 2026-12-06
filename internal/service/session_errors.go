package service

import (
	"errors"
	"net/http"

	apperrors "aegis/pkg/errors"
)

// 会话流程（登录、刷新令牌、访问令牌校验、退出）的错误码与对外文案，规则见 docs/session-errors.md。
//
// 码是对外协议：客户端 SDK 按码决定「刷新令牌后重试」「回到登录页」还是「原样提示」，已发布的码不改号、不复用。
// 文案写给终端用户，不出现令牌、会话、设备码这类技术名词；接入方需要的细节写在 /config 错误目录的 hint 里。
const (
	// ErrCodeSignInRequired 未登录，或访问令牌失效、过期：客户端用刷新令牌换一次新令牌再重发。
	ErrCodeSignInRequired = 40100
	// ErrCodeCredentialsInvalid 账号或密码错误。
	ErrCodeCredentialsInvalid = 40101
	// ErrCodeSessionInvalid 登录凭据无法识别：格式错误、被篡改、签发密钥已停用，或请求里没有带刷新令牌。
	ErrCodeSessionInvalid = 40102
	// ErrCodeSessionAccountUnavailable 登录凭据对应的账号已不存在。
	ErrCodeSessionAccountUnavailable = 40103
	// ErrCodeSessionRevoked 登录已被收回：刷新令牌已换发过（超出宽限期的重复使用）、整条登录链被吊销，或换了设备。
	ErrCodeSessionRevoked = 40104
	// ErrCodeSessionExpired 登录已过期：服务端已没有这份登录记录。
	ErrCodeSessionExpired = 40105
	// ErrCodeCurrentPasswordIncorrect 修改密码、验证身份时输入的当前密码不正确。
	ErrCodeCurrentPasswordIncorrect = 40106
	// ErrCodeSessionServiceUnavailable 登录服务暂时不可用（会话存储、签发密钥等基础设施故障）；稍后重试，不要回登录页。
	ErrCodeSessionServiceUnavailable = 50320
	// ErrCodeLoginAccountLocked 该账号连续登录失败，被临时锁定；message 带剩余时长。
	ErrCodeLoginAccountLocked = 42923
	// ErrCodeLoginNetworkLocked 当前网络（IP / 设备）登录失败过多，被临时限制；message 带剩余时长。
	ErrCodeLoginNetworkLocked = 42924
)

// 会话流程的对外文案。
const (
	MsgSignInRequired            = "请先登录"
	MsgSessionEnded              = "登录状态已失效，请重新登录"
	MsgSessionExpired            = "登录状态已过期，请重新登录"
	MsgSessionAccountUnavailable = "账号已不可用，请重新登录"
	MsgCredentialsInvalid        = "账号或密码错误"
	MsgCurrentPasswordIncorrect  = "当前密码不正确"
	MsgSessionServiceUnavailable = "登录服务暂时不可用，请稍后再试"
	MsgDeviceLimitSignedOut      = "账号已在其他设备登录，当前设备已退出登录"
	MsgDeviceRemoved             = "当前设备已在设备管理中被移除，请重新登录"
	MsgSecureServiceUnavailable  = "安全验证服务暂时不可用，请稍后再试"
	// MsgDeviceUnrecognized 应用开启了登录设备检查而请求没带设备信息（或只带了全零等占位值）：通常是客户端版本过旧。
	MsgDeviceUnrecognized = "未能识别当前设备，请更新应用后重试"
)

// 两步验证与通行密钥的对外文案。
const (
	msgSecondFactorExpired     = "验证已超时，请重新登录"
	msgSecondFactorEnabled     = "两步验证已开启"
	msgSecondFactorDisabled    = "两步验证未开启"
	msgSecondFactorSetupExpire = "两步验证设置已失效，请重新设置"
	msgSecondFactorCodeMissing = "请输入两步验证码"
	msgSecondFactorNoMethod    = "请输入两步验证码或恢复码"
	msgSecondFactorCodeInvalid = "验证码不正确"
	msgRecoveryCodeInvalid     = "恢复码不正确"
	msgPasskeySetupExpired     = "通行密钥添加已超时，请重新操作"
	msgPasskeyResultMissing    = "未收到通行密钥的验证结果，请重试"
	msgPasskeySetupFailed      = "通行密钥添加未成功，请重试"
	msgPasskeyNotFound         = "通行密钥不存在"
	msgPasskeyLoginExpired     = "通行密钥验证已超时，请重试"
	msgPasskeyLoginFailed      = "通行密钥验证未通过"
	msgPasskeyUnknown          = "此通行密钥未关联本应用的账号，请改用其他方式登录"
	msgPasskeyAppDisabled      = "当前应用未开放通行密钥"
	msgPasskeySettingsChanged  = "通行密钥设置已更新，请重新操作"
)

// 第三方账号登录的对外文案。
const (
	msgOAuthProviderUnsupported     = "暂不支持该第三方账号登录"
	msgOAuthProviderUnavailable     = "该第三方账号登录暂未开放"
	msgOAuthAuthorizationExpired    = "第三方授权已过期，请重新授权"
	msgOAuthAuthorizationIncomplete = "第三方授权未完成，请重新授权"
	msgOAuthServiceUnavailable      = "第三方账号服务暂时不可用，请稍后重试"
)

// SignInRequiredError 请求没有带登录凭据。
func SignInRequiredError() *apperrors.AppError {
	return apperrors.New(ErrCodeSignInRequired, http.StatusUnauthorized, MsgSignInRequired)
}

// SessionServiceUnavailableError 登录服务的基础设施故障。文案标为正式文案，响应层不会把它改写成「服务维护中」。
func SessionServiceUnavailableError() *apperrors.AppError {
	return apperrors.NewPublic(ErrCodeSessionServiceUnavailable, http.StatusServiceUnavailable, MsgSessionServiceUnavailable)
}

// secureServiceUnavailableError 二次验证、通行密钥、扫码登录等依赖的安全存储暂时不可用。
func secureServiceUnavailableError() *apperrors.AppError {
	return apperrors.NewPublic(ErrCodeSessionServiceUnavailable, http.StatusServiceUnavailable, MsgSecureServiceUnavailable)
}

// SecureServiceUnavailableError 供传输层使用的 secureServiceUnavailableError。
func SecureServiceUnavailableError() *apperrors.AppError {
	return secureServiceUnavailableError()
}

// OAuthServiceUnavailableError 第三方账号服务（渠道目录、绑定）暂时不可用。
func OAuthServiceUnavailableError() *apperrors.AppError {
	return apperrors.NewPublic(50390, http.StatusServiceUnavailable, msgOAuthServiceUnavailable)
}

func credentialsInvalidError() *apperrors.AppError {
	return apperrors.New(ErrCodeCredentialsInvalid, http.StatusUnauthorized, MsgCredentialsInvalid)
}

func currentPasswordIncorrectError() *apperrors.AppError {
	return apperrors.New(ErrCodeCurrentPasswordIncorrect, http.StatusUnauthorized, MsgCurrentPasswordIncorrect)
}

func sessionInvalidError() *apperrors.AppError {
	return apperrors.New(ErrCodeSessionInvalid, http.StatusUnauthorized, MsgSessionEnded)
}

// SessionCredentialMissingError 刷新请求里没有带刷新令牌。
func SessionCredentialMissingError() *apperrors.AppError {
	return sessionInvalidError()
}

func sessionAccountUnavailableError() *apperrors.AppError {
	return apperrors.New(ErrCodeSessionAccountUnavailable, http.StatusUnauthorized, MsgSessionAccountUnavailable)
}

func sessionRevokedError() *apperrors.AppError {
	return apperrors.New(ErrCodeSessionRevoked, http.StatusUnauthorized, MsgSessionEnded)
}

func sessionExpiredError() *apperrors.AppError {
	return apperrors.New(ErrCodeSessionExpired, http.StatusUnauthorized, MsgSessionExpired)
}

func deviceLimitSignedOutError() *apperrors.AppError {
	return apperrors.New(errCodeDeviceLimitKicked, http.StatusUnauthorized, MsgDeviceLimitSignedOut)
}

func deviceRemovedError() *apperrors.AppError {
	return apperrors.New(errCodeDeviceRemoved, http.StatusUnauthorized, MsgDeviceRemoved)
}

// AccessTokenFailure 把访问令牌校验（ValidateAccessToken）的失败翻译成对外响应。
//
//   - 401 一律报 40100，客户端据此换一次令牌；只有「被挤下线」（40130）与「在设备管理中被移除」（40131）原样透出：
//     这两种情况刷新令牌也一并失效了，客户端要据此提示用户并回到登录页（docs/device-limit.md）。
//   - 其余业务错误（应用被冻结等）原样透出，换令牌解决不了。
//   - 不是业务错误的（会话存储连不上等）报 50320，客户端稍后重试，不会因此退出登录。
func AccessTokenFailure(err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) {
		return SessionServiceUnavailableError()
	}
	if appErr.HTTPStatus != http.StatusUnauthorized {
		return appErr
	}
	switch appErr.Code {
	case errCodeDeviceLimitKicked, errCodeDeviceRemoved:
		return appErr
	}
	return apperrors.New(ErrCodeSignInRequired, http.StatusUnauthorized, MsgSessionEnded)
}
