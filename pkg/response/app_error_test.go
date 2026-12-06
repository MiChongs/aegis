package response

import (
	"net/http"
	"testing"

	apperrors "aegis/pkg/errors"
)

// 标了 Public 的正式文案在 429 / 503 上原样保留：登录锁定的剩余时长、短信服务暂不可用这类提示不能被改写成通用文案。
func TestAppErrorKeepsPublicMessageOnRateLimitAndUnavailable(t *testing.T) {
	cases := []*apperrors.AppError{
		apperrors.NewPublic(42923, http.StatusTooManyRequests, "登录失败次数过多，该账号已被临时锁定，请 15 分钟后重试"),
		apperrors.NewPublic(50320, http.StatusServiceUnavailable, "登录服务暂时不可用，请稍后再试"),
	}
	for _, ae := range cases {
		c, w := ctxWith(http.MethodPost, "/api/v1/apps/demo/auth/login", "application/json")
		AppError(c, ae)
		if w.Code != ae.HTTPStatus {
			t.Fatalf("状态码应为 %d，实际 %d", ae.HTTPStatus, w.Code)
		}
		env := decode(t, w.Body.String())
		if env.Code != ae.Code || env.Message != ae.Message {
			t.Fatalf("正式文案应原样返回，期望 %d %q，实际 %d %q", ae.Code, ae.Message, env.Code, env.Message)
		}
	}
}

// 没标 Public 的 429 / 5xx 照旧按状态码改写，内部错误原文不出现在响应里。
func TestAppErrorSanitizesNonPublicServerMessages(t *testing.T) {
	c, w := ctxWith(http.MethodGet, "/api/v1/apps/demo/me", "application/json")
	AppError(c, apperrors.New(50000, http.StatusInternalServerError, "dial tcp 10.0.0.5:6379: connection refused"))
	if env := decode(t, w.Body.String()); env.Message != "服务暂时不可用" {
		t.Fatalf("5xx 应改写成通用文案，实际 %q", env.Message)
	}

	c, w = ctxWith(http.MethodPost, "/api/v1/apps/demo/auth/sms/code", "application/json")
	AppError(c, apperrors.New(42974, http.StatusTooManyRequests, "Resend 限频或配额已用尽"))
	if env := decode(t, w.Body.String()); env.Message != "请求过于频繁，请稍后再试" {
		t.Fatalf("未标正式文案的 429 应改写成通用文案，实际 %q", env.Message)
	}
}

// 4xx 的业务文案与 data 原样返回，与 ErrorData 一致。
func TestAppErrorKeepsBusinessMessageAndData(t *testing.T) {
	c, w := ctxWith(http.MethodPost, "/api/v1/apps/demo/auth/login", "application/json")
	AppError(c, apperrors.New(40301, http.StatusForbidden, "您的账号已被封禁。").WithData(map[string]any{"suspension": map[string]any{"reason": "spam"}}))
	env := decode(t, w.Body.String())
	if env.Code != 40301 || env.Message != "您的账号已被封禁。" || env.Data == nil {
		t.Fatalf("业务错误应原样返回码、文案与 data，实际 %+v", env)
	}
}
