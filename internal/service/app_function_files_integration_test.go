package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	functiondomain "aegis/internal/domain/appfunction"
	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// 函数文件：上传到对象存储（本地存储），脚本经 aegis.files 读到地址与摘要；同名上传替换并删掉旧对象；
// 文件名、大小、数量校验；删除。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestAppFunctionFilesIntegration
func TestAppFunctionFilesIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	log := zap.NewNop()
	const appID = int64(40730)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'function-files') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := pg.UpsertStorageConfig(ctx, storagedomain.Config{
		Scope: storagedomain.ScopeGlobal, Provider: storagedomain.ProviderLocal, ConfigName: "local-function-files",
		AccessMode: storagedomain.AccessPrivate, Enabled: true, IsDefault: true,
		ConfigData: map[string]any{"root_dir": root},
	}); err != nil {
		t.Fatal(err)
	}
	storage := NewStorageService(log, pg, nil, "test")
	storage.SetLinkSigningKey("master")
	svc := NewAppFunctionService(log, pg, "integration-root-secret")
	svc.SetScriptDeps(ScriptSDKDeps{
		Points:        NewPointsService(log, pg, nil),
		Vip:           NewVipService(log, pg),
		Notifications: &NotificationService{},
		Audit:         NewAuditService(log, pg),
	})
	svc.SetStorage(storage)

	fn, err := svc.CreateFunction(ctx, functiondomain.CreateFunctionInput{
		AppID: appID, Name: "catalog", Runtime: functiondomain.RuntimeScript, TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	source := `function handle(ctx) {
  var one = aegis.files.get(ctx.input.name);
  return { one: one, missing: aegis.files.get("nope.json"), all: aegis.files.list().map(function (f) { return f.name; }) };
}`
	if _, err := svc.CreateVersion(ctx, fn, functiondomain.CreateVersionInput{AppID: appID, FunctionID: fn.ID, Version: "1.0.0", Source: source}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ActivateVersion(ctx, appID, "catalog", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	upload := func(name, fileName string, body []byte, declared int64) (*functiondomain.File, error) {
		return svc.UploadFile(ctx, appID, "catalog", FunctionFileUploadInput{
			Name: name, FileName: fileName, ContentType: "application/json", ContentLength: declared,
			Content: bytes.NewReader(body), BaseURL: "https://aegis.example",
		})
	}
	digest := func(body []byte) string {
		sum := sha256.Sum256(body)
		return hex.EncodeToString(sum[:])
	}
	objects := func() int {
		count := 0
		_ = filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				count++
			}
			return nil
		})
		return count
	}

	v1 := []byte(`{"version":1}`)
	first, err := upload("", "vod.json", v1, int64(len(v1)))
	if err != nil {
		t.Fatalf("上传失败：%v", err)
	}
	if first.Name != "vod.json" || first.SHA256 != digest(v1) || first.Size != int64(len(v1)) || !strings.HasPrefix(first.URL, "https://aegis.example/") {
		t.Fatalf("文件信息不对：%+v", first)
	}
	if _, err := upload("novel.premium.json", "x.json", []byte(`[]`), 2); err != nil {
		t.Fatal(err)
	}
	v2 := []byte(`{"version":2,"more":true}`)
	second, err := upload("vod.json", "anything.json", v2, int64(len(v2)))
	if err != nil {
		t.Fatal(err)
	}
	if second.SHA256 != digest(v2) || second.URL == first.URL {
		t.Fatalf("同名上传应换成新对象：%+v", second)
	}
	if got := objects(); got != 2 {
		t.Fatalf("替换后旧对象应删除，存储里应剩 2 个对象，实际 %d", got)
	}

	// 校验：名称、大小、声明的大小与实际不符
	if _, err := upload("../escape.json", "a", v1, int64(len(v1))); errCode(err) != errCodeFunctionFileInvalid {
		t.Fatalf("非法文件名应被拒：%v", err)
	}
	if _, err := upload("big.json", "a", v1, functiondomain.MaxFileBytes+1); errCode(err) != errCodeFunctionFileInvalid {
		t.Fatalf("超过大小上限应被拒：%v", err)
	}
	if _, err := upload("short.json", "a", v1, int64(len(v1))+5); errCode(err) != errCodeFunctionFileInvalid {
		t.Fatalf("内容短于声明的大小应被拒：%v", err)
	}
	if got := objects(); got != 2 {
		t.Fatalf("被拒的上传不应留下对象，实际 %d", got)
	}

	// 脚本读到的就是最新一份
	id := insertTestUser(t, ctx, pool, appID, "files-alice", "0")
	result, err := svc.Invoke(ctx, appID, "catalog", uuid.NewString(), json.RawMessage(`{"name":"vod.json"}`),
		functiondomain.Caller{Type: functiondomain.CallerUser, UserID: &id})
	if err != nil {
		page, _ := svc.ListInvocations(ctx, appID, "catalog", functiondomain.InvocationQuery{})
		if page != nil && len(page.List) > 0 {
			t.Fatalf("调用失败：%v（%s）", err, page.List[0].ErrorMessage)
		}
		t.Fatal(err)
	}
	var out struct {
		One     map[string]any `json:"one"`
		Missing any            `json:"missing"`
		All     []string       `json:"all"`
	}
	if err := json.Unmarshal(result.Output, &out); err != nil {
		t.Fatal(err)
	}
	if out.One["sha256"] != digest(v2) || out.One["url"] != second.URL || out.One["size"].(float64) != float64(len(v2)) || out.Missing != nil {
		t.Fatalf("脚本读到的文件不对：%s", result.Output)
	}
	if strings.Join(out.All, ",") != "novel.premium.json,vod.json" {
		t.Fatalf("list 应按名称排序列出全部：%v", out.All)
	}

	// 删除
	if err := svc.DeleteFile(ctx, appID, "catalog", "vod.json"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteFile(ctx, appID, "catalog", "vod.json"); errCode(err) != errCodeFunctionFileNotFound {
		t.Fatalf("删过的文件再删应回 404：%v", err)
	}
	files, err := svc.ListFiles(ctx, appID, "catalog")
	if err != nil || len(files) != 1 || files[0].Name != "novel.premium.json" {
		t.Fatalf("删除后只剩一个：%v %+v", err, files)
	}
	if got := objects(); got != 1 {
		t.Fatalf("删除文件应删掉对象，实际剩 %d", got)
	}
}
