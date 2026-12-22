package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 发布中心第二版的集成测试：人群、规则定向、分阶段放量、熔断、历史、受众预估、客户端分布、检查清单与复制。
// 运行方式同 TestReleaseCenterIntegration。
func TestReleaseCenterV2Integration(t *testing.T) {
	dsn := os.Getenv("AEGIS_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("未设置 AEGIS_TEST_PG_DSN")
	}
	ctx := WithReleaseOperator(context.Background(), 0, "测试员")
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	resetTestDatabase(t, ctx, pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	svc := NewReleaseService(nil, pgrepo.New(pool), nil, time.UTC)
	const appID, base = int64(10000), "https://aegis.example.com"
	ptr := func(s string) *string { return &s }

	rule := func(field, op string, values ...string) appdomain.ReleaseRule {
		return appdomain.ReleaseRule{Match: "all", Conditions: []appdomain.ReleaseCondition{{Field: field, Op: op, Values: values}}}
	}
	audience, err := svc.SaveAudience(ctx, appdomain.ReleaseAudience{AppID: appID, Name: "小米", Rule: rule("brand", "in", "xiaomi")})
	must(err)
	if _, err := svc.SaveAudience(ctx, appdomain.ReleaseAudience{AppID: appID, Name: "小米", Rule: rule("brand", "in", "redmi")}); err == nil {
		t.Fatal("同名人群应被拒绝")
	}

	code := int64(2000)
	levelRule := rule("level", "gte", "1")
	levelRule.Not = true
	item, err := svc.Save(ctx, appdomain.ReleaseMutation{
		AppID: appID, Version: ptr("2.0.0"), VersionCode: &code, Notes: ptr("<p>说明</p>"),
		Targeting: &appdomain.ReleaseTargeting{AudienceIDs: []int64{audience.ID}, Rule: &levelRule},
		RolloutPlan: &appdomain.ReleaseRolloutPlan{Enabled: true,
			Stages: []appdomain.ReleaseRolloutStage{{Bps: 5000, HoldMinutes: 10}, {Bps: 10000}},
			Guard:  appdomain.ReleaseRolloutGuard{Enabled: true, MinSamples: 4, MaxFailurePct: 40, WindowDays: 2}},
		Assets: []appdomain.ReleaseAssetInput{{Abi: "universal", URL: "https://cdn.example.com/a.apk", SHA256: strings.Repeat("a", 64),
			Meta: &appdomain.ReleaseAssetMeta{PackageName: "com.a", VersionCode: 2000}}},
	}, base)
	must(err)
	if item.RolloutBps != 5000 || item.Assets[0].Meta == nil {
		t.Fatalf("计划第一阶段与安装包元信息应落库: %+v", item)
	}
	if audiences, _ := svc.Audiences(ctx, appID); len(audiences) != 1 || audiences[0].UsedBy != 1 {
		t.Fatalf("usedBy: %+v", audiences)
	}
	if svc.DeleteAudience(ctx, appID, audience.ID) == nil {
		t.Fatal("使用中的人群不能删除")
	}
	_, err = svc.Publish(ctx, appID, item.ID, nil, base)
	must(err)

	client := func(device, brand string) appdomain.ReleaseClient {
		return appdomain.ReleaseClient{Platform: "android", VersionCode: 100, DeviceID: device, Brand: brand, OSVersion: 34, IP: "127.0.0.1"}
	}
	offered := 0
	devices := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}
	for _, device := range devices {
		result, err := svc.Check(ctx, appID, client(device, "Xiaomi"), base)
		must(err)
		if result.HasUpdate {
			offered++
		}
		other, err := svc.Check(ctx, appID, client("x"+device, "vivo"), base)
		must(err)
		if other.HasUpdate {
			t.Fatal("人群之外的设备不应收到")
		}
	}
	if offered == 0 || offered == len(devices) {
		t.Fatalf("50%% 灰度应只有一部分人收到，得到 %d", offered)
	}
	estimate, err := svc.EstimateReach(ctx, appID, ReleaseReachInput{ReleaseID: item.ID, Platform: "android", VersionCode: 2000, Visibility: "public", Targeting: item.Targeting, RolloutBps: 5000})
	must(err)
	if estimate.Total != 24 || estimate.Targeted != 12 || estimate.Reached != int64(offered) {
		t.Fatalf("预估应与真实下发一致: %+v offered=%d", estimate, offered)
	}
	clients, err := svc.ClientStats(ctx, appID, "", 30)
	must(err)
	if clients.Total != 24 || len(clients.Brands) != 2 {
		t.Fatalf("客户端分布: %+v", clients)
	}

	stored, err := svc.Detail(ctx, appID, item.ID, base)
	must(err)
	if stored.RolloutStageAt == nil || stored.RolloutNextAt == nil {
		t.Fatal("发布后应开始计时")
	}
	svc.AdvanceRollouts(ctx, time.Now().Add(11*time.Minute))
	stored, _ = svc.Detail(ctx, appID, item.ID, base)
	if stored.RolloutBps != 10000 || stored.RolloutStage != 1 {
		t.Fatalf("到点应全量: %+v", stored)
	}

	for i, device := range []string{"a", "b", "c", "d"} {
		event := appdomain.ReleaseEventFailed
		if i == 0 {
			event = appdomain.ReleaseEventInstalled
		}
		must(svc.RecordEvent(ctx, appID, item.ID, event, 0, appdomain.ReleaseClient{DeviceID: device}, nil))
	}
	svc.AdvanceRollouts(ctx, time.Now())
	stored, _ = svc.Detail(ctx, appID, item.ID, base)
	if stored.Status != appdomain.ReleaseStatusPaused || stored.StatusReason == "" {
		t.Fatalf("失败率越线应自动暂停: %s %q", stored.Status, stored.StatusReason)
	}
	stats, err := svc.Stats(ctx, appID, item.ID, 7)
	must(err)
	if stats.Window.Failed != 3 || len(stats.Dimensions[appdomain.ReleaseDimensionBrand]) != 1 || stats.Dimensions[appdomain.ReleaseDimensionBrand][0].Failed != 3 {
		t.Fatalf("失败应按检测时的品牌归类: %+v", stats)
	}
	_, err = svc.Transition(ctx, appID, item.ID, "resume", "", base)
	must(err)
	svc.AdvanceRollouts(ctx, time.Now())
	if stored, _ = svc.Detail(ctx, appID, item.ID, base); stored.Status != appdomain.ReleaseStatusPublished || stored.StatusReason != "" {
		t.Fatalf("恢复后旧失败不应立刻再次熔断: %s %q", stored.Status, stored.StatusReason)
	}

	copied, err := svc.Duplicate(ctx, appID, item.ID, appdomain.ReleaseDuplicateInput{Version: "2.1.0", VersionCode: 2100}, nil, base)
	must(err)
	if copied.Status != appdomain.ReleaseStatusDraft || len(copied.Targeting.AudienceIDs) != 1 || len(copied.Assets) != 0 {
		t.Fatalf("复制: %+v", copied)
	}
	list, err := svc.Checklist(ctx, appID, copied.ID)
	must(err)
	if list.Errors == 0 {
		t.Fatalf("没有安装包应是错误: %+v", list)
	}
	results, err := svc.Bulk(ctx, appID, []int64{item.ID, copied.ID}, "pause", "", base)
	must(err)
	if !results[0].OK || results[1].OK || results[1].Message == "" {
		t.Fatalf("批量应逐个给结果: %+v", results)
	}
	page, err := svc.Timeline(ctx, appID, item.ID, 0, 3)
	must(err)
	if len(page.Items) != 3 || page.NextCursor == 0 || page.Items[0].Action != appdomain.ReleaseActionPaused || page.Items[0].AdminName != "测试员" {
		t.Fatalf("历史: %+v", page)
	}
	if _, err := svc.Overview(ctx, appID, base); err != nil {
		t.Fatal(err)
	}

	// 暂停后又攒了失败，改成定时发布：到点后熔断从改定时那一刻起算，不会立刻再暂停
	_, err = svc.Transition(ctx, appID, item.ID, "resume", "", base)
	must(err)
	for _, device := range []string{"e", "f", "g", "h"} {
		must(svc.RecordEvent(ctx, appID, item.ID, appdomain.ReleaseEventFailed, 0, appdomain.ReleaseClient{DeviceID: device}, nil))
	}
	svc.AdvanceRollouts(ctx, time.Now())
	at := time.Now().Add(time.Minute)
	_, err = svc.Publish(ctx, appID, item.ID, &at, base)
	must(err)
	svc.AdvanceRollouts(ctx, at.Add(time.Second))
	if stored, _ = svc.Detail(ctx, appID, item.ID, base); stored.Status != appdomain.ReleaseStatusScheduled {
		t.Fatalf("定时发布到点后不应因旧失败熔断: %s %q", stored.Status, stored.StatusReason)
	}

	// 读出之后被后台改过的版本不能用旧值盖回去
	repo := pgrepo.New(pool)
	stale, err := repo.GetRelease(ctx, appID, item.ID)
	must(err)
	_, err = repo.SetReleaseStatus(ctx, appID, item.ID, appdomain.ReleaseStatusPaused, "熔断", nil, nil)
	must(err)
	if _, err := repo.SaveRelease(ctx, *stale, nil); !errors.Is(err, pgrepo.ErrReleaseChanged) {
		t.Fatalf("过期写入应被拒绝: %v", err)
	}
	title := "新标题"
	saved, err := svc.Save(ctx, appdomain.ReleaseMutation{AppID: appID, ID: item.ID, Title: &title}, base)
	must(err)
	if saved.Status != appdomain.ReleaseStatusPaused || saved.Title != title {
		t.Fatalf("保存应保留后台的暂停: %s %q", saved.Status, saved.Title)
	}
	if all, err := svc.ClientStats(ctx, appID, "all", 7); err != nil || all.Total == 0 {
		t.Fatalf("platform=all 应等于不限: %+v %v", all, err)
	}
}
