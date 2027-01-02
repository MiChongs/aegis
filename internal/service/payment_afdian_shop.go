package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	paymentdomain "aegis/internal/domain/payment"
	apperrors "aegis/pkg/errors"

	"github.com/shopspring/decimal"
)

const (
	afdianCartKey       = "afdianShop"
	afdianReviewProduct = "product_mismatch"
)

var (
	afdianShopID = regexp.MustCompile("^[a-fA-F0-9]{32}$")
	afdianPrice  = regexp.MustCompile("^[1-9][0-9]{0,8}([.][0-9]{1,2})?$")
)

type afdianSKU struct {
	ID    string `json:"sku_id"`
	Count int    `json:"count"`
}

type afdianCart struct {
	ProductID string      `json:"plan_id"`
	Items     []afdianSKU `json:"sku"`
}

type afdianPriceKey struct {
	PlanID int64
	Price  string
}

// 同一商品可以同时配置套餐专属型号和所有套餐共用的计价型号。
func (cfg *afdianConfig) shopCatalog() (map[afdianPriceKey]string, error) {
	invalid := func(message string) error { return apperrors.New(40078, http.StatusBadRequest, message) }
	if !afdianShopID.MatchString(cfg.ShopProductID) {
		return nil, invalid("请填写电铺商品的 32 位 ID")
	}
	var rows []struct {
		PlanID int64  `json:"planId"`
		Price  string `json:"price"`
		SKU    string `json:"skuId"`
	}
	raw := []byte(cfg.ShopSKUs)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid(raw) || decoder.Decode(&rows) != nil || len(rows) == 0 {
		return nil, invalid("请填写电铺型号和单价列表")
	}
	catalog := make(map[afdianPriceKey]string, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.PlanID < 0 || !afdianShopID.MatchString(row.SKU) || !afdianPrice.MatchString(row.Price) {
			return nil, invalid("请核对会员套餐、型号 ID 和单价，单价至少 1 元，最多两位小数")
		}
		price, err := decimal.NewFromString(row.Price)
		if err != nil {
			return nil, invalid("电铺单价无效")
		}
		key := afdianPriceKey{row.PlanID, price.StringFixed(2)}
		if catalog[key] != "" || seen[row.SKU] {
			return nil, invalid("型号 ID 或同一套餐下的单价重复")
		}
		catalog[key] = row.SKU
		seen[row.SKU] = true
	}
	return catalog, nil
}

// 先匹配套餐对应的成交价，再匹配通用型号。小额订单可以用整元和尾数组合。
// 没有对应型号时，达到自选赞助起付金额的订单仍可直接按应付金额付款。
func (cfg *afdianConfig) membershipCart(metadata map[string]any, payable decimal.Decimal) (*afdianCart, error) {
	if cfg.OrderMode != afdianModeShop || metaString(metadata, paymentdomain.MetaKeyPurpose) != paymentdomain.PurposeVipPurchase {
		return nil, nil
	}
	catalog, err := cfg.shopCatalog()
	if err != nil {
		return nil, err
	}
	plan := metaInt64(metadata, paymentdomain.MetaKeyVipPlanID)
	if plan <= 0 || payable.LessThan(decimal.NewFromInt(1)) || !payable.Equal(payable.Round(2)) {
		return nil, apperrors.New(40117, http.StatusBadRequest, "该金额无法使用此付款方式，请选择其他方式")
	}
	cart := &afdianCart{ProductID: cfg.ShopProductID}
	price := payable.StringFixed(2)
	id := catalog[afdianPriceKey{plan, price}]
	if id == "" {
		id = catalog[afdianPriceKey{0, price}]
	}
	if id != "" {
		cart.Items = []afdianSKU{{id, 1}}
		return cart, nil
	}
	if payable.GreaterThanOrEqual(afdianCustomMinimum) {
		return nil, nil
	}
	unit := catalog[afdianPriceKey{0, "1.00"}]
	// 优先选择件数最少的组合，例如 4.40 元可用一件 2.40 元和两件 1 元。
	for units := 1; unit != "" && units < int(payable.IntPart()); units++ {
		remainder := payable.Sub(decimal.NewFromInt(int64(units)))
		id := catalog[afdianPriceKey{0, remainder.StringFixed(2)}]
		if id == "" {
			continue
		}
		if id == unit {
			units++
		} else {
			cart.Items = append(cart.Items, afdianSKU{id, 1})
		}
		cart.Items = append(cart.Items, afdianSKU{unit, units})
		return cart, nil
	}
	return nil, apperrors.New(40117, http.StatusBadRequest, "此付款方式暂不支持当前优惠价，请选择其他方式")
}

// 在占用优惠券之前保存商品明细。订单只接受服务端计算的型号和数量。
func prepareAfdianShop(data, metadata map[string]any, payable decimal.Decimal) error {
	delete(metadata, afdianCartKey)
	cfg, err := decodeAfdianConfig(data)
	if err != nil {
		return err
	}
	cart, err := cfg.membershipCart(metadata, payable)
	if err != nil {
		return err
	}
	if cart != nil {
		metadata[afdianCartKey] = cart
	}
	return nil
}

// 回调和补单均核对开放 API 的成交记录。型号顺序可变，商品、数量和外部单号必须一致。
func afdianProductMatches(order *paymentdomain.Order, result *paymentdomain.CallbackResult) bool {
	snapshot, ok := order.Metadata[afdianCartKey]
	raw, hasRaw := result.RawData["order"]
	if !ok && !hasRaw {
		return true
	}
	var paid struct {
		ProductType afdianNumber `json:"product_type"`
		ProductID   string       `json:"plan_id"`
		External    string       `json:"custom_order_id"`
		Trade       string       `json:"out_trade_no"`
		Items       []struct {
			ID    string       `json:"sku_id"`
			Count afdianNumber `json:"count"`
		} `json:"sku_detail"`
	}
	b, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(b, &paid) != nil {
		return false
	}
	if !ok {
		return paid.ProductType == "" || paid.ProductType == "0"
	}
	var expected afdianCart
	b, err = json.Marshal(snapshot)
	if err != nil || json.Unmarshal(b, &expected) != nil || len(expected.Items) == 0 ||
		!result.Amount.IsPositive() || paid.ProductType != "1" || paid.ProductID != expected.ProductID || paid.External != order.OrderNo ||
		strings.TrimSpace(paid.Trade) == "" || paid.Trade != result.ProviderOrderNo ||
		len(paid.Items) != len(expected.Items) {
		return false
	}
	counts := map[string]int{}
	for _, item := range expected.Items {
		counts[item.ID] = item.Count
	}
	for _, item := range paid.Items {
		count := item.Count.Int()
		if count <= 0 || counts[item.ID] != count {
			return false
		}
		delete(counts, item.ID)
	}
	return len(counts) == 0
}
