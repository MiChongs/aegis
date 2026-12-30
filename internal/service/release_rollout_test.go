package service

import (
	"testing"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"
)

func TestReleaseRuleFieldsHaveMatcher(t *testing.T) {
	facts := &appdomain.ReleaseUserFacts{IsVip: true, Level: 3, VipTierIDs: []int64{7}, RegisteredAt: time.Now().AddDate(0, 0, -10)}
	viewer := &releaseViewer{Facts: facts, Client: appdomain.ReleaseClient{UserID: 9, DeviceID: "dev", Platform: "android", VersionCode: 5, VersionName: "1.2.0",
		OSName: "Android", OSVersion: 34, OSVersionName: "14.0", Brand: "Xiaomi", DeviceModel: "Mi 14", Locale: "zh-CN", Region: "CN", Country: "CN",
		Province: "广东省", City: "深圳市", ISP: "电信", Abis: []string{"arm64-v8a"}}}
	want := map[string]string{"platform": "android", "versionCode": "5", "versionName": "1.2.0", "osName": "android", "osVersion": "14.0", "osApi": "34",
		"brand": "xiaomi", "model": "mi 14", "abi": "arm64-v8a", "locale": "zh-cn", "deviceId": "dev", "region": "cn", "country": "cn", "province": "广东省",
		"city": "深圳市", "isp": "电信", "signedIn": "true", "userId": "9", "vip": "true", "vipTier": "7", "level": "3", "registeredDays": "10"}
	for _, field := range appdomain.ReleaseRuleCatalogView().Fields {
		value, ok := want[field.Key]
		if !ok {
			t.Errorf("字段 %s 没有测试取值", field.Key)
			continue
		}
		op := "eq"
		for _, candidate := range field.Ops {
			if candidate == "in" {
				op = "in"
			}
		}
		if !compileReleaseCondition(appdomain.ReleaseCondition{Field: field.Key, Op: op, Values: []string{value}})(viewer, time.Now()) {
			t.Errorf("字段 %s %s %s 应命中", field.Key, op, value)
		}
	}
}

func TestReleaseRuleGroups(t *testing.T) {
	cond := func(field, op string, values ...string) appdomain.ReleaseCondition {
		return appdomain.ReleaseCondition{Field: field, Op: op, Values: values}
	}
	rule := appdomain.ReleaseRule{Match: "all", Conditions: []appdomain.ReleaseCondition{cond("osVersion", "gte", "17.2")},
		Groups: []appdomain.ReleaseRule{{Match: "any", Not: true, Conditions: []appdomain.ReleaseCondition{cond("region", "in", "US"), cond("attr.lane", "eq", "beta")}}}}
	if msg := appdomain.NormalizeReleaseRule(&rule); msg != "" {
		t.Fatal(msg)
	}
	match := compileReleaseRule(rule)
	for _, tc := range []struct {
		os, region, lane string
		want             bool
	}{
		{"17.10", "CN", "", true}, {"17.1", "CN", "", false}, {"18", "US", "", false}, {"18", "CN", "beta", false},
	} {
		v := &releaseViewer{Client: appdomain.ReleaseClient{OSVersionName: tc.os, Region: tc.region, Attributes: map[string]string{"lane": tc.lane}}}
		if got := match(v, time.Now()); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

func TestPlanReleaseStep(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	plan := func() *appdomain.ReleaseRolloutPlan {
		return &appdomain.ReleaseRolloutPlan{Enabled: true, Stages: []appdomain.ReleaseRolloutStage{{Bps: 50, HoldMinutes: 60}, {Bps: 1000}, {Bps: 10000}},
			Guard: appdomain.ReleaseRolloutGuard{Enabled: true, MinSamples: 10, MaxFailurePct: 5, WindowDays: 3}}
	}
	outcomes := func(installed, failed int64) func(string) (int64, int64, error) {
		return func(string) (int64, int64, error) { return installed, failed, nil }
	}
	step := func(rel *appdomain.Release, installed, failed int64) pgrepo.ReleaseRolloutStep {
		got, err := planReleaseStep(rel, now, outcomes(installed, failed))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	first := step(&appdomain.Release{RolloutPlan: plan()}, 0, 0)
	if first.State == nil || first.State.Bps != 50 || !first.State.NextAt.Equal(now.Add(time.Hour)) || first.Action != "" {
		t.Fatalf("首次应启动计时: %+v", first)
	}
	next := step(&appdomain.Release{RolloutPlan: plan(), RolloutBps: 50, RolloutStageAt: &past, RolloutNextAt: &past}, 100, 1)
	if next.State == nil || next.State.Bps != 1000 || next.State.NextAt != nil || next.Action != appdomain.ReleaseActionStage {
		t.Fatalf("到点应进入下一阶段，且等待手动推进: %+v", next)
	}
	future := now.Add(time.Minute)
	if got := step(&appdomain.Release{RolloutPlan: plan(), RolloutStageAt: &past, RolloutNextAt: &future}, 0, 0); got.State != nil || got.PauseReason != "" {
		t.Fatalf("没到点不应有动作: %+v", got)
	}
	// 到点与越线同时发生时只熔断
	if got := step(&appdomain.Release{RolloutPlan: plan(), RolloutStageAt: &past, RolloutNextAt: &past}, 90, 10); got.State != nil || got.PauseReason == "" {
		t.Fatalf("失败率越线应暂停: %+v", got)
	}
	// 恢复下发之前的失败不再计入
	resumed := plan()
	resumed.Guard.SinceDay, resumed.Guard.BaseInstalled, resumed.Guard.BaseFailed = "2026-12-23", 90, 10
	if got := step(&appdomain.Release{RolloutPlan: resumed, RolloutStageAt: &past}, 110, 10); got.PauseReason != "" {
		t.Fatalf("恢复后应重新计数: %+v", got)
	}
}

func TestApplyReleasePlanKeepsReach(t *testing.T) {
	now := time.Now()
	published := now.Add(-time.Hour)
	stages := []appdomain.ReleaseRolloutStage{{Bps: 100, HoldMinutes: 10}, {Bps: 5000, HoldMinutes: 10}, {Bps: 10000}}
	live := &appdomain.Release{Status: appdomain.ReleaseStatusPublished, PublishedAt: &published, RolloutBps: 2000}
	if err := applyReleasePlan(live, appdomain.ReleaseRolloutPlan{Enabled: true, Stages: stages}, now); err != nil {
		t.Fatal(err)
	}
	if live.RolloutStage != 1 || live.RolloutBps != 5000 || live.RolloutNextAt == nil {
		t.Fatalf("下发中的版本不能缩小范围: %+v", live)
	}
	stageAt := live.RolloutStageAt
	if err := applyReleasePlan(live, *live.RolloutPlan, now.Add(time.Minute)); err != nil || live.RolloutStageAt != stageAt {
		t.Fatal("计划没变时不应重新计时")
	}
	setManualBps(live, 300)
	if live.RolloutPlan.Enabled || live.RolloutBps != 300 || live.RolloutPct != 3 || live.RolloutNextAt != nil {
		t.Fatalf("手动调整应停用计划: %+v", live)
	}
	draft := &appdomain.Release{Status: appdomain.ReleaseStatusDraft, RolloutBps: 10000}
	if err := applyReleasePlan(draft, appdomain.ReleaseRolloutPlan{Enabled: true, Stages: stages}, now); err != nil || draft.RolloutBps != 100 || draft.RolloutStageAt != nil {
		t.Fatalf("草稿从第一阶段开始、发布后才计时: %+v", draft)
	}
}

func TestReleaseCounterMergesAndRestores(t *testing.T) {
	c := newReleaseCounter()
	for range 3 {
		c.event(1, 2, appdomain.ReleaseEventDownloaded, "2026-12-23", map[string]string{"brand": "xiaomi", "region": ""})
	}
	batch, _ := c.take()
	if len(batch.Counts) != 2 || len(batch.Downloads) != 2 {
		t.Fatalf("应合并成总计与品牌两行、版本与安装包两行: %+v", batch)
	}
	c.event(1, 2, appdomain.ReleaseEventDownloaded, "2026-12-23", nil)
	c.putBack(batch)
	batch, _ = c.take()
	var total int64
	for _, row := range batch.Counts {
		if row.Dimension == "" {
			total = row.Downloaded
		}
	}
	if total != 4 {
		t.Fatalf("写库失败的计数应放回，得到 %d", total)
	}

	now := time.Now()
	client := appdomain.ReleaseClient{DeviceID: "d1", VersionCode: 1, Attributes: map[string]string{"a": "1", "b": "2"}}
	c.sight(1, client, now)
	c.take()
	c.sight(1, client, now.Add(time.Hour))
	if _, clients := c.take(); len(clients) != 0 {
		t.Fatal("环境没变不应重复写")
	}
	client.VersionCode = 2
	c.sight(1, client, now.Add(time.Hour))
	if _, clients := c.take(); len(clients) != 1 {
		t.Fatal("升级后应更新")
	}
}
