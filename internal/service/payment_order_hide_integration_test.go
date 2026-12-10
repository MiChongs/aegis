package service

import (
	"testing"

	authdomain "aegis/internal/domain/auth"
	paymentdomain "aegis/internal/domain/payment"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 用户删除订单：只能删已过期、支付失败（含过了有效期仍待支付）的订单；删后「我的订单」与详情都不再显示，
// 管理端照常可查；删过的订单迟到付款变成已支付时重新显示；别人的订单删不了。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestPaymentOrderHideIntegration
func TestPaymentOrderHideIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	pay := &PaymentService{log: zap.NewNop(), pg: pg, providers: make(map[string]paymentProvider)}

	const appID = int64(20410)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'hide-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	var configID int64
	if err := pool.QueryRow(ctx, `INSERT INTO payment_configs (appid, payment_method, config_name) VALUES ($1, 'alipay', 'test') RETURNING id`, appID).Scan(&configID); err != nil {
		t.Fatal(err)
	}
	alice := insertTestUser(t, ctx, pool, appID, "hide-alice", "0")
	bob := insertTestUser(t, ctx, pool, appID, "hide-bob", "0")
	session := &authdomain.Session{AppID: appID, UserID: alice}

	insert := func(userID int64, orderNo, status, expire string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO payment_orders (appid, user_id, config_id, order_no, subject, amount, payment_method, provider_type, status, expire_at)
VALUES ($1, $2, $3, $4, '会员', 9.9, 'alipay', 'alipay', $5, NOW() + $6::interval)`, appID, userID, configID, orderNo, status, expire); err != nil {
			t.Fatal(err)
		}
	}
	insert(alice, "H-EXPIRED", "expired", "-1 hour")
	insert(alice, "H-FAILED", "failed", "-1 hour")
	insert(alice, "H-LAPSED", "pending", "-1 minute")
	insert(alice, "H-PENDING", "pending", "15 minutes")
	insert(alice, "H-PAID", "paid", "-1 hour")
	insert(bob, "H-BOB", "expired", "-1 hour")

	visible := func() map[string]bool {
		t.Helper()
		result, err := pay.ListUserOrders(ctx, session, paymentdomain.OrderListQuery{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, o := range result.Items {
			seen[o.OrderNo] = true
		}
		if int(result.Total) != len(seen) {
			t.Fatalf("总数 %d 与列表 %d 条不一致", result.Total, len(seen))
		}
		return seen
	}
	if got := visible(); len(got) != 5 {
		t.Fatalf("删除前应看到 5 笔：%v", got)
	}

	for _, no := range []string{"H-EXPIRED", "H-FAILED", "H-LAPSED"} {
		if err := pay.HideUserOrder(ctx, session, " "+no+" "); err != nil {
			t.Fatalf("%s 应能删除：%v", no, err)
		}
	}
	for _, no := range []string{"H-PENDING", "H-PAID"} {
		if err := pay.HideUserOrder(ctx, session, no); errCode(err) != 40244 {
			t.Fatalf("%s 不应能删除，得到 %v", no, err)
		}
	}
	if err := pay.HideUserOrder(ctx, session, "H-BOB"); errCode(err) != 40472 {
		t.Fatalf("别人的订单应当查不到，得到 %v", err)
	}
	if err := pay.HideUserOrder(ctx, session, "H-EXPIRED"); errCode(err) != 40472 {
		t.Fatalf("删过的订单再删应当查不到，得到 %v", err)
	}

	got := visible()
	if len(got) != 2 || !got["H-PENDING"] || !got["H-PAID"] {
		t.Fatalf("删除后只剩待支付与已支付：%v", got)
	}
	if order, err := pg.GetPaymentOrderByOrderNoForUser(ctx, appID, alice, "H-FAILED"); err != nil || order != nil {
		t.Fatalf("删除的订单详情应当查不到：%v / %v", order, err)
	}
	if order, err := pg.GetPaymentOrderByOrderNo(ctx, "H-FAILED"); err != nil || order == nil {
		t.Fatalf("管理端仍应查得到：%v", err)
	}

	// 删过的过期订单迟到付款变成已支付：重新出现在列表里。
	if _, err := pool.Exec(ctx, `UPDATE payment_orders SET status = 'paid', paid_at = NOW() WHERE order_no = 'H-EXPIRED'`); err != nil {
		t.Fatal(err)
	}
	if got := visible(); !got["H-EXPIRED"] || len(got) != 3 {
		t.Fatalf("迟到付款的订单应当重新显示：%v", got)
	}
}
