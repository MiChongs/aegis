package service

import (
	"errors"
	"testing"
	"time"

	"go.uber.org/zap"

	"aegis/internal/domain/usernumber"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 首位为 0 的号码（含一位的「0」）的端到端集成测试：真实 Postgres。
// 「007」与「7」是两个号、各自唯一；管理员能指定「007」、用「007」登录；短号开放后用户能自选「0」；
// 零字头默认精品；leadingZero=admin 时用户被拦、管理员照样能指定；deny 时谁都不行；默认号首位永不为 0；
// 换下来的「007」冻结时号码原样保留；保留号、库存按串长统计。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestUserNumberLeadingZeroIntegration -p 1
func TestUserNumberLeadingZeroIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	numbers := NewUserNumberService(zap.NewNop(), pg, nil)
	auth := &AuthService{log: zap.NewNop(), pg: pg}
	clock := time.Now()
	numbers.now = func() time.Time { return clock }
	code := func(err error) int {
		t.Helper()
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return appErr.Code
		}
		t.Fatalf("not an app error: %v", err)
		return 0
	}

	const appID = int64(33200)
	mustExec(t, ctx, pool, `INSERT INTO apps (id, name) VALUES ($1, 'user-number-zero') ON CONFLICT DO NOTHING`, appID)
	alice := insertTestUser(t, ctx, pool, appID, "unz-alice", "0")
	bob := insertTestUser(t, ctx, pool, appID, "unz-bob", "0")
	carol := insertTestUser(t, ctx, pool, appID, "unz-carol", "0")

	// 默认号首位不是 0
	for _, id := range []int64{alice, bob, carol} {
		rec, err := pg.GetUserNumber(ctx, appID, id)
		if err != nil || len(rec.Number) != 9 || rec.Number[0] == '0' {
			t.Fatalf("default number %+v %v", rec, err)
		}
	}

	// 管理员指定「007」与「7」：两个号，互不冲突
	if _, err := numbers.Assign(ctx, appID, alice, "007", true, "", "admin"); err != nil {
		t.Fatalf("assign 007: %v", err)
	}
	if _, err := numbers.Assign(ctx, appID, bob, "7", true, "", "admin"); err != nil {
		t.Fatalf("assign 7 next to 007: %v", err)
	}
	if _, err := numbers.Assign(ctx, appID, carol, "007", true, "", "admin"); code(err) != errCodeUserNumberTaken {
		t.Fatalf("007 is taken: %v", err)
	}
	rec, _ := pg.GetUserNumber(ctx, appID, alice)
	if rec.Number != "007" || rec.Tier != usernumber.TierSupreme {
		t.Fatalf("alice: %+v", rec)
	}
	// 「007」登录认的是 alice，「7」认的是 bob
	for identifier, want := range map[string]int64{"007": alice, "7": bob} {
		users, err := auth.resolveLoginCandidates(ctx, appID, identifier)
		if err != nil || len(users) != 1 || users[0].ID != want {
			t.Fatalf("login %s: %v %v", identifier, users, err)
		}
	}
	if id, err := pg.FindUserIDByNumber(ctx, appID, "0007"); err != nil || id != 0 {
		t.Fatalf("0007 is another number: %d %v", id, err)
	}

	// 查号：零字头默认精品（9 位），能用改号卡以外的靓号券换
	check, err := numbers.Check(ctx, appID, carol, "038172946")
	if err != nil || !check.Valid || !check.Available || check.Number != "038172946" || check.Tier != usernumber.TierFine {
		t.Fatalf("check leading zero: %+v %v", check, err)
	}
	if _, err := pg.GrantUserNumberRight(ctx, usernumber.Grant{AppID: appID, UserID: carol, Kind: usernumber.RightTicket,
		Level: usernumber.TierFine, Amount: 1, Origin: usernumber.OriginAdmin}); err != nil {
		t.Fatal(err)
	}
	res, err := numbers.Change(ctx, appID, carol, "038172946", 0, "", 0)
	if err != nil || res.Number != "038172946" || res.OldNumber == nil || res.Source != usernumber.SourceTicket {
		t.Fatalf("change to leading zero: %+v %v", res, err)
	}

	// 短号开放 1 位并给所有人一条自选规则：用户能自选「0」
	st := usernumber.DefaultSettings()
	st.CooldownDays = 0
	st.Short = usernumber.ShortPolicy{Enabled: true, Lengths: []int{1}}
	st.Rules = []usernumber.Rule{{ID: "one", Name: "一位号", Enabled: true,
		Match:  usernumber.Matcher{Kind: usernumber.MatchLength, Lengths: []int{1}},
		Access: []usernumber.Access{{Audience: usernumber.AudienceAll, Pick: true, Cost: usernumber.Cost{Kind: usernumber.CostFree}}}}}
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err != nil {
		t.Fatal(err)
	}
	res, err = numbers.Change(ctx, appID, carol, "0", 0, "", 0)
	if err != nil || res.Number != "0" || res.Rule != "one" || res.Tier != usernumber.TierSupreme {
		t.Fatalf("pick 0: %+v %v", res, err)
	}
	// 换下来的「038172946」冻结给 carol，号码原样（不丢前导零）
	avail, err := pg.CheckUserNumber(ctx, appID, "038172946")
	if err != nil || avail.Hold == nil || avail.Hold.Number != "038172946" || avail.Hold.Kind != usernumber.HoldFrozen {
		t.Fatalf("frozen leading zero: %+v %v", avail.Hold, err)
	}
	// 联想：输入「00」排第一的就是「00」本身（2 位短号没开放，所以被剔掉），其余都含「00」
	suggested, err := numbers.Suggest(ctx, appID, carol, "00", -1, 6, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range suggested {
		if item.Number == "00" || len(item.Number) < st.MinLength {
			t.Fatalf("suggestion %+v", item)
		}
	}

	// admin：用户拿不到首位为 0 的号，管理员能指定
	st.LeadingZero = usernumber.LeadingZeroAdmin
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err != nil {
		t.Fatal(err)
	}
	check, err = numbers.Check(ctx, appID, bob, "8")
	if err != nil || !check.Available {
		t.Fatalf("8 still open: %+v %v", check, err)
	}
	check, err = numbers.Check(ctx, appID, bob, "038172947")
	if err != nil || check.Valid || check.Reason != numberReasonLeadingZero {
		t.Fatalf("admin mode must block users: %+v %v", check, err)
	}
	if _, err := numbers.Change(ctx, appID, bob, "038172947", 0, "", 0); code(err) == 0 {
		t.Fatal("admin mode change must fail")
	}
	if _, err := numbers.Assign(ctx, appID, bob, "038172947", false, "", "admin"); err != nil {
		t.Fatalf("admin still assigns in admin mode: %v", err)
	}
	// deny：管理员也不行，保留会跳过
	st.LeadingZero = usernumber.LeadingZeroDeny
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := numbers.Assign(ctx, appID, bob, "0123", true, "", "admin"); code(err) != errCodeUserNumberInvalid {
		t.Fatalf("deny mode assign: %v", err)
	}
	reserved, err := numbers.Reserve(ctx, appID, []string{"0999", "99999"}, "", nil, "admin")
	if err != nil || len(reserved.Reserved) != 1 || reserved.Reserved[0] != "99999" {
		t.Fatalf("deny mode reserve: %+v %v", reserved, err)
	}
	// 已经持有首位为 0 的号的人不受影响
	rec, _ = pg.GetUserNumber(ctx, appID, alice)
	if rec.Number != "007" {
		t.Fatalf("existing 007 kept: %+v", rec)
	}

	// 库存按串长统计：1 位在用的是「0」（bob 已从「7」换走，「7」冻结给他），3 位是「007」；deny 时号码空间不算首位为 0 的
	inv, err := numbers.Inventory(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	if inv[0].InUse != 1 || inv[0].LeadingZero != 1 || inv[0].Frozen != 1 || inv[2].InUse != 1 || inv[2].LeadingZero != 1 || inv[0].Space != 9 {
		t.Fatalf("inventory: %+v %+v", inv[0], inv[2])
	}

	// 号码约束：库里只能是 1–12 位数字
	if _, err := pool.Exec(ctx, `UPDATE users SET number = '12a' WHERE id = $1`, bob); err == nil {
		t.Fatal("non-digit number must violate the check")
	}
}
