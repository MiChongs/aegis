package financeengine

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	financedomain "aegis/internal/domain/finance"
	"aegis/internal/service/reportengine"
)

const (
	topProducts = 30
	topPayers   = 50
)

// group 一个维度值的累计
type group struct {
	key, label, purpose string
	orders              int64
	users               map[int64]struct{}
	amount, refunds     cents
	fees                cents
	seconds             []int64
}

type groups map[string]*group

func (g groups) at(key string) *group {
	x := g[key]
	if x == nil {
		x = &group{key: key, users: map[int64]struct{}{}}
		g[key] = x
	}
	return x
}

func (g groups) order(key string, o Order, amount cents) *group {
	x := g.at(key)
	x.orders++
	x.amount += amount
	if o.UserID > 0 {
		x.users[o.UserID] = struct{}{}
	}
	return x
}

func (g groups) rows(total cents) []financedomain.BreakdownRow {
	out := make([]financedomain.BreakdownRow, 0, len(g))
	for _, x := range g {
		out = append(out, financedomain.BreakdownRow{
			Key: x.key, Label: x.label, Purpose: x.purpose, Orders: x.orders, Payers: int64(len(x.users)),
			Amount: x.amount, Refunds: x.refunds, Net: x.amount - x.refunds,
			Share: financedomain.Share(x.amount, total), RefundRate: financedomain.Share(x.refunds, x.amount),
		})
	}
	slices.SortFunc(out, func(a, b financedomain.BreakdownRow) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Key, b.Key))
	})
	return out
}

func channels(in Input, total cents) []financedomain.ChannelRow {
	g := groups{}
	for _, o := range in.Current.Orders {
		x := g.order(o.Method, o, o.paid())
		x.fees += in.Settings.Fee(o.Method, o.paid())
		if d := o.PaidAt.Sub(o.CreatedAt); d >= 0 {
			x.seconds = append(x.seconds, int64(d/time.Second))
		}
	}
	for _, r := range in.Current.Refunds {
		x := g.at(r.Method)
		x.refunds += r.Amount
		x.fees -= in.Settings.FeeBack(r.Method, r.Amount)
	}
	previous := map[string]cents{}
	for _, o := range in.Previous.Orders {
		previous[o.Method] += o.paid()
	}
	for method := range in.Current.Created { // 只有人下单、没人付成的渠道也要列出来
		g.at(method)
	}
	out := make([]financedomain.ChannelRow, 0, len(g))
	for method, x := range g {
		created := in.Current.Created[method]
		row := financedomain.ChannelRow{
			Method: method, Name: in.MethodName(method), Orders: x.orders, Payers: int64(len(x.users)),
			Collected: x.amount, Refunds: x.refunds, Fees: x.fees, Net: x.amount - x.refunds - x.fees,
			Previous: previous[method], Change: financedomain.Change(x.amount, previous[method]),
			Share: financedomain.Share(x.amount, total), RefundRate: financedomain.Share(x.refunds, x.amount),
			FeeRate: financedomain.Share(x.fees, x.amount), Created: created.Created, PaySeconds: median(x.seconds),
		}
		if created.Created > 0 {
			row.SuccessRate = reportengine.Ptr(reportengine.Round(float64(created.Paid)/float64(created.Created), 8))
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b financedomain.ChannelRow) int {
		return cmp.Or(cmp.Compare(b.Collected, a.Collected), cmp.Compare(a.Method, b.Method))
	})
	return out
}

func median(xs []int64) int64 {
	if len(xs) == 0 {
		return 0
	}
	slices.Sort(xs)
	return xs[len(xs)/2]
}

func purposes(f *Facts, total cents) []financedomain.BreakdownRow {
	g := groups{}
	for _, o := range f.Orders {
		g.order(purposeOf(o.Purpose), o, o.paid())
	}
	for _, r := range f.Refunds {
		g.at(purposeOf(r.Purpose)).refunds += r.Amount
	}
	for key, x := range g {
		x.label = financedomain.PurposeLabel(key)
	}
	return g.rows(total)
}

func products(f *Facts, total cents) []financedomain.BreakdownRow {
	name := func(s string) string {
		if s = strings.TrimSpace(s); s == "" {
			return "未命名商品"
		}
		return s
	}
	g := groups{}
	for _, o := range f.Orders {
		x := g.order(name(o.Subject), o, o.paid())
		x.label, x.purpose = x.key, financedomain.PurposeLabel(purposeOf(o.Purpose))
	}
	for _, r := range f.Refunds {
		x := g.at(name(r.Subject))
		x.label, x.purpose = x.key, financedomain.PurposeLabel(purposeOf(r.Purpose))
		x.refunds += r.Amount
	}
	rows := g.rows(total)
	return rows[:min(len(rows), topProducts)]
}

func promotions(f *Facts) []financedomain.PromotionRow {
	type key struct{ kind, name string }
	m := map[key]*financedomain.PromotionRow{}
	add := func(kind, name string, off cents, o Order) {
		if off <= 0 {
			return
		}
		if name == "" {
			name = "未命名"
		}
		k := key{kind, name}
		if m[k] == nil {
			m[k] = &financedomain.PromotionRow{Kind: kind, Name: name}
		}
		m[k].Orders++
		m[k].Discount += off
		m[k].Amount += o.Amount
	}
	for _, o := range f.Orders {
		add("promotion", o.PromotionName, o.PromotionCents, o)
		add("coupon", o.CouponName, o.CouponCents, o)
	}
	out := make([]financedomain.PromotionRow, 0, len(m))
	for _, r := range m {
		r.Leverage = financedomain.Share(r.Amount, r.Discount)
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b financedomain.PromotionRow) int {
		return cmp.Or(cmp.Compare(b.Discount, a.Discount), cmp.Compare(a.Kind+a.Name, b.Kind+b.Name))
	})
	return out
}

func customers(w *reportengine.Window, f *Facts, now time.Time, total cents) financedomain.Customers {
	m := map[int64]*financedomain.TopPayer{}
	for _, o := range f.Orders {
		if o.UserID <= 0 {
			continue
		}
		p := m[o.UserID]
		if p == nil {
			p = &financedomain.TopPayer{UserID: o.UserID, New: !f.Returning[o.UserID]}
			m[o.UserID] = p
		}
		p.Orders++
		p.Amount += o.paid()
		if o.PaidAt.After(p.LastPaidAt) {
			p.LastPaidAt = o.PaidAt
		}
	}
	for _, r := range f.Refunds {
		if p := m[r.UserID]; p != nil {
			p.Refunds += r.Amount
		}
	}
	all := make([]financedomain.TopPayer, 0, len(m))
	var paid cents
	c := financedomain.Customers{Concentration: []financedomain.ConcentrationPoint{}, Segments: []financedomain.SegmentRow{}}
	for _, p := range m {
		p.Share = financedomain.Share(p.Amount, total)
		paid += p.Amount
		if p.New {
			c.NewPayers++
			c.NewAmount += p.Amount
		} else {
			c.ReturningPayers++
			c.ReturningAmount += p.Amount
		}
		all = append(all, *p)
	}
	slices.SortFunc(all, func(a, b financedomain.TopPayer) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.UserID, b.UserID))
	})
	c.Top = all[:min(len(all), topPayers)]
	if paid > 0 {
		for _, share := range []float64{0.01, 0.05, 0.1, 0.2, 0.5, 1} {
			n := int(math.Ceil(share * float64(len(all))))
			var part cents
			for _, p := range all[:n] {
				part += p.Amount
			}
			c.Concentration = append(c.Concentration, financedomain.ConcentrationPoint{
				TopShare: share, Users: int64(n), Share: reportengine.Round(float64(part)/float64(paid), 8)})
		}
	}
	end := w.End()
	if now.Before(end) {
		end = now
	}
	c.Segments = segments(all, end, time.Duration(w.Days)*24*time.Hour, total)
	return c
}

// segments RFM 分层：看最近一次付款离区间末尾多近、付了几次。门槛跟着区间长度走
func segments(all []financedomain.TopPayer, end time.Time, span time.Duration, total cents) []financedomain.SegmentRow {
	rows := []financedomain.SegmentRow{
		{Key: "champion", Label: "高频活跃"}, {Key: "loyal", Label: "近期复购"}, {Key: "new", Label: "近期新客"},
		{Key: "at_risk", Label: "复购转冷"}, {Key: "one_time", Label: "单次付费"},
	}
	for _, p := range all {
		age, i := end.Sub(p.LastPaidAt), 4
		switch {
		case p.Orders >= 3 && age <= span/3:
			i = 0
		case p.Orders >= 2 && age <= span/2:
			i = 1
		case p.Orders >= 2:
			i = 3
		case p.New && age <= span/2:
			i = 2
		}
		rows[i].Users++
		rows[i].Orders += p.Orders
		rows[i].Amount += p.Amount
	}
	for i := range rows {
		rows[i].Share = financedomain.Share(rows[i].Amount, total)
	}
	return rows
}
