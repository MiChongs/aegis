package httptransport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestVipLifetimeStatusRequestBinding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		body string
		want string
		ok   bool
	}{
		{name: "字符串号码", body: `{"user":"123456789"}`, want: "123456789", ok: true},
		{name: "数字号码", body: `{"user":123456789}`, want: "123456789", ok: true},
		{name: "数字对外 ID", body: `{"user":9007199254740991}`, want: "9007199254740991", ok: true},
		{name: "邮箱", body: `{"user":"bob@example.com"}`, want: "bob@example.com", ok: true},
		{name: "缺字段", body: `{}`, ok: false},
		{name: "空串", body: `{"user":""}`, ok: false},
		{name: "布尔值", body: `{"user":true}`, ok: false},
		{name: "对象", body: `{"user":{"id":1}}`, ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/api/apps/demo/vip/lifetime", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			var req VipLifetimeStatusRequest
			err := bind(c, &req)
			if (err == nil) != tc.ok {
				t.Fatalf("bind 错误 = %v，期望成功 = %v", err, tc.ok)
			}
			if tc.ok && string(req.User) != tc.want {
				t.Fatalf("user = %q，期望 %q", req.User, tc.want)
			}
		})
	}
}

func TestVipLifetimeStatusResponseShape(t *testing.T) {
	raw, err := json.Marshal(VipLifetimeStatusResponse{Status: true, QueryCount: 3})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"status":true,"queryCount":3}` {
		t.Fatalf("应答体 = %s", raw)
	}
}
