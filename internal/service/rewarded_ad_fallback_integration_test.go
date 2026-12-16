package service

import (
	"testing"

	"aegis/internal/config"
	cardkeydomain "aegis/internal/domain/cardkey"
	rewardedad "aegis/internal/domain/rewardedad"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 双方确认模式的兜底结算：平台回调到了、客户端过了宽限期仍没上报的观看，按平台的确认发奖；
// 场景从回调里百分号编码的 EXTRAINFO 取，取不到时只认广告位唯一挂着的场景。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestRewardedAdFallbackIntegration
func TestRewardedAdFallbackIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	rewarded := NewRewardedAdService(zap.NewNop(), pg, config.Config{})
	const appID = int64(20300)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'fallback-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}

	integral := func(amount int64) []rewardedad.Reward {
		return []rewardedad.Reward{{Type: cardkeydomain.RewardIntegral, Amount: amount}}
	}
	// 一个广告位挂两个场景（与线上「支持开发」「看广告领会员」共用广告位相同），另一个广告位只挂一个。
	scenes := []rewardedad.Scene{
		{Key: "support", Name: "支持开发", PlacementID: "shared", Enabled: true, Rewards: integral(20)},
		{Key: "vip", Name: "看广告领会员", PlacementID: "shared", Enabled: true, Rewards: integral(50)},
		{Key: "solo", Name: "单独场景", PlacementID: "solo-placement", Enabled: true, Rewards: integral(5)},
	}
	if _, err := rewarded.SaveConfig(ctx, rewardedad.SaveConfigInput{
		AppID: appID, Enabled: true, Provider: rewardedad.ProviderApex, ProviderAppID: "1", SecurityKey: "fallback-key",
		VerifyMode: rewardedad.VerifyDual, Scenes: scenes, Operator: "admin",
	}, "fallback-test"); err != nil {
		t.Fatal(err)
	}

	user := insertTestUser(t, ctx, pool, appID, "fallback-a", "0")
	status, err := rewarded.ClientStatus(ctx, appID, user)
	if err != nil {
		t.Fatal(err)
	}
	callback := func(trans, placement, extra string) {
		t.Helper()
		valid, reason := rewarded.AdCallback(ctx, AdCallbackInput{
			AppID: appID, UserID: status.UserID, TransID: trans, Sign: rewardedad.CallbackSign("fallback-key", trans),
			PlacementID: placement, Extra: extra,
		})
		if !valid || reason != rewardedad.StatusPending {
			t.Fatalf("dual mode should hold %s pending for the client report, got %v %q", trans, valid, reason)
		}
	}
	age := func(trans string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE app_rewarded_ad_views SET server_verified_at = NOW() - INTERVAL '10 minutes'
WHERE appid = $1 AND trans_id = $2`, appID, trans); err != nil {
			t.Fatal(err)
		}
	}
	read := func(trans string) (string, string, string) {
		t.Helper()
		var status, reason, scene string
		if err := pool.QueryRow(ctx, `SELECT status, reason, scene FROM app_rewarded_ad_views WHERE appid = $1 AND trans_id = $2`,
			appID, trans).Scan(&status, &reason, &scene); err != nil {
			t.Fatal(err)
		}
		return status, reason, scene
	}

	// 线上回调的真实形态：EXTRAINFO 的 JSON 被百分号编码了一遍
	callback("fb-encoded", "shared", `%7B%22aegisScene%22%3A%22support%22%2C%22AD_BTD%22%3A%22x_1%22%7D`)
	if _, _, scene := read("fb-encoded"); scene != "support" {
		t.Fatalf("the callback should read the scene from the encoded extra, got %q", scene)
	}
	age("fb-encoded")
	callback("fb-ambiguous", "shared", "")
	age("fb-ambiguous")
	callback("fb-solo", "solo-placement", "")
	age("fb-solo")
	callback("fb-fresh", "shared", `{"aegisScene":"vip"}`)

	// 客户端上报了、平台没回调的：兜底不碰
	pending, err := rewarded.Claim(ctx, RewardedAdClaimInput{AppID: appID, UserID: user, Scene: "vip", TransID: "fb-client", PlacementID: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != rewardedad.StatusPending {
		t.Fatalf("a client report without a callback should wait, got %q", pending.Status)
	}

	granted, err := rewarded.RunServerOnlyFallback(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if granted != 2 {
		t.Fatalf("the encoded and the single-scene views should be granted, got %d", granted)
	}
	if status, _, scene := read("fb-encoded"); status != rewardedad.StatusGranted || scene != "support" {
		t.Fatalf("encoded extra view: got %q %q", status, scene)
	}
	if status, _, scene := read("fb-solo"); status != rewardedad.StatusGranted || scene != "solo" {
		t.Fatalf("single-scene placement view: got %q %q", status, scene)
	}
	if status, reason, _ := read("fb-ambiguous"); status != rewardedad.StatusRejected || reason != rewardedad.ReasonSceneUnavailable {
		t.Fatalf("a shared placement without a scene must not be guessed, got %q %q", status, reason)
	}
	if status, _, _ := read("fb-fresh"); status != rewardedad.StatusPending {
		t.Fatalf("a callback inside the grace period should keep waiting, got %q", status)
	}
	if status, _, _ := read("fb-client"); status != rewardedad.StatusPending {
		t.Fatalf("a client-only view should keep waiting, got %q", status)
	}
	var balance int64
	if err := pool.QueryRow(ctx, `SELECT integral FROM users WHERE id = $1`, user).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 25 {
		t.Fatalf("20 + 5 integral should have been granted, got %d", balance)
	}

	// 再跑一遍：已结算的不会重发
	again, err := rewarded.RunServerOnlyFallback(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("a second run should settle nothing, got %d", again)
	}

	// 客户端迟到的上报落在已发放的行上：只读不写，不再发一次
	late, err := rewarded.Claim(ctx, RewardedAdClaimInput{AppID: appID, UserID: user, Scene: "support", TransID: "fb-encoded", PlacementID: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	if late.Status != rewardedad.StatusGranted {
		t.Fatalf("a late client report should see the granted view, got %q", late.Status)
	}
	if err := pool.QueryRow(ctx, `SELECT integral FROM users WHERE id = $1`, user).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 25 {
		t.Fatalf("a late client report must not grant twice, got %d", balance)
	}
}
