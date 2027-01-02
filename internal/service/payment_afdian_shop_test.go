package service

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	paymentdomain "aegis/internal/domain/payment"
	"github.com/go-resty/resty/v2"
	"github.com/shopspring/decimal"
)

const (
	testProduct  = "11111111111111111111111111111111"
	testUnit     = "22222222222222222222222222222222"
	testFraction = "33333333333333333333333333333333"
	testMonth    = "44444444444444444444444444444444"
)

func shopConfig() map[string]any {
	return map[string]any{"userId": "creator", "token": "test", "orderMode": "shop", "shopProductId": testProduct,
		"shopSkus": fmt.Sprintf(`[{"price":"1","skuId":"%s"},{"price":"1.40","skuId":"%s"},{"price":"6","planId":14,"skuId":"%s"}]`, testUnit, testFraction, testMonth)}
}

func shopMetadata() map[string]any {
	return map[string]any{paymentdomain.MetaKeyPurpose: paymentdomain.PurposeVipPurchase, paymentdomain.MetaKeyVipPlanID: 14, afdianCartKey: "untrusted"}
}

func TestAfdianShopPrices(t *testing.T) {
	provider := newAfdianProvider(resty.New())
	data := shopConfig()
	if err := provider.ValidateConfig(data); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		price  string
		sku    string
		count  int
		reject bool
	}{
		{"1.00", testUnit, 1, false}, {"2.40", testFraction, 1, false}, {"4", testUnit, 4, false}, {"6", testMonth, 1, false},
		{"5.40", "", 0, false}, {"198", "", 0, false}, {"0.99", "", 0, true}, {"2.01", "", 0, true}, {"1.001", "", 0, true},
	} {
		t.Run(test.price, func(t *testing.T) {
			m := shopMetadata()
			amount := decimal.RequireFromString(test.price)
			err := prepareAfdianShop(data, m, amount)
			if test.reject {
				if err == nil {
					t.Fatal("未拦截无法匹配的金额")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			out, err := provider.CreateOrder(t.Context(), data, PaymentOrderRequest{OrderNo: "P123", Amount: amount, Metadata: m})
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(out.PaymentURL)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			if q.Get("custom_order_id") != "P123" || strings.Contains(u.RawQuery, "token") {
				t.Fatal("订单关联错误")
			}
			if test.sku == "" {
				if m[afdianCartKey] != nil || q.Get("custom_price") != amount.StringFixed(2) || q.Has("sku") {
					t.Fatal(q)
				}
				return
			}
			var lines []afdianSKU
			if err = json.Unmarshal([]byte(q.Get("sku")), &lines); err != nil {
				t.Fatal(err)
			}
			if q.Get("product_type") != "1" || q.Get("plan_id") != testProduct || q.Has("custom_price") || q.Has("month") || len(lines) == 0 || lines[0] != (afdianSKU{test.sku, test.count}) {
				t.Fatal(q)
			}
			if test.price == "2.40" && (len(lines) != 2 || lines[1] != (afdianSKU{testUnit, 1})) {
				t.Fatal(lines)
			}
		})
	}
}

func TestAfdianShopDiscountCombination(t *testing.T) {
	data := shopConfig()
	data["shopSkus"] = strings.Replace(data["shopSkus"].(string), "1.40", "2.40", 1)
	meta := shopMetadata()
	if err := prepareAfdianShop(data, meta, decimal.RequireFromString("4.40")); err != nil {
		t.Fatal(err)
	}
	items := meta[afdianCartKey].(*afdianCart).Items
	if len(items) != 2 || items[0] != (afdianSKU{testFraction, 1}) || items[1] != (afdianSKU{testUnit, 2}) {
		t.Fatal(items)
	}
}

func TestAfdianShopCentCoverage(t *testing.T) {
	var rows []map[string]string
	for cents := 100; cents < 200; cents++ {
		rows = append(rows, map[string]string{"price": decimal.New(int64(cents), -2).StringFixed(2), "skuId": fmt.Sprintf("%032d", cents)})
	}
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	cfg := afdianConfig{OrderMode: afdianModeShop, ShopProductID: testProduct, ShopSKUs: string(b)}
	for cents := 100; cents < 500; cents++ {
		cart, err := cfg.membershipCart(shopMetadata(), decimal.New(int64(cents), -2))
		if err != nil || cart == nil {
			t.Fatalf("%d: %v", cents, err)
		}
		total := 0
		for _, line := range cart.Items {
			unit := decimal.RequireFromString(line.ID).IntPart()
			if unit < 100 || unit >= 200 || line.Count < 1 {
				t.Fatal(line)
			}
			total += int(unit) * line.Count
		}
		if total != cents || len(cart.Items) > 2 {
			t.Fatalf("%d: %+v", cents, cart)
		}
	}
}

func TestAfdianShopConfigAndPurposes(t *testing.T) {
	provider := newAfdianProvider(resty.New())
	for _, raw := range []string{"", "[]", "null", "{}",
		`[{"price":"1.001","skuId":"` + testUnit + `"}]`, `[{"price":"0.99","skuId":"` + testUnit + `"}]`,
		`[{"price":"1","skuId":"?bad"}]`,
		`[{"price":"1","skuId":"` + testUnit + `"},{"price":"1.00","skuId":"` + testMonth + `"}]`,
		`[{"price":"1","skuId":"` + testUnit + `"},{"price":"2","skuId":"` + testUnit + `"}]`,
	} {
		data := shopConfig()
		data["shopSkus"] = raw
		if provider.ValidateConfig(data) == nil {
			t.Fatalf("接受了无效型号 %s", raw)
		}
	}
	data := shopConfig()
	for _, purpose := range []string{paymentdomain.PurposeVipPurchase, paymentdomain.PurposeWalletRecharge, paymentdomain.PurposeIntegralPurchase} {
		methods := buildUserPayMethods(map[string]paymentProvider{paymentdomain.MethodAfdian: provider}, []paymentdomain.Config{{PaymentMethod: paymentdomain.MethodAfdian, ConfigData: data, Enabled: true}}, purpose, func(string, map[string]any) string { return "CNY" })
		if len(methods.Items) != 1 {
			t.Fatal(methods)
		}
		item := methods.Items[0]
		if purpose == paymentdomain.PurposeVipPurchase {
			if item.MinAmount != "1.00" || item.PayerMinAmount != "" {
				t.Fatal(item)
			}
		} else {
			m := shopMetadata()
			m[paymentdomain.MetaKeyPurpose] = purpose
			if err := prepareAfdianShop(data, m, decimal.NewFromInt(1)); err != nil || m[afdianCartKey] != nil || item.PayerMinAmount != "5.00" {
				t.Fatal(err, m, item)
			}
		}
	}
}

func TestAfdianShopVerifiedOrders(t *testing.T) {
	meta := shopMetadata()
	amount := decimal.RequireFromString("2.40")
	if err := prepareAfdianShop(shopConfig(), meta, amount); err != nil {
		t.Fatal(err)
	}
	order := paymentdomain.Order{OrderNo: "P1234567890123456", Amount: amount}
	b, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &order.Metadata); err != nil {
		t.Fatal(err)
	}
	remote := afdianOrderFixture("A1", order.OrderNo, "2.40")
	remote["product_type"] = 1
	remote["plan_id"] = testProduct
	remote["sku_detail"] = []any{map[string]any{"sku_id": testUnit, "count": "1"}, map[string]any{"sku_id": testFraction, "count": 1}}
	_, data := newFakeAfdian(t, remote)
	provider := newAfdianProvider(resty.New())
	callback, err := provider.HandleCallback(t.Context(), data, afdianWebhook(remote), "")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.SettleRemoteOrders(t.Context(), data, []string{order.OrderNo})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []*paymentdomain.CallbackResult{callback, batch[order.OrderNo]} {
		if result == nil || !result.Paid || !afdianProductMatches(&order, result) {
			t.Fatal("正常订单未通过核对")
		}
		raw := result.RawData["order"].(map[string]any)
		for key, bad := range map[string]any{"product_type": 0, "plan_id": testUnit, "custom_order_id": "", "out_trade_no": "", "sku_detail": []any{}} {
			saved := raw[key]
			raw[key] = bad
			if afdianProductMatches(&order, result) {
				t.Fatal(key)
			}
			raw[key] = saved
		}
		first := raw["sku_detail"].([]any)[0].(map[string]any)
		first["count"] = 2
		if afdianProductMatches(&order, result) {
			t.Fatal("数量错误")
		}
		first["count"] = 1
		first["sku_id"] = testFraction
		if afdianProductMatches(&order, result) {
			t.Fatal("型号重复")
		}
		if afdianProductMatches(&paymentdomain.Order{OrderNo: order.OrderNo}, result) {
			t.Fatal("商品付款匹配了赞助订单")
		}
	}
}
