package service

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	storagedomain "aegis/internal/domain/storage"
	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// 四家网盘按各自的公开协议起一个本地服务，驱动走真实 HTTP。服务里保存文件内容，
// 断言看的是「写进去的能不能原样拿回来」和协议要求的签名、令牌、分片参数。

func testRedis(t *testing.T) *redislib.Client {
	t.Helper()
	server := miniredis.RunT(t)
	client := redislib.NewClient(&redislib.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return client
}

type fakeDriveFile struct {
	id, parent, name string
	folder           bool
	body             []byte
	created          int
}

// fakeDrive 按 ID 组织的文件树，三家网盘共用。
type fakeDrive struct {
	mu    sync.Mutex
	seq   int
	files map[string]*fakeDriveFile
	calls map[string]int
}

func newFakeDrive() *fakeDrive {
	return &fakeDrive{files: map[string]*fakeDriveFile{}, calls: map[string]int{}, seq: 100}
}

func (d *fakeDrive) hit(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls[name]++
}

func (d *fakeDrive) count(name string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls[name]
}

func (d *fakeDrive) add(parent, name string, folder bool, body []byte) *fakeDriveFile {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	file := &fakeDriveFile{id: strconv.Itoa(d.seq), parent: parent, name: name, folder: folder, body: body, created: d.seq}
	d.files[file.id] = file
	return file
}

func (d *fakeDrive) get(id string) *fakeDriveFile {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.files[id]
}

func (d *fakeDrive) remove(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.files, id)
}

func (d *fakeDrive) children(parent string) []*fakeDriveFile {
	d.mu.Lock()
	defer d.mu.Unlock()
	items := slices.DeleteFunc(slices.Collect(maps.Values(d.files)), func(f *fakeDriveFile) bool { return f.parent != parent })
	slices.SortFunc(items, func(a, b *fakeDriveFile) int { return b.created - a.created })
	return items
}

func (d *fakeDrive) named(name string) []*fakeDriveFile {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.DeleteFunc(slices.Collect(maps.Values(d.files)), func(f *fakeDriveFile) bool { return f.name != name })
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func readJSON(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	body := map[string]any{}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("读取请求失败：%v", err)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("%s 请求体不是 JSON：%s", r.URL.Path, raw)
		}
	}
	return body
}

// memoryConfigStore 保存在内存里的配置，读写语义与数据库一致：读出的是副本，按旧值比较后写入。
type memoryConfigStore struct {
	mu  sync.Mutex
	cfg storagedomain.Config
}

func (s *memoryConfigStore) GetStorageConfigByID(context.Context, int64) (*storagedomain.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.cfg
	item.ConfigData = maps.Clone(s.cfg.ConfigData)
	return &item, nil
}

func (s *memoryConfigStore) PatchStorageConfigData(_ context.Context, _ int64, key, expected string, patch map[string]any) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.ConfigData[key] != expected {
		return false, nil
	}
	maps.Copy(s.cfg.ConfigData, patch)
	return true, nil
}

func uploadText(t *testing.T, provider storageProvider, cfg *storagedomain.Config, key, content string) {
	t.Helper()
	stored, err := provider.Upload(context.Background(), cfg, storagedomain.UploadInput{
		ObjectKey: key, FileName: "f", ContentType: "text/plain", ContentLength: int64(len(content)), Content: strings.NewReader(content),
	})
	if err != nil {
		t.Fatalf("上传 %s 失败：%v", key, err)
	}
	sum := md5.Sum([]byte(content))
	if stored.Size != int64(len(content)) || stored.ETag != hex.EncodeToString(sum[:]) {
		t.Fatalf("上传结果不对：%+v", stored)
	}
}

func readObject(t *testing.T, provider storageProvider, cfg *storagedomain.Config, key string) string {
	t.Helper()
	reader, err := provider.Open(context.Background(), cfg, key)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", key, err)
	}
	defer reader.Body.Close()
	data, err := io.ReadAll(reader.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// exerciseDrive 写入 → 读回 → 覆盖 → 读回新内容 → 删除 → 不存在。
func exerciseDrive(t *testing.T, provider storageProvider, cfg *storagedomain.Config, drive *fakeDrive, large string) {
	t.Helper()
	ctx := context.Background()
	if _, err := provider.HealthCheck(ctx, cfg); err != nil {
		t.Fatalf("连通检测失败：%v", err)
	}
	const key = "apps/7/releases/包 v1.apk"
	uploadText(t, provider, cfg, key, large)
	if got := readObject(t, provider, cfg, key); got != large {
		t.Fatalf("读回的内容不一致：%d 字节，应为 %d 字节", len(got), len(large))
	}
	uploadText(t, provider, cfg, key, "second")
	if got := readObject(t, provider, cfg, key); got != "second" {
		t.Fatalf("覆盖后读到 %q", got)
	}
	if files := drive.named("包 v1.apk"); len(files) != 1 {
		t.Fatalf("覆盖后应只剩一个文件，实际 %d 个", len(files))
	}
	if folders := drive.named("releases"); len(folders) != 1 {
		t.Fatalf("目录不应重复创建，实际 %d 个", len(folders))
	}

	// 目录在网盘客户端里被删掉重来：缓存里的 ID 失效后要能自己恢复。
	for _, name := range []string{"apps", "7", "releases", "包 v1.apk"} {
		for _, file := range drive.named(name) {
			drive.remove(file.id)
		}
	}
	if _, err := provider.Open(ctx, cfg, key); !isStorageObjectNotFound(err) {
		t.Fatalf("文件已不在，应报不存在：%v", err)
	}
	uploadText(t, provider, cfg, key, "third")
	if got := readObject(t, provider, cfg, key); got != "third" {
		t.Fatalf("重建目录后读到 %q", got)
	}

	deleter := provider.(storageObjectDeleter)
	if err := deleter.Delete(ctx, cfg, key); err != nil {
		t.Fatalf("删除失败：%v", err)
	}
	if err := deleter.Delete(ctx, cfg, key); err != nil {
		t.Fatalf("重复删除不应报错：%v", err)
	}
	if _, err := provider.Open(ctx, cfg, key); !isStorageObjectNotFound(err) {
		t.Fatalf("删除后应报不存在：%v", err)
	}
}

/* ── 123 云盘 ── */

type fakePan123 struct {
	*fakeDrive
	t       *testing.T
	token   string
	slices  map[string]map[int][]byte
	pending map[string]map[string]any
	limited bool
	polled  map[string]bool
	server  *httptest.Server
}

func newFakePan123(t *testing.T) *fakePan123 {
	fake := &fakePan123{fakeDrive: newFakeDrive(), t: t, token: "token-1", slices: map[string]map[int][]byte{}, pending: map[string]map[string]any{}, polled: map[string]bool{}}
	fake.server = httptest.NewServer(fake)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakePan123) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hit(r.URL.Path)
	ok := func(data any) { writeJSON(w, 200, map[string]any{"code": 0, "message": "ok", "data": data}) }
	fail := func(code int, message string) { writeJSON(w, 200, map[string]any{"code": code, "message": message}) }
	if strings.HasPrefix(r.URL.Path, "/dl/") {
		file := f.get(strings.TrimPrefix(r.URL.Path, "/dl/"))
		if file == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(file.body)
		return
	}
	if r.Header.Get("Platform") != "open_platform" {
		f.t.Errorf("%s 缺少 Platform 头", r.URL.Path)
	}
	if r.URL.Path == "/api/v1/access_token" {
		body := readJSON(f.t, r)
		if body["clientID"] != "cid" || body["clientSecret"] != "secret" {
			fail(1, "凭据错误")
			return
		}
		ok(map[string]any{"accessToken": f.token, "expiredAt": time.Now().Add(24 * time.Hour).Format(time.RFC3339)})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		fail(401, "token 无效")
		return
	}
	switch r.URL.Path {
	case "/api/v1/user/info":
		ok(map[string]any{"uid": 42, "spaceUsed": 1, "spacePermanent": 10, "spaceTemp": 5})
	case "/api/v2/file/list":
		if !f.limited {
			f.limited = true
			fail(429, "请求过快")
			return
		}
		items := []map[string]any{}
		for _, file := range f.children(r.URL.Query().Get("parentFileId")) {
			id, _ := strconv.Atoi(file.id)
			kind := 0
			if file.folder {
				kind = 1
			}
			items = append(items, map[string]any{"fileId": id, "filename": file.name, "type": kind, "size": len(file.body), "trashed": 0})
			// 回收站里的同名文件，驱动应当忽略
			items = append(items, map[string]any{"fileId": id + 100000, "filename": file.name, "type": kind, "trashed": 1})
		}
		ok(map[string]any{"lastFileId": -1, "fileList": items})
	case "/upload/v1/file/mkdir":
		body := readJSON(f.t, r)
		dir := f.add(fmt.Sprint(body["parentID"]), body["name"].(string), true, nil)
		id, _ := strconv.Atoi(dir.id)
		ok(map[string]any{"dirID": id})
	case "/upload/v2/file/create":
		body := readJSON(f.t, r)
		if body["duplicate"] != float64(2) {
			f.t.Errorf("同名文件应覆盖：%v", body["duplicate"])
		}
		parent := strconv.FormatInt(int64(body["parentFileId"].(float64)), 10)
		if parent != "0" && f.get(parent) == nil {
			fail(5066, "目录不存在")
			return
		}
		f.mu.Lock()
		id := fmt.Sprintf("pre-%d", len(f.pending)+1)
		f.pending[id] = body
		f.slices[id] = map[int][]byte{}
		f.mu.Unlock()
		ok(map[string]any{"fileID": 0, "preuploadID": id, "reuse": false, "sliceSize": 8, "servers": []string{f.server.URL}})
	case "/upload/v2/file/slice":
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			f.t.Errorf("分片表单无效：%v", err)
			return
		}
		file, _, err := r.FormFile("slice")
		if err != nil {
			f.t.Errorf("分片缺少文件：%v", err)
			return
		}
		data, _ := io.ReadAll(file)
		sum := md5.Sum(data)
		if r.FormValue("sliceMD5") != hex.EncodeToString(sum[:]) {
			f.t.Errorf("分片 %s 的 MD5 不对", r.FormValue("sliceNo"))
		}
		number, _ := strconv.Atoi(r.FormValue("sliceNo"))
		f.mu.Lock()
		f.slices[r.FormValue("preuploadID")][number] = data
		f.mu.Unlock()
		ok(nil)
	case "/upload/v2/file/upload_complete":
		id := readJSON(f.t, r)["preuploadID"].(string)
		f.mu.Lock()
		first := !f.polled[id]
		f.polled[id] = true
		meta, parts := f.pending[id], f.slices[id]
		f.mu.Unlock()
		if first {
			fail(20103, "文件正在校验中")
			return
		}
		var body []byte
		for number := 1; number <= len(parts); number++ {
			body = append(body, parts[number]...)
		}
		sum := md5.Sum(body)
		if meta["etag"] != hex.EncodeToString(sum[:]) || meta["size"] != float64(len(body)) {
			f.t.Errorf("合并后的内容与声明不一致：%d 字节", len(body))
		}
		parent := strconv.FormatInt(int64(meta["parentFileId"].(float64)), 10)
		for _, file := range f.children(parent) {
			if file.name == meta["filename"] {
				f.remove(file.id)
			}
		}
		file := f.add(parent, meta["filename"].(string), false, body)
		fileID, _ := strconv.Atoi(file.id)
		ok(map[string]any{"completed": true, "fileID": fileID})
	case "/api/v1/file/download_info", "/api/v1/direct-link/url":
		id := firstNonEmpty(r.URL.Query().Get("fileId"), r.URL.Query().Get("fileID"))
		if f.get(id) == nil {
			fail(5066, "文件不存在")
			return
		}
		link := f.server.URL + "/dl/" + id
		ok(map[string]any{"downloadUrl": link, "url": link})
	case "/api/v1/file/trash":
		for _, id := range readJSON(f.t, r)["fileIDs"].([]any) {
			f.remove(strconv.Itoa(int(id.(float64))))
		}
		ok(nil)
	default:
		f.t.Errorf("未预期的请求 %s", r.URL.Path)
	}
}

// unlimited 测试不等真实的每秒限额。
func unlimitedPan123(driver *pan123Driver) *pan123Driver {
	driver.pollInterval = time.Millisecond
	driver.unlimited = true
	return driver
}

func TestPan123DriveRoundTrip(t *testing.T) {
	fake := newFakePan123(t)
	redis := testRedis(t)
	driver := unlimitedPan123(newPan123Driver(http.DefaultClient, newStorageCredentials(zap.NewNop(), nil, redis, "test")))
	driver.baseURL = fake.server.URL
	provider := newDriveProvider(driver, http.DefaultClient, redis, "test")
	cfg := &storagedomain.Config{ID: 9, Provider: storagedomain.ProviderPan123, ConfigData: map[string]any{"client_id": "cid", "client_secret": "secret"}}
	exerciseDrive(t, provider, cfg, fake.fakeDrive, "0123456789abcdefXYZ")
	if fake.count("/api/v1/access_token") != 1 {
		t.Fatalf("令牌应复用，实际登录 %d 次", fake.count("/api/v1/access_token"))
	}

	// 令牌被对方作废：重新登录后继续。
	fake.mu.Lock()
	fake.token = "token-2"
	fake.mu.Unlock()
	uploadText(t, provider, cfg, "after.txt", "ok")
	if fake.count("/api/v1/access_token") != 2 {
		t.Fatalf("令牌失效后应重新登录一次，实际 %d 次", fake.count("/api/v1/access_token"))
	}

	cfg.ConfigData["direct_link"] = true
	cfg.ConfigData["direct_link_secret"] = "key"
	link, err := provider.DirectLink(context.Background(), cfg, "after.txt", directLinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := neturl.Parse(link.URL)
	parts := strings.Split(parsed.Query().Get("auth_key"), "-")
	if len(parts) != 4 || parts[2] != "42" {
		t.Fatalf("直链鉴权参数不对：%s", link.URL)
	}
	sum := md5.Sum([]byte(parsed.Path + "-" + parts[0] + "-" + parts[1] + "-42-key"))
	if parts[3] != hex.EncodeToString(sum[:]) {
		t.Fatalf("直链签名不对：%s", link.URL)
	}
}

/* ── 阿里云盘 ── */

type fakeAlipan struct {
	*fakeDrive
	t       *testing.T
	refresh string
	access  string
	rounds  int
	pending map[string]map[string]any
	parts   map[string][]byte
	expired bool
	server  *httptest.Server
}

func alipanToken(t *testing.T, subject string, round int) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: subject, ID: strconv.Itoa(round)}).SignedString([]byte("k"))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func newFakeAlipan(t *testing.T) *fakeAlipan {
	fake := &fakeAlipan{fakeDrive: newFakeDrive(), t: t, refresh: alipanToken(t, "user-a", 0), pending: map[string]map[string]any{}, parts: map[string][]byte{}}
	fake.server = httptest.NewServer(fake)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeAlipan) partURLs(fileID string, parts []any) []map[string]any {
	urls := []map[string]any{}
	for _, part := range parts {
		number := int(part.(map[string]any)["part_number"].(float64))
		urls = append(urls, map[string]any{"part_number": number, "upload_url": fmt.Sprintf("%s/put/%s/%d", f.server.URL, fileID, number)})
	}
	return urls
}

func (f *fakeAlipan) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hit(r.URL.Path)
	fail := func(status int, code string) { writeJSON(w, status, map[string]any{"code": code, "message": code}) }
	switch {
	case strings.HasPrefix(r.URL.Path, "/dl/"):
		file := f.get(strings.TrimPrefix(r.URL.Path, "/dl/"))
		if file == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(file.body)
		return
	case strings.HasPrefix(r.URL.Path, "/put/"):
		if r.Header.Get("Authorization") != "" {
			f.t.Error("上传地址不应带登录令牌")
		}
		if !f.expired {
			// 第一次上传时地址已过期，驱动应换新地址重传
			f.expired = true
			w.WriteHeader(http.StatusForbidden)
			return
		}
		data, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.parts[strings.TrimPrefix(r.URL.Path, "/put/")] = data
		f.mu.Unlock()
		return
	}
	body := readJSON(f.t, r)
	if r.URL.Path == "/oauth/access_token" {
		if body["refresh_token"] != f.refresh {
			fail(400, "InvalidParameter.RefreshToken")
			return
		}
		f.rounds++
		f.refresh = alipanToken(f.t, "user-a", f.rounds)
		f.access = fmt.Sprintf("access-%d", f.rounds)
		writeJSON(w, 200, map[string]any{"access_token": f.access, "refresh_token": f.refresh, "expires_in": 7200})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+f.access {
		fail(401, "AccessTokenInvalid")
		return
	}
	if strings.Contains(r.URL.Path, "/openFile/") && body["drive_id"] != "res" {
		f.t.Errorf("%s 的空间不对：%v", r.URL.Path, body["drive_id"])
	}
	switch strings.TrimPrefix(r.URL.Path, "/adrive/v1.0/") {
	case "user/getDriveInfo":
		writeJSON(w, 200, map[string]any{"default_drive_id": "def", "resource_drive_id": "res"})
	case "user/getSpaceInfo":
		writeJSON(w, 200, map[string]any{"personal_space_info": map[string]any{"total_size": 10, "used_size": 1}})
	case "openFile/list":
		items := []map[string]any{}
		for _, file := range f.children(body["parent_file_id"].(string)) {
			kind := "file"
			if file.folder {
				kind = "folder"
			}
			items = append(items, map[string]any{"file_id": file.id, "name": file.name, "type": kind, "size": len(file.body)})
		}
		writeJSON(w, 200, map[string]any{"items": items, "next_marker": ""})
	case "openFile/create":
		parent := body["parent_file_id"].(string)
		if parent != "root" && f.get(parent) == nil {
			fail(404, "NotFound.ParentFileId")
			return
		}
		if body["type"] == "folder" {
			writeJSON(w, 200, map[string]any{"file_id": f.add(parent, body["name"].(string), true, nil).id})
			return
		}
		f.mu.Lock()
		f.seq++
		id := "up-" + strconv.Itoa(f.seq)
		f.pending[id] = body
		f.mu.Unlock()
		writeJSON(w, 200, map[string]any{"file_id": id, "upload_id": "u-" + id, "part_info_list": f.partURLs(id, body["part_info_list"].([]any))})
	case "openFile/getUploadUrl":
		writeJSON(w, 200, map[string]any{"part_info_list": f.partURLs(body["file_id"].(string), body["part_info_list"].([]any))})
	case "openFile/complete":
		id := body["file_id"].(string)
		f.mu.Lock()
		meta := f.pending[id]
		var data []byte
		for number := 1; number <= len(meta["part_info_list"].([]any)); number++ {
			data = append(data, f.parts[fmt.Sprintf("%s/%d", id, number)]...)
		}
		f.seq++
		f.files[id] = &fakeDriveFile{id: id, parent: meta["parent_file_id"].(string), name: meta["name"].(string), body: data, created: f.seq}
		f.mu.Unlock()
		writeJSON(w, 200, map[string]any{"file_id": id})
	case "openFile/getDownloadUrl":
		if f.get(body["file_id"].(string)) == nil {
			fail(404, "NotFound.FileId")
			return
		}
		writeJSON(w, 200, map[string]any{"url": f.server.URL + "/dl/" + body["file_id"].(string)})
	case "openFile/recyclebin/trash":
		f.remove(body["file_id"].(string))
		w.WriteHeader(http.StatusAccepted)
	default:
		f.t.Errorf("未预期的请求 %s", r.URL.Path)
	}
}

func TestAlipanDriveRoundTrip(t *testing.T) {
	fake := newFakeAlipan(t)
	redis := testRedis(t)
	credentials := newStorageCredentials(zap.NewNop(), nil, redis, "test")
	driver := newAlipanDriver(http.DefaultClient, credentials)
	driver.baseURL = fake.server.URL
	provider := newDriveProvider(driver, http.DefaultClient, redis, "test")
	cfg := &storagedomain.Config{ID: 9, Provider: storagedomain.ProviderAlipan, ConfigData: map[string]any{
		"client_id": "cid", "client_secret": "secret", "refresh_token": fake.refresh, "drive_type": "resource",
	}}
	store := &memoryConfigStore{cfg: storagedomain.Config{ID: 9, Provider: cfg.Provider, ConfigData: maps.Clone(cfg.ConfigData)}}
	credentials.store = store
	exerciseDrive(t, provider, cfg, fake.fakeDrive, "阿里云盘内容")
	if fake.count("/adrive/v1.0/openFile/getUploadUrl") == 0 {
		t.Fatal("上传地址失效后应换新地址")
	}
	if fake.rounds != 1 || store.cfg.ConfigData["refresh_token"] != fake.refresh {
		t.Fatalf("换新的 Refresh Token 应写回配置，登录 %d 次", fake.rounds)
	}
	// 令牌被作废：用写回的新凭据再换一次，手里拿着旧配置的调用方也不受影响。
	fake.access = "revoked"
	uploadText(t, provider, cfg, "after.txt", "ok")
	if fake.rounds != 2 || store.cfg.ConfigData["refresh_token"] != fake.refresh {
		t.Fatalf("应再换一次并写回，登录 %d 次", fake.rounds)
	}
}

func TestAlipanPartsCoverWholeFile(t *testing.T) {
	for _, size := range []int64{0, 1, alipanPartSize, alipanPartSize + 1, alipanPartSize*alipanMaxParts + 1} {
		partSize, parts := alipanParts(size)
		if len(parts) == 0 || len(parts) > alipanMaxParts || partSize*int64(len(parts)) < size {
			t.Errorf("%d 字节分成 %d 片，每片 %d 字节", size, len(parts), partSize)
		}
	}
}

/* ── OpenList ── */

func TestOpenListRoundTrip(t *testing.T) {
	var mu sync.Mutex
	files := map[string][]byte{}
	folders := map[string]bool{"/": true}
	token, logins := "jwt-1", 0
	seen := http.Header{}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		ok := func(data any) { writeJSON(w, 200, map[string]any{"code": 200, "message": "success", "data": data}) }
		fail := func(code int, message string) {
			writeJSON(w, 200, map[string]any{"code": code, "message": message, "data": nil})
		}
		if name, found := strings.CutPrefix(r.URL.Path, "/raw"); found {
			_, _ = w.Write(files[name])
			return
		}
		if r.URL.Path == "/api/auth/login" {
			body := readJSON(t, r)
			if body["username"] != "admin" || body["password"] != "pass" {
				fail(400, "password is incorrect")
				return
			}
			logins++
			ok(map[string]any{"token": token})
			return
		}
		if r.Header.Get("Authorization") != token {
			fail(401, "token is expired")
			return
		}
		switch r.URL.Path {
		case "/api/fs/get":
			seen = r.Header.Clone()
			name := readJSON(t, r)["path"].(string)
			body, isFile := files[name]
			switch {
			case isFile:
				ok(map[string]any{"name": name, "size": len(body), "raw_url": server.URL + "/raw" + (&neturl.URL{Path: name}).EscapedPath()})
			case folders[name]:
				ok(map[string]any{"name": name, "is_dir": true, "provider": "Local"})
			default:
				fail(500, "failed get obj: object not found")
			}
		case "/api/fs/mkdir":
			folders[readJSON(t, r)["path"].(string)] = true
			ok(nil)
		case "/api/fs/put":
			name, err := neturl.PathUnescape(r.Header.Get("File-Path"))
			if err != nil || r.Method != http.MethodPut || r.Header.Get("Overwrite") != "true" {
				t.Errorf("上传请求不对：%s %v", r.Method, r.Header)
			}
			body, _ := io.ReadAll(r.Body)
			if int64(len(body)) != r.ContentLength {
				t.Errorf("Content-Length %d 与内容 %d 不一致", r.ContentLength, len(body))
			}
			files[name] = body
			ok(nil)
		case "/api/fs/remove":
			body := readJSON(t, r)
			name := body["dir"].(string) + "/" + body["names"].([]any)[0].(string)
			if _, found := files[name]; !found {
				fail(500, "object not found")
				return
			}
			delete(files, name)
			ok(nil)
		default:
			t.Errorf("未预期的请求 %s", r.URL.Path)
		}
	}))
	defer server.Close()

	provider := newOpenListProvider(http.DefaultClient, newStorageCredentials(zap.NewNop(), nil, testRedis(t), "test"))
	cfg := &storagedomain.Config{ID: 3, Provider: storagedomain.ProviderOpenList, ConfigData: map[string]any{
		"endpoint": strings.Replace(server.URL, "127.0.0.1", "localhost", 1), "username": "admin", "password": "pass", "mount_path": "/移动云盘/aegis",
	}}
	ctx := context.Background()
	health, err := provider.HealthCheck(ctx, cfg)
	if err != nil || health["folderCreated"] != true {
		t.Fatalf("写入目录应自动建好：%v %v", health, err)
	}
	uploadText(t, provider, cfg, "a/包 1.txt", "hello")
	if got := readObject(t, provider, cfg, "a/包 1.txt"); got != "hello" {
		t.Fatalf("读到 %q", got)
	}
	if logins != 1 {
		t.Fatalf("登录状态应复用，实际登录 %d 次", logins)
	}

	mu.Lock()
	token = "jwt-2"
	mu.Unlock()
	link, err := provider.(directLinkProvider).DirectLink(ctx, cfg, "a/包 1.txt", directLinkOptions{ClientIP: "203.0.113.9", UserAgent: "Voyage/1"})
	if err != nil {
		t.Fatalf("登录过期后应重新登录：%v", err)
	}
	if !link.PerClient || seen.Get("User-Agent") != "Voyage/1" || seen.Get("X-Forwarded-For") != "203.0.113.9" {
		t.Fatalf("解析直链时应带上访问者信息：%+v %v", link, seen)
	}
	deleter := provider.(storageObjectDeleter)
	for range 2 {
		if err := deleter.Delete(ctx, cfg, "a/包 1.txt"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := provider.Open(ctx, cfg, "a/包 1.txt"); !isStorageObjectNotFound(err) {
		t.Fatalf("删除后应报不存在：%v", err)
	}
}

/* ── 移动云盘 ── */

type fakeYun139 struct {
	*fakeDrive
	t       *testing.T
	auth    string
	renewed string
	pending map[string]map[string]any
	parts   map[string][]byte
	expired bool
	server  *httptest.Server
}

func yun139Credential(expires time.Time, tag string) string {
	return base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "pc:13800000000:%s|1|RCS|%d|sig", tag, expires.UnixMilli()))
}

func (f *fakeYun139) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hit(r.URL.Path)
	ok := func(data any) {
		writeJSON(w, 200, map[string]any{"success": true, "code": "0000", "message": "ok", "data": data})
	}
	fail := func(code string) { writeJSON(w, 200, map[string]any{"success": false, "code": code, "message": code}) }
	switch {
	case strings.HasPrefix(r.URL.Path, "/dl/"):
		file := f.get(strings.TrimPrefix(r.URL.Path, "/dl/"))
		if file == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(file.body)
		return
	case strings.HasPrefix(r.URL.Path, "/put/"):
		if !f.expired {
			f.expired = true
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "<Error><Code>AccessDenied</Code><Message>Request has expired</Message></Error>")
			return
		}
		data, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.parts[strings.TrimPrefix(r.URL.Path, "/put/")] = data
		f.mu.Unlock()
		return
	case r.URL.Path == "/renew":
		decoded, _ := base64.StdEncoding.DecodeString(f.renewed)
		_, _ = fmt.Fprintf(w, "<root><return>0</return><token>%s</token></root>", strings.SplitN(string(decoded), ":", 3)[2])
		f.auth = f.renewed
		return
	}
	raw, _ := io.ReadAll(r.Body)
	sign := strings.Split(r.Header.Get("mcloud-sign"), ",")
	if len(sign) != 3 || sign[2] != yun139Sign(string(raw), sign[0], sign[1]) {
		f.t.Errorf("%s 的签名不对：%v", r.URL.Path, sign)
	}
	if r.Header.Get("Authorization") != "Basic "+f.auth {
		fail("05050001")
		return
	}
	body := map[string]any{}
	if err := json.Unmarshal(raw, &body); err != nil {
		f.t.Errorf("请求体不是 JSON：%s", raw)
	}
	parts := func(id string, items []any) []map[string]any {
		urls := []map[string]any{}
		for _, item := range items {
			number := int(item.(map[string]any)["partNumber"].(float64))
			urls = append(urls, map[string]any{"partNumber": number, "uploadUrl": fmt.Sprintf("%s/put/%s/%d", f.server.URL, id, number)})
		}
		return urls
	}
	switch r.URL.Path {
	case "/route":
		ok(map[string]any{"routePolicyList": []map[string]any{{"modName": "group", "httpsUrl": "https://x"}, {"modName": "personal", "httpsUrl": f.server.URL + "/hcy"}}})
	case "/hcy/file/list":
		items := []map[string]any{}
		for _, file := range f.children(body["parentFileId"].(string)) {
			kind := "file"
			if file.folder {
				kind = "folder"
			}
			items = append(items, map[string]any{"fileId": file.id, "name": file.name, "type": kind, "size": len(file.body)})
		}
		ok(map[string]any{"items": items})
	case "/hcy/file/create":
		parent := body["parentFileId"].(string)
		if parent != "/" && f.get(parent) == nil {
			fail("04010001")
			return
		}
		name := body["name"].(string)
		if body["type"] == "folder" {
			ok(map[string]any{"fileId": f.add(parent, name, true, nil).id, "fileName": name})
			return
		}
		for _, file := range f.children(parent) {
			if file.name == name {
				body["name"] = "副本 " + name
			}
		}
		f.mu.Lock()
		f.seq++
		id := "up-" + strconv.Itoa(f.seq)
		f.pending[id] = body
		f.mu.Unlock()
		ok(map[string]any{"fileId": id, "uploadId": "u", "fileName": body["name"], "partInfos": parts(id, body["partInfos"].([]any))})
	case "/hcy/file/getUploadUrl":
		ok(map[string]any{"partInfos": parts(body["fileId"].(string), body["partInfos"].([]any))})
	case "/hcy/file/complete":
		id := body["fileId"].(string)
		f.mu.Lock()
		meta := f.pending[id]
		f.seq++
		f.files[id] = &fakeDriveFile{id: id, parent: meta["parentFileId"].(string), name: meta["name"].(string), body: f.parts[id+"/1"], created: f.seq}
		f.mu.Unlock()
		ok(nil)
	case "/hcy/file/update":
		file := f.get(body["fileId"].(string))
		f.mu.Lock()
		file.name = body["name"].(string)
		f.mu.Unlock()
		ok(nil)
	case "/hcy/file/getDownloadUrl":
		id := body["fileId"].(string)
		if f.get(id) == nil {
			fail("04010002")
			return
		}
		ok(map[string]any{"url": f.server.URL + "/dl/" + id})
	case "/hcy/recyclebin/batchTrash":
		for _, id := range body["fileIds"].([]any) {
			f.remove(id.(string))
		}
		ok(nil)
	default:
		f.t.Errorf("未预期的请求 %s", r.URL.Path)
	}
}

func TestYun139DriveRoundTrip(t *testing.T) {
	// 凭据还剩 5 天：第一次使用就应换新并写回。
	old := yun139Credential(time.Now().Add(5*24*time.Hour), "old")
	fake := &fakeYun139{fakeDrive: newFakeDrive(), t: t, auth: old, renewed: yun139Credential(time.Now().Add(30*24*time.Hour), "new"),
		pending: map[string]map[string]any{}, parts: map[string][]byte{}}
	fake.server = httptest.NewServer(fake)
	defer fake.server.Close()
	redis := testRedis(t)
	credentials := newStorageCredentials(zap.NewNop(), nil, redis, "test")
	driver := newYun139Driver(http.DefaultClient, credentials)
	driver.routeURL, driver.refreshURL = fake.server.URL+"/route", fake.server.URL+"/renew"
	provider := newDriveProvider(driver, http.DefaultClient, redis, "test")
	cfg := &storagedomain.Config{ID: 5, Provider: storagedomain.ProviderYun139, ConfigData: map[string]any{"authorization": "Basic " + old}}
	store := &memoryConfigStore{cfg: storagedomain.Config{ID: 5, Provider: cfg.Provider, ConfigData: maps.Clone(cfg.ConfigData)}}
	credentials.store = store
	exerciseDrive(t, provider, cfg, fake.fakeDrive, "移动云盘 & <内容>")
	if store.cfg.ConfigData["authorization"] != fake.renewed || fake.count("/renew") != 1 {
		t.Fatalf("凭据应换新一次并写回，实际 %d 次", fake.count("/renew"))
	}
	if fake.count("/hcy/file/getUploadUrl") == 0 {
		t.Fatal("上传地址过期后应换新地址")
	}
}

func TestParseYun139Authorization(t *testing.T) {
	expires := time.Now().Add(20 * 24 * time.Hour).UnixMilli()
	raw := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "pc:13800000000:abc|1|RCS|%d|sig", expires))
	for _, text := range []string{raw, "Basic " + raw, "  Basic " + raw + "\n"} {
		auth, err := parseYun139Authorization(text)
		if err != nil {
			t.Fatalf("%q：%v", text, err)
		}
		if auth.expiresAt.UnixMilli() != expires {
			t.Fatalf("到期时间不对：%s", auth.expiresAt)
		}
	}
	for _, text := range []string{"", "not base64 !!", base64.StdEncoding.EncodeToString([]byte("pc:only"))} {
		if _, err := parseYun139Authorization(text); err == nil {
			t.Errorf("%q 应被拒绝", text)
		}
	}
}

/* ── 公共部分 ── */

func TestStorageCredentialsShareOneExchange(t *testing.T) {
	credentials := newStorageCredentials(zap.NewNop(), nil, testRedis(t), "test")
	cfg := &storagedomain.Config{ID: 1, Provider: "x", ConfigData: map[string]any{"secret": "s"}}
	var mu sync.Mutex
	exchanges := 0
	exchange := func(context.Context, *storagedomain.Config, string) (*driveSession, error) {
		mu.Lock()
		defer mu.Unlock()
		exchanges++
		time.Sleep(20 * time.Millisecond)
		return &driveSession{Access: fmt.Sprintf("t%d", exchanges), ExpiresAt: time.Now().Add(time.Hour)}, nil
	}
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			if token, err := credentials.Token(context.Background(), cfg, "secret", "", exchange); err != nil || token != "t1" {
				t.Errorf("token=%q err=%v", token, err)
			}
		})
	}
	group.Wait()
	if exchanges != 1 {
		t.Fatalf("并发取令牌应只换一次，实际 %d 次", exchanges)
	}
	// 20 个请求同时发现 t1 失效，也只换一次。
	for range 20 {
		group.Go(func() {
			if token, err := credentials.Token(context.Background(), cfg, "secret", "t1", exchange); err != nil || token != "t2" {
				t.Errorf("token=%q err=%v", token, err)
			}
		})
	}
	group.Wait()
	if exchanges != 2 {
		t.Fatalf("应只再换一次，实际共 %d 次", exchanges)
	}
	// 管理员换了长期凭据：旧令牌不能再用。
	cfg.ConfigData["secret"] = "new"
	if token, _ := credentials.Token(context.Background(), cfg, "secret", "", exchange); token != "t3" {
		t.Fatalf("换凭据后仍在用旧令牌 %q", token)
	}
}

func TestNewDriveContentRejectsTruncatedInput(t *testing.T) {
	if _, err := newDriveContent(strings.NewReader("abc"), 5); err == nil {
		t.Fatal("内容比声明的短，应拒绝")
	}
	content, err := newDriveContent(io.MultiReader(strings.NewReader("abc"), strings.NewReader("def")), 6)
	if err != nil {
		t.Fatal(err)
	}
	defer content.cleanup()
	section, err := content.Section(2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := io.ReadAll(section); string(data) != "cde" {
		t.Fatalf("读到 %q", data)
	}
	_ = section.Close()
	if _, err := section.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("关闭后不应再读：%v", err)
	}
}
