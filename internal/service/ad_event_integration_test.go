package service

import (
	"os"
	"testing"
	"time"

	"go.uber.org/zap"

	"aegis/internal/config"
	"aegis/internal/domain/adevent"
	"aegis/internal/domain/adpolicy"
	pgrepo "aegis/internal/repository/postgres"
)

// 广告事件的端到端集成测试：真实 Postgres，走一遍
// 「账号绑定（自带标识 / 令牌 / 匿名 / 伪造标识）→ 开屏按时长判定播完与跳过 → 激励视频与观看记录对上到账 →
// 看板汇总、环比、趋势补零、分组、失败原因、时长分布 → 明细筛选 → 用户指标 → 开屏频控读新表 → 旧表数据搬迁」。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestAdEventsIntegration
func TestAdEventsIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	rewarded := NewRewardedAdService(zap.NewNop(), pg, config.Config{})
	policySvc := NewAdPolicyService(zap.NewNop(), pg, rewarded)
	svc := policySvc.Events()
	const appID = int64(20100)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'ad-events-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	userA := insertTestUser(t, ctx, pool, appID, "ev-a", "0")
	userB := insertTestUser(t, ctx, pool, appID, "ev-b", "0")
	tagA := rewarded.AdUserToken(ctx, appID, userA)
	if _, err := policySvc.SavePolicy(ctx, adpolicy.SavePolicyInput{AppID: appID, ConsentVersion: 1, VipExempt: true,
		Splash: adpolicy.SplashConfig{Enabled: true, DailyLimit: 5, CompleteMs: 4000}}); err != nil {
		t.Fatal(err)
	}
	if _, err := policySvc.SavePolicy(ctx, adpolicy.SavePolicyInput{AppID: appID, ConsentVersion: 1,
		Splash: adpolicy.SplashConfig{CompleteMs: 500}}); errCode(err) != 40000 {
		t.Fatalf("播完时长越界应被拒，得到 %v", err)
	}

	now := time.Now().UTC()
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	verified := true
	client := adevent.Client{DeviceID: "dev-a", AppVersion: "9.1.0", Platform: "android", Brand: "Xiaomi"}
	report, err := svc.Report(ctx, adevent.ReportInput{AppID: appID, TokenUserID: userB, Client: client, Events: []adevent.Input{
		// 发生时登录的是 A（自带标识），换成 B 之后才补报：仍记在 A 上
		{EventID: "ev-splash-01", Format: "splash", AdUserID: tagA, Result: "ok", Loaded: true, Shown: true, ShowMs: 4200,
			LoadMs: 900, NetworkName: "穿山甲", ECPM: "2000", Currency: "CNY", OccurredAt: at(time.Minute)},
		{EventID: "ev-splash-02", Format: "splash", AdUserID: tagA, Result: "ok", Loaded: true, Shown: true, ShowMs: 1500,
			LoadMs: 700, NetworkName: "优量汇", ECPM: "1000", OccurredAt: at(2 * time.Minute)},
		{EventID: "ev-splash-03", Format: "splash", AdUserID: tagA, Result: "ok", Loaded: true, Shown: true, Clicked: true,
			ShowMs: 800, LoadMs: 600, OccurredAt: at(3 * time.Minute)},
		// 伪造的标识：不挂任何人，也不退回令牌的账号
		{EventID: "ev-splash-04", Format: "splash", AdUserID: "12345.deadbeefdeadbeef", Result: "timeout", OccurredAt: at(4 * time.Minute)},
		// 没带标识、没声明匿名：按令牌记到 B
		{EventID: "ev-reward-01", Format: "rewarded", Scene: "vip_day", PlacementID: "p1", Result: "ok", Loaded: true, Cached: true,
			Shown: true, Completed: true, Rewarded: true, Verified: &verified, TransID: "trans-0001", ShowMs: 30000,
			NetworkName: "快手", ECPM: "3000"},
		// 声明匿名：只留设备
		{EventID: "ev-reward-02", Format: "rewarded", Scene: "vip_day", PlacementID: "p1", Anonymous: true, Result: "ok",
			Loaded: true, Shown: true, Rewarded: true, TransID: "trans-0002", ShowMs: 20000},
		{EventID: "ev-reward-03", Format: "rewarded", Scene: "vip_day", PlacementID: "p1", AdUserID: tagA, Result: "ok",
			Loaded: true, Shown: true, ShowMs: 3000},
		{EventID: "ev-reward-04", Format: "rewarded", Scene: "music", PlacementID: "p2", AdUserID: tagA, Result: "failed",
			Stage: "load", ErrorCode: "6000", ErrorMsg: "no fill", LoadMs: 2500},
		{EventID: "ev-reward-05", Format: "rewarded", Scene: "music", PlacementID: "p2", AdUserID: tagA, Result: "unavailable"},
		{EventID: "ev-reward-05", Format: "rewarded", Result: "ok"},
		{EventID: "bad", Format: "rewarded"},
		{EventID: "ev-banner-01", Format: "banner"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if report.Received != 12 || report.Recorded != 9 {
		t.Fatalf("应记录 9 条，得到 %+v", report)
	}
	again, err := svc.Report(ctx, adevent.ReportInput{AppID: appID, Events: []adevent.Input{{EventID: "ev-splash-01", Format: "splash"}}})
	if err != nil || again.Recorded != 0 {
		t.Fatalf("重传不应重复记录，得到 %+v / %v", again, err)
	}

	// 账号绑定
	owners := map[string]struct {
		user int64
		bind string
	}{}
	rows, err := pool.Query(ctx, `SELECT event_id, COALESCE(user_id, 0), bind_source, outcome FROM app_ad_events WHERE appid = $1`, appID)
	if err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]string{}
	for rows.Next() {
		var id, bind, outcome string
		var user int64
		if err := rows.Scan(&id, &user, &bind, &outcome); err != nil {
			t.Fatal(err)
		}
		owners[id] = struct {
			user int64
			bind string
		}{user, bind}
		outcomes[id] = outcome
	}
	rows.Close()
	expectOwner := map[string]int64{"ev-splash-01": userA, "ev-splash-04": 0, "ev-reward-01": userB, "ev-reward-02": 0, "ev-reward-03": userA}
	for id, want := range expectOwner {
		if owners[id].user != want {
			t.Errorf("%s 应属于 %d，实际 %d（%s）", id, want, owners[id].user, owners[id].bind)
		}
	}
	if owners["ev-splash-01"].bind != adevent.BindTag || owners["ev-reward-01"].bind != adevent.BindToken {
		t.Fatalf("绑定来源不对：%+v", owners)
	}
	expectOutcome := map[string]string{
		"ev-splash-01": "completed", "ev-splash-02": "skipped", "ev-splash-03": "clicked", "ev-splash-04": "timeout",
		"ev-reward-01": "completed", "ev-reward-02": "skipped", "ev-reward-03": "skipped", "ev-reward-04": "load_failed",
		"ev-reward-05": "unavailable",
	}
	for id, want := range expectOutcome {
		if outcomes[id] != want {
			t.Errorf("%s 结局应为 %s，实际 %s", id, want, outcomes[id])
		}
	}

	// 激励视频的观看记录已发放：按交易号对上，算进到账
	if _, err := pool.Exec(ctx, `INSERT INTO app_rewarded_ad_views (appid, user_id, trans_id, scene, status, granted_at)
VALUES ($1, $2, 'trans-0001', 'vip_day', 'granted', NOW())`, appID, userB); err != nil {
		t.Fatal(err)
	}

	// 看板
	board, err := svc.Metrics(ctx, MetricsQuery{Filter: adevent.Filter{AppID: appID}, Days: 7, Timezone: "Asia/Shanghai"})
	if err != nil {
		t.Fatal(err)
	}
	s := board.Summary
	if s.Attempts != 9 || s.Unavailable != 1 || s.Requests != 8 || s.Filled != 6 || s.Impressions != 6 ||
		s.Completed != 2 || s.Skipped != 3 || s.ClickedOut != 1 || s.Clicks != 1 || s.Rewarded != 2 || s.Granted != 1 ||
		s.SkippedBeforeReward != 1 || s.LoadFailed != 1 || s.Timeouts != 1 || s.Cached != 1 {
		t.Fatalf("汇总计数不对：%+v", s.Counters)
	}
	if s.FillRate != 0.75 || s.CompletionRate != 0.3333 || s.SkipRate != 0.5 || s.GrantRate != 0.5 || s.Accounts != 2 {
		t.Fatalf("比率不对：%+v", s.Rates)
	}
	// eCPM 按分：(2000 + 1000 + 3000) / 3 = 2000 分 = 20 元；收益 6000 / 1000 / 100 = 0.06 元
	if s.AvgECPM != 20 || s.EstimatedRevenue != 0.06 || s.PricedImpressions != 3 {
		t.Fatalf("eCPM 与收益不对：%+v", s)
	}
	if board.Interval != "day" || len(board.Trend) != 7 || board.SplashCompleteMs != 4000 {
		t.Fatalf("趋势应补齐 7 天：%s %d %d", board.Interval, len(board.Trend), board.SplashCompleteMs)
	}
	if board.Previous.Attempts != 0 {
		t.Fatalf("上一段窗口没有数据：%+v", board.Previous.Counters)
	}
	if len(board.Errors) != 2 || board.Errors[0].Count != 1 {
		t.Fatalf("失败原因应有超时与无填充两类：%+v", board.Errors)
	}
	var showTotal int64
	for _, bucket := range board.ShowDurations {
		showTotal += bucket.Count
	}
	if showTotal != 6 {
		t.Fatalf("展示时长分布应覆盖 6 次展示，得到 %d", showTotal)
	}
	hourly, err := svc.Metrics(ctx, MetricsQuery{Filter: adevent.Filter{AppID: appID, Format: "splash"}, Days: 1})
	if err != nil || hourly.Interval != "hour" || len(hourly.Trend) != 24 || hourly.Summary.Attempts != 4 {
		t.Fatalf("一天的窗口应按小时分桶：%v %+v", err, hourly)
	}

	byFormat, err := svc.Breakdown(ctx, MetricsQuery{Filter: adevent.Filter{AppID: appID}, Days: 7}, adevent.DimensionFormat)
	if err != nil || len(byFormat.Groups) != 2 || byFormat.Groups[0].Key != "rewarded" || byFormat.Groups[0].Label != "激励视频" {
		t.Fatalf("按形式分组不对：%+v / %v", byFormat, err)
	}
	byNetwork, err := svc.Breakdown(ctx, MetricsQuery{Filter: adevent.Filter{AppID: appID, Format: "splash"}, Days: 7}, adevent.DimensionNetwork)
	if err != nil || len(byNetwork.Groups) != 3 {
		t.Fatalf("开屏按网络分组应有 穿山甲 / 优量汇 / 未知 三组：%+v / %v", byNetwork, err)
	}
	if _, err := svc.Breakdown(ctx, MetricsQuery{Filter: adevent.Filter{AppID: appID}}, "nonsense"); errCode(err) != 40000 {
		t.Fatalf("未知维度应被拒：%v", err)
	}
	if _, err := svc.Metrics(ctx, MetricsQuery{Filter: adevent.Filter{AppID: appID}, Timezone: "Mars/Base"}); errCode(err) != 40000 {
		t.Fatalf("未知时区应被拒：%v", err)
	}

	// 明细
	list, err := svc.ListEvents(ctx, adevent.Query{Filter: adevent.Filter{AppID: appID, Format: "rewarded"}, Keyword: "trans-0001"})
	if err != nil || list.Total != 1 || list.Items[0].RewardStatus != "granted" || list.Items[0].Account != "ev-b" ||
		list.Items[0].RewardVerified == nil || !*list.Items[0].RewardVerified {
		t.Fatalf("明细应带上观看记录的结论：%+v / %v", list, err)
	}
	guests, err := svc.ListEvents(ctx, adevent.Query{Filter: adevent.Filter{AppID: appID, SignedIn: ptrTo(false)}})
	if err != nil || guests.Total != 2 {
		t.Fatalf("未登录的记录应有 2 条：%+v / %v", guests, err)
	}

	// 用户指标
	userMetrics, err := svc.UserMetrics(ctx, appID, userA)
	if err != nil {
		t.Fatal(err)
	}
	if userMetrics.All.Attempts != 6 || userMetrics.Splash.Impressions != 3 || userMetrics.Rewarded.Attempts != 3 ||
		len(userMetrics.Devices) != 1 || userMetrics.LastShownAt == nil || len(userMetrics.Recent) != 6 {
		t.Fatalf("用户指标不对：%+v", userMetrics)
	}

	// 开屏频控读新表：A 今天展示了 3 次（播完、跳过、点击都算展示）
	clientPolicy, err := policySvc.ClientPolicy(ctx, appID, userA, "dev-a")
	if err != nil || clientPolicy.Splash.TodayCount != 3 {
		t.Fatalf("开屏频控应数到 3 次展示：%+v / %v", clientPolicy, err)
	}
	legacy, err := policySvc.ListSplashEvents(ctx, adpolicy.SplashQuery{AppID: appID, UserID: userA, Status: "shown"})
	if err != nil || legacy.Total != 2 || legacy.Items[0].Status != "shown" {
		t.Fatalf("老接口的 shown 应包含播完与跳过：%+v / %v", legacy, err)
	}
	profile, err := policySvc.UserProfile(ctx, appID, userA)
	if err != nil || profile.Splash.Shown != 3 || profile.Splash.Completed != 1 || profile.Splash.Skipped != 1 {
		t.Fatalf("用户详情的开屏汇总不对：%+v / %v", profile, err)
	}

	// 旧表里的行在迁移重跑时搬过来，重复执行不重复
	if _, err := pool.Exec(ctx, `INSERT INTO app_splash_ad_events (appid, user_id, event_id, device_id, placement_id, status,
shown_ms, error_code, occurred_at) VALUES
($1, $2, 'old-0000001', 'dev-old', 'sp', 'shown', 5000, '', NOW()),
($1, NULL, 'old-0000002', 'dev-old', 'sp', 'failed', 0, 'no_show', NOW())`, appID, userB); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../migrations/postgres/000194_ad_events.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 2; round++ {
		if _, err := pool.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("重跑 000194：%v", err)
		}
	}
	moved, err := svc.ListEvents(ctx, adevent.Query{Filter: adevent.Filter{AppID: appID}, Keyword: "old-"})
	if err != nil || moved.Total != 2 {
		t.Fatalf("旧表的两行应搬过来且只搬一次：%+v / %v", moved, err)
	}
	for _, item := range moved.Items {
		want := map[string]string{"old-0000001": "completed", "old-0000002": "show_failed"}[item.EventID]
		if item.Outcome != want || item.Scene != "launch" {
			t.Errorf("%s 搬过来的结局应为 %s，实际 %+v", item.EventID, want, item)
		}
	}
}
