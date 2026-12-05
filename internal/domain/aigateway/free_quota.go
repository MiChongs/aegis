package aigateway

import (
	"slices"

	"github.com/shopspring/decimal"
)

// 免费额度加价：用免费或赠送的额度付款时，这些额度按倍率消耗。
//
// 免费额度指每日免费额度、会员每日 / 每月额度，以及新人礼、管理员发放、活动发放的限期批次；
// 买来的额度包、永久额度与余额直付不受影响。
//
// 本次价格（Hold.Micro、Charge.Micro）与付款来源无关，仍是「计量 × 单价 × 倍率」。加价只发生在来源这一层，
// 与余额直付按 walletRate 把价格换成分是同一种做法：
//
//	免费额度能付的价格 = ⌊剩余 × 100 ÷ 倍率×100⌋
//	付 p 微点价格要移走的额度 = ⌈p × 倍率×100 ÷ 100⌉
//
// 倍率最多两位小数，两步都用整数算，所以 FreeQuotaUnits(FreeQuotaCapacity(u)) ≤ u 恒成立，
// 暂扣不会把额度扣成负数；FreeQuotaUnits 单调，结算用掉的价格不超过暂扣时，移走的额度也不超过暂扣时。

// FreeQuotaPricing 免费额度加价的设置。
type FreeQuotaPricing struct {
	Enabled bool `json:"enabled"`
	// Multiplier 免费额度的消耗倍率，1–100，最多两位小数。
	Multiplier decimal.Decimal `json:"multiplier"`
	// Models 对外模型名、Kinds 模型种类，空表示全部；都填时同时满足。
	Models []string `json:"models"`
	Kinds  []string `json:"kinds"`
}

var (
	decimalOne      = decimal.NewFromInt(1)
	freeQuotaScale  = int32(2)
	freeQuotaFactor = decimal.New(1, freeQuotaScale)
)

// IsFreeQuotaSource 周期额度来源（每日免费、会员每日、会员每月）都算免费额度。
func IsFreeQuotaSource(source string) bool {
	return source == SourceFreeDaily || source == SourceVipDaily || source == SourceVipMonthly
}

// IsFreeQuotaLot 新人礼、管理员发放与活动发放的批次算免费额度，买来的批次不算。
func IsFreeQuotaLot(origin string) bool {
	return origin == LotWelcome || origin == LotAdmin || origin == LotGrant
}

// FreeQuotaMultiplier 这次调用里免费额度的消耗倍率；不加价时为 1。
func (s Settings) FreeQuotaMultiplier(model, kind string) decimal.Decimal {
	f := s.FreeQuota
	if !f.Enabled || f.Multiplier.LessThanOrEqual(decimalOne) {
		return decimalOne
	}
	if len(f.Models) > 0 && !slices.Contains(f.Models, model) {
		return decimalOne
	}
	if len(f.Kinds) > 0 && !slices.Contains(f.Kinds, kind) {
		return decimalOne
	}
	return f.Multiplier
}

// FreeQuotaMultiplierOf 快照里记下的倍率；旧记录没有这一项，按 1。
func (b BillingSnapshot) FreeQuotaMultiplierOf() decimal.Decimal {
	if b.FreeQuotaMultiplier.LessThanOrEqual(decimalOne) {
		return decimalOne
	}
	return b.FreeQuotaMultiplier
}

// multiplierHundredths 倍率 × 100（整数）；不加价时为 0。
func multiplierHundredths(m decimal.Decimal) int64 {
	if m.LessThanOrEqual(decimalOne) {
		return 0
	}
	return m.Mul(freeQuotaFactor).Ceil().IntPart()
}

// FreeQuotaUnits 付 micro 微点价格要从免费额度里移走多少微点（向上取整）。
func FreeQuotaUnits(micro int64, m decimal.Decimal) int64 {
	if micro <= 0 {
		return 0
	}
	hundredths := multiplierHundredths(m)
	if hundredths == 0 {
		return micro
	}
	return decimal.NewFromInt(micro).Mul(decimal.NewFromInt(hundredths)).Div(freeQuotaFactor).Ceil().IntPart()
}

// FreeQuotaCapacity units 微点免费额度最多能付多少微点价格（向下取整）。
func FreeQuotaCapacity(units int64, m decimal.Decimal) int64 {
	if units <= 0 {
		return 0
	}
	hundredths := multiplierHundredths(m)
	if hundredths == 0 {
		return units
	}
	quotient, _ := decimal.NewFromInt(units).Mul(freeQuotaFactor).QuoRem(decimal.NewFromInt(hundredths), 0)
	return quotient.IntPart()
}

// QuotaMicro 周期额度来源实际移走的额度：加价时记在 Quota，没有加价（含旧记录）时等于 Micro。
func (h Hold) QuotaMicro() int64 {
	if h.Quota > 0 {
		return h.Quota
	}
	return h.Micro
}

// QuotaMicro 同 Hold.QuotaMicro。
func (c Charge) QuotaMicro() int64 {
	if c.Quota > 0 {
		return c.Quota
	}
	return c.Micro
}

// PriceMicro 这个批次承担的价格：加价时记在 Price，没有加价（含旧记录）时等于从批次移走的 Micro。
func (p LotPart) PriceMicro() int64 {
	if p.Price > 0 {
		return p.Price
	}
	return p.Micro
}

// LotTake 从一个批次付 price 微点价格：批次有 remaining 微点、消耗倍率 m。
// 返回实际付得起的价格与要从批次移走的微点（不超过 remaining）。
func LotTake(remaining, price int64, m decimal.Decimal) (paid, units int64) {
	if remaining <= 0 || price <= 0 {
		return 0, 0
	}
	paid = min(FreeQuotaCapacity(remaining, m), price)
	return paid, FreeQuotaUnits(paid, m)
}

func normalizeFreeQuota(in FreeQuotaPricing) (FreeQuotaPricing, error) {
	out := in
	if out.Multiplier.IsZero() {
		out.Multiplier = decimalOne
	}
	if out.Multiplier.LessThan(decimalOne) || out.Multiplier.GreaterThan(maxMultiple) {
		return out, invalid("免费额度的消耗倍率应在 1-100 之间")
	}
	if !out.Multiplier.Equal(out.Multiplier.Round(freeQuotaScale)) {
		return out, invalid("免费额度的消耗倍率最多保留两位小数")
	}
	out.Models = normalizeNames(out.Models)
	kinds := normalizeNames(out.Kinds)
	for _, kind := range kinds {
		if !ValidKind(kind) {
			return out, invalid("免费额度加价的模型种类「%s」无效", kind)
		}
	}
	out.Kinds = kinds
	return out, nil
}
