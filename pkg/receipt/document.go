// Package receipt 生成多语言的支付凭证 PDF。
//
// 它只认识一个与业务无关的 Document 模型：谁收钱、谁付钱、买了什么、付了多少、
// 退了多少。业务侧（PaymentService）负责把订单、用户、应用、退款单装配成 Document，
// 本包负责把它排成一份任何语言下都读得懂的 A4 凭证。
//
// 三个刻意的设计约束：
//
//   - **字体随二进制走**。简繁中文、日文、韩文、拉丁、西里尔字形全部内嵌（见 fonts.go），
//     凭证长什么样与运行环境无关：空容器、没装字体的 Linux、开发机产出的是同一份文件。
//   - **系统内部信息没有字段可放**。凭证会被转发、报销、存档，Document 里因此刻意没有
//     客户端 IP、应用编号、用户主键、支付通道、经办人、退款原因与账户余额 ——
//     不是「渲染时不画」，而是装配方根本填不进来。
//   - 默认语言是英文：没有任何语言线索时，它是最不会读不懂的兜底。
package receipt

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// DocType 凭证类型。它决定抬头文案与编号前缀，不改变版式。
type DocType string

const (
	// TypeReceipt 收据：钱已经收到
	TypeReceipt DocType = "receipt"
	// TypeInvoice 账单：钱还没收到，是一份付款要求
	TypeInvoice DocType = "invoice"
	// TypeCreditNote 退款凭证：钱退回去了
	TypeCreditNote DocType = "credit_note"
)

// Status 凭证上展示的交易状态。与订单状态一一对应，但用凭证的措辞表达。
type Status string

const (
	StatusPaid              Status = "paid"
	StatusPending           Status = "pending"
	StatusRefunded          Status = "refunded"
	StatusPartiallyRefunded Status = "partially_refunded"
	StatusExpired           Status = "expired"
	StatusFailed            Status = "failed"
	StatusCancelled         Status = "cancelled"
)

// Party 凭证上的一方（收款方或付款方）。
type Party struct {
	Name     string   // 主名称
	Subtitle string   // 副标题，如脱敏后的账号
	Lines    []string // 自由文本行（地址、税号等）
	Email    string   // 脱敏后的邮箱
	// CustomerID 对外用户 ID。只能填用户自己在 App 里看得到的那个号，不能填数据库主键。
	CustomerID string
}

// LineItem 一行商品。数量与单价可以为零值 —— 单件商品的凭证不必强行凑出「x1」。
type LineItem struct {
	// Name 品名字面值
	Name string
	// NameKey 品名的译文键；有译文时取代 Name。
	//
	// 与 KeyValue.ValueKey 同一套约定：**平台生成**的品名（钱包流水的
	// 「余额支付订单」「管理员调整」之类）必须能跟着凭证语言走，否则一份
	// 英文凭证的商品栏会是中文。用户自己填的品名走 Name，不参与翻译。
	NameKey     string
	Description string
	Quantity    decimal.Decimal
	UnitPrice   decimal.Decimal
	Amount      decimal.Decimal
}

// PaymentInfo 支付详情。
type PaymentInfo struct {
	// MethodKey 付款人认得的支付方式（alipay_native / stripe / …），译文按 method.<key> 查。
	// 没有译文的键一律显示为「在线支付」：把原始渠道标识印出来等于公开平台接了哪家通道。
	MethodKey       string
	ProviderOrderNo string
	PaidAt          *time.Time
}

// RefundInfo 一笔退款。
//
// 没有「原因」字段：退款原因是客服在后台写的内部记录，不是写给付款人看的正式文案。
type RefundInfo struct {
	Number string
	Amount decimal.Decimal
	// Status 退款单状态键，译文按 refund.status.<status> 查
	Status string
	At     *time.Time
}

// KeyValue 附加信息区的一行。
//
// 标签恒为译文键（这些标签全部由平台生成），值默认是字面量。
// 之所以不用「以 @ 开头即译文键」这类约定：值里混着用户数据，
// 一个叫「@Gold」的套餐名会被当成译文键，翻不到就静默丢掉那个 @。
// 可翻译的值必须显式声明。
type KeyValue struct {
	// Key 标签的译文键；缺译文时露出键名本身，便于发现漏翻
	Key string
	// Value 字面值
	Value string
	// ValueKey 值的译文键（用于枚举值）；非空时取代 Value
	ValueKey string
	// CountKey 带复数形式的译文键（「365 天」「1 day」），与 Count 搭配；非空时取代 Value
	CountKey string
	Count    int64
}

// Note 一条备注。Key 非空时取译文，否则直接展示 Text。
type Note struct {
	Key  string
	Text string
}

// Document 一份凭证的完整内容。
type Document struct {
	Type   DocType
	Status Status

	// Number 凭证编号；空则由渲染器按订单号派生
	Number   string
	OrderNo  string
	IssuedAt time.Time

	Issuer   Party
	Customer Party

	// Currency ISO 4217 代码。空串时金额只显示数字，不带符号 ——
	// 与其猜一个币种印在凭证上，不如不印。
	Currency string

	Items []LineItem
	// Discount 折扣金额（正数表示减免）
	Discount decimal.Decimal
	// TaxRate 税率（0.06 表示 6%），仅用于展示标签
	TaxRate decimal.Decimal
	// TaxAmount 税额
	TaxAmount decimal.Decimal
	// Total 应付总额
	Total decimal.Decimal
	// RefundedTotal 已退金额
	RefundedTotal decimal.Decimal

	Payment PaymentInfo
	Refunds []RefundInfo

	// Notes 附注，每项一行
	Notes []Note
	// Metadata 附加信息表（订单 metadata、履约快照等）
	Metadata []KeyValue

	// Brand 抬头处的品牌名，通常是平台名
	Brand string
	// FooterNote 页脚说明；空则用译文里的默认声明
	FooterNote string
	// VerifyURL 核验地址，以二维码形式印在汇总区左侧
	VerifyURL string
}

// Subtotal 行项目合计。没有行项目时退回总额 —— 凭证不该出现「小计 0，合计 100」。
func (d *Document) Subtotal() decimal.Decimal {
	if len(d.Items) == 0 {
		return d.Total.Add(d.Discount).Sub(d.TaxAmount)
	}
	sum := decimal.Zero
	for _, item := range d.Items {
		sum = sum.Add(item.Amount)
	}
	return sum
}

// NetPaid 实收净额 = 应付总额 - 已退金额。
func (d *Document) NetPaid() decimal.Decimal {
	return d.Total.Sub(d.RefundedTotal)
}

// HasRefunds 是否需要展示退款区块。
func (d *Document) HasRefunds() bool {
	return len(d.Refunds) > 0 || d.RefundedTotal.IsPositive()
}

// normalize 补齐可推导的字段，让渲染器不必到处判空。
func (d *Document) normalize() {
	if d.Type == "" {
		d.Type = TypeReceipt
	}
	if d.Status == "" {
		d.Status = StatusPaid
	}
	if d.IssuedAt.IsZero() {
		d.IssuedAt = time.Now().UTC()
	}
	if strings.TrimSpace(d.Number) == "" {
		d.Number = d.OrderNo
	}
	if d.Currency != "" {
		d.Currency = strings.ToUpper(strings.TrimSpace(d.Currency))
	}
}
