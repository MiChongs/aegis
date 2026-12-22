package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	storagedomain "aegis/internal/domain/storage"
)

// redirectTransport 把官方域名的请求转到本机的模拟服务。
type redirectTransport struct{ target *url.URL }

func (t redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = t.target.Scheme, t.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// 超过单次上限的文件走上传会话，每段的偏移与长度首尾相接。
func TestDropboxUploadSplitsLargeFiles(t *testing.T) {
	const key = "发布/安装包 😀.apk"
	for name, total := range map[string]int64{"小文件": 1 << 20, "大文件": dropboxSingleUploadLimit + 1} {
		t.Run(name, func(t *testing.T) {
			var received int64
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				header := r.Header.Get("Dropbox-API-Arg")
				for _, b := range []byte(header) {
					if b >= 0x7f {
						t.Errorf("请求头含非 ASCII 字节：%q", header)
						break
					}
				}
				var arg struct {
					Path   string `json:"path"`
					Cursor struct {
						SessionID string `json:"session_id"`
						Offset    int64  `json:"offset"`
					} `json:"cursor"`
					Commit struct {
						Path string `json:"path"`
					} `json:"commit"`
				}
				if err := json.Unmarshal([]byte(header), &arg); err != nil {
					t.Errorf("参数不是 JSON：%v", err)
				}
				endpoint := r.URL.Path[len("/2/files/"):]
				calls = append(calls, endpoint)
				if arg.Cursor.Offset != received {
					t.Errorf("%s 偏移 %d，已收到 %d", endpoint, arg.Cursor.Offset, received)
				}
				n, _ := io.Copy(io.Discard, r.Body)
				received += n
				switch endpoint {
				case "upload_session/start":
					_, _ = io.WriteString(w, `{"session_id":"s1"}`)
				case "upload_session/append_v2":
					_, _ = io.WriteString(w, `null`)
				case "upload", "upload_session/finish":
					if got := arg.Path + arg.Commit.Path; got != "/"+key {
						t.Errorf("路径 = %q", got)
					}
					_ = json.NewEncoder(w).Encode(map[string]string{"id": "id:1", "path_display": "/" + key})
				}
			}))
			defer server.Close()
			target, _ := url.Parse(server.URL)
			provider := &dropboxProvider{httpClient: &http.Client{Transport: redirectTransport{target}}}
			stored, err := provider.Upload(context.Background(),
				&storagedomain.Config{ConfigData: map[string]any{"access_token": "t"}},
				storagedomain.UploadInput{ObjectKey: key, ContentLength: total, Content: io.LimitReader(zeroReader{}, total)})
			if err != nil {
				t.Fatal(err)
			}
			if received != total || stored.Key != key {
				t.Fatalf("收到 %d / %d，key=%q", received, total, stored.Key)
			}
			if wantSession := total > dropboxSingleUploadLimit; wantSession != (calls[0] == "upload_session/start") {
				t.Fatalf("调用顺序 = %v", calls)
			}
		})
	}
}
