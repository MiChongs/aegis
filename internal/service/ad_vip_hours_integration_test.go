package service

import (
	"strings"
	"testing"
	"time"

	"aegis/internal/config"
	"aegis/internal/domain/adpolicy"
	cardkeydomain "aegis/internal/domain/cardkey"
	rewardedad "aegis/internal/domain/rewardedad"
	vipdomain "aegis/internal/domain/vip"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 「会员时长」、看广告会员累计上限与免广告权益标识的端到端集成测试：真实 Postgres，跑全部迁移，
// 再走一遍「每次 12 小时、累计最多 12 小时 → 第二次只发积分 → 免广告只认 no_ad → 付费档位带 no_ad 即免除」。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestAdVipHoursIntegration
func TestAdVipHoursIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	vip := NewVipService(zap.NewNop(), pg)
	rewarded := NewRewardedAdService(zap.NewNop(), pg, config.Config{})
	ads := NewAdPolicyService(zap.NewNop(), pg, rewarded)
	const appID = int64(20001)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'ad-vip-hours-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"no_ad", "export"} {
		if _, err := vip.AdminSaveFeature(ctx, vipdomain.FeatureMutation{AppID: appID, Tag: tag, Name: ptrTo(tag)}); err != nil {
			t.Fatal(err)
		}
	}
	userA := insertTestUser(t, ctx, pool, appID, "ad-hours-a", "0")
	userB := insertTestUser(t, ctx, pool, appID, "ad-hours-b", "0")

	keepAds := false
	scene := rewardedad.Scene{
		Key: "vip", Name: "看广告领会员", PlacementID: "p1", Enabled: true,
		Rewards: []rewardedad.Reward{
			{Type: rewardedad.RewardVipHours, Amount: 12},
			{Type: cardkeydomain.RewardIntegral, Amount: 50},
		},
		Membership: rewardedad.SceneMembership{Features: []string{"export"}, AdFree: &keepAds, MaxHours: 12},
	}
	if _, err := rewarded.SaveConfig(ctx, rewardedad.SaveConfigInput{
		AppID: appID, Enabled: true, VerifyMode: rewardedad.VerifyClient, Scenes: []rewardedad.Scene{scene}, Operator: "admin",
	}, "ad-vip-hours-test"); err != nil {
		t.Fatal(err)
	}

	verified := true
	claim := func(user int64, trans string) *rewardedad.ClaimResult {
		t.Helper()
		view, err := rewarded.Claim(ctx, RewardedAdClaimInput{AppID: appID, UserID: user, Scene: "vip", TransID: trans, Verified: &verified})
		if err != nil {
			t.Fatal(err)
		}
		if view.Status != rewardedad.StatusGranted {
			t.Fatalf("claim should be granted, got %+v", view)
		}
		return view
	}

	// 第一次：顺延 12 小时（不是一整天）
	first := claim(userA, "hours-0001")
	if len(first.Results) == 0 || first.Results[0].Detail != "会员 12 小时" {
		t.Fatalf("first claim should grant 12 hours, got %+v", first.Results)
	}
	ent := mustEntitlement(t, vip, appID, userA)
	if !ent.IsVIP || ent.RemainingSeconds < 11*3600 || ent.RemainingSeconds > 12*3600 {
		t.Fatalf("membership should last 12 hours, got %+v", ent)
	}

	// 第二次：看广告会员还剩将近 12 小时，上限只剩几秒以内，会员不再发；积分照发
	second := claim(userA, "hours-0002")
	membership, points := second.Results[0], second.Results[1]
	// 第一次领完到第二次结算之间过去的那几秒会空出一点余量：要么整项不发，要么只补那几秒
	if !strings.Contains(membership.Detail, "最多累计 12 小时") {
		t.Fatalf("second claim should hit the cap, got %+v", second.Results)
	}
	if points.Type != cardkeydomain.RewardIntegral || points.TransactionNo == "" {
		t.Fatalf("integral should still be granted, got %+v", points)
	}
	after := mustEntitlement(t, vip, appID, userA)
	if after.ExpireAt == nil || ent.ExpireAt == nil || after.ExpireAt.Sub(*ent.ExpireAt) > time.Minute {
		t.Fatalf("cap reached: expiry should not move, before %v after %v", ent.ExpireAt, after.ExpireAt)
	}

	// 免广告权益标识：设了 no_ad 以后，看广告赠送的会员（场景不带 no_ad）不免广告
	noAd := "no_ad"
	if _, err := ads.SavePolicy(ctx, adpolicy.SavePolicyInput{AppID: appID, Enabled: true, ConsentVersion: 1,
		VipExempt: true, ExemptFeature: &noAd, Splash: adpolicy.SplashConfig{Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	policy, err := ads.ClientPolicy(ctx, appID, userA, "")
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Vip || policy.AdFree || policy.Exempt || policy.ExemptFeature != "no_ad" {
		t.Fatalf("ad-granted membership without no_ad is not exempt, got %+v", policy)
	}

	// 场景的会员权益里加上 no_ad：同一段会员随即免广告（就算场景本身设为不免）
	scene.Membership.Features = []string{"export", "no_ad"}
	if _, err := rewarded.SaveConfig(ctx, rewardedad.SaveConfigInput{
		AppID: appID, Enabled: true, VerifyMode: rewardedad.VerifyClient, Scenes: []rewardedad.Scene{scene}, Operator: "admin",
	}, "ad-vip-hours-test"); err != nil {
		t.Fatal(err)
	}
	if policy, err = ads.ClientPolicy(ctx, appID, userA, ""); err != nil || !policy.AdFree || !policy.Exempt {
		t.Fatalf("membership carrying no_ad should be exempt, got %+v / %v", policy, err)
	}

	// 老版本控制台保存（不带 exemptFeature）不会清掉它
	if _, err := ads.SavePolicy(ctx, adpolicy.SavePolicyInput{AppID: appID, Enabled: true, ConsentVersion: 1,
		VipExempt: true, Splash: adpolicy.SplashConfig{Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	admin, err := ads.AdminPolicy(ctx, appID)
	if err != nil || admin.ExemptFeature != "no_ad" {
		t.Fatalf("saving without exemptFeature should keep it, got %+v / %v", admin, err)
	}

	// 付费档位：管理员按带 no_ad 的功能开通 30 天，免广告；不带 no_ad 的不免
	if _, err := vip.AdminGrantVip(ctx, AdminVipGrantInput{AppID: appID, UserID: userB, Days: 30,
		Features: []string{"export"}, Reason: "测试", Operator: "admin"}); err != nil {
		t.Fatal(err)
	}
	if policy, err = ads.ClientPolicy(ctx, appID, userB, ""); err != nil || !policy.Vip || policy.AdFree {
		t.Fatalf("paid membership without no_ad keeps ads under the feature rule, got %+v / %v", policy, err)
	}
	if _, err := vip.AdminGrantVip(ctx, AdminVipGrantInput{AppID: appID, UserID: userB, Days: 30,
		Features: []string{"no_ad"}, Reason: "测试", Operator: "admin"}); err != nil {
		t.Fatal(err)
	}
	if policy, err = ads.ClientPolicy(ctx, appID, userB, ""); err != nil || !policy.AdFree || !policy.Exempt || policy.Splash.Available {
		t.Fatalf("membership with no_ad should be exempt and see no splash, got %+v / %v", policy, err)
	}
}
