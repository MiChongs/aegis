package financebook

import financedomain "aegis/internal/domain/finance"

func rows[T any](list []T, cells func(T) []any) func(func([]any) error) error {
	return func(yield func([]any) error) error {
		for _, x := range list {
			if err := yield(cells(x)); err != nil {
				return err
			}
		}
		return nil
	}
}

// ReportDatasets 报表的各张表，写 CSV 用
func ReportDatasets(r *financedomain.Report) []Dataset {
	var out []Dataset
	for _, st := range r.Statements {
		out = append(out, Dataset{Title: st.Title + "（" + r.Currency + "）",
			Columns: []Column{{Title: "项目"}, {Title: "本期"}, {Title: "对比期"}, {Title: "变化"}, {Title: "占比"}},
			Each: rows(st.Lines, func(l financedomain.StatementLine) []any {
				return []any{l.Label, l.Current, l.Previous, l.Change, l.Share}
			})})
	}
	return append(out,
		Dataset{Title: "趋势",
			Columns: []Column{{Title: "日期"}, {Title: "订单"}, {Title: "付费用户"}, {Title: "收款"}, {Title: "退款"}, {Title: "手续费"}, {Title: "税费"}, {Title: "净收入"}, {Title: "累计净收入"}, {Title: "优惠"}, {Title: "对比期净收入"}},
			Each: rows(r.Periods, func(x financedomain.PeriodRow) []any {
				return []any{x.Bucket, x.Orders, x.Payers, x.Collected, x.Refunds, x.Fees, x.Tax, x.Net, x.Cumulative, x.Discount, x.PreviousNet}
			})},
		Dataset{Title: "支付渠道",
			Columns: []Column{{Title: "渠道"}, {Title: "订单"}, {Title: "付费用户"}, {Title: "收款"}, {Title: "退款"}, {Title: "手续费"}, {Title: "净额"}, {Title: "占比"}, {Title: "退款率"}, {Title: "下单数"}, {Title: "支付成功率"}},
			Each: rows(r.Channels, func(x financedomain.ChannelRow) []any {
				return []any{x.Name, x.Orders, x.Payers, x.Collected, x.Refunds, x.Fees, x.Net, x.Share, x.RefundRate, x.Created, x.SuccessRate}
			})},
		Dataset{Title: "商品",
			Columns: []Column{{Title: "名称"}, {Title: "用途"}, {Title: "订单"}, {Title: "付费用户"}, {Title: "收款"}, {Title: "退款"}, {Title: "净额"}, {Title: "占比"}, {Title: "退款率"}},
			Each: rows(r.Products, func(x financedomain.BreakdownRow) []any {
				return []any{x.Label, x.Purpose, x.Orders, x.Payers, x.Amount, x.Refunds, x.Net, x.Share, x.RefundRate}
			})},
		Dataset{Title: "用户余额变动（" + r.Wallet.Currency + "）",
			Columns: []Column{{Title: "项目"}, {Title: "笔数"}, {Title: "本金"}, {Title: "赠送"}, {Title: "合计"}},
			Each: rows(append(append([]financedomain.WalletRow{r.Wallet.Opening}, r.Wallet.Rows...), r.Wallet.Closing), func(x financedomain.WalletRow) []any {
				return []any{x.Label, x.Count, x.Cash, x.Bonus, x.Total}
			})},
	)
}
