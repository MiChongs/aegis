package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"path"
	"strings"
	"time"

	storagedomain "aegis/internal/domain/storage"
	"aegis/pkg/circuitbreaker"
	"aegis/pkg/egress"
	"aegis/pkg/resilience"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/sas"
	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/qiniu/go-sdk/v7/auth/qbox"
	qiniustorage "github.com/qiniu/go-sdk/v7/storage"
	cos "github.com/tencentyun/cos-go-sdk-v5"
	"go.uber.org/zap"
)

// 直链跳转：代理地址被访问时，向提供商要一个真实下载链接，302 过去，流量不经过 Aegis。
//
// 对外交出去的始终是代理地址：它永久有效，IP / Referer 名单照常判定，存储迁移之后也不用改。
// 真实链接都是短时的，过期后再访问一次代理地址就有新的。
//
// 拿不到能用的链接时改由 Aegis 转发内容，下载不会因此失败：提供商不支持、接口报错、
// 链接指向内网（自建对象存储常见）、HTTPS 页面拿到 HTTP 链接（浏览器与安卓会拦）。

const (
	directLinkTTL = time.Hour
	// 剩余有效期不足这个数的链接不再发出，给客户端留出建立连接的时间。
	directLinkMinRemaining = 2 * time.Minute
)

type directLinkOptions struct {
	ClientIP  string
	UserAgent string
	// FileName 非空时要求以附件形式下载并用这个文件名
	FileName string
	TTL      time.Duration
}

// directLinkProvider 能给出真实下载链接的提供商。
type directLinkProvider interface {
	DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error)
}

// directLinkLooksUp 取链接时要请求对方接口的提供商：对方会如实答复对象不存在，结果也值得缓存。
// 其余提供商在本地签名，不知道对象在不在，签之前先查文件索引。
func directLinkLooksUp(provider string) bool {
	switch provider {
	case storagedomain.ProviderOneDrive, storagedomain.ProviderDropbox, storagedomain.ProviderOpenList,
		storagedomain.ProviderYun139, storagedomain.ProviderPan123, storagedomain.ProviderAlipan:
		return true
	default:
		return false
	}
}

func asDirectLinkProvider(provider storageProvider) (directLinkProvider, bool) {
	if wrapped, ok := provider.(*circuitBreakeredStorageProvider); ok {
		if _, ok := wrapped.upstream.(directLinkProvider); !ok {
			return nil, false
		}
		return wrapped, true
	}
	direct, ok := provider.(directLinkProvider)
	return direct, ok
}

// DirectLink 熔断包装的转发；与 Open 一样，「对象不存在」不计入故障。
func (p *circuitBreakeredStorageProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	upstream, ok := p.upstream.(directLinkProvider)
	if !ok {
		return nil, errors.New("该存储不支持直链")
	}
	type outcome struct {
		link    *storagedomain.DirectLink
		missing error
	}
	value, err := resilience.Execute(ctx, circuitbreaker.Name(p.name, "direct-link"), storageResilienceOptions("direct-link"), func(callCtx context.Context) (outcome, error) {
		link, err := upstream.DirectLink(callCtx, cfg, objectKey, options)
		if isStorageObjectNotFound(err) {
			return outcome{missing: err}, nil
		}
		return outcome{link: link}, err
	})
	if err != nil {
		return nil, classifyStorageBreakerError(p.upstream.Name(), err)
	}
	return value.link, value.missing
}

// ProxyDownload 代理地址的一次访问结果：RedirectURL 非空时跳转过去，否则发送 Reader 的内容。
type ProxyDownload struct {
	Ticket      *storagedomain.ProxyTicket
	Config      *storagedomain.Config
	Reader      *storagedomain.ObjectReader
	RedirectURL string
}

// ServeProxyObject 代理下载入口：先按 CDN 设置里的 IP / Referer 名单判定，再决定跳转还是转发。
func (s *StorageService) ServeProxyObject(ctx context.Context, ticketID string, request ProxyRequest) (*ProxyDownload, error) {
	ticket, cfg, err := s.resolveProxyTicket(ctx, ticketID, &request)
	if err != nil {
		return nil, err
	}
	if link, servedBy := s.redirectTarget(ctx, cfg, ticket, request); link != "" {
		return &ProxyDownload{Ticket: ticket, Config: servedBy, RedirectURL: link}, nil
	}
	reader, servedBy, err := s.openProxyTicket(ctx, cfg, ticket)
	if err != nil {
		return nil, err
	}
	return &ProxyDownload{Ticket: ticket, Config: servedBy, Reader: reader}, nil
}

// redirectTarget 按与 openStoredObject 相同的顺序（原处 → 转向链 → 池内其他成员）找对象所在的存储，
// 那个存储设的是直链跳转就给出链接；返回空串表示由 Aegis 转发。
func (s *StorageService) redirectTarget(ctx context.Context, cfg *storagedomain.Config, ticket *storagedomain.ProxyTicket, request ProxyRequest) (string, *storagedomain.Config) {
	visited := map[int64]bool{}
	try := func(candidate *storagedomain.Config) (link string, done bool) {
		if visited[candidate.ID] || !candidate.Enabled {
			return "", false
		}
		visited[candidate.ID] = true
		if candidate.DownloadMode != storagedomain.DownloadRedirect {
			return "", true
		}
		resolved, err := s.resolveDirectLink(ctx, candidate, ticket, request)
		if isStorageObjectNotFound(err) {
			return "", false
		}
		if err == nil {
			err = clientReachable(resolved.URL, request.Secure)
		}
		if err != nil {
			s.log.Warn("取直链失败，改由服务器转发", zap.Int64("config_id", candidate.ID), zap.String("provider", candidate.Provider),
				zap.String("key", ticket.ObjectKey), zap.Error(err))
			return "", true
		}
		return resolved.URL, true
	}

	current := cfg
	for hops := 0; ; hops++ {
		if link, done := try(current); done {
			return link, current
		}
		if hops >= 4 || current.RedirectConfigID == nil {
			break
		}
		next, err := s.pg.GetStorageConfigByID(ctx, *current.RedirectConfigID)
		if err != nil || next == nil {
			break
		}
		current = next
	}
	siblings, err := s.fallbackSiblings(ctx, cfg.ID)
	if err != nil {
		return "", nil
	}
	for _, sibling := range siblings {
		if link, done := try(sibling); done {
			return link, sibling
		}
	}
	return "", nil
}

func (s *StorageService) resolveDirectLink(ctx context.Context, cfg *storagedomain.Config, ticket *storagedomain.ProxyTicket, request ProxyRequest) (*storagedomain.DirectLink, error) {
	provider, err := s.buildProvider(cfg)
	if err != nil {
		return nil, err
	}
	direct, ok := asDirectLinkProvider(provider)
	if !ok {
		return nil, errors.New("该存储不支持直链")
	}
	options := directLinkOptions{ClientIP: request.ClientIP, UserAgent: request.UserAgent, TTL: directLinkTTL}
	if !ticket.ExpiresAt.IsZero() {
		// 限时地址换出来的链接不能比地址本身活得更久。
		options.TTL = max(time.Minute, min(options.TTL, time.Until(ticket.ExpiresAt)))
	}
	if ticket.Download {
		options.FileName = firstNonEmpty(ticket.FileName, path.Base(ticket.ObjectKey))
	}
	if !directLinkLooksUp(cfg.Provider) {
		indexed, err := s.pg.GetStorageObjectByKey(ctx, cfg.ID, ticket.AppID, ticket.ObjectKey)
		if err != nil {
			return nil, err
		}
		if indexed == nil {
			return nil, errDriveObjectMissing()
		}
		if s.servesThroughDomain(ctx, cfg) {
			link, err := s.publicObjectURL(ctx, cfg, provider, ticket.ObjectKey, options.TTL, false)
			if err != nil {
				return nil, err
			}
			return &storagedomain.DirectLink{URL: link, ExpiresAt: time.Now().Add(options.TTL)}, nil
		}
		return direct.DirectLink(ctx, cfg, ticket.ObjectKey, options)
	}

	cacheKey := s.directLinkKey(cfg.ID, ticket.ObjectKey)
	if s.redis != nil {
		if raw, err := s.redis.Get(ctx, cacheKey).Bytes(); err == nil {
			var cached storagedomain.DirectLink
			if json.Unmarshal(raw, &cached) == nil && time.Until(cached.ExpiresAt) > directLinkMinRemaining {
				return &cached, nil
			}
		}
	}
	link, err := direct.DirectLink(ctx, cfg, ticket.ObjectKey, options)
	if err != nil {
		return nil, err
	}
	if ttl := time.Until(link.ExpiresAt) - directLinkMinRemaining; s.redis != nil && !link.PerClient && ttl > 0 {
		if raw, err := json.Marshal(link); err == nil {
			_ = s.redis.Set(ctx, cacheKey, raw, ttl).Err()
		}
	}
	return link, nil
}

// servesThroughDomain 有 CDN 或自有域名可以分发：流量走那里。
// 私有存储只用开了签名的 CDN —— 不签名的域名地址永久有效，等于把文件公开了。
func (s *StorageService) servesThroughDomain(ctx context.Context, cfg *storagedomain.Config) bool {
	public := cfg.AccessMode == storagedomain.AccessPublic
	if cdn := s.cdnConfig(ctx, cfg.ID); cdn != nil && strings.TrimSpace(cdn.CDNDomain) != "" {
		return public || cdn.SignURLEnabled && strings.TrimSpace(cdn.SignURLSecret) != ""
	}
	return public && strings.TrimSpace(cfg.BaseURL) != ""
}

func (s *StorageService) directLinkKey(configID int64, objectKey string) string {
	return fmt.Sprintf("%s:storage:direct:%d:%s", s.keyPrefix, configID, hashSecret(objectKey))
}

// forgetDirectLink 对象被覆盖或删除后，缓存里的链接指向的是旧内容。
func (s *StorageService) forgetDirectLink(ctx context.Context, configID int64, objectKey string) {
	if s.redis != nil {
		_ = s.redis.Del(ctx, s.directLinkKey(configID, objectKey)).Err()
	}
}

// clientReachable 链接能不能交给客户端：内网地址、只在集群里有意义的主机名都不行。
func clientReachable(link string, secure bool) error {
	parsed, err := neturl.Parse(link)
	if err != nil || parsed.Hostname() == "" || parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("链接无效")
	}
	if secure && parsed.Scheme == "http" {
		return errors.New("链接是 HTTP，HTTPS 页面与安卓应用会拦截")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		if egress.IsBlockedOutboundIP(ip) {
			return errors.New("链接指向内网地址")
		}
		return nil
	}
	if !strings.Contains(host, ".") {
		return errors.New("链接的主机名只在内网有效")
	}
	for _, suffix := range []string{".local", ".internal", ".lan", ".localhost", ".svc", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return errors.New("链接的主机名只在内网有效")
		}
	}
	return nil
}

// probeDirectLink 深度检测用：按客户端的方式访问一次链接。
func (s *StorageService) probeDirectLink(ctx context.Context, provider storageProvider, cfg *storagedomain.Config, objectKey string, want []byte) (string, error) {
	direct, ok := asDirectLinkProvider(provider)
	if !ok {
		return "", errors.New("该存储不支持直链")
	}
	const agent = "Aegis-Storage"
	link, err := direct.DirectLink(ctx, cfg, objectKey, directLinkOptions{UserAgent: agent, TTL: 10 * time.Minute})
	if err != nil {
		return "", err
	}
	if err := clientReachable(link.URL, true); err != nil {
		return "", fmt.Errorf("%w，下载会改由服务器转发", err)
	}
	resp, err := openDirectLink(ctx, s.httpClient, storageProviderDisplayName(cfg.Provider), link.URL, map[string]string{"User-Agent": agent})
	if err != nil {
		return "", err
	}
	defer closeSilently(resp.Body)
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(want))+1))
	if err != nil {
		return "", err
	}
	if string(data) != string(want) {
		return "", errors.New("从直链下载的内容与写入的不一致")
	}
	host := ""
	if parsed, err := neturl.Parse(link.URL); err == nil {
		host = parsed.Hostname()
	}
	return host, nil
}

// AttachmentDisposition 以附件形式下载时的 Content-Disposition。
func AttachmentDisposition(fileName string) string {
	return "attachment; filename*=UTF-8''" + neturl.PathEscape(fileName)
}

func dispositionFor(options directLinkOptions) string {
	if options.FileName == "" {
		return ""
	}
	return AttachmentDisposition(options.FileName)
}

func signedLink(url string, ttl time.Duration) *storagedomain.DirectLink {
	return &storagedomain.DirectLink{URL: url, ExpiresAt: time.Now().Add(ttl)}
}

func (p *s3StorageProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	client, raw, err := p.client(ctx, cfg)
	if err != nil {
		return nil, err
	}
	ttl := min(options.TTL, s3PresignedReadMaxTTL)
	signed, err := awss3.NewPresignClient(client).PresignGetObject(ctx, &awss3.GetObjectInput{
		Bucket: &raw.Bucket, Key: &objectKey, ResponseContentDisposition: nullableStringForAWS(dispositionFor(options)),
	}, awss3.WithPresignExpires(ttl))
	if err != nil {
		return nil, err
	}
	return signedLink(signed.URL, ttl), nil
}

func (p *minioProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	client, raw, err := p.client(cfg)
	if err != nil {
		return nil, err
	}
	params := neturl.Values{}
	if disposition := dispositionFor(options); disposition != "" {
		params.Set("response-content-disposition", disposition)
	}
	signed, err := client.PresignedGetObject(ctx, raw.Bucket, objectKey, options.TTL, params)
	if err != nil {
		return nil, err
	}
	return signedLink(signed.String(), options.TTL), nil
}

// DirectLink 私有存储填了访问域名（绑在桶上的自有域名）就签那个域名：
// OSS 的默认域名不允许分发安装包，自有域名没有这个限制。
func (p *aliyunOSSProvider) DirectLink(_ context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	raw, err := decodeAliyunOSSConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	endpoint, clientOptions := raw.Endpoint, []oss.ClientOption{}
	if domain := strings.TrimSpace(cfg.BaseURL); domain != "" {
		endpoint, clientOptions = strings.TrimRight(domain, "/"), append(clientOptions, oss.UseCname(true))
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	client, err := oss.New(endpoint, raw.AccessKeyID, raw.AccessKeySecret, clientOptions...)
	if err != nil {
		return nil, err
	}
	bucket, err := client.Bucket(raw.Bucket)
	if err != nil {
		return nil, err
	}
	var signOptions []oss.Option
	if disposition := dispositionFor(options); disposition != "" {
		signOptions = append(signOptions, oss.ResponseContentDisposition(disposition))
	}
	signed, err := bucket.SignURL(objectKey, oss.HTTPGet, int64(options.TTL/time.Second), signOptions...)
	if err != nil {
		return nil, err
	}
	return signedLink(signed, options.TTL), nil
}

func (p *tencentCOSProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	raw, err := decodeTencentCOSConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	base, err := neturl.Parse(firstNonEmpty(cfg.BaseURL, raw.BucketURL, raw.Endpoint))
	if err != nil {
		return nil, err
	}
	query := neturl.Values{}
	if disposition := dispositionFor(options); disposition != "" {
		query.Set("response-content-disposition", disposition)
	}
	signed, err := cos.NewClient(&cos.BaseURL{BucketURL: base}, nil).Object.GetPresignedURL(ctx, http.MethodGet, objectKey,
		raw.SecretID, raw.SecretKey, options.TTL, &cos.PresignedURLOptions{Query: &query, Header: &http.Header{}})
	if err != nil {
		return nil, err
	}
	return signedLink(signed.String(), options.TTL), nil
}

func (p *qiniuKodoProvider) DirectLink(_ context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	raw, err := decodeQiniuKodoConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	domain := qiniuBaseDomain(cfg, raw)
	if strings.TrimSpace(domain) == "" {
		return nil, errors.New("七牛云 Kodo 没有配置访问域名")
	}
	query := neturl.Values{}
	if options.FileName != "" {
		query.Set("attname", options.FileName)
	}
	signed := qiniustorage.MakePrivateURLv2WithQuery(qbox.NewMac(raw.AccessKey, raw.SecretKey), domain, objectKey, query, time.Now().Add(options.TTL).Unix())
	return signedLink(signed, options.TTL), nil
}

func (p *azureBlobProvider) DirectLink(_ context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	client, raw, err := p.client(cfg)
	if err != nil {
		return nil, err
	}
	key := strings.Trim(strings.TrimSpace(objectKey), "/")
	target := client.ServiceClient().NewContainerClient(raw.Container).NewBlobClient(key)
	expires := time.Now().UTC().Add(options.TTL)
	disposition := dispositionFor(options)
	if disposition == "" || strings.TrimSpace(raw.ConnectionString) != "" {
		signed, err := target.GetSASURL(sas.BlobPermissions{Read: true}, expires, nil)
		if err != nil {
			return nil, err
		}
		return signedLink(signed, options.TTL), nil
	}
	credential, err := azblob.NewSharedKeyCredential(raw.AccountName, raw.AccountKey)
	if err != nil {
		return nil, err
	}
	params, err := sas.BlobSignatureValues{
		Protocol: sas.ProtocolHTTPS, ExpiryTime: expires, Permissions: (&sas.BlobPermissions{Read: true}).String(),
		ContainerName: raw.Container, BlobName: key, ContentDisposition: disposition,
	}.SignWithSharedKey(credential)
	if err != nil {
		return nil, err
	}
	return signedLink(target.URL()+"?"+params.Encode(), options.TTL), nil
}

// DirectLink Graph 在文件信息里带一个约一小时有效、不需要登录的下载地址。
func (p *oneDriveProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, _ directLinkOptions) (*storagedomain.DirectLink, error) {
	raw, err := decodeOneDriveConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	resp, err := p.graphJSONRequest(ctx, cfg, http.MethodGet, p.itemURL(raw, objectKey), nil)
	if err != nil {
		return nil, err
	}
	defer closeSilently(resp.Body)
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, storageStatusError("OneDrive ", "获取下载链接", resp.StatusCode)
	}
	var item struct {
		URL string `json:"@microsoft.graph.downloadUrl"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, driveResponseLimit)).Decode(&item); err != nil {
		return nil, err
	}
	if item.URL == "" {
		return nil, &driveAPIError{Provider: "OneDrive ", Op: "获取下载链接", Message: "没有返回下载地址"}
	}
	return signedLink(item.URL, 50*time.Minute), nil
}

// DirectLink Dropbox 的临时链接四小时有效。
func (p *dropboxProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, _ directLinkOptions) (*storagedomain.DirectLink, error) {
	resp, err := p.apiJSON(ctx, cfg, "https://api.dropboxapi.com/2/files/get_temporary_link", map[string]any{
		"path": "/" + strings.Trim(strings.TrimSpace(objectKey), "/"),
	})
	if err != nil {
		return nil, err
	}
	defer closeSilently(resp.Body)
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, dropboxStatusError(resp, "获取下载链接")
	}
	var data struct {
		Link string `json:"link"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, driveResponseLimit)).Decode(&data); err != nil {
		return nil, err
	}
	if data.Link == "" {
		return nil, &driveAPIError{Provider: "Dropbox ", Op: "获取下载链接", Message: "没有返回下载地址"}
	}
	return signedLink(data.Link, 4*time.Hour-10*time.Minute), nil
}

// dropboxStatusError Dropbox 用 409 表示业务错误，路径不存在时响应体里带 not_found。
func dropboxStatusError(resp *http.Response, op string) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode == http.StatusConflict && strings.Contains(string(body), "not_found") {
		return errDriveObjectMissing()
	}
	return &driveAPIError{Provider: "Dropbox ", Op: op, Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
}
