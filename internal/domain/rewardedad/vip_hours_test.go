package rewardedad

import (
	"strings"
	"testing"

	cardkeydomain "aegis/internal/domain/cardkey"
)

func TestCapMembershipSeconds(t *testing.T) {
	const hour = int64(3600)
	cases := []struct {
		name      string
		requested int64
		remaining int64
		maxHours  int
		want      int64
	}{
		{"不限", 24 * hour, 100 * hour, 0, 24 * hour},
		{"首次 12 小时、上限 12", 12 * hour, 0, 12, 12 * hour},
		{"还剩 5 小时只补到 12", 12 * hour, 5 * hour, 12, 7 * hour},
		{"已满不发", 12 * hour, 12 * hour, 12, 0},
		{"超出上限也不发", 12 * hour, 20 * hour, 12, 0},
		{"整天按上限截断", 24 * hour, 0, 12, 12 * hour},
		{"负余量按 0", 3 * hour, -10, 12, 3 * hour},
		{"没配时长", 0, 0, 12, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CapMembershipSeconds(tc.requested, tc.remaining, tc.maxHours); got != tc.want {
				t.Fatalf("CapMembershipSeconds(%d, %d, %d) = %d, want %d", tc.requested, tc.remaining, tc.maxHours, got, tc.want)
			}
		})
	}
}

func TestVipHoursReward(t *testing.T) {
	spec, ok := FindRewardSpec(RewardVipHours)
	if !ok || spec.Unit != "小时" || spec.Max != MaxVipHours {
		t.Fatalf("vip_hours spec = %+v, %v", spec, ok)
	}
	found := false
	for _, item := range RewardCatalog() {
		if item.Type == RewardVipHours {
			found = true
		}
	}
	if !found {
		t.Fatal("vip_hours missing from the rewarded ad catalog")
	}
	if err := ValidateRewards([]Reward{{Type: RewardVipHours, Amount: 12}}); err != nil {
		t.Fatalf("12 hours should be valid: %v", err)
	}
	for _, amount := range []int64{0, MaxVipHours + 1} {
		if err := ValidateRewards([]Reward{{Type: RewardVipHours, Amount: amount}}); err == nil {
			t.Fatalf("%d hours should be rejected", amount)
		}
	}
	if err := ValidateRewards([]Reward{{Type: RewardVipHours, Amount: 1}, {Type: RewardVipHours, Amount: 2}}); err == nil {
		t.Fatal("duplicate vip_hours should be rejected")
	}
}

func TestNormalizeRewardsKeepsVipHoursWithMembership(t *testing.T) {
	out := NormalizeRewards([]Reward{
		{Type: cardkeydomain.RewardIntegral, Amount: 50},
		{Type: RewardAICredit, Amount: 50},
		{Type: RewardVipHours, Amount: 12, RefID: 9},
	})
	if len(out) != 3 || out[0].Type != RewardVipHours || out[0].Amount != 12 || out[0].RefID != 0 {
		t.Fatalf("normalized rewards = %+v", out)
	}
	if out[1].Type != cardkeydomain.RewardIntegral || out[2].Type != RewardAICredit {
		t.Fatalf("normalized order = %+v", out)
	}
}

func TestSceneMembershipCap(t *testing.T) {
	scene := Scene{
		Key: "vip", Name: "看广告领会员", PlacementID: "5736335593863633", Enabled: true,
		Rewards:    []Reward{{Type: RewardVipHours, Amount: 12}, {Type: cardkeydomain.RewardIntegral, Amount: 50}},
		Membership: SceneMembership{MaxHours: 12},
	}
	if !scene.GrantsMembership() || !scene.GrantsVipDays() {
		t.Fatal("vip_hours should count as membership without a plan")
	}
	if err := ValidateScenes([]Scene{scene}); err != nil {
		t.Fatalf("scene should be valid: %v", err)
	}
	if summary := DescribeScene(scene, nil, nil); !strings.Contains(summary, "会员 12 小时") ||
		!strings.Contains(summary, "最多累计 12 小时") {
		t.Fatalf("scene summary = %q", summary)
	}

	noMembership := scene
	noMembership.Rewards = []Reward{{Type: cardkeydomain.RewardIntegral, Amount: 20}}
	if err := ValidateScenes([]Scene{noMembership}); err == nil {
		t.Fatal("a cap without membership rewards should be rejected")
	}
	tooLarge := scene
	tooLarge.Membership.MaxHours = MaxMembershipHours + 1
	if err := ValidateScenes([]Scene{tooLarge}); err == nil {
		t.Fatal("a cap beyond one year should be rejected")
	}
}

func TestDescribeMembershipSeconds(t *testing.T) {
	cases := map[int64]string{
		86400:      "会员 1 天",
		12 * 3600:  "会员 12 小时",
		7*3600 + 1: "会员 8 小时",
		2 * 86400:  "会员 2 天",
	}
	for seconds, want := range cases {
		if got := DescribeMembershipSeconds(seconds); got != want {
			t.Fatalf("DescribeMembershipSeconds(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestLifetimeConvertsVipHours(t *testing.T) {
	out := convertOwned([]Reward{{Type: RewardVipHours, Amount: 12}},
		SceneLifetime{Policy: LifetimeConvert, Target: cardkeydomain.RewardIntegral, PerVipDay: 10, PerFeatureHour: 10}, nil)
	if len(out) != 1 || out[0].Type != cardkeydomain.RewardIntegral || out[0].Amount != 5 {
		t.Fatalf("converted = %+v, want 5 integral", out)
	}
}
