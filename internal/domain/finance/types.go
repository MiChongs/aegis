package finance

import (
	"time"

	reportdomain "aegis/internal/domain/report"
)

// 对比口径
const (
	ComparePrevious = "previous" // 环比：紧挨着的上一个等长区间
	CompareYear     = "year"     // 同比：去年同日期的区间
)

// 收款用途。普通商品单没有用途，归入 PurposeGoods
const PurposeGoods = "goods"

// MoneyMetric 一个金额指标：本期、对比期、相对变化与按桶走势
type MoneyMetric struct {
	Value    Cents    `json:"value"`
	Previous Cents    `json:"previous"`
	Change   *float64 `json:"change,omitempty"`
	Spark    []Cents  `json:"spark,omitempty"`
}

// NewMoneyMetric 组装一个金额指标
func NewMoneyMetric(cur, prev Cents, spark []Cents) MoneyMetric {
	return MoneyMetric{Value: cur, Previous: prev, Change: Change(cur, prev), Spark: spark}
}

// CurrencyShare 区间内出现过的一种结算币种。不同币种的金额从不相加。
type CurrencyShare struct {
	Code   string `json:"code"`
	Orders int64  `json:"orders"`
	Amount Cents  `json:"amount"`
}

// 报表行的种类
const (
	LineItem     = "item"
	LineSubtotal = "subtotal"
	LineTotal    = "total"
)

// StatementLine 报表的一行。扣减项的金额存成负数：一段里的小计就是上面各行直接相加。
type StatementLine struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Current  Cents    `json:"current"`
	Previous Cents    `json:"previous"`
	Change   *float64 `json:"change,omitempty"`
	// Share 占「收款合计」（现金口径）或「确认收入」（权责口径）的比例
	Share *float64 `json:"share,omitempty"`
}

// Statement 一张报表。Base 是计算占比的那一行的键
type Statement struct {
	Key   string          `json:"key"`
	Title string          `json:"title"`
	Base  string          `json:"base"`
	Lines []StatementLine `json:"lines"`
}

// Line 按键取一行，没有返回零值
func (s Statement) Line(key string) StatementLine {
	for _, l := range s.Lines {
		if l.Key == key {
			return l
		}
	}
	return StatementLine{}
}

// PeriodRow 按桶的一行（日 / 周 / 月）
type PeriodRow struct {
	Bucket      string `json:"bucket"`
	Orders      int64  `json:"orders"`
	Payers      int64  `json:"payers"`
	Collected   Cents  `json:"collected"`
	Refunds     Cents  `json:"refunds"`
	Fees        Cents  `json:"fees"`
	Tax         Cents  `json:"tax"`
	Net         Cents  `json:"net"`
	Discount    Cents  `json:"discount"`
	PreviousNet Cents  `json:"previousNet"`
	Cumulative  Cents  `json:"cumulative"`
}

// ChannelRow 一个支付渠道
type ChannelRow struct {
	Method      string   `json:"method"`
	Name        string   `json:"name"`
	Orders      int64    `json:"orders"`
	Payers      int64    `json:"payers"`
	Collected   Cents    `json:"collected"`
	Refunds     Cents    `json:"refunds"`
	Fees        Cents    `json:"fees"`
	Net         Cents    `json:"net"`
	Previous    Cents    `json:"previous"`
	Change      *float64 `json:"change,omitempty"`
	Share       *float64 `json:"share,omitempty"`
	RefundRate  *float64 `json:"refundRate,omitempty"`
	FeeRate     *float64 `json:"feeRate,omitempty"`
	Created     int64    `json:"created"`
	SuccessRate *float64 `json:"successRate,omitempty"`
	// PaySeconds 下单到付款的中位耗时（秒）
	PaySeconds int64 `json:"paySeconds"`
}

// BreakdownRow 按用途或商品的一行
type BreakdownRow struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Purpose    string   `json:"purpose,omitempty"`
	Orders     int64    `json:"orders"`
	Payers     int64    `json:"payers"`
	Amount     Cents    `json:"amount"`
	Refunds    Cents    `json:"refunds"`
	Net        Cents    `json:"net"`
	Share      *float64 `json:"share,omitempty"`
	RefundRate *float64 `json:"refundRate,omitempty"`
}

// PromotionRow 一个优惠活动或一张券的让利效果
type PromotionRow struct {
	Kind     string `json:"kind"` // promotion / coupon
	Name     string `json:"name"`
	Orders   int64  `json:"orders"`
	Discount Cents  `json:"discount"`
	Amount   Cents  `json:"amount"`
	// Leverage 每让利 1 元带来的收款
	Leverage *float64 `json:"leverage,omitempty"`
}

// TopPayer 付费最多的用户
type TopPayer struct {
	UserID     int64     `json:"userId"`
	Account    string    `json:"account"`
	Nickname   string    `json:"nickname"`
	Orders     int64     `json:"orders"`
	Amount     Cents     `json:"amount"`
	Refunds    Cents     `json:"refunds"`
	Share      *float64  `json:"share,omitempty"`
	LastPaidAt time.Time `json:"lastPaidAt"`
	New        bool      `json:"new"`
}

// ConcentrationPoint 付费最多的前 TopShare 用户贡献了多少收款
type ConcentrationPoint struct {
	TopShare float64 `json:"topShare"`
	Users    int64   `json:"users"`
	Share    float64 `json:"share"`
}

// SegmentRow RFM 分层
type SegmentRow struct {
	Key    string   `json:"key"`
	Label  string   `json:"label"`
	Users  int64    `json:"users"`
	Orders int64    `json:"orders"`
	Amount Cents    `json:"amount"`
	Share  *float64 `json:"share,omitempty"`
}

// Customers 付费用户
type Customers struct {
	NewPayers       int64                `json:"newPayers"`
	ReturningPayers int64                `json:"returningPayers"`
	NewAmount       Cents                `json:"newAmount"`
	ReturningAmount Cents                `json:"returningAmount"`
	Top             []TopPayer           `json:"top"`
	Concentration   []ConcentrationPoint `json:"concentration"`
	Segments        []SegmentRow         `json:"segments"`
}

// WalletRow 钱包往来的一行（按流水类型与方向）
type WalletRow struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	Count int64  `json:"count"`
	Cash  Cents  `json:"cash"`
	Bonus Cents  `json:"bonus"`
	Total Cents  `json:"total"`
}

// WalletRoll 用户余额的滚动表：期初 + 本期各类变动 = 期末。余额是平台欠用户的钱
type WalletRoll struct {
	Currency string      `json:"currency"`
	Users    int64       `json:"users"`
	Opening  WalletRow   `json:"opening"`
	Rows     []WalletRow `json:"rows"`
	Closing  WalletRow   `json:"closing"`
	Trend    []Cents     `json:"trend"` // 每个桶末的余额
}

// ForecastPoint 预测的一天
type ForecastPoint struct {
	Date  string `json:"date"`
	Value Cents  `json:"value"`
	Low   Cents  `json:"low"`
	High  Cents  `json:"high"`
}

// Forecast 净收入预测（线性趋势 × 星期因子，80% 预测区间）
type Forecast struct {
	Horizon int             `json:"horizon"`
	Points  []ForecastPoint `json:"points"`
	Total   Cents           `json:"total"`
	Low     Cents           `json:"low"`
	High    Cents           `json:"high"`
	// Error 最近一段回测的加权绝对误差（WAPE），越小越可信
	Error *float64 `json:"error,omitempty"`
}

// Target 本月目标进度。按自然月算，与所选区间无关
type Target struct {
	Month       string  `json:"month"`
	Target      Cents   `json:"target"`
	Achieved    Cents   `json:"achieved"`
	Progress    float64 `json:"progress"`
	Projected   Cents   `json:"projected"`
	DaysLeft    int     `json:"daysLeft"`
	DailyNeeded Cents   `json:"dailyNeeded"`
}

// Report 财务报表
type Report struct {
	Window     reportdomain.Window `json:"window"`
	Compare    string              `json:"compare"`
	Currency   string              `json:"currency"`
	Currencies []CurrencyShare     `json:"currencies"`
	// WalletIncluded 钱包币种与报表币种一致，权责口径里含余额消费
	WalletIncluded bool                        `json:"walletIncluded"`
	Money          map[string]MoneyMetric      `json:"money"`
	Numbers        map[string]reportdomain.KPI `json:"numbers"`
	Statements     []Statement                 `json:"statements"`
	Periods        []PeriodRow                 `json:"periods"`
	Channels       []ChannelRow                `json:"channels"`
	Purposes       []BreakdownRow              `json:"purposes"`
	Products       []BreakdownRow              `json:"products"`
	Promotions     []PromotionRow              `json:"promotions"`
	Customers      Customers                   `json:"customers"`
	Amounts        reportdomain.Summary        `json:"amounts"`
	Histogram      []reportdomain.Bin          `json:"histogram"`
	Heatmap        reportdomain.Heatmap        `json:"heatmap"`
	Wallet         WalletRoll                  `json:"wallet"`
	Forecast       *Forecast                   `json:"forecast,omitempty"`
	Target         *Target                     `json:"target,omitempty"`
	Insights       []reportdomain.Insight      `json:"insights"`
	Settings       Settings                    `json:"settings"`
}

// Statement 按键取一张报表
func (r *Report) Statement(key string) Statement {
	for _, s := range r.Statements {
		if s.Key == key {
			return s
		}
	}
	return Statement{}
}
