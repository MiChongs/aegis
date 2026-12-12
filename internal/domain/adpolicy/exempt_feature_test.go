package adpolicy

import "testing"

func TestMemberAdFree(t *testing.T) {
	cases := []struct {
		name     string
		feature  string
		features []string
		legacy   bool
		want     bool
	}{
		{"没设标识沿用旧口径：免", "", nil, true, true},
		{"没设标识沿用旧口径：不免", "", []string{"no_ad"}, false, false},
		{"设了标识且拥有", "no_ad", []string{"custom_splash", "no_ad"}, false, true},
		{"设了标识但没有：看广告赠送的会员", "no_ad", []string{"custom_splash"}, true, false},
		{"设了标识、不是会员也没有功能", "no_ad", []string{}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MemberAdFree(tc.feature, tc.features, tc.legacy); got != tc.want {
				t.Fatalf("MemberAdFree(%q, %v, %v) = %v, want %v", tc.feature, tc.features, tc.legacy, got, tc.want)
			}
		})
	}
}

func TestExemptFeatureNormalizeAndValidate(t *testing.T) {
	raw := "  NO_AD "
	policy := NormalizePolicy(SavePolicyInput{AppID: 1, ExemptFeature: &raw})
	if policy.ExemptFeature != "no_ad" {
		t.Fatalf("normalized exempt feature = %q, want no_ad", policy.ExemptFeature)
	}
	if err := ValidatePolicy(policy); err != nil {
		t.Fatalf("no_ad should be valid: %v", err)
	}
	if NormalizePolicy(SavePolicyInput{AppID: 1}).ExemptFeature != "" {
		t.Fatal("nil exempt feature should normalize to empty")
	}
	for _, bad := range []string{"1abc", "a", "no ad", "无广告"} {
		value := bad
		policy := NormalizePolicy(SavePolicyInput{AppID: 1, ExemptFeature: &value})
		if err := ValidatePolicy(policy); err == nil {
			t.Fatalf("exempt feature %q should be rejected", bad)
		}
	}
}
