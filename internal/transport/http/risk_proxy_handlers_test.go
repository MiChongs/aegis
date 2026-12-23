package httptransport

import (
	"strings"
	"testing"
)

func TestRiskUpstreamPath(t *testing.T) {
	params := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name, template string
		params         map[string]string
		appID          int64
		want           string
		ok             bool
	}{
		{"平台", "/api/admin/system/risk/scenes/:key/publish", map[string]string{"key": "login"}, 0, "/v1/scenes/login/publish", true},
		{"应用写进路径", "/api/admin/apps/:appkey/risk/cases/:id/review", map[string]string{"appkey": "music", "id": "9"}, 7, "/v1/apps/7/cases/9/review", true},
		{"参数里的斜杠转义，出不了这一段", "/api/admin/apps/:appkey/risk/decisions/:id", map[string]string{"id": "../../scenes"}, 7, "/v1/apps/7/decisions/..%2F..%2Fscenes", true},
		{"点点拒绝", "/api/admin/apps/:appkey/risk/decisions/:id", map[string]string{"id": ".."}, 7, "", false},
		{"空参数拒绝", "/api/admin/system/risk/scenes/:key", nil, 0, "", false},
	}
	for _, tc := range cases {
		got, ok := riskUpstreamPath(tc.template, params(tc.params), tc.appID)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s：得到 %q %v，应为 %q %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

// 改场景、规则、模型、特征、行为模式、地理策略与查看系统状态都属于平台，应用作用域里不能有这些接口。
func TestRiskAppRoutesHavePlatformOnlyConfigExcluded(t *testing.T) {
	writable := map[string]bool{
		"POST /lists": true, "POST /lists/remove": true, "POST /lists/check": true,
		"POST /cases/:id/review": true, "POST /dispose": true,
	}
	for _, r := range riskAppRoutes {
		if r.method != "GET" && !writable[r.method+" "+r.path] {
			t.Errorf("应用作用域不该有写接口 %s %s", r.method, r.path)
		}
		for _, prefix := range []string{"/status", "/audit", "/report", "/templates", "/geo/zones", "/geo/rules", "/geo/anomaly", "/geo/draft", "/geo/releases"} {
			if strings.HasPrefix(r.path, prefix) {
				t.Errorf("%s 属于平台", r.path)
			}
		}
	}
}
