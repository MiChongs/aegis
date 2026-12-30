package middleware

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hashicorp/golang-lru/v2/expirable"
)

// AppKeyResolver appKey → 应用 ID；不存在时返回 0。
type AppKeyResolver func(ctx context.Context, appKey string) int64

// requestAppsBodyLimit 认应用时最多读多大的请求体，超过的当成认不出来。
const requestAppsBodyLimit = 256 << 10

// SetAppKeyResolver 注入 appKey 解析（应用级地理访问开关用）。结果缓存 5 分钟，查不到的同样缓存。
func (f *Firewall) SetAppKeyResolver(resolve AppKeyResolver) {
	if f == nil || resolve == nil {
		return
	}
	cache := expirable.NewLRU[string, int64](4096, nil, 5*time.Minute)
	f.appKeys = func(ctx context.Context, key string) int64 {
		if id, ok := cache.Get(key); ok {
			return id
		}
		id := resolve(ctx, key)
		cache.Add(key, id)
		return id
	}
}

// requestApps 这次请求涉及的应用，防火墙在鉴权之前调用，所以这里的来源都还没有验证过。
//
// 用途只有一个：全部涉及的应用都关了地理访问时放过地理规则。为了不让人拿一个已关闭应用的标识去绕过别的应用的规则：
//   - 接入协议 /api/v1/apps/{appKey} 只看路径，处理函数也只认路径；
//   - 其余接口把请求头、令牌、查询串、请求体里出现的应用全部列出来，由调用方要求「全部关闭」；
//   - 请求体读不懂（加密、上传、过大）时返回空，按认不出来处理，规则照常生效。
func (f *Firewall) requestApps(c *gin.Context) []int64 {
	path := c.Request.URL.Path
	if strings.HasPrefix(path, "/api/admin/") {
		return nil // 管理端不属于任何应用的终端用户流量
	}
	if rest, ok := strings.CutPrefix(path, "/api/v1/apps/"); ok {
		key, _, _ := strings.Cut(rest, "/")
		if key == "" || f.appKeys == nil {
			return nil
		}
		if id := f.appKeys(c.Request.Context(), key); id > 0 {
			return []int64{id}
		}
		return nil
	}
	var out []int64
	add := func(raw string) bool {
		if raw = strings.TrimSpace(raw); raw == "" {
			return true
		}
		id, ok := parseOptionalInt64(raw)
		if ok {
			out = append(out, id)
		}
		return ok
	}
	query := c.Request.URL.Query()
	for _, group := range [][]string{c.Request.Header.Values(appEncryptionHeaderAppID), query["appid"], query["appId"]} {
		for _, raw := range group {
			if !add(raw) {
				return nil
			}
		}
	}
	if id, ok := bearerAppID(c.GetHeader("Authorization")); ok {
		out = append(out, id)
	}
	ids, ok := bodyApps(c)
	if !ok {
		return nil
	}
	return append(out, ids...)
}

// bodyApps 请求体里的应用；读不懂时 ok 为 false。读过的内容放回去，后面的处理照常。
func bodyApps(c *gin.Context) ([]int64, bool) {
	if c.Request.Body == nil || c.Request.Body == http.NoBody || c.Request.ContentLength == 0 {
		return nil, true
	}
	if c.Request.ContentLength < 0 || c.Request.ContentLength > requestAppsBodyLimit || isEncryptedRequest(c.Request) {
		return nil, false
	}
	contentType := strings.ToLower(c.ContentType())
	switch {
	case strings.Contains(contentType, "json"):
		ids, err := jsonBodyAppIDs(c)
		return ids, err == nil
	case strings.Contains(contentType, "x-www-form-urlencoded"):
		raw, err := io.ReadAll(c.Request.Body)
		c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		if err != nil {
			return nil, false
		}
		values, err := url.ParseQuery(string(raw))
		if err != nil {
			return nil, false
		}
		var out []int64
		for _, v := range append(values["appid"], values["appId"]...) {
			id, ok := parseOptionalInt64(v)
			if !ok {
				return nil, false
			}
			out = append(out, id)
		}
		return out, true
	}
	return nil, false
}
