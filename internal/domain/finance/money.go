// Package finance 交易中心的财务报表：口径、数据形状与纯计算。
//
// 金额全程用整数「分」（Cents）：库里的金额列都是 NUMERIC(18,2)，换成分以后加减没有误差，
// 报表上每一行小计都能与明细逐分对上。只有比率与预测用浮点。
package finance

import (
	"math"
	"strconv"

	"github.com/shopspring/decimal"
)

// Cents 以分计的金额。序列化成两位小数的字符串，与平台其他金额字段一致。
type Cents int64

// String 两位小数，如 -1234.50
func (c Cents) String() string {
	sign, v := "", uint64(c)
	if c < 0 {
		sign, v = "-", uint64(-c)
	}
	frac := strconv.FormatUint(v%100, 10)
	if len(frac) == 1 {
		frac = "0" + frac
	}
	return sign + strconv.FormatUint(v/100, 10) + "." + frac
}

// MarshalJSON 输出带引号的十进制字符串
func (c Cents) MarshalJSON() ([]byte, error) { return []byte(`"` + c.String() + `"`), nil }

// Float 以元计的浮点值，只用于图表、Excel 单元格与统计
func (c Cents) Float() float64 { return float64(c) / 100 }

// FromDecimal 十进制金额 → 分（四舍五入）
func FromDecimal(d decimal.Decimal) Cents { return Cents(d.Shift(2).Round(0).IntPart()) }

// FromFloat 以元计的浮点值 → 分
func FromFloat(v float64) Cents { return Cents(math.Round(v * 100)) }

// Share a / b，b 为 0 时返回 nil（没有分母不等于 0%）
func Share(a, b Cents) *float64 {
	if b == 0 {
		return nil
	}
	v := roundRatio(float64(a) / float64(b))
	return &v
}

// Change 相对变化（0.12 即 +12%），上期为 0 时返回 nil
func Change(current, previous Cents) *float64 {
	if previous == 0 {
		return nil
	}
	v := roundRatio(float64(current-previous) / math.Abs(float64(previous)))
	return &v
}

// roundRatio 比率保留 8 位小数，避免展示成一位小数的百分数时二次舍入
func roundRatio(v float64) float64 { return math.Round(v*1e8) / 1e8 }

// mulPPM 金额 × 百万分率，四舍五入到分，正负对称
func mulPPM(amount Cents, ppm int64) Cents {
	n := int64(amount) * ppm
	if n < 0 {
		return Cents(-((-n + 500_000) / 1_000_000))
	}
	return Cents((n + 500_000) / 1_000_000)
}
