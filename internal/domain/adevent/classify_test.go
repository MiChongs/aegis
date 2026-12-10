package adevent

import (
	"testing"
	"time"
)

func TestClassifyRewarded(t *testing.T) {
	cases := []struct {
		name  string
		facts Facts
		want  Verdict
	}{
		{"播到结尾", Facts{Format: FormatRewarded, Result: ResultOK, Loaded: true, Shown: true, Completed: true, Rewarded: true},
			Verdict{Outcome: OutcomeCompleted, Loaded: true, Shown: true, Completed: true}},
		{"拿到奖励后提前关闭", Facts{Format: FormatRewarded, Result: ResultOK, Loaded: true, Shown: true, Rewarded: true},
			Verdict{Outcome: OutcomeSkipped, Loaded: true, Shown: true, Skipped: true}},
		{"没拿奖励就关", Facts{Format: FormatRewarded, Result: ResultOK, Loaded: true, Shown: true},
			Verdict{Outcome: OutcomeSkipped, Loaded: true, Shown: true, Skipped: true}},
		{"播放出错", Facts{Format: FormatRewarded, Result: ResultFailed, Stage: StageShow, Loaded: true, Shown: true},
			Verdict{Outcome: OutcomeShowFailed, FailStage: StageShow, Loaded: true, Shown: true}},
		{"出错前已播完", Facts{Format: FormatRewarded, Result: ResultFailed, Loaded: true, Shown: true, Completed: true},
			Verdict{Outcome: OutcomeCompleted, Loaded: true, Shown: true, Completed: true}},
		{"没有填充", Facts{Format: FormatRewarded, Result: ResultFailed, Stage: StageLoad},
			Verdict{Outcome: OutcomeLoadFailed, FailStage: StageLoad}},
		{"初始化失败", Facts{Format: FormatRewarded, Result: ResultFailed, Stage: StageInit},
			Verdict{Outcome: OutcomeLoadFailed, FailStage: StageInit}},
		{"加载超时", Facts{Format: FormatRewarded, Result: ResultTimeout, Loaded: true},
			Verdict{Outcome: OutcomeTimeout, FailStage: StageLoad}},
		{"加载到了没放出来", Facts{Format: FormatRewarded, Result: ResultFailed, Stage: StageShow, Loaded: true},
			Verdict{Outcome: OutcomeShowFailed, FailStage: StageShow, Loaded: true}},
		{"SDK 不可用", Facts{Format: FormatRewarded, Result: ResultUnavailable, Loaded: true},
			Verdict{Outcome: OutcomeUnavailable, FailStage: StageInit}},
		{"展示前离开", Facts{Format: FormatRewarded, Result: ResultCancelled, Stage: StageLoad},
			Verdict{Outcome: OutcomeCancelled, FailStage: StageLoad}},
		{"展示中页面没了", Facts{Format: FormatRewarded, Result: ResultCancelled, Loaded: true, Shown: true},
			Verdict{Outcome: OutcomeSkipped, Loaded: true, Shown: true, Skipped: true}},
		{"展示过一定加载过", Facts{Format: FormatRewarded, Result: ResultOK, Shown: true, Completed: true},
			Verdict{Outcome: OutcomeCompleted, Loaded: true, Shown: true, Completed: true}},
	}
	for _, tc := range cases {
		if got := Classify(tc.facts, 0); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestClassifySplashByDuration(t *testing.T) {
	base := Facts{Format: FormatSplash, Result: ResultOK, Loaded: true, Shown: true}
	long := base
	long.ShowMs = 4800
	if got := Classify(long, 0); got.Outcome != OutcomeCompleted || !got.Completed {
		t.Fatalf("4.8 秒应算播完：%+v", got)
	}
	short := base
	short.ShowMs = 1200
	if got := Classify(short, 0); got.Outcome != OutcomeSkipped || !got.Skipped {
		t.Fatalf("1.2 秒应算跳过：%+v", got)
	}
	// 阈值按应用配置
	if got := Classify(short, 1000); got.Outcome != OutcomeCompleted {
		t.Fatalf("阈值 1 秒时 1.2 秒应算播完：%+v", got)
	}
	clicked := short
	clicked.Clicked = true
	if got := Classify(clicked, 0); got.Outcome != OutcomeClicked || got.Skipped || got.Completed {
		t.Fatalf("点击离开不算跳过也不算播完：%+v", got)
	}
}

func TestSplashCompleteMsFallsBackToDefault(t *testing.T) {
	for _, value := range []int{0, -1, 500, 999999} {
		if got := SplashCompleteMs(value); got != DefaultSplashCompleteMs {
			t.Errorf("%d → %d", value, got)
		}
	}
	if got := SplashCompleteMs(3000); got != 3000 {
		t.Errorf("3000 → %d", got)
	}
}

func TestNormalize(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	client := Client{DeviceID: " dev-1 ", AppVersion: "9.1.0", Platform: "Android", Brand: "Xiaomi"}
	if _, ok := Normalize(Input{EventID: "short", Format: FormatSplash}, client, now, 0); ok {
		t.Fatal("eventId 过短应丢弃")
	}
	if _, ok := Normalize(Input{EventID: "ev-12345678", Format: "banner"}, client, now, 0); ok {
		t.Fatal("未知形式应丢弃")
	}
	old := now.Add(-8 * 24 * time.Hour)
	event, ok := Normalize(Input{
		EventID: "ev-12345678", Format: "SPLASH", Loaded: true, Shown: true, ShowMs: 5100,
		ECPM: "1234.56789", Currency: "cny", NetworkName: "穿山甲", OccurredAt: &old,
	}, client, now, 0)
	if !ok {
		t.Fatal("应接受")
	}
	if event.Scene != SceneLaunch || event.Outcome != OutcomeCompleted || event.DeviceID != "dev-1" ||
		event.Platform != "android" || event.AppVersion != "9.1.0" || event.Currency != "CNY" {
		t.Fatalf("清洗结果不对：%+v", event)
	}
	if event.ECPM != 1234.5679 {
		t.Fatalf("eCPM %v", event.ECPM)
	}
	if !event.OccurredAt.Equal(now) {
		t.Fatalf("超过 7 天的发生时间应按收到时间记：%v", event.OccurredAt)
	}

	// 没展示的不记 eCPM 与展示时长；激励视频的奖励只在展示过时作数
	verified := true
	failed, _ := Normalize(Input{
		EventID: "ev-87654321", Format: FormatRewarded, Result: "failed", Stage: "load", ErrorCode: "6000",
		ShowMs: 900, ECPM: "50", Rewarded: true, Verified: &verified, AppVersion: "9.2.0",
	}, client, now, 0)
	if failed.Outcome != OutcomeLoadFailed || failed.ShowMs != 0 || failed.ECPM != 0 || failed.Rewarded ||
		failed.RewardVerified != nil || failed.AppVersion != "9.2.0" {
		t.Fatalf("失败记录清洗不对：%+v", failed)
	}

	// 没写结束方式但带错误码且未展示：按失败算
	implied, _ := Normalize(Input{EventID: "ev-11112222", Format: FormatRewarded, ErrorCode: "timeout"}, client, now, 0)
	if implied.Outcome != OutcomeLoadFailed {
		t.Fatalf("带错误码的未展示记录应算加载失败：%+v", implied)
	}
}

func TestFromSplashStatusMatchesMigration(t *testing.T) {
	cases := []struct {
		status, code string
		outcome      string
	}{
		{"shown", "", OutcomeSkipped},
		{"clicked", "", OutcomeClicked},
		{"timeout", "", OutcomeTimeout},
		{"failed", "6001", OutcomeLoadFailed},
		{"failed", "no_show", OutcomeShowFailed},
		{"failed", "9903", OutcomeShowFailed},
		{"failed", "not_ready", OutcomeShowFailed},
	}
	for _, tc := range cases {
		result, stage, loaded, shown, clicked, ok := FromSplashStatus(tc.status, tc.code)
		if !ok {
			t.Fatalf("%s 应认得", tc.status)
		}
		verdict := Classify(Facts{Format: FormatSplash, Result: result, Stage: stage, Loaded: loaded, Shown: shown,
			Clicked: clicked, ShowMs: 1000}, 0)
		if verdict.Outcome != tc.outcome {
			t.Errorf("%s/%s → %s，应为 %s", tc.status, tc.code, verdict.Outcome, tc.outcome)
		}
		if LegacySplashStatus(verdict.Outcome) != map[string]string{"shown": "shown", "clicked": "clicked",
			"timeout": "timeout", "failed": "failed"}[tc.status] {
			t.Errorf("%s 换回老状态不一致：%s", tc.status, LegacySplashStatus(verdict.Outcome))
		}
	}
	if _, _, _, _, _, ok := FromSplashStatus("bogus", ""); ok {
		t.Fatal("未知状态应丢弃")
	}
}

func TestCompute(t *testing.T) {
	m := Compute(Counters{
		Requests: 200, Filled: 150, Cached: 30, Impressions: 120, Clicks: 6, Completed: 90, Skipped: 30,
		Rewarded: 100, Granted: 95, LoadFailed: 40, Timeouts: 10, ShowFailed: 30, Users: 60,
		ECPMSum: 120 * 2000, PricedImpressions: 120,
	})
	check := func(name string, got, want float64) {
		if got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("fill", m.FillRate, 0.75)
	check("show", m.ShowRate, 0.8)
	check("impression", m.ImpressionRate, 0.6)
	check("ctr", m.CTR, 0.05)
	check("completion", m.CompletionRate, 0.75)
	check("skip", m.SkipRate, 0.25)
	check("grant", m.GrantRate, 0.95)
	check("failure", m.FailureRate, 0.4)
	check("cache", m.CacheHitRate, 0.2)
	check("perUser", m.ImpressionsPerUser, 2)
	check("avgEcpm", m.AvgECPM, 20)
	check("revenue", m.EstimatedRevenue, 2.4)
	if zero := Compute(Counters{}); zero.FillRate != 0 || zero.AvgECPM != 0 {
		t.Fatalf("分母为 0 时应为 0：%+v", zero)
	}
}
