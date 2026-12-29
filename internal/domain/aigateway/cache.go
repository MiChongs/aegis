package aigateway

import (
	"aegis/internal/domain/ai"

	"github.com/shopspring/decimal"
)

// InputCosts 计入倍率、整笔取整之前的三项输入费用（额度）。
type InputCosts struct {
	Ordinary decimal.Decimal `json:"ordinary"`
	Read     decimal.Decimal `json:"read"`
	Write    decimal.Decimal `json:"write"`
}

func (p Price) cachePrice(value *decimal.Decimal) decimal.Decimal {
	if value == nil {
		return p.InputPrice
	}
	return *value
}

// ReservationPrice 暂扣时尚未收到用量，按可能出现的最高输入单价检查预算。
func (p Price) ReservationPrice() Price {
	p.InputPrice = decimal.Max(p.InputPrice, p.cachePrice(p.CacheReadPrice), p.cachePrice(p.CacheWritePrice))
	return p
}

func (m Meters) NormalizeTokens() Meters {
	m.InputTokens = max(0, m.InputTokens)
	m.OutputTokens = max(0, m.OutputTokens)
	m.CacheReadTokens, m.CacheWriteTokens = ai.NormalizeCacheTokens(m.InputTokens, m.CacheReadTokens, m.CacheWriteTokens)
	return m
}

func (p Price) inputMicro(m Meters) InputCosts {
	if p.Free {
		return InputCosts{}
	}
	m = m.NormalizeTokens()
	return InputCosts{
		Ordinary: decimal.NewFromInt(m.InputTokens - m.CacheReadTokens - m.CacheWriteTokens).Mul(p.InputPrice),
		Read:     decimal.NewFromInt(m.CacheReadTokens).Mul(p.cachePrice(p.CacheReadPrice)),
		Write:    decimal.NewFromInt(m.CacheWriteTokens).Mul(p.cachePrice(p.CacheWritePrice)),
	}
}

func (p Price) InputCosts(m Meters, factor decimal.Decimal) InputCosts {
	c := p.inputMicro(m)
	scale := factor.Shift(-6)
	return InputCosts{Ordinary: c.Ordinary.Mul(scale), Read: c.Read.Mul(scale), Write: c.Write.Mul(scale)}
}
