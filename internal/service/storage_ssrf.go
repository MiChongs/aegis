package service

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"aegis/pkg/egress"
)

// storageResponseHeaderTimeout 请求发完后等响应头的上限。
//
// 上传时对方要收完整个文件、写入后端才答复（OpenList 还要再转存到网盘），等几分钟是正常的；
// 普通接口调用的时限由 storageResilienceOptions 按操作给，比这里短得多。
const storageResponseHeaderTimeout = 30 * time.Minute

// sharedStorageTransport 没有自己的 HTTP 客户端的 SDK 共用一个 transport，连接可以复用。
var sharedStorageTransport = sync.OnceValue(newStorageOutboundTransport)

func validateStorageEndpoint(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return fmt.Errorf("存储 Endpoint 无效")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("存储 Endpoint 仅允许 http 或 https")
	}
	if parsed.User != nil {
		return fmt.Errorf("存储 Endpoint 不允许在 URL 中携带凭据")
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil && egress.IsBlockedOutboundIP(ip) {
		return fmt.Errorf("存储 Endpoint 不允许指向本机或私有网络")
	}
	return nil
}

// newStorageOutboundTransport 存储驱动的统一出站 transport。
//
// 它交给出海网关而不是自己拨号，于是境外对象存储（S3 / Azure Blob）能按域名后缀
// 走代理线路；BlockPrivateTargets 保留了原有的 SSRF 防线——**只在直连时生效**，
// 走代理时目标由对端解析，本地校验无从谈起，该场景靠端点白名单约束。
func newStorageOutboundTransport() http.RoundTripper {
	return egress.NewTransport(egress.Profile{
		Name:                  "storage.outbound",
		DialTimeout:           10 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: storageResponseHeaderTimeout,
		BlockPrivateTargets:   true,
	})
}
