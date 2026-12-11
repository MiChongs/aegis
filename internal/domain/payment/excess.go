package payment

import "github.com/shopspring/decimal"

// ── 多付金额转入余额（docs/payment-review.md）──
//
// 付款页上付款人能改金额的渠道（爱发电自选金额，平台最低 5 元）会收到比订单金额多的钱：
// 1 元的首单月卡、1 元余额充值，付款人只能付 5 元。订单照常按订单金额履约，
// 多出来的部分作为本金充值记进这个用户在该应用的钱包，流水幂等键 orderexcess:<订单号>。

// 订单多付金额的处理状态（payment_orders.excess_status）
const (
	// ExcessNone 没有多付，或多付了还没转入余额
	ExcessNone = "none"
	// ExcessCredited 多付金额已转入余额
	ExcessCredited = "credited"
	// ExcessManual 管理员已经在别处补偿过（迁移时按「付款后有过管理员余额调整」判定），平台不再转入
	ExcessManual = "manual"
	// ExcessNoUser 订单没有归属用户或用户已不在该应用，没有可转入的钱包
	ExcessNoUser = "no_user"
)

// ExcessIdempotencyPrefix 多付金额入账流水的幂等键前缀
const ExcessIdempotencyPrefix = "orderexcess:"

// OverpaidExcess 实付比订单金额多出的部分（保留两位小数）；没有实付记录或没有多付时为零。
func OverpaidExcess(amount decimal.Decimal, paid *decimal.Decimal) decimal.Decimal {
	if paid == nil {
		return decimal.Zero
	}
	excess := paid.Round(2).Sub(amount.Round(2))
	if !excess.IsPositive() {
		return decimal.Zero
	}
	return excess
}
