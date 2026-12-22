package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	storagedomain "aegis/internal/domain/storage"
	"aegis/pkg/circuitbreaker"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/resilience"
	"aegis/pkg/timeutil"
)

type circuitBreakeredStorageProvider struct {
	name     string
	upstream storageProvider
}

func wrapStorageProvider(cfg *storagedomain.Config, provider storageProvider) storageProvider {
	if cfg == nil || provider == nil {
		return provider
	}
	if provider.Name() == storagedomain.ProviderLocal {
		return provider
	}
	return &circuitBreakeredStorageProvider{
		name:     storageBreakerName(cfg, provider.Name()),
		upstream: provider,
	}
}

func (p *circuitBreakeredStorageProvider) Name() string {
	return p.upstream.Name()
}

func (p *circuitBreakeredStorageProvider) HealthCheck(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error) {
	breakerName := circuitbreaker.Name(p.name, "health")
	value, err := resilience.Execute(ctx, breakerName, storageResilienceOptions("health"), func(callCtx context.Context) (map[string]any, error) {
		return p.upstream.HealthCheck(callCtx, cfg)
	})
	if err != nil {
		return nil, classifyStorageBreakerError(p.upstream.Name(), err)
	}
	return value, nil
}

func (p *circuitBreakeredStorageProvider) Upload(ctx context.Context, cfg *storagedomain.Config, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	breakerName := circuitbreaker.Name(p.name, "upload")
	options := storageResilienceOptions("upload")
	options.Timeout = storageUploadTimeout(input.ContentLength)
	content, rewindable := input.Content.(io.ReadSeeker)
	var start int64
	if rewindable {
		var err error
		if start, err = content.Seek(0, io.SeekCurrent); err != nil {
			rewindable = false
		}
	}
	if !rewindable {
		// 内容读过一遍就没了，重试只会传出一个残缺的文件。
		options.MaxRetries = 0
	}
	value, err := resilience.Execute(ctx, breakerName, options, func(callCtx context.Context) (*storagedomain.StoredObject, error) {
		if !rewindable {
			return p.upstream.Upload(callCtx, cfg, input)
		}
		if _, err := content.Seek(start, io.SeekStart); err != nil {
			return nil, err
		}
		attempt := input
		lease := newSeekableLease(content, start)
		defer closeSilently(lease)
		attempt.Content = struct{ io.ReadSeeker }{lease}
		return p.upstream.Upload(callCtx, cfg, attempt)
	})
	if err != nil {
		return nil, classifyStorageBreakerError(p.upstream.Name(), err)
	}
	return value, nil
}

// Open 有两处与其他操作不同：
//
//   - 响应体要活过这次调用。resilience 在 fn 返回后就取消 callCtx，而 S3 / R2 的 GetObject
//     把响应体留给调用方之后再读 —— 跟着 callCtx 走的话，代理下载读到一半就是 context canceled。
//     所以 Open 用外层 ctx 派生的上下文，只在打开的过程中跟随 callCtx 的超时，打开之后脱钩，
//     响应体 Close 时再取消；
//   - 「对象不存在」不算存储故障：读取转向、池内回退会先在原处读到 404 再去别处，
//     计入熔断失败的话，流量一大就把一个好好的存储熔断了。
func (p *circuitBreakeredStorageProvider) Open(ctx context.Context, cfg *storagedomain.Config, objectKey string) (*storagedomain.ObjectReader, error) {
	type outcome struct {
		reader  *storagedomain.ObjectReader
		missing error
	}
	breakerName := circuitbreaker.Name(p.name, "open")
	value, err := resilience.Execute(ctx, breakerName, storageResilienceOptions("open"), func(callCtx context.Context) (outcome, error) {
		bodyCtx, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(callCtx, cancel)
		reader, err := p.upstream.Open(bodyCtx, cfg, objectKey)
		stop()
		if err != nil {
			cancel()
			if isStorageObjectNotFound(err) {
				return outcome{missing: err}, nil
			}
			return outcome{}, err
		}
		reader.Body = newCancelOnClose(reader.Body, cancel)
		return outcome{reader: reader}, nil
	})
	if err != nil {
		return nil, classifyStorageBreakerError(p.upstream.Name(), err)
	}
	if value.missing != nil {
		return nil, value.missing
	}
	return value.reader, nil
}

// storageReadIdleTimeout 读响应体时对方多久不给数据算断开。整个下载不限时长，只看有没有进展。
const storageReadIdleTimeout = 60 * time.Second

// cancelOnClose 响应体关闭、或一次读取等不到数据时，取消它所属的请求上下文。
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
	idle   *time.Timer
}

func newCancelOnClose(body io.ReadCloser, cancel context.CancelFunc) *cancelOnClose {
	idle := time.AfterFunc(storageReadIdleTimeout, cancel)
	idle.Stop()
	return &cancelOnClose{ReadCloser: body, cancel: cancel, idle: idle}
}

func (c *cancelOnClose) Read(p []byte) (int, error) {
	// 只在等对方数据时计时：下游客户端收得慢不算对方断开。
	c.idle.Reset(storageReadIdleTimeout)
	n, err := c.ReadCloser.Read(p)
	c.idle.Stop()
	return n, err
}

func (c *cancelOnClose) Close() error {
	c.idle.Stop()
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (p *circuitBreakeredStorageProvider) PublicURL(ctx context.Context, cfg *storagedomain.Config, objectKey string, expiresIn time.Duration) (string, error) {
	breakerName := circuitbreaker.Name(p.name, "public-url")
	value, err := resilience.Execute(ctx, breakerName, storageResilienceOptions("public-url"), func(callCtx context.Context) (string, error) {
		return p.upstream.PublicURL(callCtx, cfg, objectKey, expiresIn)
	})
	if err != nil {
		return "", classifyStorageBreakerError(p.upstream.Name(), err)
	}
	return value, nil
}

func storageBreakerName(cfg *storagedomain.Config, provider string) string {
	scope := "global"
	appID := "app-0"
	if cfg != nil {
		if trimmed := strings.TrimSpace(cfg.Scope); trimmed != "" {
			scope = trimmed
		}
		if cfg.AppID != nil {
			appID = fmt.Sprintf("app-%d", *cfg.AppID)
		}
	}
	configID := "config-0"
	configName := "default"
	if cfg != nil {
		if cfg.ID > 0 {
			configID = fmt.Sprintf("config-%d", cfg.ID)
		}
		if trimmed := strings.TrimSpace(cfg.ConfigName); trimmed != "" {
			configName = trimmed
		}
	}
	return circuitbreaker.Name("storage", provider, scope, appID, configID, configName)
}

func classifyStorageBreakerError(provider string, err error) error {
	if circuitbreaker.IsOpenError(err) {
		return apperrors.New(50313, http.StatusServiceUnavailable, fmt.Sprintf("%s 存储通道暂不可用，请稍后再试", storageProviderDisplayName(provider)))
	}
	return err
}

func storageProviderDisplayName(provider string) string {
	switch strings.TrimSpace(provider) {
	case storagedomain.ProviderS3:
		return "S3"
	case storagedomain.ProviderMinIO:
		return "MinIO"
	case storagedomain.ProviderRustFS:
		return "RustFS"
	case storagedomain.ProviderAliyunOSS:
		return "阿里云 OSS"
	case storagedomain.ProviderTencentCOS:
		return "腾讯云 COS"
	case storagedomain.ProviderQiniuKodo:
		return "七牛云 Kodo"
	case storagedomain.ProviderWebDAV:
		return "WebDAV"
	case storagedomain.ProviderOneDrive:
		return "OneDrive"
	case storagedomain.ProviderDropbox:
		return "Dropbox"
	case storagedomain.ProviderGoogleDrive:
		return "Google Drive"
	case storagedomain.ProviderAzureBlob:
		return "Azure Blob"
	case storagedomain.ProviderOpenList:
		return "OpenList"
	case storagedomain.ProviderYun139:
		return "移动云盘"
	case storagedomain.ProviderPan123:
		return "123 云盘"
	case storagedomain.ProviderAlipan:
		return "阿里云盘"
	default:
		return "对象存储"
	}
}

// storageUploadTimeout 按大小给上传时限：30 秒起步，再按每秒 256 KB 的慢速线路估算，最长 3 小时。
// 大小未知时给 30 分钟。
func storageUploadTimeout(size int64) time.Duration {
	if size <= 0 {
		return 30 * time.Minute
	}
	return min(30*time.Second+time.Duration(size/(256<<10))*time.Second, 3*time.Hour)
}

func storageResilienceOptions(operation string) resilience.Options {
	options := resilience.Options{
		Timeout:     timeutil.Seconds(12),
		MaxRetries:  2,
		BaseBackoff: timeutil.Milliseconds(200),
		MaxBackoff:  timeutil.Milliseconds(1200),
		RatePerSec:  12,
		Burst:       24,
	}
	switch operation {
	case "upload":
		// 时限由 storageUploadTimeout 按大小给。
		options.MaxRetries = 1
		options.RatePerSec = 8
		options.Burst = 16
	case "open", "direct-link":
		// 读是代理下载、头像、缩略图的热路径，限得和写一样紧会让一页图片排队。
		options.Timeout = timeutil.Seconds(20)
		options.MaxRetries = 1
		options.RatePerSec = 64
		options.Burst = 128
	}
	return options
}
