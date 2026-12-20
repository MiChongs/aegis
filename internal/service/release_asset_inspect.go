package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"aegis/pkg/egress"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/pkginspect"
)

// 外部下载地址的读取：服务端下载文件，算大小与 SHA-256，解析安装包信息。
//
// 发布者把安装包放在自己的网盘或下载站（如 OpenList）时，只填地址就能得到与上传文件相同的解析结果，
// 不必先上传到对象存储再删掉。下载走出海网关的 release.asset 线路：直连时拒绝解析到内网的目标（SSRF 防线），
// 重定向逐跳经过同一个 transport，同样受这道防线约束。

const (
	releaseInspectMaxConcurrent = 3
	releaseInspectMaxRedirects  = 10
	releaseInspectTotalTimeout  = 30 * time.Minute
	// releaseInspectIdleTimeout 连续这么久收不到一个字节就放弃
	releaseInspectIdleTimeout  = 60 * time.Second
	releaseInspectProgressStep = 1 << 20
	releaseInspectProgressGap  = 250 * time.Millisecond
)

// ReleaseAssetInspectInput 读取外部下载地址的参数。Expected* 来自本地已解析的同一个文件，用来核对远端是否一致。
type ReleaseAssetInspectInput struct {
	URL            string
	ExpectedSize   int64
	ExpectedSHA256 string
}

// ReleaseAssetInspection 读取结果。URL 是应当保存进安装包的地址（发布者填的原地址，不是重定向后的临时地址）。
type ReleaseAssetInspection struct {
	URL         string           `json:"url"`
	FinalURL    string           `json:"finalUrl,omitempty"`
	FileName    string           `json:"fileName"`
	FileSize    int64            `json:"fileSize"`
	SHA256      string           `json:"sha256"`
	ContentType string           `json:"contentType,omitempty"`
	Abi         string           `json:"abi"`
	Info        *pkginspect.Info `json:"info,omitempty"`
	// ParseError 文件下载成功但无法按安装包解析时的说明；大小与 SHA-256 仍然有效
	ParseError string `json:"parseError,omitempty"`
	// Mismatches 与 Expected* 不一致的项，空表示一致或未提供
	Mismatches []string `json:"mismatches"`
}

// ReleaseInspectProgress 下载进度回调；total 为 0 表示对方没有给出长度。
type ReleaseInspectProgress func(received, total int64)

type releaseAssetFetcher struct {
	once   sync.Once
	client *http.Client
	slots  chan struct{}
}

func (f *releaseAssetFetcher) get() *http.Client {
	f.once.Do(func() {
		if f.client == nil {
			f.client = &http.Client{
				Transport: egress.NewTransport(egress.Profile{
					Name:                  "release.asset",
					DialTimeout:           15 * time.Second,
					TLSHandshakeTimeout:   15 * time.Second,
					ResponseHeaderTimeout: 60 * time.Second,
					BlockPrivateTargets:   true,
				}),
			}
		}
		f.client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= releaseInspectMaxRedirects {
				return fmt.Errorf("重定向超过 %d 次", releaseInspectMaxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("重定向到了不支持的地址 %s", req.URL.Scheme)
			}
			return nil
		}
		f.slots = make(chan struct{}, releaseInspectMaxConcurrent)
	})
	return f.client
}

func releaseInspectError(message string) error {
	return apperrors.New(50284, http.StatusBadGateway, message)
}

// normalizeInspectURL 只接受带主机名的 http / https 地址，与保存安装包时的校验一致。
func normalizeInspectURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if raw == "" || err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, apperrors.New(40045, http.StatusBadRequest, "下载地址应为 http 或 https 链接")
	}
	return parsed, nil
}

// ValidateReleaseInspectRequest 开始下载前的参数校验：流式接口要在回 200 之前把参数错误按普通错误返回。
func ValidateReleaseInspectRequest(rawURL, expectedSHA256 string) error {
	if _, err := normalizeInspectURL(rawURL); err != nil {
		return err
	}
	if sha := strings.ToLower(strings.TrimSpace(expectedSHA256)); sha != "" && !releaseSHA256Pattern.MatchString(sha) {
		return apperrors.New(40045, http.StatusBadRequest, "SHA-256 应为 64 位十六进制")
	}
	return nil
}

// InspectRemoteAsset 下载外部地址上的安装包并解析。progress 可为 nil。
func (s *ReleaseService) InspectRemoteAsset(ctx context.Context, input ReleaseAssetInspectInput, progress ReleaseInspectProgress) (*ReleaseAssetInspection, error) {
	if err := ValidateReleaseInspectRequest(input.URL, input.ExpectedSHA256); err != nil {
		return nil, err
	}
	target, _ := normalizeInspectURL(input.URL)
	expectedSHA := strings.ToLower(strings.TrimSpace(input.ExpectedSHA256))
	client := s.assetFetcher.get()
	select {
	case s.assetFetcher.slots <- struct{}{}:
		defer func() { <-s.assetFetcher.slots }()
	default:
		return nil, apperrors.NewPublic(42950, http.StatusTooManyRequests, "同时读取的安装包过多，请稍后再试")
	}

	ctx, cancel := context.WithTimeout(ctx, releaseInspectTotalTimeout)
	defer cancel()
	idle := time.AfterFunc(releaseInspectIdleTimeout, cancel)
	defer idle.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, apperrors.New(40045, http.StatusBadRequest, "下载地址无效")
	}
	req.Header.Set("User-Agent", "Aegis-Release-Inspector/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, releaseInspectError(describeFetchError(ctx, err, idle))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, releaseInspectError(fmt.Sprintf("下载地址返回 HTTP %d", resp.StatusCode))
	}
	if resp.ContentLength > releaseAssetMaxSize {
		return nil, apperrors.New(40045, http.StatusBadRequest, "安装包大小应在 2 GB 以内")
	}
	total := max(resp.ContentLength, 0)

	tmp, err := os.CreateTemp("", "aegis-release-*.bin")
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	hasher := sha256.New()
	counter := &inspectCounter{total: total, progress: progress, idle: idle}
	if progress != nil {
		progress(0, total)
	}
	written, err := io.Copy(io.MultiWriter(tmp, hasher, counter), io.LimitReader(resp.Body, releaseAssetMaxSize+1))
	if err != nil {
		return nil, releaseInspectError(describeFetchError(ctx, err, idle))
	}
	if written > releaseAssetMaxSize {
		return nil, apperrors.New(40045, http.StatusBadRequest, "安装包大小应在 2 GB 以内")
	}
	if total > 0 && written != total {
		return nil, releaseInspectError(fmt.Sprintf("下载不完整：收到 %d 字节，应为 %d 字节", written, total))
	}
	if written == 0 {
		return nil, releaseInspectError("下载地址返回的文件是空的")
	}
	counter.flush()

	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	fileName := releaseRemoteFileName(resp, target)
	result := &ReleaseAssetInspection{
		URL:         target.String(),
		FileName:    fileName,
		FileSize:    written,
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		ContentType: contentType,
		Abi:         guessAbi(fileName),
		Mismatches:  []string{},
	}
	if final := resp.Request.URL.String(); final != result.URL {
		result.FinalURL = final
	}
	info, err := pkginspect.Inspect(tmp, written, fileName)
	switch {
	case err != nil && strings.HasPrefix(strings.ToLower(contentType), "text/html"):
		result.ParseError = "下载到的是网页而不是安装包，链接可能需要登录或已经过期"
	case err != nil:
		result.ParseError = err.Error()
	default:
		result.Info = info
		result.Abi = info.Abi
	}
	if input.ExpectedSize > 0 && input.ExpectedSize != written {
		result.Mismatches = append(result.Mismatches, fmt.Sprintf("远端文件大小 %d 字节，与本地文件的 %d 字节不一致", written, input.ExpectedSize))
	}
	if expectedSHA != "" && expectedSHA != result.SHA256 {
		result.Mismatches = append(result.Mismatches, "远端文件的 SHA-256 与本地文件不一致")
	}
	return result, nil
}

func describeFetchError(ctx context.Context, err error, idle *time.Timer) string {
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "下载超时（超过 30 分钟）"
		}
		if !idle.Stop() {
			return fmt.Sprintf("下载中断：%d 秒没有收到数据", int(releaseInspectIdleTimeout.Seconds()))
		}
		return "已取消读取"
	}
	return "下载失败：" + err.Error()
}

// releaseRemoteFileName 文件名优先取 Content-Disposition，其次取原地址与最终地址的最后一段路径。
func releaseRemoteFileName(resp *http.Response, original *url.URL) string {
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		if name := path.Base(strings.ReplaceAll(strings.TrimSpace(params["filename"]), "\\", "/")); name != "" && name != "." && name != "/" {
			return name
		}
	}
	for _, candidate := range []*url.URL{original, resp.Request.URL} {
		if candidate == nil {
			continue
		}
		name := path.Base(candidate.Path)
		if name != "" && name != "." && name != "/" && path.Ext(name) != "" {
			return name
		}
	}
	return "package"
}

// inspectCounter 计数、按步长与时间间隔回调进度，每收到数据就把空闲计时器往后推。
type inspectCounter struct {
	total    int64
	received int64
	reported int64
	last     time.Time
	progress ReleaseInspectProgress
	idle     *time.Timer
}

func (c *inspectCounter) Write(p []byte) (int, error) {
	c.received += int64(len(p))
	c.idle.Reset(releaseInspectIdleTimeout)
	if c.progress != nil && c.received-c.reported >= releaseInspectProgressStep && time.Since(c.last) >= releaseInspectProgressGap {
		c.flush()
	}
	return len(p), nil
}

func (c *inspectCounter) flush() {
	if c.progress == nil || c.reported == c.received {
		return
	}
	c.reported, c.last = c.received, time.Now()
	c.progress(c.received, c.total)
}
