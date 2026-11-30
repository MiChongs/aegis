package service

import (
	"strconv"
	"testing"

	vipdomain "aegis/internal/domain/vip"
	pgrepo "aegis/internal/repository/postgres"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

func TestVipLifetimeLookupIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	svc := NewVipService(zap.NewNop(), pg)
	const appID = int64(20100)
	const otherAppID = int64(20101)

	mustSavePlan(t, svc, vipdomain.PlanMutation{
		AppID: appID, Name: ptrTo("永久版"), Lifetime: ptrTo(true), Price: ptrTo(decimal.NewFromInt(99)),
	})
	monthly := mustSavePlan(t, svc, vipdomain.PlanMutation{
		AppID: appID, Name: ptrTo("月卡"), DurationDays: ptrTo(30), Price: ptrTo(decimal.NewFromInt(10)),
	})

	lifetimeUser := insertTestUser(t, ctx, pool, appID, "bot-lifetime", "0")
	timedUser := insertTestUser(t, ctx, pool, appID, "bot-timed", "0")
	plainUser := insertTestUser(t, ctx, pool, appID, "bot-plain", "0")
	outsider := insertTestUser(t, ctx, pool, otherAppID, "bot-outsider", "0")
	// 同一个邮箱挂两个账号：先注册的是普通用户，后注册的是永久会员
	sharedPlain := insertTestUser(t, ctx, pool, appID, "bot-shared-plain", "0")
	sharedLifetime := insertTestUser(t, ctx, pool, appID, "bot-shared-lifetime", "0")

	setEmail := func(userID int64, email string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
			t.Fatal(err)
		}
	}
	setEmail(lifetimeUser, "Lifetime@Example.com")
	setEmail(plainUser, "plain@example.com")
	setEmail(outsider, "outsider@example.com")
	setEmail(sharedPlain, "shared@example.com")
	setEmail(sharedLifetime, "shared@example.com")

	for _, grant := range []AdminVipGrantInput{
		{UserID: lifetimeUser, AppID: appID, Lifetime: true, Operator: "test"},
		{UserID: timedUser, AppID: appID, PlanID: monthly.ID, Quantity: 1, Operator: "test"},
		{UserID: outsider, AppID: otherAppID, Lifetime: true, Operator: "test"},
		{UserID: sharedLifetime, AppID: appID, Lifetime: true, Operator: "test"},
	} {
		if _, err := svc.AdminGrantVip(ctx, grant); err != nil {
			t.Fatal(err)
		}
	}

	identifiers := func(userID int64) (number, publicID string) {
		t.Helper()
		var n, p int64
		if err := pool.QueryRow(ctx, `SELECT number, public_id FROM users WHERE id = $1`, userID).Scan(&n, &p); err != nil {
			t.Fatal(err)
		}
		return strconv.FormatInt(n, 10), strconv.FormatInt(p, 10)
	}
	expect := func(user string, want bool, wantCount int64) {
		t.Helper()
		got, err := svc.LookupLifetimeMember(ctx, appID, user)
		if err != nil {
			t.Fatalf("查询 %s 出错：%v", user, err)
		}
		if got.Lifetime != want || got.QueryCount != wantCount {
			t.Fatalf("查询 %s 得到 %+v，期望 status=%v queryCount=%d", user, got, want, wantCount)
		}
	}
	storedCount := func(userID int64) int64 {
		t.Helper()
		var n int64
		if err := pool.QueryRow(ctx, `SELECT COALESCE((SELECT lookup_count FROM vip_lifetime_lookups WHERE user_id = $1), 0)`, userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// 号码、对外 ID、邮箱三种标识共用同一个计数
	lifetimeNumber, lifetimePublic := identifiers(lifetimeUser)
	expect(lifetimeNumber, true, 1)
	expect(lifetimePublic, true, 2)
	expect("lifetime@example.com", true, 3)
	expect(" LIFETIME@EXAMPLE.COM ", true, 4)

	timedNumber, timedPublic := identifiers(timedUser)
	expect(timedNumber, false, 1)
	expect(timedPublic, false, 2)

	plainNumber, _ := identifiers(plainUser)
	expect(plainNumber, false, 1)
	expect("plain@example.com", false, 2)

	// 别的应用的永久会员在本应用查不到，也不计数
	outsiderNumber, outsiderPublic := identifiers(outsider)
	expect(outsiderPublic, false, 0)
	expect("outsider@example.com", false, 0)
	if outsiderNumber != lifetimeNumber && outsiderNumber != timedNumber && outsiderNumber != plainNumber {
		expect(outsiderNumber, false, 0)
	}
	if got := storedCount(outsider); got != 0 {
		t.Fatalf("别的应用的用户不应被计数，得到 %d", got)
	}

	// 一个邮箱多个账号：选中永久会员那一个并只给它计数
	expect("shared@example.com", true, 1)
	expect("shared@example.com", true, 2)
	if got := storedCount(sharedPlain); got != 0 {
		t.Fatalf("未被选中的账号不应计数，得到 %d", got)
	}

	// 查无此人
	expect("1999999999999999", false, 0)
	expect("nobody@example.com", false, 0)

	for _, bad := range []string{"abc", "Bob <bob@example.com>", "bob@"} {
		if _, err := svc.LookupLifetimeMember(ctx, appID, bad); errCode(err) != 40000 {
			t.Fatalf("非法标识 %q 应以 40000 拒绝，得到 %v", bad, err)
		}
	}

	// 取消永久会员后立即返回 false，计数照常累加
	if _, err := svc.AdminRevokeVipLifetime(ctx, AdminVipRevokeLifetimeInput{UserID: lifetimeUser, AppID: appID, Reason: "测试", Operator: "test"}); err != nil {
		t.Fatal(err)
	}
	expect(lifetimeNumber, false, 5)

	// 删号后计数行随之删除
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, plainUser); err != nil {
		t.Fatal(err)
	}
	if got := storedCount(plainUser); got != 0 {
		t.Fatalf("删号后计数行应级联删除，得到 %d", got)
	}
}
