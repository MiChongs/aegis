package ticket

import (
	"testing"
	"time"
)

func TestNormalizeQueuePolicy(t *testing.T) {
	policy, err := NormalizeQueuePolicy(QueuePolicy{
		Enabled: true, Kinds: []string{"Feedback", "feedback", "ticket"}, Mode: "",
		Levels:        []QueueLevel{{TierID: 2, Label: " 领航者通道 ", BoostMinutes: 240}, {TierID: 5}},
		PriorityBoost: map[string]int{"urgent": 120, "low": 0},
	})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if policy.Mode != QueueModeWeighted || len(policy.Kinds) != 2 || policy.Levels[0].Label != "领航者通道" {
		t.Fatalf("unexpected policy: %+v", policy)
	}
	if _, ok := policy.PriorityBoost["low"]; ok {
		t.Fatalf("zero boost should be dropped: %+v", policy.PriorityBoost)
	}
	if policy.BaseLabel != "普通通道" || policy.AgentCapacity != 5 {
		t.Fatalf("defaults not applied: %+v", policy)
	}

	bad := []QueuePolicy{
		{Mode: "lottery"},
		{Enabled: true, Kinds: []string{}},
		{Kinds: []string{"chat"}},
		{Levels: []QueueLevel{{TierID: 1}, {TierID: 1}}},
		{Levels: []QueueLevel{{TierID: 0}}},
		{Levels: []QueueLevel{{TierID: 1, BoostMinutes: -1}}},
		{PriorityBoost: map[string]int{"vip": 10}},
		{MaxLength: -1},
	}
	for i, item := range bad {
		if _, err := NormalizeQueuePolicy(item); err == nil {
			t.Fatalf("case %d should fail: %+v", i, item)
		}
	}
}

func TestQueuePlaceWeighted(t *testing.T) {
	policy := QueuePolicy{
		Enabled: true, Kinds: []string{KindFeedback}, Mode: QueueModeWeighted, BaseLabel: "普通通道",
		Levels:        []QueueLevel{{TierID: 2, Label: "领航者通道", BoostMinutes: 240}, {TierID: 5, BoostMinutes: 120}, {TierID: 1, BoostMinutes: 30}},
		PriorityBoost: map[string]int{PriorityUrgent: 60},
	}
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

	plain := policy.Place(nil, nil, PriorityNormal, at)
	if plain.Priority || plain.Label != "普通通道" || !plain.OrderAt.Equal(at) || plain.Rank != 0 {
		t.Fatalf("plain: %+v", plain)
	}
	// 同时持有 VIP 与 SVIP：取靠前（更高）的 SVIP；通道名为空时用档位名
	svip := policy.Place([]int64{1, 5}, map[int64]string{5: "SVIP"}, PriorityUrgent, at)
	if svip.TierID != 5 || svip.Label != "SVIP" || svip.BoostMinutes != 180 || !svip.OrderAt.Equal(at.Add(-180*time.Minute)) {
		t.Fatalf("svip: %+v", svip)
	}
	// 提前量模式下，普通用户早到够久照样排在会员前面
	earlyPlain := policy.Place(nil, nil, PriorityNormal, at.Add(-5*time.Hour))
	lateNavigator := policy.Place([]int64{2}, nil, PriorityNormal, at)
	if !earlyPlain.OrderAt.Before(lateNavigator.OrderAt) {
		t.Fatalf("aging broken: %v vs %v", earlyPlain.OrderAt, lateNavigator.OrderAt)
	}
	if !policy.Covers(KindFeedback) || policy.Covers(KindTicket) {
		t.Fatal("covers")
	}
}

func TestQueuePlaceStrict(t *testing.T) {
	policy := QueuePolicy{
		Enabled: true, Mode: QueueModeStrict, BaseLabel: "普通",
		Levels: []QueueLevel{{TierID: 2, BoostMinutes: 999}, {TierID: 5}},
	}
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	top := policy.Place([]int64{2}, nil, PriorityNormal, at)
	second := policy.Place([]int64{5}, nil, PriorityNormal, at)
	plain := policy.Place(nil, nil, PriorityNormal, at)
	if top.Rank != 2 || second.Rank != 1 || plain.Rank != 0 {
		t.Fatalf("ranks: %d %d %d", top.Rank, second.Rank, plain.Rank)
	}
	// 严格分级不叠档位提前量
	if !top.OrderAt.Equal(at) || top.Label != "会员通道" {
		t.Fatalf("strict top: %+v", top)
	}
	again := policy.LevelOf(5, map[int64]string{5: "SVIP"}, PriorityNormal, at)
	if again.Rank != 1 || again.Label != "SVIP" {
		t.Fatalf("level of: %+v", again)
	}
}

func TestQueueEstimateAndText(t *testing.T) {
	if QueueEstimate(3, 2, 24*time.Hour) != nil {
		t.Fatal("too few samples should give no estimate")
	}
	// 一天出队 48 张 = 每 30 分钟一张；前面 3 位 → 第 4 张 → 120 分钟
	if got := QueueEstimate(3, 48, 24*time.Hour); got == nil || *got != 120 {
		t.Fatalf("estimate: %v", got)
	}
	if got := QueueEstimate(0, 100000, 24*time.Hour); got == nil || *got != 1 {
		t.Fatalf("estimate floor: %v", got)
	}
	if text := QueueStatusText(QueueStatus{State: QueueStateQueued, Ahead: 2}, true); text != "正在排队中，前面还有 2 位" {
		t.Fatal(text)
	}
	if text := QueueStatusText(QueueStatus{State: QueueStateQueued}, true); text != "正在排队中，下一位就是您" {
		t.Fatal(text)
	}
	if text := QueueStatusText(QueueStatus{State: QueueStateQueued, Ahead: 9}, false); text != "正在排队中，请耐心等待" {
		t.Fatal(text)
	}
	if text := QueueStatusText(QueueStatus{State: QueueStateServing}, true); text != "已安排专人处理，请留意回复" {
		t.Fatal(text)
	}
}
