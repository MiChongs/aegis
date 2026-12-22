package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 发布中心的端到端集成测试：真实 Postgres，跑全部迁移（两遍，验证可重复执行），
// 再用真实仓储走一遍「建版本 → 发布 → 检测 → 上报 → 灰度 → 暂停 / 撤回 → 删除」。
//
// 需要一个空库：AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestReleaseCenterIntegration
// 没有设置时跳过。
func TestReleaseCenterIntegration(t *testing.T) {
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

	// 旧接口建的版本：迁移把它的下载地址迁成通用包，新引擎能读到
	legacyVersion, legacyCode, legacyURL := "0.9.0", int64(900), "https://cdn.example.com/legacy.apk"
	legacy, err := pg.UpsertAppVersion(ctx, appdomain.AppVersionMutation{
		AppID: appID, Version: &legacyVersion, VersionCode: &legacyCode, DownloadURL: &legacyURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, mustRead(t, "../../migrations/postgres/000088_release_center.up.sql")); err != nil {
		t.Fatal(err)
	}
	var legacyAssets int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM app_version_assets WHERE version_id = $1`, legacy.ID).Scan(&legacyAssets)
	if legacyAssets != 1 {
		t.Fatalf("legacy download_url should be backfilled once, got %d assets", legacyAssets)
	}

	svc := NewReleaseService(nil, pg, nil, time.UTC)
	base := "https://aegis.example.com"
	ptr := func(s string) *string { return &s }
	code := int64(1000)
	rollout := 100

	created, err := svc.Save(ctx, appdomain.ReleaseMutation{
		AppID: appID, Version: ptr("1.0.0"), VersionCode: &code, Title: ptr("首个正式版"),
		Notes:      ptr(`<h2>新功能</h2><p>支持<strong>富文本</strong><script>alert(1)</script></p>`),
		UpdateType: ptr("recommended"), RolloutPct: &rollout,
		Assets: []appdomain.ReleaseAssetInput{
			{Abi: "arm64-v8a", URL: "https://cdn.example.com/a64.apk", FileSize: 100, SHA256: strings.Repeat("a", 64)},
			{Abi: "universal", URL: "https://cdn.example.com/uni.apk", FileSize: 200},
		},
	}, base)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != appdomain.ReleaseStatusDraft || strings.Contains(created.Notes, "script") ||
		created.Summary == "" || strings.ContainsAny(created.Summary, "*-") {
		t.Fatalf("unexpected draft: status=%s notes=%q summary=%q", created.Status, created.Notes, created.Summary)
	}
	if len(created.Assets) != 2 {
		t.Fatalf("expected 2 assets, got %d", len(created.Assets))
	}
	if _, err := svc.Save(ctx, appdomain.ReleaseMutation{AppID: appID, Version: ptr("dup"), VersionCode: &code}, base); err == nil {
		t.Fatal("duplicate version code should be rejected")
	}

	client := appdomain.ReleaseClient{VersionCode: 950, Platform: "android", Abis: []string{"arm64-v8a"}, DeviceID: "dev-1"}
	if result, _ := svc.Check(ctx, appID, client, base); result.HasUpdate && result.Release.ID == created.ID {
		t.Fatal("draft must not be offered")
	}
	if _, err := svc.Publish(ctx, appID, created.ID, nil, base); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Check(ctx, appID, client, base)
	if err != nil {
		t.Fatal(err)
	}
	if !result.HasUpdate || result.Release.ID != created.ID || result.Asset == nil || result.Asset.Abi != "arm64-v8a" {
		t.Fatalf("unexpected check result: %+v", result)
	}
	if result.Asset.URL != "" || result.Asset.DownloadURL != "https://cdn.example.com/a64.apk" {
		t.Fatalf("public asset should expose downloadUrl only: %+v", result.Asset)
	}
	if result.UpdateType != appdomain.ReleaseUpdateRecommended {
		t.Fatalf("expected recommended, got %s", result.UpdateType)
	}
	if result.Release.NotesFormat != appdomain.ReleaseNotesHTML || result.Release.NotesMarkdown != "" {
		t.Fatalf("html release should report html format: %q %q", result.Release.NotesFormat, result.Release.NotesMarkdown)
	}

	latest, err := svc.Latest(ctx, appID, appdomain.ReleaseClient{Platform: "android"}, base)
	if err != nil || latest == nil || latest.ID != created.ID {
		t.Fatalf("anonymous latest should be the public full release: %+v %v", latest, err)
	}
	history, err := svc.History(ctx, appID, appdomain.ReleaseClient{Platform: "android"}, 1, 10, base)
	if err != nil || history["total"].(int) != 2 {
		t.Fatalf("history should list the new and the legacy release: %+v %v", history, err)
	}

	if err := svc.RecordEvent(ctx, appID, created.ID, appdomain.ReleaseEventDownloaded, result.Asset.ID, client, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordEvent(ctx, appID, created.ID, appdomain.ReleaseEventInstalled, 0, client, nil); err != nil {
		t.Fatal(err)
	}
	stats, err := svc.Stats(ctx, appID, created.ID, 0)
	if err != nil || stats.Total.Offered != 1 || stats.Total.Downloaded != 1 || stats.Total.Installed != 1 || len(stats.Daily) != 1 {
		t.Fatalf("unexpected stats: %+v %v", stats, err)
	}

	// 安装问题明细：install_issue 只进明细不计漏斗，failed 两边都计；方式、步骤非法时拒绝
	hidden := &appdomain.ReleaseInstallDetail{Method: "session", Stage: "confirm_hidden", SDK: 36, Brand: " Xiaomi "}
	if err := svc.RecordEvent(ctx, appID, created.ID, appdomain.ReleaseEventInstallIssue, 0, client, hidden); err != nil {
		t.Fatal(err)
	}
	blocked := &appdomain.ReleaseInstallDetail{Method: "session", Stage: "session_status", Status: 2, Message: strings.Repeat("长", 200), SDK: 36, Brand: "xiaomi"}
	if err := svc.RecordEvent(ctx, appID, created.ID, appdomain.ReleaseEventFailed, 0, client, blocked); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordEvent(ctx, appID, created.ID, appdomain.ReleaseEventInstallIssue, 0, client, nil); err == nil {
		t.Fatal("install_issue without detail should be rejected")
	}
	if err := svc.RecordEvent(ctx, appID, created.ID, appdomain.ReleaseEventInstallIssue, 0, client, &appdomain.ReleaseInstallDetail{Method: "magic", Stage: "commit"}); err == nil {
		t.Fatal("unknown install method should be rejected")
	}
	stats, err = svc.Stats(ctx, appID, created.ID, 0)
	if err != nil || stats.Total.Failed != 1 || len(stats.Issues) != 2 {
		t.Fatalf("unexpected install issues: %+v %v", stats, err)
	}
	for _, issue := range stats.Issues {
		if issue.Brand != "xiaomi" || issue.SDK != 36 || issue.Count != 1 || len([]rune(issue.Message)) > 120 {
			t.Fatalf("install issue not normalized: %+v", issue)
		}
	}

	// Markdown 撰写：原文与渲染出的 HTML 都落库，检测结果与跨版本说明两份都带
	md := "## 修复\n- 修复闪退\n\n<span style=\"color:#D32F2F\">重要</span>"
	if _, err := svc.Save(ctx, appdomain.ReleaseMutation{ID: created.ID, AppID: appID, NotesFormat: ptr("markdown"), NotesMarkdown: &md}, base); err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc.Detail(ctx, appID, created.ID, base)
	if err != nil || reloaded.NotesFormat != appdomain.ReleaseNotesMarkdown || reloaded.NotesMarkdown != md ||
		!strings.Contains(reloaded.Notes, "<h2>修复</h2>") || !strings.Contains(reloaded.Notes, "#D32F2F") || reloaded.Summary == "" {
		t.Fatalf("markdown notes not persisted: %+v %v", reloaded, err)
	}
	if result, _ := svc.Check(ctx, appID, client, base); result.Release == nil || result.Release.NotesMarkdown != md ||
		result.Release.NotesFormat != appdomain.ReleaseNotesMarkdown || len(result.Changelog) == 0 || result.Changelog[0].NotesMarkdown != md {
		t.Fatalf("check should carry the markdown source: %+v", result)
	}
	// 旧接口只会改 HTML 正文：改完退回 html，不让过期的 Markdown 原文继续下发
	legacyNotes := "<p>旧控制台改的</p>"
	if _, err := pg.UpsertAppVersion(ctx, appdomain.AppVersionMutation{ID: created.ID, AppID: appID, ReleaseNotes: &legacyNotes}); err != nil {
		t.Fatal(err)
	}
	if reloaded, err := svc.Detail(ctx, appID, created.ID, base); err != nil || reloaded.NotesFormat != appdomain.ReleaseNotesHTML ||
		reloaded.NotesMarkdown != "" || reloaded.Notes != legacyNotes {
		t.Fatalf("legacy edit should fall back to html: %+v %v", reloaded, err)
	}

	if _, err := svc.SetRollout(ctx, appID, created.ID, 0, base); err != nil {
		t.Fatal(err)
	}
	if result, _ := svc.Check(ctx, appID, client, base); result.HasUpdate && result.Release.ID == created.ID {
		t.Fatal("0% rollout must not offer the release")
	}
	_, _ = svc.SetRollout(ctx, appID, created.ID, 10000, base)

	// 定时发布：未到点不下发
	code2 := int64(1100)
	scheduled, err := svc.Save(ctx, appdomain.ReleaseMutation{AppID: appID, Version: ptr("1.1.0"), VersionCode: &code2,
		Assets: []appdomain.ReleaseAssetInput{{Abi: "universal", URL: "https://cdn.example.com/110.apk"}}}, base)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Hour)
	if published, err := svc.Publish(ctx, appID, scheduled.ID, &at, base); err != nil || published.Status != appdomain.ReleaseStatusScheduled {
		t.Fatalf("expected scheduled: %+v %v", published, err)
	}
	if result, _ := svc.Check(ctx, appID, client, base); result.Release == nil || result.Release.ID != created.ID {
		t.Fatalf("scheduled release must not be offered before publishAt: %+v", result.Release)
	}

	if err := svc.Delete(ctx, appID, created.ID); err == nil {
		t.Fatal("live release must not be deletable")
	}
	for _, action := range []string{"pause", "resume", "revoke"} {
		if _, err := svc.Transition(ctx, appID, created.ID, action, "", base); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if err := svc.Delete(ctx, appID, created.ID); err != nil {
		t.Fatal(err)
	}

	overview, err := svc.Overview(ctx, appID, base)
	if err != nil || overview.Scheduled != 1 {
		t.Fatalf("unexpected overview: %+v %v", overview, err)
	}

	// 自助加入渠道
	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account) VALUES ($1, 'release-tester') RETURNING id`, appID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	selfJoin := true
	name, codeStr := "Beta 体验计划", "beta"
	if _, err := pg.UpsertVersionChannel(ctx, appdomain.AppVersionChannelMutation{AppID: appID, Name: &name, Code: &codeStr, SelfJoin: &selfJoin}); err != nil {
		t.Fatal(err)
	}
	channels, err := svc.SetChannelMembership(ctx, appID, userID, "beta", true)
	if err != nil {
		t.Fatal(err)
	}
	joined := false
	for _, ch := range channels {
		if ch.Code == "beta" && ch.Joined {
			joined = true
		}
	}
	if !joined {
		t.Fatalf("user should have joined beta: %+v", channels)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
