package finance

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// SettingsKey 财务设置在应用 settings 里的键
const SettingsKey = "finance"

// FeeRule 一个支付渠道的手续费规则。渠道的结算单不经过平台，这里按规则估算。
type FeeRule struct {
	// Rate 费率，百分数：0.6 即 0.6%
	Rate float64 `json:"rate"`
	// Fixed 每笔固定手续费（元）
	Fixed float64 `json:"fixed"`
	// RefundReturnsFee 退款时渠道按比例退还手续费（固定部分不退）
	RefundReturnsFee bool `json:"refundReturnsFee"`
}

// Settings 应用的财务设置。执行点：Fee / FeeBack / Tax（报表计算）与月度目标进度。
type Settings struct {
	// Fees 按支付方式的手续费规则，没有规则的渠道按 0 计
	Fees map[string]FeeRule `json:"fees"`
	// TaxRate 综合税率，百分数；按价内税反算：税 = 含税额 × r / (1 + r)
	TaxRate float64 `json:"taxRate"`
	// MonthlyTarget 月度净收入目标（元），0 表示不设目标
	MonthlyTarget float64 `json:"monthlyTarget"`
}

// Validate 校验并归一化
func (s *Settings) Validate() error {
	bad := func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) || v < 0 }
	if bad(s.TaxRate) || s.TaxRate > 100 {
		return errors.New("综合税率必须在 0–100 之间")
	}
	if bad(s.MonthlyTarget) || s.MonthlyTarget > 1e12 {
		return errors.New("月度目标超出范围")
	}
	if len(s.Fees) > 64 {
		return errors.New("手续费规则过多")
	}
	fees := make(map[string]FeeRule, len(s.Fees))
	for method, rule := range s.Fees {
		method = strings.TrimSpace(method)
		if method == "" || len(method) > 32 {
			return errors.New("支付方式无效")
		}
		if bad(rule.Rate) || rule.Rate > 100 {
			return fmt.Errorf("%s 的费率必须在 0–100 之间", method)
		}
		if bad(rule.Fixed) || rule.Fixed > 1e6 {
			return fmt.Errorf("%s 的固定手续费超出范围", method)
		}
		if rule == (FeeRule{}) {
			continue
		}
		fees[method] = rule
	}
	s.Fees = fees
	return nil
}

func ppm(percent float64) int64 { return int64(math.Round(percent * 10_000)) }

// Fee 一笔收款的手续费
func (s Settings) Fee(method string, paid Cents) Cents {
	rule, ok := s.Fees[method]
	if !ok || paid <= 0 {
		return 0
	}
	return mulPPM(paid, ppm(rule.Rate)) + FromFloat(rule.Fixed)
}

// FeeBack 一笔退款退还的手续费
func (s Settings) FeeBack(method string, refunded Cents) Cents {
	rule, ok := s.Fees[method]
	if !ok || !rule.RefundReturnsFee || refunded <= 0 {
		return 0
	}
	return mulPPM(refunded, ppm(rule.Rate))
}

// Tax 含税额里的税金
func (s Settings) Tax(base Cents) Cents {
	if s.TaxRate <= 0 || base == 0 {
		return 0
	}
	return Cents(math.Round(float64(base) * s.TaxRate / (100 + s.TaxRate)))
}
