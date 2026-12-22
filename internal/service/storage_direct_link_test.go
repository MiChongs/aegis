package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	storagedomain "aegis/internal/domain/storage"
)

func TestClientReachable(t *testing.T) {
	cases := []struct {
		link   string
		secure bool
		ok     bool
	}{
		{"https://cdn.example.com/a", true, true},
		{"http://cdn.example.com/a", true, false},
		{"http://cdn.example.com/a", false, true},
		{"https://192.168.1.4:9000/a", false, false},
		{"https://127.0.0.1/a", false, false},
		{"https://[::1]/a", false, false},
		{"https://minio:9000/a", false, false},
		{"https://minio.aegis.svc.cluster.local/a", false, false},
		{"https://nas.lan/a", false, false},
		{"https://1.1.1.1/a", true, true},
		{"ftp://example.com/a", false, false},
		{"", false, false},
	}
	for _, item := range cases {
		if err := clientReachable(item.link, item.secure); (err == nil) != item.ok {
			t.Errorf("%s（HTTPS=%v）：%v", item.link, item.secure, err)
		}
	}
}

// 目录里声明支持直链的提供商，实现必须真的能给；没声明的不能冒出来。
func TestDirectLinkCapabilityMatchesProviders(t *testing.T) {
	service := NewStorageService(nil, nil, nil, "test")
	samples := map[string]map[string]any{
		storagedomain.ProviderS3:         {"endpoint": "https://s3.example.com", "region": "us-east-1", "bucket": "b", "access_key_id": "AK", "secret_access_key": "SK"},
		storagedomain.ProviderR2:         {"account_id": strings.Repeat("a", 32), "bucket": "bucket", "access_key_id": "AK", "secret_access_key": "SK"},
		storagedomain.ProviderMinIO:      {"endpoint": "minio.example.com", "region": "us-east-1", "bucket": "bucket", "access_key_id": "AK", "secret_access_key": "SK", "use_ssl": true},
		storagedomain.ProviderAliyunOSS:  {"endpoint": "oss-cn-hangzhou.aliyuncs.com", "bucket": "bucket", "access_key_id": "AK", "access_key_secret": "SK"},
		storagedomain.ProviderTencentCOS: {"bucket_url": "https://b-1.cos.ap-guangzhou.myqcloud.com", "secret_id": "AK", "secret_key": "SK"},
		storagedomain.ProviderQiniuKodo:  {"region": "z0", "access_key": "AK", "secret_key": "SK", "bucket": "b", "domain": "https://q.example.com"},
		storagedomain.ProviderAzureBlob:  {"account_name": "acc", "account_key": "a2V5", "container": "box", "account_url": "https://acc.blob.core.windows.net"},
	}
	for provider, data := range samples {
		cfg := &storagedomain.Config{ID: 1, Provider: provider, AccessMode: storagedomain.AccessPrivate, Enabled: true, ConfigData: data}
		built, err := service.buildProvider(cfg)
		if err != nil {
			t.Errorf("%s：%v", provider, err)
			continue
		}
		direct, ok := asDirectLinkProvider(built)
		if !ok {
			t.Errorf("%s 应支持直链", provider)
			continue
		}
		link, err := direct.DirectLink(context.Background(), cfg, "apps/1/a b.apk", directLinkOptions{TTL: time.Hour, FileName: "安装包.apk"})
		if err != nil {
			t.Errorf("%s：%v", provider, err)
			continue
		}
		if err := clientReachable(link.URL, true); err != nil {
			t.Errorf("%s 的链接 %s：%v", provider, link.URL, err)
		}
		parsed, _ := url.Parse(link.URL)
		if !strings.HasSuffix(parsed.Path, "apps/1/a b.apk") {
			t.Errorf("%s 的对象路径不对：%s", provider, parsed.Path)
		}
		if query := parsed.Query().Encode(); !strings.Contains(query, "apk") {
			t.Errorf("%s 的链接没有带上文件名：%s", provider, link.URL)
		}
		if remaining := time.Until(link.ExpiresAt); remaining < 59*time.Minute || remaining > time.Hour {
			t.Errorf("%s 的有效期不对：%s", provider, remaining)
		}
	}
	for _, meta := range storagedomain.Catalog() {
		switch meta.Provider {
		case storagedomain.ProviderLocal, storagedomain.ProviderWebDAV, storagedomain.ProviderGoogleDrive:
			if meta.Capabilities.DirectLink {
				t.Errorf("%s 不能给出直链", meta.Provider)
			}
		default:
			if !meta.Capabilities.DirectLink {
				t.Errorf("%s 应声明支持直链", meta.Provider)
			}
		}
	}
	for name, provider := range service.drives {
		if _, ok := asDirectLinkProvider(provider); !ok {
			t.Errorf("%s 应支持直链", name)
		}
	}
}

func TestApplyDownloadMode(t *testing.T) {
	text := func(value string) *string { return &value }
	flag := func(value bool) *bool { return &value }
	cases := []struct {
		name     string
		item     storagedomain.Config
		mutation storagedomain.ConfigMutation
		creating bool
		want     string
		fails    bool
	}{
		{"网盘新建默认直链", storagedomain.Config{Provider: storagedomain.ProviderYun139, AccessMode: "private", ProxyDownload: true}, storagedomain.ConfigMutation{}, true, "redirect", false},
		{"对象存储新建默认转发", storagedomain.Config{Provider: storagedomain.ProviderS3, AccessMode: "private", ProxyDownload: true}, storagedomain.ConfigMutation{}, true, "proxy", false},
		{"指定直链", storagedomain.Config{Provider: storagedomain.ProviderS3, AccessMode: "private", ProxyDownload: true}, storagedomain.ConfigMutation{DownloadMode: text("redirect")}, false, "redirect", false},
		{"旧客户端只传 proxy_download=true 不丢直链设置", storagedomain.Config{Provider: storagedomain.ProviderS3, AccessMode: "private", DownloadMode: "redirect", ProxyDownload: true}, storagedomain.ConfigMutation{ProxyDownload: flag(true)}, false, "redirect", false},
		{"旧客户端关掉代理", storagedomain.Config{Provider: storagedomain.ProviderS3, AccessMode: "public", DownloadMode: "proxy", ProxyDownload: false}, storagedomain.ConfigMutation{ProxyDownload: flag(false)}, false, "public", false},
		{"私有不能用公开地址", storagedomain.Config{Provider: storagedomain.ProviderS3, AccessMode: "private"}, storagedomain.ConfigMutation{DownloadMode: text("public")}, false, "", true},
		{"未知方式", storagedomain.Config{Provider: storagedomain.ProviderS3, AccessMode: "private"}, storagedomain.ConfigMutation{DownloadMode: text("magic")}, false, "", true},
		{"本地存储没有直链", storagedomain.Config{Provider: storagedomain.ProviderLocal, AccessMode: "private"}, storagedomain.ConfigMutation{DownloadMode: text("redirect")}, false, "", true},
		{"网盘没有公开地址", storagedomain.Config{Provider: storagedomain.ProviderPan123, AccessMode: "public"}, storagedomain.ConfigMutation{DownloadMode: text("public")}, false, "", true},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			err := applyDownloadMode(&item.item, item.mutation, item.creating)
			if (err != nil) != item.fails {
				t.Fatalf("err=%v", err)
			}
			if err == nil && item.item.DownloadMode != item.want {
				t.Fatalf("得到 %q，应为 %q", item.item.DownloadMode, item.want)
			}
			if err == nil && item.item.ProxyDownload != (item.want != "public") {
				t.Fatalf("ProxyDownload=%v 与 %q 不符", item.item.ProxyDownload, item.want)
			}
		})
	}
}

// flakyProvider 第一次上传读掉一半内容后失败，用来验证重试从头开始。
type flakyProvider struct {
	storageProvider
	attempts int
	got      []byte
}

func (p *flakyProvider) Name() string { return "flaky" }

func (p *flakyProvider) Upload(_ context.Context, _ *storagedomain.Config, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	p.attempts++
	if p.attempts == 1 {
		_, _ = io.CopyN(io.Discard, input.Content, 3)
		return nil, errors.New("connection reset by peer")
	}
	data, err := io.ReadAll(input.Content)
	p.got = data
	return &storagedomain.StoredObject{Size: int64(len(data))}, err
}

func TestUploadRetryResendsWholeContent(t *testing.T) {
	content := bytes.NewReader([]byte("--payload"))
	_, _ = content.Seek(2, io.SeekStart)
	upstream := &flakyProvider{}
	provider := &circuitBreakeredStorageProvider{name: "retry-seekable", upstream: upstream}
	if _, err := provider.Upload(context.Background(), &storagedomain.Config{}, storagedomain.UploadInput{Content: content, ContentLength: 7}); err != nil {
		t.Fatal(err)
	}
	if string(upstream.got) != "payload" {
		t.Fatalf("重试传出的内容是 %q", upstream.got)
	}

	upstream = &flakyProvider{}
	provider = &circuitBreakeredStorageProvider{name: "retry-stream", upstream: upstream}
	stream := iotest.OneByteReader(strings.NewReader("payload"))
	if _, err := provider.Upload(context.Background(), &storagedomain.Config{}, storagedomain.UploadInput{Content: stream, ContentLength: 7}); err == nil || upstream.attempts != 1 {
		t.Fatalf("不能回退的内容不应重试：尝试 %d 次，err=%v", upstream.attempts, err)
	}
}

func TestStorageUploadTimeoutScalesWithSize(t *testing.T) {
	for size, want := range map[int64]time.Duration{
		0:         30 * time.Minute,
		1 << 10:   30 * time.Second,
		256 << 20: 30*time.Second + 1024*time.Second,
		1 << 40:   3 * time.Hour,
	} {
		if got := storageUploadTimeout(size); got != want {
			t.Errorf("%d 字节给了 %s，应为 %s", size, got, want)
		}
	}
}

func TestPeekContentKeepsSeekable(t *testing.T) {
	source := bytes.NewReader([]byte("xxhello"))
	_, _ = source.Seek(2, io.SeekStart)
	reader, head, err := peekContent(source)
	if (err != nil && !errors.Is(err, io.EOF)) || string(head) != "hello" {
		t.Fatalf("head=%q err=%v", head, err)
	}
	if _, ok := reader.(io.Seeker); !ok {
		t.Fatal("可回退的内容识别类型之后仍应可回退")
	}
	if data, _ := io.ReadAll(reader); string(data) != "hello" {
		t.Fatalf("读到 %q", data)
	}
}
