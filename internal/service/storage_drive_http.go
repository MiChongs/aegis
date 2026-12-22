package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"time"
)

// 网盘类提供商共用的 HTTP 收发。

// driveResponseLimit 接口响应的读取上限。列目录一页几百 KB，给足余量。
const driveResponseLimit = 8 << 20

// driveAPIError 网盘接口明确答复的失败。
type driveAPIError struct {
	Provider string
	Op       string
	Status   int
	Code     string
	Message  string
}

func (e *driveAPIError) Error() string {
	detail := strings.TrimSpace(e.Message)
	if detail == "" {
		detail = "未说明原因"
	}
	if runes := []rune(detail); len(runes) > 200 {
		detail = string(runes[:200])
	}
	suffix := ""
	switch {
	case e.Code != "" && e.Status >= http.StatusBadRequest:
		suffix = fmt.Sprintf("（%s，HTTP %d）", e.Code, e.Status)
	case e.Code != "":
		suffix = fmt.Sprintf("（%s）", e.Code)
	case e.Status >= http.StatusBadRequest:
		suffix = fmt.Sprintf("（HTTP %d）", e.Status)
	}
	return e.Provider + e.Op + "失败：" + detail + suffix
}

type driveHTTPRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    io.Reader
	// Length 请求体长度；-1 表示未知
	Length int64
}

type driveHTTPResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

// driveDo 发一次请求并把响应体读完（有上限）。
func driveDo(ctx context.Context, client *http.Client, spec driveHTTPRequest) (*driveHTTPResponse, error) {
	body := spec.Body
	if spec.Length == 0 {
		body = nil
	}
	req, err := http.NewRequestWithContext(ctx, spec.Method, spec.URL, body)
	if err != nil {
		return nil, errors.New("存储请求地址无效")
	}
	if body != nil {
		req.ContentLength = spec.Length
	}
	for key, value := range spec.Headers {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, sanitizeURLError(err)
	}
	defer closeSilently(resp.Body)
	data, err := io.ReadAll(io.LimitReader(resp.Body, driveResponseLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > driveResponseLimit {
		return nil, errors.New("存储接口的响应过大")
	}
	return &driveHTTPResponse{Status: resp.StatusCode, Header: resp.Header, Body: data}, nil
}

// driveDoJSON 以 JSON 请求体调用接口。payload 为 nil 时不带请求体。
func driveDoJSON(ctx context.Context, client *http.Client, method, url string, headers map[string]string, payload any) (*driveHTTPResponse, error) {
	spec := driveHTTPRequest{Method: method, URL: url, Headers: map[string]string{"Accept": "application/json"}}
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		spec.Body, spec.Length = bytes.NewReader(raw), int64(len(raw))
		spec.Headers["Content-Type"] = "application/json"
	}
	for key, value := range headers {
		spec.Headers[key] = value
	}
	return driveDo(ctx, client, spec)
}

// sanitizeURLError 去掉 *url.Error 里的完整地址：分片上传地址、下载地址都带签名，不能进日志与错误提示。
func sanitizeURLError(err error) error {
	urlErr, ok := errors.AsType[*neturl.Error](err)
	if !ok {
		return err
	}
	host := ""
	if parsed, parseErr := neturl.Parse(urlErr.URL); parseErr == nil {
		host = parsed.Host
	}
	return fmt.Errorf("%s %s: %w", urlErr.Op, host, urlErr.Err)
}

// openDirectLink 从真实下载链接读取内容，供代理下载与服务端内部读取使用。
func openDirectLink(ctx context.Context, client *http.Client, provider, link string, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errors.New("下载地址无效")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, sanitizeURLError(err)
	}
	if resp.StatusCode != http.StatusOK {
		closeSilently(resp.Body)
		return nil, storageStatusError(provider, "下载", resp.StatusCode)
	}
	return resp, nil
}

// sleepContext 等待一段时间，上下文取消时提前返回。
func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
