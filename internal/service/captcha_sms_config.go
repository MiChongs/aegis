package service

import (
	captchadomain "aegis/internal/domain/captcha"
	apperrors "aegis/pkg/errors"
	"net/http"
	"strings"
)

func BuildSMSProviderConfig(appID int64, purpose captchadomain.Purpose, smsCfg captchadomain.CaptchaSMSConfig) (*captchadomain.SMSProviderConfig, error) {
	provider := captchadomain.SMSProviderType(strings.ToLower(strings.TrimSpace(smsCfg.Provider)))
	if provider == "" {
		return nil, smsNotConfiguredError()
	}

	template := selectSMSTemplateForPurpose(smsCfg.Templates, purpose)
	signName := strings.TrimSpace(smsCfg.SignName)
	templateID := strings.TrimSpace(smsCfg.TemplateID)
	codeParamKey := strings.TrimSpace(smsCfg.CodeParamKey)

	if template != nil {
		if value := strings.TrimSpace(template.SignName); value != "" {
			signName = value
		}
		if value := strings.TrimSpace(template.TemplateID); value != "" {
			templateID = value
		}
		if value := strings.TrimSpace(template.CodeParamKey); value != "" {
			codeParamKey = value
		}
	}

	// 签名或模板没配：应用的短信配置不完整，对用户来说就是短信验证还不能用
	if signName == "" || templateID == "" {
		return nil, smsNotConfiguredError()
	}
	if codeParamKey == "" {
		codeParamKey = "code"
	}
	if provider == captchadomain.SMSProviderTencent && strings.TrimSpace(smsCfg.SDKAppID) == "" {
		return nil, smsNotConfiguredError()
	}

	return &captchadomain.SMSProviderConfig{
		AppID:        appID,
		Provider:     provider,
		Enabled:      true,
		IsDefault:    true,
		AccessKey:    strings.TrimSpace(smsCfg.AccessKey),
		SecretKey:    strings.TrimSpace(smsCfg.SecretKey),
		Region:       strings.TrimSpace(smsCfg.Region),
		SignName:     signName,
		TemplateID:   templateID,
		CodeParamKey: codeParamKey,
		SDKAppID:     strings.TrimSpace(smsCfg.SDKAppID),
	}, nil
}

// smsNotConfiguredError 应用的短信配置缺服务商、签名、模板或腾讯云 SDKAppID。
// 缺哪一项由控制台的配置校验告诉管理员；终端用户只需知道短信验证暂不能用。
func smsNotConfiguredError() error {
	return apperrors.New(40461, http.StatusNotFound, "短信验证暂未开放")
}

func selectSMSTemplateForPurpose(templates []captchadomain.CaptchaSMSTemplateConfig, purpose captchadomain.Purpose) *captchadomain.CaptchaSMSTemplateConfig {
	target := normalizeSMSPurpose(string(purpose))
	if target == "" {
		return nil
	}
	for i := range templates {
		item := &templates[i]
		if !item.Enabled {
			continue
		}
		if normalizeSMSPurpose(item.Purpose) == target {
			return item
		}
	}
	return nil
}

func normalizeSMSPurpose(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.ReplaceAll(value, "-", "_")
	return value
}
