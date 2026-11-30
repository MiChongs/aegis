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

	if _, err := svc.AdminGrantVip(ctx, AdminVipGrantInput{UserID: lifetimeUser, AppID: appID, Lifetime: true, Operator: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminGrantVip(ctx, AdminVipGrantInput{UserID: timedUser, AppID: appID, PlanID: monthly.ID, Quantity: 1, Operator: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminGrantVip(ctx, AdminVipGrantInput{UserID: outsider, AppID: otherAppID, Lifetime: true, Operator: "test"}); err != nil {
		t.Fatal(err)
	}

	identifiers := func(userID int64) (number, publicID string) {
		t.Helper()
		var n, p int64
		if err := pool.QueryRow(ctx, `SELECT number, public_id FROM users WHERE id = $1`, userID).Scan(&n, &p); err != nil {
			t.Fatal(err)
		}
		return strconv.FormatInt(n, 10), strconv.FormatInt(p, 10)
	}
	expect := func(user string, want bool) {
		t.Helper()
		got, err := svc.IsLifetimeMember(ctx, appID, user)
		if err != nil {
			t.Fatalf("查询 %s 出错：%v", user, err)
		}
		if got != want {
			t.Fatalf("查询 %s 得到 %v，期望 %v", user, got, want)
		}
	}

	lifetimeNumber, lifetimePublic := identifiers(lifetimeUser)
	expect(lifetimeNumber, true)
	expect(lifetimePublic, true)

	timedNumber, timedPublic := identifiers(timedUser)
	expect(timedNumber, false)
	expect(timedPublic, false)

	plainNumber, _ := identifiers(plainUser)
	expect(plainNumber, false)

	// 别的应用的永久会员在本应用查不到
	outsiderNumber, outsiderPublic := identifiers(outsider)
	expect(outsiderPublic, false)
	if outsiderNumber != lifetimeNumber {
		expect(outsiderNumber, false)
	}

	// 查无此人
	expect("1999999999999999", false)

	if _, err := svc.IsLifetimeMember(ctx, appID, "abc"); errCode(err) != 40000 {
		t.Fatalf("非法标识应以 40000 拒绝，得到 %v", err)
	}

	// 取消永久会员后立即返回 false
	if _, err := svc.AdminRevokeVipLifetime(ctx, AdminVipRevokeLifetimeInput{UserID: lifetimeUser, AppID: appID, Reason: "测试", Operator: "test"}); err != nil {
		t.Fatal(err)
	}
	expect(lifetimeNumber, false)
	expect(lifetimePublic, false)
}
