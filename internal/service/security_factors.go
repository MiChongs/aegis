package service

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	authdomain "aegis/internal/domain/auth"
	notificationdomain "aegis/internal/domain/notification"
	oauthdomain "aegis/internal/domain/oauth"
	securitydomain "aegis/internal/domain/security"
	apperrors "aegis/pkg/errors"
	riskevents "aegis/services/risk/events"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"go.uber.org/zap"
)

// 安全要素的查看、解除与重置。
//
// 用户自助与管理端走同一组底层操作，区别只在于「谁来证明」：
//   - 用户自助：账号开启了两步验证时，改动任何安全要素都要带动态码或恢复码
//     （与关闭两步验证、重置恢复码的既有要求一致）；没开启时登录会话即为凭据。
//   - 管理端：权限点 app:user:security 放行，审计目录登记，操作后给用户发站内信。

// securityOAuthBindings 第三方登录绑定的读写出口（AppOAuthService 实现）。
type securityOAuthBindings interface {
	ListUserBindings(ctx context.Context, appID, userID int64) ([]oauthdomain.Binding, error)
	Unbind(ctx context.Context, appID, userID int64, provider string, force bool) error
}

// SetOAuthBindings 接上第三方登录绑定，管理端概览与解绑经由它完成。
func (s *SecurityService) SetOAuthBindings(bindings securityOAuthBindings) {
	s.oauthBindings = bindings
}

// FactorOverview 某个用户的全部安全要素。
func (s *SecurityService) FactorOverview(ctx context.Context, appID, userID int64) (*securitydomain.FactorOverview, error) {
	user, _, err := s.loadUserProfile(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	securityState, err := s.pg.GetUserSecurityStateByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	totpRecord, err := s.pg.GetUserTOTPSecret(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	recoveryItems, err := s.pg.ListUserRecoveryCodes(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	passkeyItems, err := s.pg.ListUserPasskeys(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	bindings := []oauthdomain.Binding{}
	if s.oauthBindings != nil {
		items, err := s.oauthBindings.ListUserBindings(ctx, appID, userID)
		if err != nil {
			return nil, err
		}
		if items != nil {
			bindings = items
		}
	}

	twoFactor := securitydomain.TOTPStatus{Issuer: s.currentConfig().TOTP.Issuer}
	if totpRecord != nil {
		twoFactor = securitydomain.TOTPStatus{
			Enabled: totpRecord.Enabled, Method: "totp", Issuer: totpRecord.Issuer, AccountName: totpRecord.AccountName,
			EnabledAt: totpRecord.EnabledAt, LastVerifiedAt: totpRecord.LastVerifiedAt,
		}
	}
	return &securitydomain.FactorOverview{
		UserID:            userID,
		HasPassword:       user.PasswordHash != "",
		PasswordChangedAt: securityTimeValue(securityState, "password_changed_at"),
		TwoFactor:         twoFactor,
		RecoveryCodes:     s.buildRecoverySummary(recoveryItems),
		Passkeys:          s.buildPasskeySummary(passkeyItems),
		OAuthBindings:     bindings,
		Modules:           s.Modules(),
	}, nil
}

// verifyFactorChange 用户自助改动安全要素前的身份再验证：开启了两步验证就必须带动态码或恢复码。
func (s *SecurityService) verifyFactorChange(ctx context.Context, appID, userID int64, proof securitydomain.FactorProof) error {
	record, err := s.pg.GetUserTOTPSecret(ctx, appID, userID)
	if err != nil {
		return err
	}
	if record == nil || !record.Enabled {
		return nil
	}
	return s.verifyUserSecondFactor(ctx, appID, userID, proof.Code, proof.RecoveryCode)
}

// RemovePasskeyVerified 用户删除自己的一个 Passkey，按账号的安全等级先做身份再验证。
func (s *SecurityService) RemovePasskeyVerified(ctx context.Context, session *authdomain.Session, credentialID string, proof securitydomain.FactorProof) error {
	if err := s.ensureModuleReady(securitydomain.ModulePasskey); err != nil {
		return err
	}
	if err := s.verifyFactorChange(ctx, session.AppID, session.UserID, proof); err != nil {
		return err
	}
	return s.RemovePasskey(ctx, session, credentialID)
}

// UnbindOAuthVerified 用户解绑自己的一个第三方登录，按账号的安全等级先做身份再验证。
// 解绑最后一个登录方式的保护由 AppOAuthService.Unbind 负责。
func (s *SecurityService) UnbindOAuthVerified(ctx context.Context, session *authdomain.Session, provider string, proof securitydomain.FactorProof) error {
	if s.oauthBindings == nil {
		return OAuthServiceUnavailableError()
	}
	if err := s.verifyFactorChange(ctx, session.AppID, session.UserID, proof); err != nil {
		return err
	}
	if err := s.oauthBindings.Unbind(ctx, session.AppID, session.UserID, provider, false); err != nil {
		return err
	}
	s.invalidateSecurityCaches(ctx, session.AppID, session.UserID)
	return nil
}

// BeginTOTPReset 重新绑定两步验证：先用当前的动态码或恢复码证明身份，再发起一次替换用的绑定。
// 用户用新密钥完成 /me/2fa/totp/enable 后旧密钥失效、恢复码重新签发；放弃则旧密钥照常可用。
func (s *SecurityService) BeginTOTPReset(ctx context.Context, session *authdomain.Session, proof securitydomain.FactorProof) (*securitydomain.TOTPEnrollment, error) {
	if err := s.ensureModuleReady(securitydomain.ModuleTOTP); err != nil {
		return nil, err
	}
	if s.sessions == nil {
		return nil, secureServiceUnavailableError()
	}
	existing, err := s.pg.GetUserTOTPSecret(ctx, session.AppID, session.UserID)
	if err != nil {
		return nil, err
	}
	if existing == nil || !existing.Enabled {
		return nil, apperrors.New(40051, http.StatusBadRequest, msgSecondFactorDisabled)
	}
	if err := s.verifyUserSecondFactor(ctx, session.AppID, session.UserID, proof.Code, proof.RecoveryCode); err != nil {
		return nil, err
	}
	user, profile, err := s.loadUserProfile(ctx, session.AppID, session.UserID)
	if err != nil {
		return nil, err
	}
	return s.startTOTPEnrollment(ctx, session, s.resolveTOTPAccountName(user, profile), true)
}

// startTOTPEnrollment 生成一枚新密钥并暂存绑定状态。replace 为真时完成绑定会替换现有密钥。
func (s *SecurityService) startTOTPEnrollment(ctx context.Context, session *authdomain.Session, accountName string, replace bool) (*securitydomain.TOTPEnrollment, error) {
	cfg := s.currentConfig()
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      cfg.TOTP.Issuer,
		AccountName: accountName,
		Period:      30,
		Digits:      digitsFromInt(cfg.TOTP.Digits),
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return nil, err
	}
	enrollmentID := newChallengeID("totp")
	expiresAt := time.Now().UTC().Add(cfg.TOTP.EnrollmentTTL)
	state := securitydomain.TOTPEnrollmentState{
		EnrollmentID: enrollmentID,
		AppID:        session.AppID,
		UserID:       session.UserID,
		Secret:       key.Secret(),
		Issuer:       cfg.TOTP.Issuer,
		AccountName:  accountName,
		ExpiresAt:    expiresAt,
		Replace:      replace,
	}
	if err := s.sessions.SetTOTPEnrollmentState(ctx, state, time.Until(expiresAt)); err != nil {
		return nil, err
	}
	return &securitydomain.TOTPEnrollment{
		EnrollmentID:    enrollmentID,
		Secret:          key.Secret(),
		SecretMasked:    maskSecret(key.Secret()),
		ProvisioningURI: key.URL(),
		Issuer:          cfg.TOTP.Issuer,
		AccountName:     accountName,
		ExpiresAt:       expiresAt,
		Replace:         replace,
	}, nil
}

// AdminRevokeFactors 管理端解除或重置用户的安全要素（例如用户丢失设备时解除两步验证、删除 Passkey）。
//
// 先校验全部条件再动数据：解除全部第三方登录会让没有密码的账号登不进来，这种情况不带 Force 时
// 在改动任何一项之前拒绝，避免做到一半失败。会话吊销由调用方在本方法成功后决定是否执行。
func (s *SecurityService) AdminRevokeFactors(ctx context.Context, input securitydomain.AdminFactorInput) (*securitydomain.AdminFactorResult, error) {
	factors, err := normalizeAdminFactors(input.Factors)
	if err != nil {
		return nil, err
	}
	user, _, err := s.loadUserProfile(ctx, input.AppID, input.UserID)
	if err != nil {
		return nil, err
	}
	provider := strings.TrimSpace(input.Provider)
	if slices.Contains(factors, securitydomain.FactorOAuthBindings) {
		if s.oauthBindings == nil {
			return nil, OAuthServiceUnavailableError()
		}
		if !input.Force && user.PasswordHash == "" {
			bindings, err := s.oauthBindings.ListUserBindings(ctx, input.AppID, input.UserID)
			if err != nil {
				return nil, err
			}
			if provider == "" || len(bindings) <= 1 {
				return nil, apperrors.New(40094, http.StatusBadRequest,
					"该账号没有设置密码，解除后将无法用第三方登录进入账号；确需解除请选择强制解除")
			}
		}
	}

	result := &securitydomain.AdminFactorResult{OAuthUnbound: []string{}}
	for _, factor := range factors {
		switch factor {
		case securitydomain.FactorTOTP:
			record, err := s.pg.GetUserTOTPSecret(ctx, input.AppID, input.UserID)
			if err != nil {
				return nil, err
			}
			if record == nil || !record.Enabled {
				if len(factors) == 1 {
					return nil, apperrors.New(40051, http.StatusBadRequest, msgSecondFactorDisabled)
				}
				continue
			}
			if err := s.pg.DeleteUserTOTPSecret(ctx, input.AppID, input.UserID); err != nil {
				return nil, err
			}
			result.TOTPDisabled = true
			// 两步验证关掉后恢复码没有用处，与用户自助关闭一致地一并作废
			revoked, err := s.pg.RevokeUserRecoveryCodes(ctx, input.AppID, input.UserID)
			if err != nil {
				return nil, err
			}
			result.RecoveryCodesRevoked += int(revoked)
		case securitydomain.FactorRecoveryCodes:
			revoked, err := s.pg.RevokeUserRecoveryCodes(ctx, input.AppID, input.UserID)
			if err != nil {
				return nil, err
			}
			result.RecoveryCodesRevoked += int(revoked)
		case securitydomain.FactorPasskeys:
			removed, err := s.adminRemovePasskeys(ctx, input, user.Account)
			if err != nil {
				return nil, err
			}
			result.PasskeysRemoved += removed
		case securitydomain.FactorOAuthBindings:
			unbound, err := s.adminUnbindOAuth(ctx, input.AppID, input.UserID, provider, input.Force)
			if err != nil {
				return nil, err
			}
			result.OAuthUnbound = append(result.OAuthUnbound, unbound...)
		}
	}

	s.invalidateSecurityCaches(ctx, input.AppID, input.UserID)
	if input.Notify && result.Changed() {
		result.Notified = s.notifyAdminFactorChange(ctx, input, *result)
	}
	return result, nil
}

func (s *SecurityService) adminRemovePasskeys(ctx context.Context, input securitydomain.AdminFactorInput, account string) (int, error) {
	if input.PasskeyID > 0 {
		record, err := s.pg.DeleteUserPasskeyByID(ctx, input.AppID, input.UserID, input.PasskeyID)
		if err != nil {
			return 0, err
		}
		if record == nil {
			return 0, apperrors.New(40421, http.StatusNotFound, msgPasskeyNotFound)
		}
		s.riskReport(ctx, riskevents.Event{Type: riskevents.TypePasskeyRemove, AppID: input.AppID, UserID: input.UserID, Account: account,
			Props: map[string]any{riskevents.PropPasskeyKey: riskevents.Digest(hex.EncodeToString(record.CredentialID)), "byAdmin": true}})
		return 1, nil
	}
	removed, err := s.pg.DeleteAllUserPasskeys(ctx, input.AppID, input.UserID)
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		s.riskReport(ctx, riskevents.Event{Type: riskevents.TypePasskeyRemove, AppID: input.AppID, UserID: input.UserID, Account: account,
			Props: map[string]any{"byAdmin": true, "count": removed}})
	}
	return int(removed), nil
}

func (s *SecurityService) adminUnbindOAuth(ctx context.Context, appID, userID int64, provider string, force bool) ([]string, error) {
	bindings, err := s.oauthBindings.ListUserBindings(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	if provider != "" {
		if err := s.oauthBindings.Unbind(ctx, appID, userID, provider, force); err != nil {
			return nil, err
		}
		label := provider
		for _, binding := range bindings {
			if strings.EqualFold(binding.Provider, provider) {
				label = bindingLabel(binding)
				break
			}
		}
		return []string{label}, nil
	}
	unbound := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		// 逐个解绑时由前置检查保证账号仍有登录方式，这里一律按强制处理，免得最后一个被拦下
		if err := s.oauthBindings.Unbind(ctx, appID, userID, binding.Provider, true); err != nil {
			return nil, err
		}
		unbound = append(unbound, bindingLabel(binding))
	}
	return unbound, nil
}

func bindingLabel(binding oauthdomain.Binding) string {
	if name := strings.TrimSpace(binding.DisplayName); name != "" {
		return name
	}
	return binding.Provider
}

// normalizeAdminFactors 去重、校验并按 ResettableFactors 的顺序排列。
func normalizeAdminFactors(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请选择要解除的安全要素")
	}
	picked := map[string]bool{}
	for _, item := range raw {
		key := strings.ToLower(strings.TrimSpace(item))
		if !slices.Contains(securitydomain.ResettableFactors, key) {
			return nil, apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("不支持的安全要素：%s", item))
		}
		picked[key] = true
	}
	ordered := make([]string, 0, len(picked))
	for _, key := range securitydomain.ResettableFactors {
		if picked[key] {
			ordered = append(ordered, key)
		}
	}
	return ordered, nil
}

// adminFactorChangeLines 把一次解除的结果写成给用户看的条目。
func adminFactorChangeLines(result securitydomain.AdminFactorResult) []string {
	lines := make([]string, 0, 4)
	if result.TOTPDisabled {
		lines = append(lines, "关闭了两步验证")
	}
	if result.RecoveryCodesRevoked > 0 {
		lines = append(lines, "作废了恢复码")
	}
	if result.PasskeysRemoved > 0 {
		lines = append(lines, fmt.Sprintf("删除了 %d 个 Passkey", result.PasskeysRemoved))
	}
	if len(result.OAuthUnbound) > 0 {
		lines = append(lines, "解绑了第三方登录（"+strings.Join(result.OAuthUnbound, "、")+"）")
	}
	return lines
}

func (s *SecurityService) notifyAdminFactorChange(ctx context.Context, input securitydomain.AdminFactorInput, result securitydomain.AdminFactorResult) bool {
	if s.notifications == nil {
		return false
	}
	content := "管理员为你的账号" + strings.Join(adminFactorChangeLines(result), "，") + "。"
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		content += "原因：" + reason + "。"
	}
	content += "如果这不是你申请的，请尽快修改密码并联系客服。"
	if _, err := s.notifications.Deliver(ctx, notificationdomain.DeliverInput{
		AppID: input.AppID, UserID: input.UserID, Type: "security", Title: "账号安全设置已被管理员调整", Content: content, Level: "warning",
		Metadata: map[string]any{"module": "security", "byAdmin": true},
		Action:   notificationdomain.RouteAction(notificationdomain.RouteSecurity, "查看账号安全"),
	}); err != nil {
		s.log.Warn("create admin security notification failed", zap.Int64("appid", input.AppID), zap.Int64("userId", input.UserID), zap.Error(err))
		return false
	}
	return true
}
