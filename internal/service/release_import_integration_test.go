package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 导入历史版本：保留原始发布时间、跳过已有版本码、整批校验通过才写入。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestReleaseImportIntegration
func TestReleaseImportIntegration(t *testing.T) {
	dsn := os.Getenv("AEGIS_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("未设置 AEGIS_TEST_PG_DSN")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	resetTestDatabase(t, ctx, pool)

	pg := pgrepo.New(pool)
	const appID = int64(10000)
	svc := NewReleaseService(nil, pg, nil, time.UTC)
	base := "https://aegis.example.com"
	ptr := func(s string) *string { return &s }
	code := func(v int64) *int64 { return &v }
	asset := []appdomain.ReleaseAssetInput{{Abi: "universal", URL: "https://cdn.example.com/old.apk", FileSize: 10}}

	// 现有的 1.0.0（版本码 1000）已发布。
	current, err := svc.Save(ctx, appdomain.ReleaseMutation{AppID: appID, Version: ptr("1.0.0"), VersionCode: code(1000), Assets: asset}, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, appID, current.ID, nil, base); err != nil {
		t.Fatal(err)
	}

	march := time.Date(2026, 3, 1, 8, 0, 0, 0, time.FixedZone("CST", 8*3600))
	may := time.Date(2026, 5, 1, 20, 30, 0, 0, time.FixedZone("CST", 8*3600))
	batch := func() []appdomain.ReleaseImportItem {
		return []appdomain.ReleaseImportItem{
			{Mutation: appdomain.ReleaseMutation{Version: ptr("0.8.0"), VersionCode: code(800), Title: ptr("春季版"),
				NotesFormat: ptr("markdown"), NotesMarkdown: ptr("- 首个公开版"), Assets: asset}, PublishedAt: march},
			{Mutation: appdomain.ReleaseMutation{Version: ptr("0.9.0"), VersionCode: code(900)}, PublishedAt: may, Status: "revoked"},
			{Mutation: appdomain.ReleaseMutation{Version: ptr("1.0.0"), VersionCode: code(1000), Assets: asset}, PublishedAt: may},
		}
	}
	countVersions := func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_versions WHERE appid = $1`, appID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	expectError := func(name string, err error, wantCode int, wantText string) {
		t.Helper()
		appErr, ok := err.(*apperrors.AppError)
		if !ok || appErr.Code != wantCode || !strings.Contains(appErr.Message, wantText) {
			t.Fatalf("%s：应报 %d「%s」，得到 %v", name, wantCode, wantText, err)
		}
	}

	// 不跳过已有：第 3 个与现有 1000 冲突，整批不写。
	before := countVersions()
	_, err = svc.Import(ctx, appID, batch(), false, base)
	expectError("版本码冲突", err, 40936, "第 3 个版本")
	if countVersions() != before {
		t.Fatalf("出错时整批都不应写入")
	}

	// 跳过已有：导入两个，略过一个。
	result, err := svc.Import(ctx, appID, batch(), true, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Imported) != 2 || len(result.Skipped) != 1 || result.Skipped[0].Index != 2 || result.Skipped[0].VersionCode != 1000 {
		t.Fatalf("导入结果不对：imported=%d skipped=%+v", len(result.Imported), result.Skipped)
	}
	spring := result.Imported[0]
	if spring.Status != appdomain.ReleaseStatusPublished || spring.PublishedAt == nil || !spring.PublishedAt.Equal(march) ||
		!spring.CreatedAt.Equal(march) || spring.Summary == "" || len(spring.Assets) != 1 {
		t.Fatalf("0.8.0 应以已发布、原始时间导入：%+v", spring)
	}
	revoked := result.Imported[1]
	if revoked.Status != appdomain.ReleaseStatusRevoked || !revoked.PublishedAt.Equal(may) || !revoked.CreatedAt.Equal(may) {
		t.Fatalf("0.9.0 应以撤回状态、原始时间导入：%+v", revoked)
	}

	// 旧客户端检测：目标是现有的 1.0.0，更新日志里带上导入的 0.8.0（原始时间），撤回的 0.9.0 不出现。
	check, err := svc.Check(ctx, appID, appdomain.ReleaseClient{VersionCode: 700, Platform: "android"}, base)
	if err != nil {
		t.Fatal(err)
	}
	if check.Release == nil || check.Release.VersionCode != 1000 {
		t.Fatalf("目标应是 1.0.0：%+v", check.Release)
	}
	var sawSpring bool
	for _, entry := range check.Changelog {
		if entry.VersionCode == 900 {
			t.Fatalf("撤回的版本不应出现在更新日志里")
		}
		if entry.VersionCode == 800 {
			sawSpring = entry.PublishedAt != nil && entry.PublishedAt.Equal(march)
		}
	}
	if !sawSpring {
		t.Fatalf("更新日志应带上 0.8.0 与它的原始发布时间：%+v", check.Changelog)
	}

	// 逐项校验，错误写明第几个。
	_, err = svc.Import(ctx, appID, []appdomain.ReleaseImportItem{{Mutation: appdomain.ReleaseMutation{Version: ptr("0.7.0"), VersionCode: code(700), Assets: asset}}}, false, base)
	expectError("缺发布时间", err, 40045, "第 1 个版本：缺少原始发布时间")
	_, err = svc.Import(ctx, appID, []appdomain.ReleaseImportItem{{Mutation: appdomain.ReleaseMutation{Version: ptr("0.7.0"), VersionCode: code(700), Assets: asset}, PublishedAt: time.Now().Add(time.Hour)}}, false, base)
	expectError("发布时间在将来", err, 40045, "不能晚于现在")
	_, err = svc.Import(ctx, appID, []appdomain.ReleaseImportItem{{Mutation: appdomain.ReleaseMutation{Version: ptr("0.7.0"), VersionCode: code(700)}, PublishedAt: march}}, false, base)
	expectError("已发布却没有安装包", err, 40937, "只能以 revoked 状态导入")
	_, err = svc.Import(ctx, appID, []appdomain.ReleaseImportItem{
		{Mutation: appdomain.ReleaseMutation{Version: ptr("0.7.0"), VersionCode: code(700), Assets: asset}, PublishedAt: march},
		{Mutation: appdomain.ReleaseMutation{Version: ptr("0.7.0-b"), VersionCode: code(700), Assets: asset}, PublishedAt: march},
	}, false, base)
	expectError("批内重复", err, 40936, "第 2 个版本：与第 1 个版本")
	_, err = svc.Import(ctx, appID, []appdomain.ReleaseImportItem{{Mutation: appdomain.ReleaseMutation{Version: ptr("0.7.0"), VersionCode: code(700), Assets: asset}, PublishedAt: march, Status: "draft"}}, false, base)
	expectError("状态不对", err, 40045, "published、paused 或 revoked")
	if _, err := svc.Import(ctx, appID, nil, false, base); err == nil {
		t.Fatalf("空的导入应报错")
	}
}
