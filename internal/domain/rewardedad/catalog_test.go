package rewardedad

import (
	"strings"
	"testing"
	"time"

	cardkeydomain "aegis/internal/domain/cardkey"
)

// 文档给的签名算法：sha256(securityKey + ":" + transId)。
// 期望值是 ToBid 系平台文档里公开的示例向量，独立于本实现；签名对不上时
// 错误只会说「不对」而不说「哪里不对」，所以要有字面量钉着。
func TestCallbackSignMatchesDocumentedAlgorithm(t *testing.T) {
	const (
		key   = "D46C4341E83F33DB0DF2BC42816F21B7"
		trans = "a78f36ed-95e5-4049-9647-dfc87e6df0e1"
		want  = "db10d4a82a32597a101841988bbee1bf5f3ebca9a512456817e301d89c721270"
	)
	if got := CallbackSign(key, trans); got != want {
		t.Fatalf("CallbackSign = %q, want %q", got, want)
	}
	if !VerifyCallbackSign(key, trans, strings.ToUpper(want)) {
		t.Fatal("大写的签名也应当通过")
	}
	got := CallbackSign("key", "trans")
	if VerifyCallbackSign("", "trans", got) || VerifyCallbackSign("key", "trans", "") {
		t.Fatal("密钥或签名为空时必须拒绝")
	}
	if VerifyCallbackSign("key", "other", got) {
		t.Fatal("换了 transId 的签名不应通过")
	}
}

func TestRewardCatalogOnlyOffersAllowedTypes(t *testing.T) {
	catalog := RewardCatalog()
	if len(catalog) != len(allowedRewardTypes) {
		t.Fatalf("目录应包含 %d 档，得到 %d", len(allowedRewardTypes), len(catalog))
	}
	for _, spec := range catalog {
		if spec.Type == cardkeydomain.RewardBalance || spec.Type == cardkeydomain.RewardDeviceSlots {
			t.Fatalf("%s 不应开放给激励广告", spec.Type)
		}
	}
	// 除了广告独有的「功能时长」「AI 额度」「会员时长」，每一档都必须是卡密目录里真实存在的，否则控制台配得出、发放处认不得。
	for _, kind := range allowedRewardTypes {
		if kind == RewardFeatureMinutes || kind == RewardAICredit || kind == RewardVipHours {
			continue
		}
		if _, ok := cardkeydomain.FindRewardSpec(kind); !ok {
			t.Fatalf("%s 不在卡密权益目录里", kind)
		}
	}
	// 「功能时长」只开放给激励广告：卡密目录里出现它，卡密的发放分支就会缺一档。
	if _, ok := cardkeydomain.FindRewardSpec(RewardFeatureMinutes); ok {
		t.Fatal("功能时长不应出现在卡密的权益目录里")
	}
	spec, ok := FindRewardSpec(RewardFeatureMinutes)
	if !ok || spec.Label != "功能时长" || spec.Unit != "分钟" || spec.Min != 1 || spec.Max != MaxFeatureMinutes ||
		spec.Value != cardkeydomain.ValueFeature {
		t.Fatalf("功能时长的自述不对：%+v", spec)
	}
	// 广告独有的两档排在卡密子集之后：功能时长，然后是 AI 额度。
	if catalog[len(catalog)-2].Type != RewardFeatureMinutes || catalog[len(catalog)-1].Type != RewardAICredit {
		t.Fatal("广告独有的功能时长与 AI 额度应依次排在激励广告目录的末尾")
	}
}

func TestFeatureMinutesReward(t *testing.T) {
	scene := Scene{Key: "music", Name: "看广告听歌", PlacementID: "p1", Enabled: true,
		Rewards: []Reward{{Type: RewardFeatureMinutes, Amount: 60, Feature: " Online_Music ", RefID: 9},
			{Type: cardkeydomain.RewardIntegral, Amount: 5}}}
	normalized := NormalizeScene(scene)
	if len(normalized.Rewards) != 2 || normalized.Rewards[0].Type != cardkeydomain.RewardIntegral {
		t.Fatalf("功能时长应排在卡密档位之后：%+v", normalized.Rewards)
	}
	got := normalized.Rewards[1]
	if got.Feature != "online_music" || got.Amount != 60 || got.RefID != 0 {
		t.Fatalf("功能时长应只留清洗过的功能标识与分钟数：%+v", got)
	}
	if err := ValidateScenes([]Scene{normalized}); err != nil {
		t.Fatalf("合法的功能时长被拒：%v", err)
	}
	if tags := normalized.FeatureMinutesTags(); len(tags) != 1 || tags[0] != "online_music" {
		t.Fatalf("FeatureMinutesTags = %v", tags)
	}

	cases := map[string]Reward{
		"没有功能":   {Type: RewardFeatureMinutes, Amount: 60},
		"功能标识非法": {Type: RewardFeatureMinutes, Amount: 60, Feature: "Bad Tag"},
		"分钟为零":   {Type: RewardFeatureMinutes, Amount: 0, Feature: "online_music"},
		"超过一天":   {Type: RewardFeatureMinutes, Amount: MaxFeatureMinutes + 1, Feature: "online_music"},
	}
	for name, reward := range cases {
		if err := ValidateRewards([]Reward{reward}); err == nil {
			t.Errorf("%s：应当被拒绝", name)
		}
	}
	twice := []Reward{{Type: RewardFeatureMinutes, Amount: 1, Feature: "a1"}, {Type: RewardFeatureMinutes, Amount: 1, Feature: "b1"}}
	if err := ValidateRewards(twice); err == nil {
		t.Error("一个场景只能配一项功能时长")
	}
	if err := ValidateRewards(nil); err == nil {
		t.Error("空权益应当被拒绝")
	}

	summary := DescribeScene(normalized, nil, map[string]string{"online_music": "在线听歌"})
	if summary != "积分 5 分、在线听歌 60 分钟" {
		t.Fatalf("摘要应说清功能时长：%q", summary)
	}
	if got := DescribeRewards(normalized.Rewards[1:], nil, nil); got != "online_music 60 分钟" {
		t.Fatalf("认不出功能名时用标识：%q", got)
	}
}

func TestValidateScenes(t *testing.T) {
	valid := Scene{Key: "vip", Name: "看广告领会员", PlacementID: "4867493348237563", Enabled: true,
		Rewards: []Reward{{Type: cardkeydomain.RewardVipDays, Amount: 1}}, DailyLimit: 3, CooldownSeconds: 60}
	if err := ValidateScenes([]Scene{valid}); err != nil {
		t.Fatalf("合法场景被拒：%v", err)
	}

	cases := map[string]func(s *Scene){
		"大写标识":   func(s *Scene) { s.Key = "VIP" },
		"空名称":    func(s *Scene) { s.Name = "" },
		"广告位非法":  func(s *Scene) { s.PlacementID = "a b" },
		"负的日限额":  func(s *Scene) { s.DailyLimit = -1 },
		"冷却过长":   func(s *Scene) { s.CooldownSeconds = MaxCooldownSeconds + 1 },
		"没有权益":   func(s *Scene) { s.Rewards = nil },
		"余额不开放":  func(s *Scene) { s.Rewards = []Reward{{Type: cardkeydomain.RewardBalance}} },
		"设备位不开放": func(s *Scene) { s.Rewards = []Reward{{Type: cardkeydomain.RewardDeviceSlots, Amount: 1}} },
		"会员天数越界": func(s *Scene) { s.Rewards = []Reward{{Type: cardkeydomain.RewardVipDays, Amount: 0}} },
	}
	for name, mutate := range cases {
		scene := valid
		scene.Rewards = append([]Reward(nil), valid.Rewards...)
		mutate(&scene)
		if err := ValidateScenes([]Scene{scene}); err == nil {
			t.Errorf("%s：应当被拒绝", name)
		}
	}

	if err := ValidateScenes([]Scene{valid, valid}); err == nil {
		t.Error("重复的场景标识应当被拒绝")
	}
}

func TestSceneFromExtra(t *testing.T) {
	cases := map[string]string{
		``:                                    "",
		`{"aegisScene":"VIP","HJ_BTD":"x"}`:   "vip",
		`{"scene":"points"}`:                  "points",
		`{"HJ_BTD":"x"}`:                      "",
		`aegisScene=vip&HJ_BTD=123`:           "vip",
		`not json and not query`:              "",
		`{"aegis_scene":" daily ","other":1}`: "daily",
		`{"aegisScene":123}`:                  "",
		// 线上回调的真实形态：JSON 被百分号编码了一遍
		`%7B%22aegisScene%22%3A%22support%22%2C%22AD_BTD%22%3A%22578955fa_51533399%22%7D`: "support",
		`%7b%22aegisScene%22%3a%22scene2%22%7d`:                                           "scene2",
	}
	for input, want := range cases {
		if got := SceneFromExtra(input); got != want {
			t.Errorf("SceneFromExtra(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSettlePolicyReady(t *testing.T) {
	now := time.Now()
	serverOnly := &View{ServerVerifiedAt: &now}
	clientOnly := &View{ClientReportedAt: &now}
	both := &View{ServerVerifiedAt: &now, ClientReportedAt: &now}

	dual := SettlePolicy{VerifyMode: VerifyDual}
	if dual.Ready(serverOnly) || dual.Ready(clientOnly) || !dual.Ready(both) {
		t.Fatal("dual 模式必须两方到齐")
	}
	server := SettlePolicy{VerifyMode: VerifyServer}
	if !server.Ready(serverOnly) || server.Ready(clientOnly) {
		t.Fatal("server 模式只认服务端回调")
	}
	client := SettlePolicy{VerifyMode: VerifyClient}
	if client.Ready(serverOnly) || !client.Ready(clientOnly) {
		t.Fatal("client 模式只认客户端上报")
	}
	force := SettlePolicy{VerifyMode: VerifyDual, ForceGrant: true}
	if !force.Ready(&View{}) {
		t.Fatal("管理端补发不等另一方")
	}
}

func TestValidTransID(t *testing.T) {
	for _, ok := range []string{"a78f36ed-95e5-4049-9647-dfc87e6df0e1", "123456", "abc.def:ghi_jk"} {
		if !ValidTransID(ok) {
			t.Errorf("%q 应当合法", ok)
		}
	}
	for _, bad := range []string{"", "12345", "has space", strings.Repeat("a", 129), "<script>"} {
		if ValidTransID(bad) {
			t.Errorf("%q 应当非法", bad)
		}
	}
}

func TestSceneMembershipValidation(t *testing.T) {
	days := Scene{Key: "vip", Name: "看广告领会员", PlacementID: "p1", Enabled: true,
		Rewards: []Reward{{Type: cardkeydomain.RewardVipDays, Amount: 1}}}
	days.Membership.Features = []string{" Export ", "export", "ai.chat"}
	normalized := NormalizeScene(days)
	if got := normalized.Membership.Features; len(got) != 2 || got[0] != "ai.chat" || got[1] != "export" {
		t.Fatalf("features should be trimmed, lowercased, deduplicated and sorted: %v", got)
	}
	if err := ValidateScenes([]Scene{normalized}); err != nil {
		t.Fatalf("valid membership rejected: %v", err)
	}

	integral := Scene{Key: "points", Name: "看广告领积分", PlacementID: "p1", Enabled: true,
		Rewards: []Reward{{Type: cardkeydomain.RewardIntegral, Amount: 10}}}
	integral.Membership.Features = []string{"export"}
	if err := ValidateScenes([]Scene{NormalizeScene(integral)}); err == nil {
		t.Fatal("features without a vip_days reward must be rejected")
	}

	bad := normalized
	bad.Membership.Features = []string{"Bad Tag"}
	if err := ValidateScenes([]Scene{bad}); err == nil {
		t.Fatal("invalid feature tags must be rejected")
	}
}

func TestDescribeSceneMentionsMembershipTerms(t *testing.T) {
	scene := Scene{Rewards: []Reward{{Type: cardkeydomain.RewardVipDays, Amount: 1}}}
	scene.Membership.Features = []string{"ai.chat", "export"}
	names := map[string]string{"ai.chat": "AI 对话"}
	got := DescribeScene(scene, nil, names)
	if !strings.Contains(got, "会员可用AI 对话") || strings.Contains(got, "export") {
		t.Fatalf("only active features (by name) should be listed: %q", got)
	}
	if !strings.Contains(got, "会员期间免广告") {
		t.Fatalf("unset adFree means ad-free: %q", got)
	}
	off := false
	scene.Membership.AdFree = &off
	if strings.Contains(DescribeScene(scene, nil, names), "免广告") {
		t.Fatal("scenes that keep ads must not promise ad-free")
	}
	points := Scene{Rewards: []Reward{{Type: cardkeydomain.RewardIntegral, Amount: 10}}}
	if strings.Contains(DescribeScene(points, nil, nil), "免广告") {
		t.Fatal("scenes without membership say nothing about it")
	}
}

// 「AI 额度」与「功能时长」同为广告独有：卡密目录里不能有它，校验管数量与重复，规整后排在最后。
func TestAICreditReward(t *testing.T) {
	if _, ok := cardkeydomain.FindRewardSpec(RewardAICredit); ok {
		t.Fatal("AI 额度不应出现在卡密的权益目录里")
	}
	spec, ok := FindRewardSpec(RewardAICredit)
	if !ok || spec.Unit != "点" || spec.Min != 1 || spec.Max != MaxAICreditPoints || spec.Value != cardkeydomain.ValueAmount {
		t.Fatalf("AI 额度的自述不对：%+v", spec)
	}
	if err := ValidateRewards([]Reward{{Type: RewardAICredit, Amount: 50}}); err != nil {
		t.Fatalf("合法的 AI 额度被拒：%v", err)
	}
	for name, rewards := range map[string][]Reward{
		"为 0":  {{Type: RewardAICredit, Amount: 0}},
		"超上限":  {{Type: RewardAICredit, Amount: MaxAICreditPoints + 1}},
		"重复两次": {{Type: RewardAICredit, Amount: 1}, {Type: RewardAICredit, Amount: 2}},
	} {
		if err := ValidateRewards(rewards); err == nil {
			t.Errorf("%s：应被拒绝", name)
		}
	}
	normalized := NormalizeRewards([]Reward{
		{Type: RewardAICredit, Amount: 30, Feature: "junk"},
		{Type: cardkeydomain.RewardIntegral, Amount: 5},
	})
	if len(normalized) != 2 || normalized[1].Type != RewardAICredit || normalized[1].Amount != 30 || normalized[1].Feature != "" {
		t.Fatalf("规整结果不对：%+v", normalized)
	}
	if got := DescribeRewards(normalized, nil, nil); !strings.Contains(got, "AI 额度 30 点") {
		t.Fatalf("描述里应有 AI 额度：%s", got)
	}
}
