package finance

import "time"

// 明细行：导出与对账用。金额保留符号。

// OrderRecord 一笔订单
type OrderRecord struct {
	OrderNo         string
	ProviderOrderNo string
	UserID          int64
	Account         string
	Subject         string
	Purpose         string
	Method          string
	Currency        string
	ConfigID        int64
	Status          string
	RefundStatus    string
	Fulfillment     string
	Original        Cents
	Discount        Cents
	Amount          Cents
	Paid            Cents
	Refunded        Cents
	CreatedAt       time.Time
	PaidAt          *time.Time
}

// RefundRecord 一笔退款
type RefundRecord struct {
	RefundNo         string
	OrderNo          string
	ProviderRefundNo string
	UserID           int64
	Account          string
	Method           string
	Currency         string
	ConfigID         int64
	Amount           Cents
	Status           string
	Reversal         string
	Reason           string
	Operator         string
	CreatedAt        time.Time
	RefundedAt       *time.Time
}

// WalletRecord 一条钱包流水
type WalletRecord struct {
	TransactionNo string
	UserID        int64
	Account       string
	Type          string
	Title         string
	Amount        Cents
	Bonus         Cents
	Before        Cents
	After         Cents
	OrderNo       string
	Operator      string
	Remark        string
	CreatedAt     time.Time
}

// VipRecord 一条会员开通记录
type VipRecord struct {
	TransactionNo string
	UserID        int64
	Account       string
	Plan          string
	Days          int64
	Lifetime      bool
	Channel       string
	Amount        Cents
	OrderNo       string
	CreatedAt     time.Time
	RevokedAt     *time.Time
}

// 对账检查项
const (
	CheckUnfulfilled     = "unfulfilled"
	CheckReview          = "review"
	CheckRefundStuck     = "refund_stuck"
	CheckRefundFailed    = "refund_failed"
	CheckReversalFailed  = "reversal_failed"
	CheckRefundMismatch  = "refund_mismatch"
	CheckRechargeMissing = "recharge_missing"
	CheckExcess          = "excess"
	CheckDuplicate       = "duplicate"
	CheckWalletBalance   = "wallet_balance"
	CheckWalletChain     = "wallet_chain"
)

// CheckSample 检查命中的一条记录
type CheckSample struct {
	OrderNo  string    `json:"orderNo,omitempty"`
	RefundNo string    `json:"refundNo,omitempty"`
	UserID   int64     `json:"userId,omitempty"`
	Account  string    `json:"account,omitempty"`
	Amount   Cents     `json:"amount"`
	Expected *Cents    `json:"expected,omitempty"`
	At       time.Time `json:"at"`
}

// CheckResult 一项对账检查
type CheckResult struct {
	Key      string        `json:"key"`
	Label    string        `json:"label"`
	Severity string        `json:"severity"` // error / warning
	Count    int64         `json:"count"`
	Amount   Cents         `json:"amount"`
	Samples  []CheckSample `json:"samples"`
}

// Reconciliation 对账自检结果
type Reconciliation struct {
	CheckedAt time.Time     `json:"checkedAt"`
	Issues    int64         `json:"issues"`
	Checks    []CheckResult `json:"checks"`
}

// CheckLabels 检查项的叫法与严重程度，也是展示顺序
var CheckLabels = []struct{ Key, Label, Severity string }{
	{CheckWalletBalance, "余额与流水合计不符", "error"},
	{CheckWalletChain, "流水前后余额不连续", "error"},
	{CheckRefundMismatch, "订单已退金额与退款单不符", "error"},
	{CheckRechargeMissing, "充值已完成但没有入账", "error"},
	{CheckReversalFailed, "退款后权益回收失败", "error"},
	{CheckUnfulfilled, "已付款未发放", "warning"},
	{CheckReview, "实付金额待核对", "warning"},
	{CheckExcess, "多付金额未转余额", "warning"},
	{CheckRefundStuck, "退款处理超过 24 小时", "warning"},
	{CheckRefundFailed, "退款失败", "warning"},
	{CheckDuplicate, "疑似重复付款", "warning"},
}

// 渠道账单的比对结果
const (
	MatchOK              = "matched"
	MatchAmount          = "amount_mismatch"
	MatchStatus          = "status_mismatch"
	MatchMissingPlatform = "missing_platform"
	MatchMissingChannel  = "missing_channel"
)

// StatementRow 账单与平台订单的一行比对
type StatementRow struct {
	Result          string     `json:"result"`
	OrderNo         string     `json:"orderNo"`
	ProviderOrderNo string     `json:"providerOrderNo"`
	Subject         string     `json:"subject"`
	PlatformAmount  *Cents     `json:"platformAmount,omitempty"`
	ChannelAmount   *Cents     `json:"channelAmount,omitempty"`
	Difference      Cents      `json:"difference"`
	Fee             Cents      `json:"fee"`
	Status          string     `json:"status"`
	PaidAt          *time.Time `json:"paidAt,omitempty"`
	Line            int        `json:"line,omitempty"`
}

// StatementResult 渠道账单对账结果
type StatementResult struct {
	Method        string            `json:"method"`
	FileName      string            `json:"fileName"`
	Columns       map[string]string `json:"columns"`
	Rows          []StatementRow    `json:"rows"`
	Counts        map[string]int64  `json:"counts"`
	PlatformTotal Cents             `json:"platformTotal"`
	ChannelTotal  Cents             `json:"channelTotal"`
	Difference    Cents             `json:"difference"`
	FeeTotal      Cents             `json:"feeTotal"`
	SkippedLines  int               `json:"skippedLines"`
	Truncated     bool              `json:"truncated"`
}
