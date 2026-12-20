package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	apperrors "aegis/pkg/errors"
)

// 用真实的 APK（pkg/pkginspect/testdata）与本地 HTTP 服务走完整的下载、哈希、解析流程。
const inspectFixture = "../../pkg/pkginspect/testdata/inspect-demo-1.4.2-arm64-v8a.apk"

func inspectTestService(t *testing.T, handler http.Handler) (*ReleaseService, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	svc := NewReleaseService(nil, nil, nil, nil)
	// 本地测试服务在 127.0.0.1，生产 transport 会按 SSRF 防线拒绝；这里换成测试服务自带的客户端
	svc.assetFetcher.client = server.Client()
	return svc, server
}

func readFixture(t *testing.T) ([]byte, string) {
	t.Helper()
	data, err := os.ReadFile(inspectFixture)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func appCode(err error) int {
	if appErr, ok := errors.AsType[*apperrors.AppError](err); ok {
		return appErr.Code
	}
	return 0
}

func TestInspectRemoteAssetFollowsRedirectAndParses(t *testing.T) {
	data, sum := readFixture(t)
	mux := http.NewServeMux()
	// 与 OpenList 的 /d/ 下载地址一样：先 302 到带签名的临时地址
	mux.HandleFunc("/d/voyage/inspect-demo-1.4.2-arm64-v8a.apk", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/storage/object?sign=abc", http.StatusFound)
	})
	mux.HandleFunc("/storage/object", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	})
	svc, server := inspectTestService(t, mux)

	var lastReceived, lastTotal int64
	link := server.URL + "/d/voyage/inspect-demo-1.4.2-arm64-v8a.apk"
	result, err := svc.InspectRemoteAsset(context.Background(), ReleaseAssetInspectInput{
		URL: "  " + link + " ", ExpectedSize: int64(len(data)), ExpectedSHA256: strings.ToUpper(sum),
	}, func(received, total int64) {
		lastReceived, lastTotal = received, total
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.URL != link || !strings.HasSuffix(result.FinalURL, "/storage/object?sign=abc") {
		t.Fatalf("地址：url=%s final=%s", result.URL, result.FinalURL)
	}
	if result.FileName != "inspect-demo-1.4.2-arm64-v8a.apk" || result.FileSize != int64(len(data)) || result.SHA256 != sum {
		t.Fatalf("文件：%s %d %s", result.FileName, result.FileSize, result.SHA256)
	}
	if lastReceived != int64(len(data)) || lastTotal != int64(len(data)) {
		t.Fatalf("进度停在 %d/%d", lastReceived, lastTotal)
	}
	if result.ParseError != "" || result.Info == nil {
		t.Fatalf("解析失败：%s", result.ParseError)
	}
	if result.Info.PackageName != "com.example.inspect" || result.Info.VersionCode != 42 || result.Abi != "arm64-v8a" {
		t.Fatalf("解析结果：%+v", result.Info)
	}
	if result.Info.Signer == nil || result.Info.Signer.Scheme != "v3" {
		t.Fatalf("签名：%+v", result.Info.Signer)
	}
	if len(result.Mismatches) != 0 {
		t.Fatalf("不应有差异：%v", result.Mismatches)
	}
}

func TestInspectRemoteAssetReportsMismatchAndFileName(t *testing.T) {
	data, _ := readFixture(t)
	svc, server := inspectTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename*=UTF-8''voyage-universal.apk`)
		_, _ = w.Write(data)
	}))
	result, err := svc.InspectRemoteAsset(context.Background(), ReleaseAssetInspectInput{
		URL: server.URL + "/download?id=7", ExpectedSize: 1, ExpectedSHA256: strings.Repeat("0", 64),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.FileName != "voyage-universal.apk" {
		t.Fatalf("文件名 = %s", result.FileName)
	}
	if len(result.Mismatches) != 2 {
		t.Fatalf("差异 = %v", result.Mismatches)
	}
}

func TestInspectRemoteAssetHTMLPage(t *testing.T) {
	svc, server := inspectTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>请先登录</body></html>"))
	}))
	result, err := svc.InspectRemoteAsset(context.Background(), ReleaseAssetInspectInput{URL: server.URL + "/d/app.apk"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Info != nil || !strings.Contains(result.ParseError, "网页") || result.SHA256 == "" {
		t.Fatalf("网页结果：%+v", result)
	}
}

func TestInspectRemoteAssetErrors(t *testing.T) {
	svc, server := inspectTestService(t, http.NotFoundHandler())
	ctx := context.Background()
	if _, err := svc.InspectRemoteAsset(ctx, ReleaseAssetInspectInput{URL: server.URL + "/missing.apk"}, nil); appCode(err) != 50284 || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404：%v", err)
	}
	if _, err := svc.InspectRemoteAsset(ctx, ReleaseAssetInspectInput{URL: "ftp://example.com/a.apk"}, nil); appCode(err) != 40045 {
		t.Fatalf("非 http 地址：%v", err)
	}
	if _, err := svc.InspectRemoteAsset(ctx, ReleaseAssetInspectInput{URL: server.URL + "/a.apk", ExpectedSHA256: "xyz"}, nil); appCode(err) != 40045 {
		t.Fatalf("SHA-256 格式：%v", err)
	}
	empty, emptyServer := inspectTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	if _, err := empty.InspectRemoteAsset(ctx, ReleaseAssetInspectInput{URL: emptyServer.URL + "/a.apk"}, nil); appCode(err) != 50284 {
		t.Fatalf("空文件：%v", err)
	}
}

// 生产 transport 直连时拒绝解析到本机与内网的目标。
func TestInspectRemoteAssetBlocksPrivateTargets(t *testing.T) {
	data, _ := readFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) }))
	defer server.Close()
	svc := NewReleaseService(nil, nil, nil, nil)
	_, err := svc.InspectRemoteAsset(context.Background(), ReleaseAssetInspectInput{URL: server.URL + "/a.apk"}, nil)
	if appCode(err) != 50284 {
		t.Fatalf("应拒绝访问本机地址：%v", err)
	}
}
