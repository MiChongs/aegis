package httptransport

import (
	"encoding/json"
	"testing"
)

// 保存请求里场景的会员权益要完整带到领域层：features、adFree、maxHours 一项都不能丢。
func TestSaveRewardedAdConfigRequestKeepsMembership(t *testing.T) {
	body := `{"enabled":true,"provider":"apex","dailyLimit":30,"scenes":[{"key":"vip","name":"看广告领会员",` +
		`"placementId":"p1","enabled":true,"rewards":[{"type":"vip_hours","amount":12}],` +
		`"membership":{"features":["ai"],"adFree":false,"maxHours":12}}]}`
	var req SaveRewardedAdConfigRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode: %v", err)
	}
	input := req.toInput(10000, "tester")
	if len(input.Scenes) != 1 {
		t.Fatalf("scenes = %d, want 1", len(input.Scenes))
	}
	membership := input.Scenes[0].Membership
	if membership.MaxHours != 12 {
		t.Fatalf("maxHours = %d, want 12", membership.MaxHours)
	}
	if membership.AdFree == nil || *membership.AdFree {
		t.Fatalf("adFree = %v, want false", membership.AdFree)
	}
	if len(membership.Features) != 1 || membership.Features[0] != "ai" {
		t.Fatalf("features = %v, want [ai]", membership.Features)
	}
}
