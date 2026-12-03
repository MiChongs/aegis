package service

import (
	"strconv"
	"testing"

	userdomain "aegis/internal/domain/user"
	pgrepo "aegis/internal/repository/postgres"
	"go.uber.org/zap"
)

// 管理端用户列表的会员 / 积分 / 属地筛选、分布统计与搜索联想，跑在真实 Postgres 上：
// 会员条件是拼进 SQL 文本的，只有真库能证明它与分布统计的口径一致、各段相加对得上总数。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestAdminUserSearchIntegration
func TestAdminUserSearchIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	const appID = int64(34000)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'user-search-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	pg := pgrepo.New(pool)
	users := NewUserService(zap.NewNop(), pg, nil, nil, nil)

	type seed struct {
		account  string
		nickname string
		enabled  bool
		vip      string // lifetime / timed / expired / 空
		integral int64
		province string
		city     string
	}
	seeds := []seed{
		{account: "alice", nickname: "爱丽丝", enabled: true, vip: "lifetime", integral: 1200, province: "广东", city: "深圳"},
		{account: "alice2", nickname: "Alice Two", enabled: true, vip: "timed", integral: 300, province: "广东", city: "广州"},
		{account: "bob", nickname: "鲍勃", enabled: false, vip: "expired", integral: 50, province: "北京", city: "北京"},
		{account: "carol", nickname: "卡罗尔", enabled: true, vip: "", integral: 0, province: "浙江", city: "杭州"},
		{account: "dave", nickname: "戴夫", enabled: false, vip: "", integral: 5000, province: "上海", city: "上海"},
	}
	ids := map[string]int64{}
	for _, item := range seeds {
		user, err := pg.CreateUser(ctx, appID, item.account, "")
		if err != nil {
			t.Fatal(err)
		}
		ids[item.account] = user.ID
		vipSQL := "vip_expire_at = NULL, vip_lifetime_at = NULL"
		switch item.vip {
		case "lifetime":
			vipSQL = "vip_expire_at = NULL, vip_lifetime_at = NOW() - INTERVAL '1 day'"
		case "timed":
			vipSQL = "vip_expire_at = NOW() + INTERVAL '30 days', vip_lifetime_at = NULL"
		case "expired":
			vipSQL = "vip_expire_at = NOW() - INTERVAL '3 days', vip_lifetime_at = NULL"
		}
		if _, err := pool.Exec(ctx, `UPDATE users SET enabled = $2, integral = $3, `+vipSQL+` WHERE id = $1`, user.ID, item.enabled, item.integral); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (user_id, nickname, register_province, register_city)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE SET nickname = EXCLUDED.nickname, register_province = EXCLUDED.register_province, register_city = EXCLUDED.register_city`,
			user.ID, item.nickname, item.province, item.city); err != nil {
			t.Fatal(err)
		}
	}

	summary, err := users.GetAdminUserSummary(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	want := userdomain.AdminUserSummary{Total: 5, Enabled: 3, Disabled: 2, Member: 2, Timed: 1, Lifetime: 1, Expired: 1, NoVIP: 2}
	if *summary != want {
		t.Fatalf("summary = %+v, want %+v", *summary, want)
	}
	if summary.Lifetime+summary.Timed+summary.Expired+summary.NoVIP != summary.Total {
		t.Fatalf("vip segments do not add up to total: %+v", *summary)
	}

	list := func(query userdomain.AdminUserQuery) []string {
		t.Helper()
		query.Sort = "account"
		query.Order = "asc"
		result, err := users.ListAdminUsers(ctx, appID, query)
		if err != nil {
			t.Fatal(err)
		}
		accounts := make([]string, 0, len(result.Items))
		for _, item := range result.Items {
			accounts = append(accounts, item.Account)
		}
		if int(result.Total) != len(accounts) {
			t.Fatalf("total %d != items %d for %+v", result.Total, len(accounts), query)
		}
		return accounts
	}
	equal := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}

	equal(list(userdomain.AdminUserQuery{VIP: userdomain.VIPFilterMember}), "alice", "alice2")
	equal(list(userdomain.AdminUserQuery{VIP: userdomain.VIPFilterTimed}), "alice2")
	equal(list(userdomain.AdminUserQuery{VIP: userdomain.VIPFilterLifetime}), "alice")
	equal(list(userdomain.AdminUserQuery{VIP: userdomain.VIPFilterExpired}), "bob")
	equal(list(userdomain.AdminUserQuery{VIP: userdomain.VIPFilterNone}), "carol", "dave")

	minimum, maximum := int64(100), int64(2000)
	equal(list(userdomain.AdminUserQuery{IntegralMin: &minimum, IntegralMax: &maximum}), "alice", "alice2")
	equal(list(userdomain.AdminUserQuery{IntegralMin: &minimum}), "alice", "alice2", "dave")
	equal(list(userdomain.AdminUserQuery{Region: "广东"}), "alice", "alice2")
	equal(list(userdomain.AdminUserQuery{Region: "杭州"}), "carol")

	disabled := false
	equal(list(userdomain.AdminUserQuery{Enabled: &disabled, VIP: userdomain.VIPFilterNone}), "dave")

	// 联想：账号完全相同的人排第一，并说清命中的是哪个字段
	result, err := users.SearchAdminUsers(ctx, appID, "alice", 5)
	if err != nil {
		t.Fatal(err)
	}
	if result.Kind != userdomain.SearchKindText || result.Total != 2 || len(result.Items) != 2 {
		t.Fatalf("unexpected search result %+v", result)
	}
	top := result.Items[0]
	if top.User.Account != "alice" || top.Score != userdomain.MatchLevelExact || top.Matches[0].Field != "account" {
		t.Fatalf("exact account should rank first, got %+v", top)
	}

	// `#ID` 直达
	result, err = users.SearchAdminUsers(ctx, appID, "#"+strconv.FormatInt(ids["bob"], 10), 5)
	if err != nil {
		t.Fatal(err)
	}
	if result.Kind != userdomain.SearchKindUserID || len(result.Items) != 1 || result.Items[0].User.Account != "bob" {
		t.Fatalf("#id lookup failed: %+v", result)
	}

	// 空输入不检索
	result, err = users.SearchAdminUsers(ctx, appID, "   ", 5)
	if err != nil || len(result.Items) != 0 || result.Total != 0 {
		t.Fatalf("blank query should return nothing, got %+v %v", result, err)
	}
}
