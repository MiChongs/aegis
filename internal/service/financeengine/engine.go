// Package financeengine 财务报表的计算层：输入一段时间的订单、退款与钱包变动，输出整份报表。
//
// 这里不碰数据库。口径（docs/finance.md）：
//   - 余额支付的订单不计入收款：那笔钱在充值时已经收过一次，再算就重复了；
//   - 收款按到账时刻归日，退款按退款成功时刻归日，日历日按调用方时区；
//   - 不同币种从不相加，调用方先按币种筛好再传进来。
package financeengine

import (
	"cmp"
	"math"
	"slices"
	"time"

	financedomain "aegis/internal/domain/finance"
	reportdomain "aegis/internal/domain/report"
	"aegis/internal/service/reportengine"
)

type cents = financedomain.Cents

// Order 一笔已付款的订单（不含余额支付）
type Order struct {
	UserID         int64
	Method         string
	Purpose        string
	Subject        string
	Amount         cents // 订单金额（已扣优惠）
	Excess         cents // 实付比订单金额多出的部分
	PromotionName  string
	PromotionCents cents
	CouponName     string
	CouponCents    cents
	CreatedAt      time.Time
	PaidAt         time.Time
}

func (o Order) paid() cents     { return o.Amount + o.Excess }
func (o Order) discount() cents { return o.PromotionCents + o.CouponCents }

// Refund 一笔成功的退款（不含退回余额的）
type Refund struct {
	UserID  int64
	Method  string
	Purpose string
	Subject string
	Amount  cents
	At      time.Time
}

// WalletFlow 某一天某一类流水的合计。Cash + Bonus 即变动总额，与方向同号
type WalletFlow struct {
	Day   int // 相对窗口首日的天数
	Type  string
	Out   bool
	Count int64
	Cash  cents
	Bonus cents
}

// CreatedOrders 一个渠道在区间内创建的订单数，与其中已付款的数量
type CreatedOrders struct {
	Created int64
	Paid    int64
}

// Facts 一个窗口的全部输入
type Facts struct {
	Orders  []Order
	Refunds []Refund
	Wallet  []WalletFlow
	Created map[string]CreatedOrders
	// Returning 在本窗口之前就付过款的用户
	Returning map[int64]bool
	// BalancePaid 余额支付的订单总额，只作参考
	BalancePaid cents
}

// Input 计算一份报表需要的全部东西
type Input struct {
	Window   *reportengine.Window
	Current  *Facts
	Compare  *reportengine.Window
	Previous *Facts
	Settings financedomain.Settings
	Now      time.Time
	// WalletIncluded 钱包币种与报表币种一致
	WalletIncluded bool
	// ClosingCash / ClosingBonus 窗口结束时的余额；WalletUsers 有余额的用户数
	ClosingCash  cents
	ClosingBonus cents
	WalletUsers  int64
	MethodName   func(string) string
}

// daily 每天的几条基础序列
type daily struct {
	gross, collected, refunds, fees, tax, net, discount []cents
	orders                                              []int64
}

func newDaily(n int) *daily {
	mk := func() []cents { return make([]cents, n) }
	return &daily{gross: mk(), collected: mk(), refunds: mk(), fees: mk(), tax: mk(), net: mk(), discount: mk(), orders: make([]int64, n)}
}

func buildDaily(w *reportengine.Window, f *Facts, s financedomain.Settings) *daily {
	d := newDaily(w.Days)
	for _, o := range f.Orders {
		i := w.DayIndexOf(o.PaidAt)
		if i < 0 || i >= w.Days {
			continue
		}
		d.orders[i]++
		d.gross[i] += o.Amount
		d.collected[i] += o.paid()
		d.discount[i] += o.discount()
		d.fees[i] += s.Fee(o.Method, o.paid())
	}
	for _, r := range f.Refunds {
		i := w.DayIndexOf(r.At)
		if i < 0 || i >= w.Days {
			continue
		}
		d.refunds[i] += r.Amount
		d.fees[i] -= s.FeeBack(r.Method, r.Amount)
	}
	for i := range d.net {
		// 税按天算再相加，任何汇总粒度下各行之和都等于总数
		d.tax[i] = s.Tax(d.collected[i] - d.refunds[i])
		d.net[i] = d.collected[i] - d.refunds[i] - d.fees[i] - d.tax[i]
	}
	return d
}

// NetDaily 每天的净收入
func NetDaily(w *reportengine.Window, f *Facts, s financedomain.Settings) []financedomain.Cents {
	return buildDaily(w, f, s).net
}

func sum(xs []cents) (t cents) {
	for _, x := range xs {
		t += x
	}
	return
}

func bucketed(w *reportengine.Window, xs []cents) []cents {
	out := make([]cents, w.BucketCount())
	for i, x := range xs {
		out[w.Bucket(i)] += x
	}
	return out
}

func toFloats(xs []cents) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = x.Float()
	}
	return out
}

// Compute 计算整份报表
func Compute(in Input) *financedomain.Report {
	w, cur, prev := in.Window, in.Current, in.Previous
	if in.MethodName == nil {
		in.MethodName = func(m string) string { return m }
	}
	cd, pd := buildDaily(w, cur, in.Settings), buildDaily(in.Compare, prev, in.Settings)
	cp, pp := payerStats(cur), payerStats(prev)
	cc, pc := createdTotals(cur), createdTotals(prev)

	money := map[string]financedomain.MoneyMetric{}
	put := func(key string, c, p []cents) {
		money[key] = financedomain.NewMoneyMetric(sum(c), sum(p), bucketed(w, c))
	}
	put("gross", cd.gross, pd.gross)
	put("collected", cd.collected, pd.collected)
	put("refunds", cd.refunds, pd.refunds)
	put("fees", cd.fees, pd.fees)
	put("tax", cd.tax, pd.tax)
	put("net", cd.net, pd.net)
	put("discount", cd.discount, pd.discount)
	collected, collectedPrev := sum(cd.collected), sum(pd.collected)
	refunds, refundsPrev := sum(cd.refunds), sum(pd.refunds)
	nOrders, nOrdersPrev := int64(len(cur.Orders)), int64(len(prev.Orders))
	money["avgOrder"] = financedomain.NewMoneyMetric(divide(sum(cd.gross), nOrders), divide(sum(pd.gross), nOrdersPrev), nil)
	money["arppu"] = financedomain.NewMoneyMetric(divide(sum(cd.gross), cp.payers), divide(sum(pd.gross), pp.payers), nil)
	money["balancePaid"] = financedomain.NewMoneyMetric(cur.BalancePaid, prev.BalancePaid, nil)

	accrual := accrualStatement(w, in, cd, pd)
	recognized := accrual.Line("recognized")
	money["recognized"] = financedomain.NewMoneyMetric(recognized.Current, recognized.Previous, nil)
	roll := walletRoll(in)
	money["walletBalance"] = financedomain.NewMoneyMetric(roll.Closing.Total, roll.Opening.Total, nil)

	orderSpark := make([]float64, w.BucketCount())
	for i, n := range cd.orders {
		orderSpark[w.Bucket(i)] += float64(n)
	}
	count := func(c, p int64) reportdomain.KPI {
		return reportengine.NewKPI(float64(c), reportengine.Ptr(float64(p)), nil)
	}
	numbers := map[string]reportdomain.KPI{
		"orders":      reportengine.NewKPI(float64(nOrders), reportengine.Ptr(float64(nOrdersPrev)), orderSpark),
		"payers":      count(cp.payers, pp.payers),
		"newPayers":   count(cp.newPayers, pp.newPayers),
		"refundCount": count(int64(len(cur.Refunds)), int64(len(prev.Refunds))),
		"refundRate":  ratio(float64(refunds), float64(collected), float64(refundsPrev), float64(collectedPrev)),
		"feeRate":     ratio(float64(sum(cd.fees)), float64(collected), float64(sum(pd.fees)), float64(collectedPrev)),
		"netMargin":   ratio(float64(sum(cd.net)), float64(collected), float64(sum(pd.net)), float64(collectedPrev)),
		"successRate": ratio(float64(cc.Paid), float64(cc.Created), float64(pc.Paid), float64(pc.Created)),
		"repeatRate":  ratio(float64(cp.repeat), float64(cp.payers), float64(pp.repeat), float64(pp.payers)),
	}

	amounts := make([]float64, 0, len(cur.Orders))
	var heat reportdomain.Heatmap
	for _, o := range cur.Orders {
		amounts = append(amounts, o.Amount.Float())
		wd, hour := w.Weekday(o.PaidAt)
		reportengine.HeatmapAdd(&heat, wd, hour, 1)
	}
	summary := reportengine.Summarize(amounts)
	elapsed := w.ElapsedDays(in.Now)
	insights := reportengine.Anomalies("net", w.Buckets()[:w.Bucket(elapsed-1)+1],
		toFloats(bucketed(w, cd.net))[:w.Bucket(elapsed-1)+1], 7, 2.5, 1)
	slices.SortStableFunc(insights, func(a, b reportdomain.Insight) int { return cmp.Compare(math.Abs(b.Score), math.Abs(a.Score)) })
	if len(insights) > 6 {
		insights = insights[:6]
	}

	return &financedomain.Report{
		Window:         publicWindow(in),
		WalletIncluded: in.WalletIncluded,
		Money:          money,
		Numbers:        numbers,
		Statements:     []financedomain.Statement{cashStatement(cur, prev, cd, pd), accrual},
		Periods:        periods(w, in.Compare, cur, cd, pd),
		Channels:       channels(in, collected),
		Purposes:       purposes(cur, collected),
		Products:       products(cur, collected),
		Promotions:     promotions(cur),
		Customers:      customers(w, cur, in.Now, collected),
		Amounts:        summary,
		Histogram:      reportengine.Histogram(amounts, reportengine.MoneyEdges(summary.Max), binLabel),
		Heatmap:        heat,
		Wallet:         roll,
		Forecast:       Predict(w, cd.net[:completeDays(w, in.Now)]),
		Insights:       insights,
		Settings:       in.Settings,
	}
}

func publicWindow(in Input) reportdomain.Window {
	p := in.Window.Public(in.Now)
	p.PreviousFrom, p.PreviousTo = in.Compare.DayLabel(0), in.Compare.DayLabel(in.Compare.Days-1)
	return p
}

// completeDays 已经过完的天数：今天还没过完，拿去做趋势会把末端压低
func completeDays(w *reportengine.Window, now time.Time) int {
	return min(max(w.DayIndexOf(now), 0), w.Days)
}

func ratio(num, den, prevNum, prevDen float64) reportdomain.KPI {
	if prevDen == 0 {
		return reportengine.NewKPI(reportengine.Ratio(num, den), nil, nil)
	}
	return reportengine.NewKPI(reportengine.Ratio(num, den), reportengine.Ptr(reportengine.Ratio(prevNum, prevDen)), nil)
}

func divide(total cents, n int64) cents {
	if n <= 0 {
		return 0
	}
	return cents(math.Round(float64(total) / float64(n)))
}

func binLabel(lo, hi float64) string {
	if math.IsInf(hi, 1) {
		return trim(lo) + " 以上"
	}
	return trim(lo) + "–" + trim(hi)
}

func trim(v float64) string {
	s := financedomain.FromFloat(v).String()
	if len(s) > 3 && s[len(s)-3:] == ".00" {
		return s[:len(s)-3]
	}
	return s
}

type payers struct{ payers, newPayers, repeat int64 }

func payerStats(f *Facts) (p payers) {
	seen := map[int64]int{}
	for _, o := range f.Orders {
		if o.UserID > 0 {
			seen[o.UserID]++
		}
	}
	for uid, n := range seen {
		p.payers++
		if !f.Returning[uid] {
			p.newPayers++
		}
		if n > 1 {
			p.repeat++
		}
	}
	return
}

func createdTotals(f *Facts) (t CreatedOrders) {
	for _, c := range f.Created {
		t.Created += c.Created
		t.Paid += c.Paid
	}
	return
}

func periods(w, cw *reportengine.Window, f *Facts, d, pd *daily) []financedomain.PeriodRow {
	rows := make([]financedomain.PeriodRow, w.BucketCount())
	for i, b := range w.Buckets() {
		rows[i].Bucket = b
	}
	for i := range w.Days {
		r := &rows[w.Bucket(i)]
		r.Orders += d.orders[i]
		r.Collected += d.collected[i]
		r.Refunds += d.refunds[i]
		r.Fees += d.fees[i]
		r.Tax += d.tax[i]
		r.Net += d.net[i]
		r.Discount += d.discount[i]
		if i < cw.Days { // 对比期按「第几天」对齐；同比跨闰年时可能差一天
			r.PreviousNet += pd.net[i]
		}
	}
	type key struct {
		bucket int
		user   int64
	}
	seen := map[key]bool{}
	for _, o := range f.Orders {
		b := w.Bucket(w.DayIndexOf(o.PaidAt))
		if b < 0 || o.UserID <= 0 || seen[key{b, o.UserID}] {
			continue
		}
		seen[key{b, o.UserID}] = true
		rows[b].Payers++
	}
	var running cents
	for i := range rows {
		running += rows[i].Net
		rows[i].Cumulative = running
	}
	return rows
}
