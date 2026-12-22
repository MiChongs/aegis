package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"strings"
	"sync"
	"testing"

	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 直链跳转的端到端集成测试：真实 Postgres + 本机模拟的 OpenList。
//
// 走一遍「保存配置 → 上传 → 访问代理地址跳转到真实链接 → 链接客户端打不开时由服务器转发 →
// 改回代理转发 → 对象删除后地址失效」，以及凭据写回数据库的比较交换。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestStorageDirectLinkIntegration
func TestStorageDirectLinkIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)

	var mu sync.Mutex
	files := map[string][]byte{}
	rawHost := "https://download.example.com"
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		ok := func(data any) { writeJSON(w, 200, map[string]any{"code": 200, "message": "success", "data": data}) }
		if name, found := strings.CutPrefix(r.URL.Path, "/raw"); found {
			_, _ = w.Write(files[name])
			return
		}
		switch r.URL.Path {
		case "/api/fs/get":
			name := readJSON(t, r)["path"].(string)
			body, found := files[name]
			if !found {
				writeJSON(w, 200, map[string]any{"code": 500, "message": "object not found"})
				return
			}
			ok(map[string]any{"name": name, "size": len(body), "raw_url": rawHost + "/raw" + (&neturl.URL{Path: name}).EscapedPath()})
		case "/api/fs/put":
			name, _ := neturl.PathUnescape(r.Header.Get("File-Path"))
			files[name], _ = io.ReadAll(r.Body)
			ok(nil)
		case "/api/fs/remove":
			body := readJSON(t, r)
			delete(files, body["dir"].(string)+"/"+body["names"].([]any)[0].(string))
			ok(nil)
		default:
			ok(nil)
		}
	}))
	defer server.Close()
	setRawHost := func(host string) {
		mu.Lock()
		defer mu.Unlock()
		rawHost = host
	}

	svc := NewStorageService(zap.NewNop(), pg, nil, "test")
	svc.SetLinkSigningKey("master")
	// 线上的出站 transport 拦截本机地址，模拟服务恰好在本机
	svc.httpClient.Transport = http.DefaultTransport

	text := func(value string) *string { return &value }
	save := func(mutation storagedomain.ConfigMutation) *storagedomain.Config {
		t.Helper()
		mutation.Scope = storagedomain.ScopeGlobal
		if _, err := svc.Save(ctx, mutation); err != nil {
			t.Fatal(err)
		}
		configs, err := pg.ListStorageConfigs(ctx, storagedomain.ListQuery{Scope: storagedomain.ScopeGlobal, Provider: storagedomain.ProviderOpenList})
		if err != nil || len(configs) != 1 {
			t.Fatalf("应只有一条配置：%d %v", len(configs), err)
		}
		return &configs[0]
	}
	isDefault := true
	cfg := save(storagedomain.ConfigMutation{
		Provider: text(storagedomain.ProviderOpenList), ConfigName: text("openlist"), AccessMode: text(storagedomain.AccessPrivate), IsDefault: &isDefault,
		ConfigData: map[string]any{"endpoint": strings.Replace(server.URL, "127.0.0.1", "localhost", 1), "token": "tk", "mount_path": "/移动云盘"},
	})
	if cfg.DownloadMode != storagedomain.DownloadRedirect || !cfg.ProxyDownload {
		t.Fatalf("OpenList 默认应为直链跳转，且对外仍给代理地址：%q %v", cfg.DownloadMode, cfg.ProxyDownload)
	}

	stored, err := svc.UploadForApp(ctx, 0, storagedomain.UploadInput{
		FileName: "包.txt", ContentType: "text/plain", ContentLength: 5, Content: strings.NewReader("hello"),
	})
	if err != nil {
		t.Fatal(err)
	}
	link, found := strings.CutPrefix(stored.URL, "/api/storage/proxy/")
	if !found {
		t.Fatalf("上传返回的应是代理地址，得到 %q", stored.URL)
	}
	token, err := neturl.PathUnescape(link)
	if err != nil {
		t.Fatal(err)
	}
	visit := func() (redirect, content string) {
		t.Helper()
		download, err := svc.ServeProxyObject(ctx, token, ProxyRequest{ClientIP: "203.0.113.9", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		if download.RedirectURL != "" {
			return download.RedirectURL, ""
		}
		defer download.Reader.Body.Close()
		data, err := io.ReadAll(download.Reader.Body)
		if err != nil {
			t.Fatal(err)
		}
		return "", string(data)
	}

	if redirect, _ := visit(); !strings.HasPrefix(redirect, "https://download.example.com/raw/") {
		t.Fatalf("应跳转到真实链接，得到 %q", redirect)
	}
	setRawHost(server.URL)
	if redirect, content := visit(); redirect != "" || content != "hello" {
		t.Fatalf("链接指向内网时应由服务器转发：%q %q", redirect, content)
	}

	save(storagedomain.ConfigMutation{ID: cfg.ID, DownloadMode: text(storagedomain.DownloadProxy)})
	if redirect, content := visit(); redirect != "" || content != "hello" {
		t.Fatalf("改为代理转发后不应跳转：%q %q", redirect, content)
	}
	if _, err := svc.Save(ctx, storagedomain.ConfigMutation{ID: cfg.ID, Scope: storagedomain.ScopeGlobal, DownloadMode: text(storagedomain.DownloadPublic)}); err == nil {
		t.Fatal("私有存储不应能设为公开地址")
	}

	save(storagedomain.ConfigMutation{ID: cfg.ID, DownloadMode: text(storagedomain.DownloadRedirect)})
	setRawHost("https://download.example.com")
	if err := svc.DeleteObject(ctx, cfg.ID, stored.Key); err != nil {
		t.Fatal(err)
	}
	if download, err := svc.ServeProxyObject(ctx, token, ProxyRequest{Secure: true}); err == nil {
		t.Fatalf("对象删除后地址应失效，得到 %+v", download)
	}

	// 凭据写回：只有库里还是换取时用的旧值才写得进去，其他字段保留
	if changed, err := pg.PatchStorageConfigData(ctx, cfg.ID, "token", "tk", map[string]any{"token": "tk2"}); err != nil || !changed {
		t.Fatalf("旧值一致应写入：%v %v", changed, err)
	}
	if changed, err := pg.PatchStorageConfigData(ctx, cfg.ID, "token", "tk", map[string]any{"token": "tk3"}); err != nil || changed {
		t.Fatalf("旧值已变不应写入：%v %v", changed, err)
	}
	latest, err := pg.GetStorageConfigByID(ctx, cfg.ID)
	if err != nil || latest.ConfigData["token"] != "tk2" || latest.ConfigData["mount_path"] != "/移动云盘" {
		t.Fatalf("写回后的配置不对：%+v %v", latest, err)
	}
}
