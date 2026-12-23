package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequestApps(t *testing.T) {
	gin.SetMode(gin.TestMode)
	f := &Firewall{}
	f.SetAppKeyResolver(func(_ context.Context, key string) int64 {
		if key == "music" {
			return 7
		}
		return 0
	})
	cases := []struct {
		name, method, target, contentType, body string
		header                                  map[string]string
		want                                    []int64
	}{
		{name: "接入协议按路径", method: "GET", target: "/api/v1/apps/music/config", want: []int64{7}},
		{name: "接入协议不认请求头里的别的应用", method: "GET", target: "/api/v1/apps/music/config?appid=9", header: map[string]string{appEncryptionHeaderAppID: "9"}, want: []int64{7}},
		{name: "不存在的 appKey", method: "GET", target: "/api/v1/apps/none/config"},
		{name: "管理端不算", method: "GET", target: "/api/admin/apps/music?appid=7"},
		{name: "查询串与请求头全部列出", method: "GET", target: "/api/user/info?appid=9", header: map[string]string{appEncryptionHeaderAppID: "7"}, want: []int64{7, 9}},
		{name: "JSON 请求体", method: "POST", target: "/api/auth/login", contentType: "application/json", body: `{"appid":7,"account":"a"}`, want: []int64{7}},
		{name: "表单请求体与查询串不一致时两个都列", method: "POST", target: "/api/auth/login?appid=7", contentType: "application/x-www-form-urlencoded", body: "appid=9", want: []int64{7, 9}},
		{name: "查询串里的应用不是数字", method: "GET", target: "/api/user/info?appid=x", header: map[string]string{appEncryptionHeaderAppID: "7"}},
		{name: "读不懂的请求体按认不出处理", method: "POST", target: "/api/upload?appid=7", contentType: "application/octet-stream", body: "xx"},
		{name: "加密请求体按认不出处理", method: "POST", target: "/api/auth/login?appid=7", contentType: "application/json", body: `{"appid":7}`, header: map[string]string{appEncryptionHeaderEnabled: "1"}},
		{name: "认不出应用", method: "GET", target: "/api/user/info"},
	}
	for _, tc := range cases {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		var body io.Reader = http.NoBody
		if tc.body != "" {
			body = strings.NewReader(tc.body)
		}
		c.Request = httptest.NewRequest(tc.method, tc.target, body)
		if tc.contentType != "" {
			c.Request.Header.Set("Content-Type", tc.contentType)
		}
		for k, v := range tc.header {
			c.Request.Header.Set(k, v)
		}
		if got := f.requestApps(c); !slices.Equal(got, tc.want) {
			t.Errorf("%s：得到 %v，应为 %v", tc.name, got, tc.want)
		}
		if tc.body != "" {
			if raw, _ := io.ReadAll(c.Request.Body); string(raw) != tc.body {
				t.Errorf("%s：请求体没有放回去，剩 %q", tc.name, raw)
			}
		}
	}
}
