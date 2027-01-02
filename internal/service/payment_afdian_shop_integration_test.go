package service

import (
	"net/url"
	"testing"

	authdomain "aegis/internal/domain/auth"
	paymentdomain "aegis/internal/domain/payment"
	vipdomain "aegis/internal/domain/vip"
	pgrepo "aegis/internal/repository/postgres"

	"github.com/go-resty/resty/v2"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

func TestAfdianShopMembershipIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	const app = int64(20600)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id,name) VALUES ($1,'shop-test')`, app); err != nil {
		t.Fatal(err)
	}
	pg := pgrepo.New(pool)
	pay := &PaymentService{log: zap.NewNop(), pg: pg, providers: make(map[string]paymentProvider)}
	pay.registerBuiltinProviders(resty.New())
	vips := NewVipService(zap.NewNop(), pg)
	remote, data := newFakeAfdian(t)
	for key, value := range shopConfig() {
		if key != "userId" && key != "token" {
			data[key] = value
		}
	}
	if _, err := pg.UpsertPaymentConfig(ctx, paymentdomain.Config{AppID: app, PaymentMethod: paymentdomain.MethodAfdian, ConfigName: "shop", Enabled: true, IsDefault: true, ConfigData: data}); err != nil {
		t.Fatal(err)
	}
	plan := mustSavePlan(t, vips, vipdomain.PlanMutation{AppID: app, Name: ptrTo("月卡"), DurationDays: ptrTo(30), Price: ptrTo(decimal.NewFromInt(1)), IsActive: ptrTo(true)})
	user := insertTestUser(t, ctx, pool, app, "shop-member", "0")
	session := &authdomain.Session{AppID: app, UserID: user}
	buy := func(trade, sku, paid string) (*paymentdomain.Order, map[string]any) {
		t.Helper()
		payload, order, err := pay.CreateOrderFromInput(ctx, session, PaymentOrderInput{PaymentMethod: paymentdomain.MethodAfdian, Intent: OrderIntent{Purpose: "vip", PlanID: plan.ID}, ClientIP: "127.0.0.1"})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(payload.PaymentURL)
		if err != nil || u.Query().Get("product_type") != "1" || u.Query().Get("custom_order_id") != order.OrderNo {
			t.Fatal("下单链接错误", err)
		}
		row := afdianOrderFixture(trade, order.OrderNo, paid)
		row["plan_id"] = testProduct
		row["product_type"] = 1
		row["sku_detail"] = []any{map[string]any{"sku_id": sku, "count": 1}}
		remote.orders = append([]map[string]any{row}, remote.orders...)
		return order, row
	}
	callback := func(row map[string]any) error {
		_, err := pay.HandleCallback(ctx, paymentdomain.MethodAfdian, afdianWebhook(row), "POST", "127.0.0.1")
		return err
	}
	for _, tc := range []struct{ sku, amount, reason string }{{testMonth, "1", afdianReviewProduct}, {testUnit, "1.01", paymentdomain.ReviewAmountMismatch}, {testUnit, "0.99", paymentdomain.ReviewAmountMismatch}} {
		order, row := buy(tc.sku+tc.amount, tc.sku, tc.amount)
		if callback(row) == nil {
			t.Fatal("异常订单通过核对")
		}
		saved, err := pg.GetPaymentOrderByOrderNo(ctx, order.OrderNo)
		if err != nil || saved.ReviewReason != tc.reason || saved.Status == "paid" || pay.orderSettleable(saved) {
			t.Fatalf("人工复核状态错误 %+v %v", saved, err)
		}
	}
	if mustEntitlement(t, vips, app, user).IsVIP {
		t.Fatal("异常订单开通了会员")
	}
	_, row := buy("shop-paid", testUnit, "1.00")
	for i := 0; i < 2; i++ {
		if err := callback(row); err != nil {
			t.Fatal(err)
		}
	}
	if !mustEntitlement(t, vips, app, user).IsVIP {
		t.Fatal("会员未开通")
	}
	pending, _ := buy("shop-query", testUnit, "1")
	got, err := pay.GetUserOrder(ctx, session, pending.OrderNo)
	if err != nil || got.Status != "paid" || got.FulfillmentStatus != paymentdomain.FulfillmentDone {
		t.Fatalf("主动查单未履约 %+v %v", got, err)
	}
	var cnt int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM vip_transactions WHERE appid=$1 AND user_id=$2`, app, user).Scan(&cnt); err != nil || cnt != 2 {
		t.Fatalf("会员流水 %d %v", cnt, err)
	}
}
