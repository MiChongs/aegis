package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	appdomain "aegis/internal/domain/app"
	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 安装包分片上传：两个实例轮流收分片、断点续传、片大小中途变化、校验值不符、中断后接管、取消与清理。
// 运行方式同 TestStorageLinkIntegration。
func TestReleaseUploadIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wantCode := func(err error, code int) {
		t.Helper()
		if appErr, ok := errors.AsType[*apperrors.AppError](err); !ok || appErr.Code != code {
			t.Fatalf("应报 %d，得到 %v", code, err)
		}
	}
	_, err := pg.UpsertStorageConfig(ctx, storagedomain.Config{Scope: storagedomain.ScopeGlobal, Provider: storagedomain.ProviderLocal,
		ConfigName: "local-test", AccessMode: storagedomain.AccessPrivate, Enabled: true, IsDefault: true, ProxyDownload: true,
		ConfigData: map[string]any{"root_dir": t.TempDir()}})
	must(err)
	storage := NewStorageService(zap.NewNop(), pg, nil, "test")
	replica := func() *ReleaseService {
		svc := NewReleaseService(zap.NewNop(), pg, nil, time.UTC)
		svc.SetStorageService(storage)
		return svc
	}
	a, b := replica(), replica()
	const appID, base = int64(10000), "https://aegis.example.com"

	content := make([]byte, 3<<20+123)
	_, _ = rand.Read(content)
	digest := sha256.Sum256(content)
	input := ReleaseUploadInput{FileName: "app-arm64-v8a.apk", FileSize: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}
	put := func(svc *ReleaseService, id string, offset, size int64) error {
		return svc.SaveUploadPart(ctx, appID, id, offset, size, bytes.NewReader(content[offset:offset+size]))
	}
	finish := func(svc *ReleaseService, id string) *ReleaseUploadView {
		t.Helper()
		_, err := svc.CompleteUpload(ctx, appID, base, id)
		must(err)
		svc.background.Wait()
		view, err := b.UploadStatus(ctx, appID, id)
		must(err)
		return view
	}

	bad := input
	bad.SHA256 = "abc"
	_, err = a.OpenUpload(ctx, appID, bad)
	wantCode(err, 40000)
	big := input
	big.FileSize = releaseAssetMaxSize + 1
	_, err = a.OpenUpload(ctx, appID, big)
	wantCode(err, 40045)

	session, err := a.OpenUpload(ctx, appID, input)
	must(err)
	must(put(a, session.ID, 0, 2<<20))
	_, err = a.CompleteUpload(ctx, appID, base, session.ID)
	wantCode(err, 40047)
	wantCode(put(a, "missing", 0, 1), 40483)
	wantCode(a.SaveUploadPart(ctx, appID, session.ID, input.FileSize-1, 2, bytes.NewReader([]byte{1, 2})), 40000)
	wantCode(a.SaveUploadPart(ctx, appID, session.ID, 2<<20, 10, bytes.NewReader([]byte{1})), 40046)
	if _, err := b.UploadStatus(ctx, appID+1, session.ID); err == nil {
		t.Fatal("别的应用不应看到这次上传")
	}

	// 在另一个实例上续传：同一个会话、已收到的区间都在；之后的片更小，且与已有的重叠
	resumed, err := b.OpenUpload(ctx, appID, input)
	must(err)
	if resumed.ID != session.ID || len(resumed.Received) != 1 || resumed.Received[0].Size != 2<<20 {
		t.Fatalf("应续上原会话，得到 %+v", resumed)
	}
	must(put(b, session.ID, 2<<20-1000, 1<<20))
	must(put(a, session.ID, 3<<20-1000, 1123))
	done := finish(b, session.ID)
	if done.Status != appdomain.ReleaseUploadDone {
		t.Fatalf("应已完成，得到 %+v", done)
	}
	var result ReleaseAssetUploadResult
	must(json.Unmarshal(done.Result, &result))
	if result.SHA256 != input.SHA256 || result.FileSize != input.FileSize || result.Abi != "arm64-v8a" || result.StorageName != "local-test" {
		t.Fatalf("结果不对：%+v", result)
	}
	configID, key, ok := parseStorageReference(result.Reference)
	if !ok {
		t.Fatalf("引用无法解析：%s", result.Reference)
	}
	cfg, err := pg.GetStorageConfigByID(ctx, configID)
	must(err)
	provider, err := storage.buildProvider(cfg)
	must(err)
	object, err := provider.Open(ctx, cfg, key)
	must(err)
	stored, err := io.ReadAll(object.Body)
	_ = object.Body.Close()
	must(err)
	if !bytes.Equal(stored, content) {
		t.Fatal("存储里的文件与原文件不一致")
	}
	if parts, err := pg.ListReleaseUploadParts(ctx, session.ID); err != nil || len(parts) != 0 {
		t.Fatalf("完成后分片应清空：%v %v", parts, err)
	}
	wantCode(put(a, session.ID, 0, 10), 40939)

	// 校验值不符：分片作废，再传从头开始
	wrong := input
	wrong.SHA256 = hex.EncodeToString(make([]byte, 32))
	session, err = a.OpenUpload(ctx, appID, wrong)
	must(err)
	must(put(a, session.ID, 0, input.FileSize))
	if view := finish(a, session.ID); view.Status != appdomain.ReleaseUploadFailed || view.ErrorCode != 40046 || len(view.Received) != 0 {
		t.Fatalf("校验值不符应失败并丢弃分片，得到 %+v", view)
	}
	must(a.CancelUpload(ctx, appID, session.ID))
	wantCode(a.CancelUpload(ctx, appID, session.ID), 40483)

	// 实例关机打断入库：分片还在，另一个实例接着完成
	session, err = a.OpenUpload(ctx, appID, input)
	must(err)
	must(put(a, session.ID, 0, input.FileSize))
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	a.lifetime = stopped
	if view := finish(a, session.ID); view.Status != appdomain.ReleaseUploadFailed || len(view.Received) != 1 {
		t.Fatalf("被打断的入库应可重试，得到 %+v", view)
	}
	// 进程直接消失：状态停在 storing，心跳过期后可接管，旧任务的结果写不进去
	dead, err := pg.ClaimReleaseUpload(ctx, session.ID, releaseUploadStale)
	must(err)
	wantCode(b.CancelUpload(ctx, appID, session.ID), 40939)
	if again, err := pg.ClaimReleaseUpload(ctx, session.ID, releaseUploadStale); err != nil || again != nil {
		t.Fatalf("心跳正常时不能接管：%v %v", again, err)
	}
	_, err = pool.Exec(ctx, `UPDATE app_release_uploads SET heartbeat_at = NOW() - INTERVAL '5 minutes' WHERE id = $1`, session.ID)
	must(err)
	if view := finish(b, session.ID); view.Status != appdomain.ReleaseUploadDone {
		t.Fatalf("接管后应完成，得到 %+v", view)
	}
	dead.Status = appdomain.ReleaseUploadFailed
	must(pg.FinishReleaseUpload(ctx, dead, false))
	if view, err := b.UploadStatus(ctx, appID, session.ID); err != nil || view.Status != appdomain.ReleaseUploadDone {
		t.Fatalf("旧任务不应改写结果：%+v %v", view, err)
	}

	// 暂存容量：未完成的上传占满后不再接收新的
	if item, err := pg.OpenReleaseUpload(ctx, appdomain.ReleaseUpload{ID: "cap", AppID: appID, FileName: "x", FileSize: 100, SHA256: input.SHA256}, 99); err != nil || item != nil {
		t.Fatalf("超出容量应拒绝：%v %v", item, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE app_release_uploads SET updated_at = NOW() - INTERVAL '2 days'`); err != nil {
		t.Fatal(err)
	}
	b.purgeUploads(ctx)
	_, err = b.UploadStatus(ctx, appID, session.ID)
	wantCode(err, 40483)
}
