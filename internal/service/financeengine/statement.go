package financeengine

import (
	"cmp"
	"slices"

	financedomain "aegis/internal/domain/finance"
	paymentdomain "aegis/internal/domain/payment"
	walletdomain "aegis/internal/domain/wallet"
	"aegis/internal/service/reportengine"
)

type lineBuilder struct {
	lines []financedomain.StatementLine
}

func (b *lineBuilder) add(key, label, kind string, cur, prev cents) {
	change := financedomain.Change(cur, prev)
	if kind == financedomain.LineItem && prev < 0 { // 扣减项是负数，按规模的增减算
		change = financedomain.Change(-cur, -prev)
	}
	b.lines = append(b.lines, financedomain.StatementLine{Key: key, Label: label, Kind: kind, Current: cur, Previous: prev, Change: change})
}

func (b *lineBuilder) build(key, title, base string) financedomain.Statement {
	s := financedomain.Statement{Key: key, Title: title, Base: base, Lines: b.lines}
	total := s.Line(base).Current
	for i := range s.Lines {
		s.Lines[i].Share = financedomain.Share(s.Lines[i].Current, total)
	}
	return s
}

// byPurpose 各用途的合计
func byPurpose(f *Facts, value func(Order) cents) map[string]cents {
	out := map[string]cents{}
	for _, o := range f.Orders {
		out[purposeOf(o.Purpose)] += value(o)
	}
	return out
}

func purposeOf(p string) string {
	if p == "" {
		return financedomain.PurposeGoods
	}
	return p
}

// cashStatement 现金口径：这段时间实际收了多少、退了多少、扣掉手续费和税还剩多少
func cashStatement(cur, prev *Facts, cd, pd *daily) financedomain.Statement {
	list := func(o Order) cents { return o.Amount + o.discount() }
	c, p := byPurpose(cur, list), byPurpose(prev, list)
	b := &lineBuilder{}
	for _, key := range financedomain.Purposes() {
		b.add("sale_"+key, financedomain.PurposeLabel(key)+"（原价）", financedomain.LineItem, c[key], p[key])
	}
	b.add("discount", "优惠让利", financedomain.LineItem, -sum(cd.discount), -sum(pd.discount))
	b.add("gross", "订单收款", financedomain.LineSubtotal, sum(cd.gross), sum(pd.gross))
	b.add("excess", "多付金额", financedomain.LineItem, sum(cd.collected)-sum(cd.gross), sum(pd.collected)-sum(pd.gross))
	b.add("collected", "收款合计", financedomain.LineSubtotal, sum(cd.collected), sum(pd.collected))
	b.add("refunds", "退款", financedomain.LineItem, -sum(cd.refunds), -sum(pd.refunds))
	b.add("fees", "渠道手续费", financedomain.LineItem, -sum(cd.fees), -sum(pd.fees))
	b.add("tax", "税费", financedomain.LineItem, -sum(cd.tax), -sum(pd.tax))
	b.add("net", "净收入", financedomain.LineTotal, sum(cd.net), sum(pd.net))
	return b.build("cash", "收支表（现金口径）", "collected")
}

// 余额出账里算作「把预收款花掉了」的类型
var consumeTypes = map[string]bool{
	walletdomain.TxnTypeConsume: true, walletdomain.TxnTypeOrderPay: true,
	walletdomain.TxnTypeVipPurchase: true, walletdomain.TxnTypeAIPackage: true,
}

type walletRecognized struct{ consume, exchange, refund cents }

// recognizeWallet 只认本金：赠送余额没有对应的收款，花掉它不产生收入
func recognizeWallet(f *Facts) (r walletRecognized) {
	for _, x := range f.Wallet {
		switch {
		case x.Out && consumeTypes[x.Type]:
			r.consume -= x.Cash
		case x.Out && x.Type == walletdomain.TxnTypeIntegralExchange:
			r.exchange -= x.Cash
		case !x.Out && (x.Type == walletdomain.TxnTypeRefund || x.Type == walletdomain.TxnTypeAIRefund):
			r.refund += x.Cash
		}
	}
	return
}

// accrualStatement 权责口径：充值是预收款，用户把余额花掉时才算收入
func accrualStatement(_ *reportengine.Window, in Input, cd, pd *daily) financedomain.Statement {
	amount := func(o Order) cents { return o.Amount }
	c, p := byPurpose(in.Current, amount), byPurpose(in.Previous, amount)
	var cw, pw walletRecognized
	if in.WalletIncluded {
		cw, pw = recognizeWallet(in.Current), recognizeWallet(in.Previous)
	}
	refundOf := func(f *Facts) (t cents) {
		for _, r := range f.Refunds {
			if r.Purpose != paymentdomain.PurposeWalletRecharge {
				t += r.Amount
			}
		}
		return
	}
	b := &lineBuilder{}
	var ct, pt cents
	add := func(key, label string, cur, prev cents) {
		ct, pt = ct+cur, pt+prev
		b.add(key, label, financedomain.LineItem, cur, prev)
	}
	for _, key := range financedomain.Purposes() {
		if key != paymentdomain.PurposeWalletRecharge {
			add("direct_"+key, financedomain.PurposeLabel(key)+"直接销售", c[key], p[key])
		}
	}
	add("wallet_consume", "余额消费（本金）", cw.consume, pw.consume)
	add("wallet_exchange", "余额兑换积分", cw.exchange, pw.exchange)
	b.add("recognizedGross", "确认收入", financedomain.LineSubtotal, ct, pt)
	add("direct_refunds", "销售退款", -refundOf(in.Current), -refundOf(in.Previous))
	add("wallet_refunds", "退回余额（本金）", -cw.refund, -pw.refund)
	b.add("recognized", "净确认收入", financedomain.LineSubtotal, ct, pt)
	add("accrual_fees", "渠道手续费", -sum(cd.fees), -sum(pd.fees))
	b.add("grossProfit", "税前毛利", financedomain.LineTotal, ct, pt)
	return b.build("accrual", "收入确认表（权责口径）", "recognizedGross")
}

func walletRoll(in Input) financedomain.WalletRoll {
	type key struct {
		kind string
		out  bool
	}
	rows := map[key]*financedomain.WalletRow{}
	perDay := make([]cents, in.Window.Days)
	var cash, bonus cents
	for _, x := range in.Current.Wallet {
		k := key{x.Type, x.Out}
		r := rows[k]
		if r == nil {
			r = &financedomain.WalletRow{Type: x.Type, Label: financedomain.WalletLabel(x.Type, x.Out)}
			rows[k] = r
		}
		r.Count += x.Count
		r.Cash += x.Cash
		r.Bonus += x.Bonus
		r.Total += x.Cash + x.Bonus
		cash += x.Cash
		bonus += x.Bonus
		if x.Day >= 0 && x.Day < len(perDay) {
			perDay[x.Day] += x.Cash + x.Bonus
		}
	}
	line := func(kind, label string, c, b cents) financedomain.WalletRow {
		return financedomain.WalletRow{Type: kind, Label: label, Cash: c, Bonus: b, Total: c + b}
	}
	roll := financedomain.WalletRoll{
		Users:   in.WalletUsers,
		Opening: line("opening", "期初余额", in.ClosingCash-cash, in.ClosingBonus-bonus),
		Closing: line("closing", "期末余额", in.ClosingCash, in.ClosingBonus),
		Rows:    make([]financedomain.WalletRow, 0, len(rows)),
	}
	for _, r := range rows {
		roll.Rows = append(roll.Rows, *r)
	}
	slices.SortFunc(roll.Rows, func(a, b financedomain.WalletRow) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Type, b.Type))
	})
	roll.Trend = bucketed(in.Window, perDay)
	running := roll.Opening.Total
	for i, v := range roll.Trend {
		running += v
		roll.Trend[i] = running
	}
	return roll
}
