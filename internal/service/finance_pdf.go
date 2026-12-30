package service

import (
	"fmt"
	"strings"
	"time"

	financedomain "aegis/internal/domain/finance"
	"aegis/internal/service/financebook"
	"aegis/pkg/receipt"
)

// financePDF 财务报表 → PDF 的版面内容
func financePDF(meta financebook.Meta, r *financedomain.Report, check *financedomain.Reconciliation) receipt.Report {
	compare := "环比"
	if r.Compare == financedomain.CompareYear {
		compare = "同比"
	}
	doc := receipt.Report{
		Title: "财务报表", Brand: meta.Brand, IssuedAt: meta.GeneratedAt, Notes: financebook.Notes(r),
		Footer: fmt.Sprintf("%s · %s 至 %s · %s", meta.App, r.Window.From, r.Window.To, r.Currency),
		Subtitle: []string{
			fmt.Sprintf("%s    %s 至 %s    %s", meta.App, r.Window.From, r.Window.To, r.Currency),
			fmt.Sprintf("%s区间 %s 至 %s    生成于 %s（%s）", compare, r.Window.PreviousFrom, r.Window.PreviousTo, meta.GeneratedAt.In(meta.Loc).Format(time.DateTime), r.Window.TimeZone),
		},
	}
	figure := func(label, value string, change *float64, goodUp int) {
		f := receipt.Figure{Label: label, Value: value, Change: compare + " –"}
		if change != nil {
			f.Change = compare + " " + signedPercent(*change)
			switch {
			case *change > 0:
				f.Trend = goodUp
			case *change < 0:
				f.Trend = -goodUp
			}
		}
		doc.Figures = append(doc.Figures, f)
	}
	money := func(label, key string, goodUp int) {
		m := r.Money[key]
		figure(label, groupMoney(m.Value), m.Change, goodUp)
	}
	number := func(label, key string, goodUp int, percent bool) {
		k := r.Numbers[key]
		v := fmt.Sprintf("%.0f", k.Value)
		if percent {
			v = percentText(&k.Value)
		}
		figure(label, v, k.Change, goodUp)
	}
	money("净收入", "net", 1)
	money("收款合计", "collected", 1)
	money("退款", "refunds", -1)
	money("渠道手续费", "fees", 0)
	number("已付款订单", "orders", 1, false)
	number("付费用户", "payers", 1, false)
	money("客单价", "avgOrder", 1)
	number("退款率", "refundRate", -1, true)

	chart := &receipt.Chart{BarName: "收款", LineName: "净收入"}
	for _, x := range r.Periods {
		label := x.Bucket
		if r.Window.Granularity != "month" && len(label) == 10 {
			label = label[5:]
		}
		chart.Labels = append(chart.Labels, label)
		chart.Bars = append(chart.Bars, x.Collected.Float())
		chart.Line = append(chart.Line, x.Net.Float())
	}
	doc.Blocks = append(doc.Blocks, receipt.Block{Title: "收款与净收入", Chart: chart})

	for _, st := range r.Statements {
		t := &receipt.Table{Head: []string{"项目", "本期", "对比期", compare, "占比"}, Widths: []float64{34, 20, 20, 13, 13}}
		for _, l := range st.Lines {
			change := "–"
			if l.Change != nil {
				change = signedPercent(*l.Change)
			}
			t.Rows = append(t.Rows, receipt.Row{Cells: []string{l.Label, groupMoney(l.Current), groupMoney(l.Previous), change, percentText(l.Share)},
				Strong: l.Kind == financedomain.LineSubtotal, Total: l.Kind == financedomain.LineTotal})
		}
		doc.Blocks = append(doc.Blocks, receipt.Block{Title: st.Title, Table: t})
	}

	bar := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	if len(r.Channels) > 0 {
		t := &receipt.Table{Head: []string{"渠道", "订单", "收款", "退款", "手续费", "净额", "占比", "成功率"}, Widths: []float64{22, 9, 16, 13, 13, 16, 10, 10}}
		for _, x := range r.Channels {
			t.Rows = append(t.Rows, receipt.Row{Bar: bar(x.Share), Cells: []string{x.Name, fmt.Sprint(x.Orders), groupMoney(x.Collected), groupMoney(x.Refunds),
				groupMoney(x.Fees), groupMoney(x.Net), percentText(x.Share), percentText(x.SuccessRate)}})
		}
		doc.Blocks = append(doc.Blocks, receipt.Block{Title: "支付渠道", Table: t})
	}
	if len(r.Products) > 0 {
		t := &receipt.Table{Head: []string{"商品", "用途", "订单", "收款", "退款", "占比"}, Widths: []float64{36, 12, 10, 17, 15, 10}, Left: []int{1}}
		for _, x := range r.Products[:min(len(r.Products), 15)] {
			t.Rows = append(t.Rows, receipt.Row{Bar: bar(x.Share), Cells: []string{x.Label, x.Purpose, fmt.Sprint(x.Orders), groupMoney(x.Amount), groupMoney(x.Refunds), percentText(x.Share)}})
		}
		doc.Blocks = append(doc.Blocks, receipt.Block{Title: "商品排行", Table: t})
	}
	w := &receipt.Table{Head: []string{"项目", "笔数", "本金", "赠送", "合计"}, Widths: []float64{30, 13, 19, 19, 19}}
	walletRow := func(x financedomain.WalletRow, strong, total bool) {
		count := ""
		if !strong && !total {
			count = fmt.Sprint(x.Count)
		}
		w.Rows = append(w.Rows, receipt.Row{Strong: strong, Total: total, Cells: []string{x.Label, count, groupMoney(x.Cash), groupMoney(x.Bonus), groupMoney(x.Total)}})
	}
	walletRow(r.Wallet.Opening, true, false)
	for _, x := range r.Wallet.Rows {
		walletRow(x, false, false)
	}
	walletRow(r.Wallet.Closing, false, true)
	doc.Blocks = append(doc.Blocks, receipt.Block{Title: "用户余额变动（" + r.Wallet.Currency + "）", Table: w})

	if check != nil {
		t := &receipt.Table{Head: []string{"检查项", "数量", "涉及金额", "结果"}, Widths: []float64{45, 15, 22, 18}}
		for _, x := range check.Checks {
			result := "正常"
			if x.Count > 0 {
				result = "需处理"
			}
			t.Rows = append(t.Rows, receipt.Row{Cells: []string{x.Label, fmt.Sprint(x.Count), groupMoney(x.Amount), result}})
		}
		doc.Blocks = append(doc.Blocks, receipt.Block{Title: "对账检查", Table: t})
	}
	return doc
}

// groupMoney 带千分位的金额
func groupMoney(c financedomain.Cents) string {
	s := c.String()
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return sign + whole + "." + frac
}

func percentText(v *float64) string {
	if v == nil {
		return "–"
	}
	return fmt.Sprintf("%.1f%%", *v*100)
}

func signedPercent(v float64) string { return fmt.Sprintf("%+.1f%%", v*100) }
