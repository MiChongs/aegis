package financeengine

import (
	"math"
	"testing"
	"time"

	financedomain "aegis/internal/domain/finance"
	paymentdomain "aegis/internal/domain/payment"
	walletdomain "aegis/internal/domain/wallet"
	"aegis/internal/service/reportengine"
)

func window(t *testing.T, from, to, granularity string) *reportengine.Window {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Shanghai")
	a, _ := time.ParseInLocation(time.DateOnly, from, loc)
	b, _ := time.ParseInLocation(time.DateOnly, to, loc)
	w, err := reportengine.NewWindow(a, b, "Asia/Shanghai", granularity)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func sample(t *testing.T) Input {
	w, c := window(t, "2026-11-01", "2026-11-30", "week"), window(t, "2026-10-02", "2026-10-31", "week")
	at := func(d, h int) time.Time { return w.DayStart(d - 1).Add(time.Duration(h) * time.Hour) }
	cur := &Facts{
		Orders: []Order{
			{UserID: 1, Method: "alipay", Purpose: paymentdomain.PurposeVipPurchase, Subject: "年卡", Amount: 9900, PromotionName: "双十一", PromotionCents: 2000, CouponName: "新人券", CouponCents: 100, CreatedAt: at(2, 9), PaidAt: at(2, 10)},
			{UserID: 1, Method: "alipay", Purpose: paymentdomain.PurposeVipPurchase, Subject: "月卡", Amount: 1999, CreatedAt: at(20, 9), PaidAt: at(20, 10)},
			{UserID: 2, Method: "wechat", Purpose: paymentdomain.PurposeWalletRecharge, Subject: "充值", Amount: 5000, Excess: 1, CreatedAt: at(3, 0), PaidAt: at(3, 1)},
			{UserID: 3, Method: "wechat", Subject: "", Amount: 333, CreatedAt: at(30, 23), PaidAt: at(30, 23)},
		},
		Refunds: []Refund{{UserID: 1, Method: "alipay", Purpose: paymentdomain.PurposeVipPurchase, Subject: "月卡", Amount: 1999, At: at(21, 8)}},
		Wallet: []WalletFlow{
			{Day: 2, Type: walletdomain.TxnTypeRecharge, Count: 1, Cash: 5001},
			{Day: 2, Type: walletdomain.TxnTypeRechargeBonus, Count: 1, Bonus: 500},
			{Day: 9, Type: walletdomain.TxnTypeOrderPay, Out: true, Count: 1, Cash: -1000, Bonus: -500},
			{Day: 10, Type: walletdomain.TxnTypeRefund, Count: 1, Cash: 200, Bonus: 100},
			{Day: 11, Type: walletdomain.TxnTypeIntegralExchange, Out: true, Count: 1, Cash: -300},
		},
		Created:   map[string]CreatedOrders{"alipay": {Created: 4, Paid: 2}, "stripe": {Created: 3}},
		Returning: map[int64]bool{2: true},
	}
	prev := &Facts{Orders: []Order{{UserID: 2, Method: "wechat", Amount: 10000, PaidAt: c.DayStart(3).Add(time.Hour)}}}
	return Input{Window: w, Compare: c, Current: cur, Previous: prev, WalletIncluded: true, Now: w.End().Add(time.Hour),
		ClosingCash: 6000, ClosingBonus: 400, WalletUsers: 3,
		Settings: financedomain.Settings{Fees: map[string]financedomain.FeeRule{"alipay": {Rate: 0.6, Fixed: 0.1, RefundReturnsFee: true}, "wechat": {Rate: 1}}, TaxRate: 6}}
}

func TestStatementsAddUp(t *testing.T) {
	r := Compute(sample(t))
	cash := r.Statement("cash")
	want := map[string]cents{
		"sale_vip_purchase": 13999, "sale_wallet_recharge": 5000, "sale_goods": 333, "discount": -2100, "gross": 17232,
		"excess": 1, "collected": 17233, "refunds": -1999,
		// 支付宝 59+10、12+10，退回 12；微信 50、3
		"fees": -(69 + 22 - 12 + 50 + 3),
	}
	for key, v := range want {
		if got := cash.Line(key).Current; got != v {
			t.Errorf("%s = %s, want %s", key, got, v)
		}
	}
	// 每张表的小计都等于上一个小计加其后各行，Excel 里的公式按这条规律写
	for _, st := range r.Statements {
		var running, previous cents
		for _, l := range st.Lines {
			if l.Kind == financedomain.LineItem {
				running += l.Current
				previous += l.Previous
				continue
			}
			if l.Current != running || l.Previous != previous {
				t.Errorf("%s/%s: %s / %s, running %s / %s", st.Key, l.Key, l.Current, l.Previous, running, previous)
			}
		}
	}
	var net, collected cents
	for _, p := range r.Periods {
		net += p.Net
		collected += p.Collected
	}
	if net != cash.Line("net").Current || collected != 17233 || r.Periods[len(r.Periods)-1].Cumulative != net {
		t.Errorf("periods net %s collected %s, statement net %s", net, collected, cash.Line("net").Current)
	}
	var channelNet cents
	for _, c := range r.Channels {
		channelNet += c.Net
	}
	if channelNet+cash.Line("tax").Current != net {
		t.Errorf("channels net %s + tax %s != %s", channelNet, cash.Line("tax").Current, net)
	}
}

func TestAccrualRecognizesOnlyCash(t *testing.T) {
	st := Compute(sample(t)).Statement("accrual")
	for key, v := range map[string]cents{"wallet_consume": 1000, "wallet_exchange": 300, "wallet_refunds": -200, "direct_refunds": -1999,
		"recognizedGross": 11899 + 333 + 1300, "recognized": 11899 + 333 + 1300 - 1999 - 200} {
		if got := st.Line(key).Current; got != v {
			t.Errorf("%s = %s, want %s", key, got, v)
		}
	}
	in := sample(t)
	in.WalletIncluded = false
	if got := Compute(in).Statement("accrual").Line("wallet_consume").Current; got != 0 {
		t.Errorf("币种不同时不该计入余额消费，得到 %s", got)
	}
}

func TestWalletRollBalances(t *testing.T) {
	w := Compute(sample(t)).Wallet
	total := w.Opening.Total
	for _, r := range w.Rows {
		total += r.Total
	}
	if total != w.Closing.Total || w.Trend[len(w.Trend)-1] != w.Closing.Total {
		t.Fatalf("期初加变动 %s，期末 %s，趋势末 %s", total, w.Closing.Total, w.Trend[len(w.Trend)-1])
	}
	if w.Opening.Cash != 6000-5001+1000-200+300 {
		t.Fatalf("期初本金 %s", w.Opening.Cash)
	}
}

func TestCustomersAndChannels(t *testing.T) {
	r := Compute(sample(t))
	c := r.Customers
	if c.NewPayers != 2 || c.ReturningPayers != 1 || c.Top[0].UserID != 1 || c.Top[0].Refunds != 1999 {
		t.Fatalf("customers %+v", c)
	}
	var users int64
	for _, s := range c.Segments {
		users += s.Users
	}
	if users != 3 {
		t.Fatalf("分层人数 %d", users)
	}
	// 只有人下单、没人付成的渠道也列出来
	found := false
	for _, ch := range r.Channels {
		if ch.Method == "stripe" {
			found = ch.Created == 3 && ch.SuccessRate != nil && *ch.SuccessRate == 0
		}
	}
	if !found {
		t.Fatal("缺少没有成交的渠道")
	}
	if len(r.Promotions) != 2 || r.Promotions[0].Discount != 2000 {
		t.Fatalf("promotions %+v", r.Promotions)
	}
}

func TestEmptyWindow(t *testing.T) {
	in := sample(t)
	in.Current, in.Previous = &Facts{}, &Facts{}
	in.Now = in.Window.Start.Add(-48 * time.Hour) // 区间全在未来
	r := Compute(in)
	if r.Money["net"].Value != 0 || r.Forecast != nil || len(r.Channels) != 0 {
		t.Fatalf("空区间应为零：%+v", r.Money["net"])
	}
}

func TestForecastFollowsTrendAndWeekday(t *testing.T) {
	w := window(t, "2026-09-01", "2026-11-09", "day")
	net := make([]financedomain.Cents, w.Days)
	shape := []float64{1, 1, 1, 1, 1.2, 1.6, 1.4}
	for i := range net {
		net[i] = financedomain.FromFloat((1000 + 10*float64(i)) * shape[i%7])
	}
	f := Predict(w, net)
	if f == nil || f.Horizon != 30 || f.Points[0].Date != "2026-11-10" {
		t.Fatalf("forecast %+v", f)
	}
	for i, p := range f.Points {
		want := (1000 + 10*float64(70+i)) * shape[(70+i)%7]
		if math.Abs(p.Value.Float()-want)/want > 0.06 {
			t.Errorf("%s 预测 %s，应接近 %.2f", p.Date, p.Value, want)
		}
		if p.Low > p.Value || p.High < p.Value {
			t.Errorf("%s 区间不含预测值", p.Date)
		}
	}
	if f.Error == nil || *f.Error > 0.08 {
		t.Errorf("回测误差 %v", f.Error)
	}
	if Predict(w, net[:20]) != nil || Predict(w, make([]financedomain.Cents, 40)) != nil {
		t.Error("数据不足或没有收入时不该预测")
	}
}

func TestProgress(t *testing.T) {
	w := window(t, "2026-11-01", "2026-11-30", "day")
	net := make([]financedomain.Cents, 30)
	for i := range 10 {
		net[i] = 10000
	}
	p := Progress(w, net, 600000, w.DayStart(10).Add(time.Hour))
	if p.Achieved != 100000 || p.DaysLeft != 20 || p.Projected != 300000 || p.DailyNeeded != 25000 || p.Month != "2026-11" {
		t.Fatalf("progress %+v", p)
	}
	if p := Progress(w, net, 600000, w.Start.Add(time.Hour)); p.DaysLeft != 30 {
		t.Fatalf("月初 %+v", p)
	}
}

func TestSettingsMath(t *testing.T) {
	s := financedomain.Settings{Fees: map[string]financedomain.FeeRule{"a": {Rate: 0.6}}, TaxRate: 13}
	if s.Fee("a", 12345) != 74 || s.Fee("none", 12345) != 0 || s.FeeBack("a", 12345) != 0 {
		t.Error("手续费")
	}
	if s.Tax(11300) != 1300 || s.Tax(-11300) != -1300 {
		t.Error("税费")
	}
	for _, bad := range []financedomain.Settings{{TaxRate: -1}, {TaxRate: math.NaN()}, {MonthlyTarget: math.Inf(1)}, {Fees: map[string]financedomain.FeeRule{"a": {Rate: 101}}}} {
		if bad.Validate() == nil {
			t.Errorf("应拒绝 %+v", bad)
		}
	}
	if financedomain.Cents(-5).String() != "-0.05" || financedomain.Cents(123456).String() != "1234.56" {
		t.Error("金额格式")
	}
}
