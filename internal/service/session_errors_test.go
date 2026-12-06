package service

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	authdomain "aegis/internal/domain/auth"
	apperrors "aegis/pkg/errors"
)

// 访问令牌校验失败的对外翻译：可换令牌的一律 40100，被收回的原样透出，基础设施故障不算登录失效。
func TestAccessTokenFailure(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantCode   int
		wantStatus int
		wantPublic bool
	}{
		{"令牌无法识别", sessionInvalidError(), ErrCodeSignInRequired, http.StatusUnauthorized, false},
		{"登录已过期", sessionExpiredError(), ErrCodeSignInRequired, http.StatusUnauthorized, false},
		{"登录链已吊销", sessionRevokedError(), ErrCodeSignInRequired, http.StatusUnauthorized, false},
		{"被挤下线", deviceLimitSignedOutError(), errCodeDeviceLimitKicked, http.StatusUnauthorized, false},
		{"在设备管理中被移除", deviceRemovedError(), errCodeDeviceRemoved, http.StatusUnauthorized, false},
		{"应用被冻结", apperrors.New(40371, http.StatusForbidden, "应用已暂停服务"), 40371, http.StatusForbidden, false},
		{"会话存储连不上", errors.New("dial tcp 10.0.0.5:6379: connection refused"), ErrCodeSessionServiceUnavailable, http.StatusServiceUnavailable, true},
	}
	for _, tc := range cases {
		got := AccessTokenFailure(tc.err)
		if got.Code != tc.wantCode || got.HTTPStatus != tc.wantStatus || got.Public != tc.wantPublic {
			t.Fatalf("%s：期望 %d/%d/public=%v，实际 %d/%d/public=%v", tc.name, tc.wantCode, tc.wantStatus, tc.wantPublic,
				got.Code, got.HTTPStatus, got.Public)
		}
		if strings.Contains(got.Message, "dial tcp") {
			t.Fatalf("%s：对外文案不应包含内部错误原文：%q", tc.name, got.Message)
		}
	}
	if got := AccessTokenFailure(sessionExpiredError()); got.Message != MsgSessionEnded {
		t.Fatalf("可换令牌的失败统一说「%s」，实际 %q", MsgSessionEnded, got.Message)
	}
}

// 会话流程的对外文案不出现技术名词。
func TestSessionMessagesAreFormal(t *testing.T) {
	banned := []string{"Token", "token", "令牌", "会话", "Passkey", "OAuth", "nonce", "Nonce", "deviceId", "appKey", "AppKey", "JWT", "refresh"}
	messages := []string{
		MsgSignInRequired, MsgSessionEnded, MsgSessionExpired, MsgSessionAccountUnavailable, MsgCredentialsInvalid,
		MsgCurrentPasswordIncorrect, MsgSessionServiceUnavailable, MsgDeviceLimitSignedOut, MsgDeviceRemoved,
		MsgSecureServiceUnavailable, MsgDeviceUnrecognized, MsgRequestRejected, MsgClockSkewed, MsgRequestDuplicate,
		msgSecondFactorExpired, msgPasskeyUnknown, msgPasskeyLoginFailed, msgOAuthProviderUnsupported,
		msgOAuthProviderUnavailable, msgOAuthAuthorizationExpired, msgOAuthAuthorizationIncomplete, msgOAuthServiceUnavailable,
	}
	for _, message := range messages {
		for _, word := range banned {
			if strings.Contains(message, word) {
				t.Fatalf("对外文案 %q 含技术名词 %q", message, word)
			}
		}
	}
}

// 错误目录里会话与接入层各码的文案同样不含技术名词，且每个码只登记一次。
func TestGatewayCatalogSessionEntriesAreFormal(t *testing.T) {
	banned := []string{"Token", "令牌", "会话", "nonce", "Nonce", "AppKey", "appKey", "载荷", "签名", "密钥", "时间戳", "Passkey", "OAuth"}
	formal := map[int]bool{
		40070: true, 40071: true, 40072: true, 40073: true, 40074: true, 40075: true, 40076: true, 40077: true, 40078: true,
		40079: true, 40084: true, 40100: true, 40101: true, 40102: true, 40103: true, 40104: true, 40105: true, 40106: true,
		40024: true, 40026: true, 40130: true, 40131: true, 40174: true, 40175: true, 40176: true, 40372: true, 40471: true,
		40970: true, 42670: true, 42923: true, 42924: true, 50320: true, 50370: true, 50372: true,
	}
	seen := map[int]int{}
	for _, item := range gatewayErrors {
		if !formal[item.Code] {
			continue
		}
		seen[item.Code]++
		for _, word := range banned {
			if strings.Contains(item.Message, word) {
				t.Fatalf("错误目录 %d 的文案 %q 含技术名词 %q", item.Code, item.Message, word)
			}
		}
	}
	for code := range formal {
		if seen[code] != 1 {
			t.Fatalf("错误目录里 %d 应恰好登记一次，实际 %d 次", code, seen[code])
		}
	}
}

// 接入网关的错误：码与状态码不变，文案换成错误目录里那条正式文案。
func TestPublicGatewayError(t *testing.T) {
	got := PublicGatewayError(apperrors.New(40175, http.StatusUnauthorized, "请求签名校验失败"))
	if got.Code != 40175 || got.HTTPStatus != http.StatusUnauthorized || got.Message != MsgRequestRejected {
		t.Fatalf("签名失败应换成正式文案，实际 %+v", got)
	}
	got = PublicGatewayError(apperrors.New(40071, http.StatusBadRequest, "请求时间戳无效或已过期"))
	if got.Message != MsgClockSkewed {
		t.Fatalf("时钟偏差应提示校准时间，实际 %q", got.Message)
	}
	got = PublicGatewayError(errors.New("redis: connection pool timeout"))
	if got.Code != 50370 || got.HTTPStatus != http.StatusServiceUnavailable || strings.Contains(got.Message, "redis") {
		t.Fatalf("依赖故障应报 50370 与正式文案，实际 %+v", got)
	}
	unknown := apperrors.New(40999, http.StatusBadRequest, "其他业务错误")
	if got = PublicGatewayError(unknown); got != unknown {
		t.Fatalf("目录里没有的码应原样返回，实际 %+v", got)
	}
}

// 刷新令牌重放宽限：从第一次换发算起，窗口内放行，窗口外、未换发过、关闭宽限都不放行。
func TestRefreshReuseWithinGrace(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	used := now.Add(-30 * time.Second)
	session := &authdomain.RefreshSession{UsedAt: &used}
	if !refreshReuseWithinGrace(session, now, time.Minute) {
		t.Fatal("30 秒前换发过、宽限 60 秒：应放行")
	}
	if refreshReuseWithinGrace(session, now, 20*time.Second) {
		t.Fatal("30 秒前换发过、宽限 20 秒：不应放行")
	}
	if refreshReuseWithinGrace(session, now, 0) {
		t.Fatal("宽限为 0 表示关闭：不应放行")
	}
	if refreshReuseWithinGrace(&authdomain.RefreshSession{ReplacedByToken: "next"}, now, time.Minute) {
		t.Fatal("没有换发时间的记录不应放行")
	}
	future := now.Add(time.Minute)
	if refreshReuseWithinGrace(&authdomain.RefreshSession{UsedAt: &future}, now, time.Minute) {
		t.Fatal("换发时间晚于当前（时钟回拨）不应放行")
	}
}
