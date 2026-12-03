package user

import "testing"

func TestClassifyAdminUserSearch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input string
		want  AdminUserSearchKind
	}{
		{"", SearchKindText},
		{"#42", SearchKindUserID},
		{"# 42", SearchKindUserID},
		{"#1234567890123456", SearchKindPublicID},
		{"1234567890123456", SearchKindPublicID},
		{"0123456789012345", SearchKindPhone},
		{"007", SearchKindNumber},
		{"13800138000", SearchKindNumber},
		{"8613800138000", SearchKindPhone},
		{"+8613800138000", SearchKindPhone},
		{"alice@example.com", SearchKindEmail},
		{"@qq.com", SearchKindEmail},
		{"192.168.1.1", SearchKindIP},
		{"10.0.", SearchKindIP},
		{"fe80::1", SearchKindIP},
		{"v1.2", SearchKindText},
		{"张三", SearchKindText},
		{"zhangsan", SearchKindText},
		{"#abc", SearchKindText},
	}
	for _, tc := range cases {
		if got := ClassifyAdminUserSearch(tc.input); got != tc.want {
			t.Errorf("ClassifyAdminUserSearch(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestNormalizeVIPFilter(t *testing.T) {
	t.Parallel()

	if got := NormalizeVIPFilter(" Lifetime "); got != VIPFilterLifetime {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeVIPFilter("gold"); got != "" {
		t.Fatalf("unknown value should be dropped, got %q", got)
	}
}

func TestMatchAdminUserFields(t *testing.T) {
	t.Parallel()

	user := AdminUserView{
		ID:         42,
		PublicID:   1234567890123456,
		Number:     "007",
		Account:    "alice_w",
		Nickname:   "张三",
		Email:      "Alice@Example.com",
		Phone:      "138-0013-8000",
		InviteCode: "AB12CD",
		RegisterIP: "192.168.1.10",
	}

	t.Run("exact number beats contains", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "007")
		if len(matches) == 0 || matches[0].Field != "number" || matches[0].Level != MatchLevelExact {
			t.Fatalf("want exact number first, got %+v", matches)
		}
	})

	t.Run("phone ignores separators", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "13800138000")
		if len(matches) == 0 || matches[0].Field != "phone" || matches[0].Level != MatchLevelExact {
			t.Fatalf("want exact phone, got %+v", matches)
		}
	})

	t.Run("email is case insensitive prefix", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "alice@")
		found := false
		for _, match := range matches {
			if match.Field == "email" && match.Level == MatchLevelPrefix {
				found = true
			}
		}
		if !found {
			t.Fatalf("want email prefix match, got %+v", matches)
		}
	})

	t.Run("hash id only matches id fields", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "#42")
		if len(matches) != 1 || matches[0].Field != "id" || matches[0].Level != MatchLevelExact {
			t.Fatalf("want only the id field, got %+v", matches)
		}
	})

	t.Run("public id", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "1234567890123456")
		if len(matches) == 0 || matches[0].Field != "publicId" || matches[0].Level != MatchLevelExact {
			t.Fatalf("want public id, got %+v", matches)
		}
	})

	t.Run("pinyin hit falls back to nickname", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "zhangsan")
		if len(matches) != 1 || matches[0].Field != "pinyin" || matches[0].Value != "张三" {
			t.Fatalf("want pinyin fallback, got %+v", matches)
		}
	})

	t.Run("ip contains", func(t *testing.T) {
		matches := MatchAdminUserFields(user, "168.1")
		found := false
		for _, match := range matches {
			if match.Field == "registerIp" && match.Level == MatchLevelContains {
				found = true
			}
		}
		if !found {
			t.Fatalf("want register ip contains, got %+v", matches)
		}
	})
}

func TestRankAdminUserSearchHits(t *testing.T) {
	t.Parallel()

	items := []AdminUserView{
		{ID: 1, Account: "bob_alice"},
		{ID: 2, Account: "alice2"},
		{ID: 3, Account: "alice"},
		{ID: 4, Nickname: "爱丽丝"},
	}
	hits := RankAdminUserSearchHits(items, "alice", 3)
	if len(hits) != 3 {
		t.Fatalf("want 3 hits, got %d", len(hits))
	}
	order := []int64{hits[0].User.ID, hits[1].User.ID, hits[2].User.ID}
	want := []int64{3, 2, 1}
	for index := range want {
		if order[index] != want[index] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if hits[0].Score != MatchLevelExact {
		t.Fatalf("top score = %d", hits[0].Score)
	}
}
