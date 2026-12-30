package financebook

import (
	"fmt"
	"io"
	"strings"
	"time"

	financedomain "aegis/internal/domain/finance"
	reportdomain "aegis/internal/domain/report"

	"github.com/xuri/excelize/v2"
)

// Meta 抬头信息
type Meta struct {
	App         string
	Brand       string
	Currency    string
	GeneratedAt time.Time
	Loc         *time.Location
}

type book struct {
	f        *excelize.File
	style    *styler
	meta     Meta
	subtitle string
	sheets   int
	tables   int
	err      error
}

func (b *book) check(err error) {
	if err != nil && b.err == nil {
		b.err = err
	}
}

func newBook(meta Meta, subtitle, title string) *book {
	if meta.Loc == nil {
		meta.Loc = time.UTC
	}
	f := excelize.NewFile()
	b := &book{f: f, meta: meta, subtitle: subtitle, style: &styler{f: f, ids: map[spec]int{}}}
	b.check(f.SetDefaultFont(fontName))
	b.check(f.SetDocProps(&excelize.DocProperties{Title: title, Creator: meta.Brand, Subject: meta.App,
		Created: meta.GeneratedAt.UTC().Format(time.RFC3339), Modified: meta.GeneratedAt.UTC().Format(time.RFC3339)}))
	recalc := true
	b.check(f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &recalc}))
	return b
}

func (b *book) write(w io.Writer) error {
	defer b.f.Close()
	b.check(b.style.fail)
	if b.err != nil {
		return b.err
	}
	b.f.SetActiveSheet(0)
	return b.f.Write(w)
}

// Report 一份完整的财务工作簿
type Report struct {
	Meta           Meta
	Report         *financedomain.Report
	Reconciliation *financedomain.Reconciliation
	Details        []Dataset
}

// Write 写出工作簿
func Write(w io.Writer, in Report) error {
	r := in.Report
	compare := "环比"
	if r.Compare == financedomain.CompareYear {
		compare = "同比"
	}
	sub := fmt.Sprintf("%s    %s 至 %s    %s %s 至 %s    %s    %s", in.Meta.App, r.Window.From, r.Window.To,
		compare, r.Window.PreviousFrom, r.Window.PreviousTo, r.Currency, r.Window.TimeZone)
	b := newBook(in.Meta, sub, "财务报表")
	// 概览引用后面的表，先占住第一个位置，最后再写
	overview := b.page("概览", "财务报表", 20, 16, 16, 16, 16, 16, 16, 16)
	cash := b.statements(r, compare)
	trend := b.trend(r)
	channel := b.channels(r)
	b.products(r)
	b.customers(r)
	b.rhythm(r)
	b.wallet(r)
	if r.Forecast != nil {
		b.forecast(r)
	}
	if in.Reconciliation != nil {
		b.reconcile(in.Reconciliation)
	}
	overview.overview(r, compare, cash, trend, channel)
	for _, d := range in.Details {
		b.dataset(d)
	}
	return b.write(w)
}

// WriteDatasets 只有明细的工作簿
func WriteDatasets(w io.Writer, meta Meta, subtitle string, sets ...Dataset) error {
	b := newBook(meta, subtitle, "交易明细")
	for _, d := range sets {
		b.dataset(d)
	}
	return b.write(w)
}

// ── 报表 ──

const statementSheet = "收支表"

// statements 两张报表。返回收支表每一行所在的行号
func (b *book) statements(r *financedomain.Report, compare string) map[string]int {
	p := b.page(statementSheet, "收支表", 30, 18, 18, 14, 14)
	b.print(statementSheet, "portrait", 1)
	rows := map[string]int{}
	row := 4
	for _, st := range r.Statements {
		p.heading(row, st.Title)
		p.head(row+1, []string{"项目", "本期", "对比期", compare, "占比"})
		row += 2
		first := row
		at := map[string]int{}
		for i, l := range st.Lines {
			at[l.Key] = row + i
		}
		base := at[st.Base]
		var subtotals []int
		blockStart := first
		for _, l := range st.Lines {
			p.height(row, 21)
			label, num, pct, chg := textCell, body(fmtMoney), body(fmtPct), body(fmtChange)
			label.indent = 2
			if l.Kind != financedomain.LineItem {
				label, num, pct, chg = totalText, total(fmtMoney), total(fmtPct), total(fmtChange)
			}
			if l.Kind == financedomain.LineTotal {
				label.fill, num.fill, pct.fill, chg.fill = cTint, cTint, cTint, cTint
				label.heavier, num.heavier, pct.heavier, chg.heavier = true, true, true, true
			}
			p.put(1, row, l.Label, label)
			for c, v := range map[int]financedomain.Cents{2: l.Current, 3: l.Previous} {
				if l.Kind == financedomain.LineItem {
					p.put(c, row, v.Float(), num)
					continue
				}
				// 小计 = 上一个小计 + 其后各行
				col := colName(c)
				expr := fmt.Sprintf("SUM(%s%d:%s%d)", col, blockStart, col, row-1)
				if len(subtotals) > 0 {
					expr = fmt.Sprintf("%s%d+%s", col, subtotals[len(subtotals)-1], expr)
				}
				p.formula(c, row, expr, v.Float(), num)
			}
			// 扣减项是负数，按规模的增减算：退款从 -20 到 -40 是 +100%
			rate := `IF(C%d=0,"",(B%d-C%d)/ABS(C%d))`
			if l.Kind == financedomain.LineItem {
				rate = `IF(C%d=0,"",(B%d-C%d)/C%d)`
			}
			p.formula(4, row, fmt.Sprintf(rate, row, row, row, row), optional(l.Change), chg)
			p.formula(5, row, fmt.Sprintf(`IF($B$%d=0,"",B%d/$B$%d)`, base, row, base), optional(l.Share), pct)
			if l.Kind != financedomain.LineItem {
				subtotals = append(subtotals, row)
				blockStart = row + 1
			}
			if st.Key == "cash" {
				rows[l.Key] = row
			}
			row++
		}
		row += 2
	}
	return rows
}

const trendSheet = "趋势"

type span struct{ from, to int }

func (b *book) trend(r *financedomain.Report) span {
	p := b.page(trendSheet, "收支趋势", 14, 10, 10, 15, 15, 15, 15, 15, 15, 15, 15)
	p.head(4, []string{"日期", "订单", "付费用户", "收款", "退款", "手续费", "税费", "净收入", "累计净收入", "优惠", "对比期净收入"})
	first := 5
	for i, x := range r.Periods {
		row := first + i
		p.put(1, row, x.Bucket, textCell)
		p.put(2, row, x.Orders, body(fmtInt))
		p.put(3, row, x.Payers, body(fmtInt))
		p.put(4, row, x.Collected.Float(), body(fmtMoney))
		p.put(5, row, x.Refunds.Float(), body(fmtMoney))
		p.put(6, row, x.Fees.Float(), body(fmtMoney))
		p.put(7, row, x.Tax.Float(), body(fmtMoney))
		p.formula(8, row, fmt.Sprintf("D%d-E%d-F%d-G%d", row, row, row, row), x.Net.Float(), body(fmtMoney))
		p.formula(9, row, fmt.Sprintf("SUM($H$%d:H%d)", first, row), x.Cumulative.Float(), body(fmtMoney))
		p.put(10, row, x.Discount.Float(), body(fmtMoney))
		p.put(11, row, x.PreviousNet.Float(), body(fmtMoney))
	}
	last := first + len(r.Periods) - 1
	sum := func(pick func(financedomain.PeriodRow) financedomain.Cents) (t financedomain.Cents) {
		for _, x := range r.Periods {
			t += pick(x)
		}
		return
	}
	var orders int64
	for _, x := range r.Periods {
		orders += x.Orders
	}
	end := last + 1
	p.put(1, end, "合计", totalText)
	p.formula(2, end, fmt.Sprintf("SUM(B%d:B%d)", first, last), orders, total(fmtInt))
	p.put(3, end, nil, total(fmtInt)) // 各日付费用户有重复，不能相加
	for col, pick := range map[int]func(financedomain.PeriodRow) financedomain.Cents{
		4:  func(x financedomain.PeriodRow) financedomain.Cents { return x.Collected },
		5:  func(x financedomain.PeriodRow) financedomain.Cents { return x.Refunds },
		6:  func(x financedomain.PeriodRow) financedomain.Cents { return x.Fees },
		7:  func(x financedomain.PeriodRow) financedomain.Cents { return x.Tax },
		8:  func(x financedomain.PeriodRow) financedomain.Cents { return x.Net },
		10: func(x financedomain.PeriodRow) financedomain.Cents { return x.Discount },
		11: func(x financedomain.PeriodRow) financedomain.Cents { return x.PreviousNet },
	} {
		c := colName(col)
		p.formula(col, end, fmt.Sprintf("SUM(%s%d:%s%d)", c, first, c, last), sum(pick).Float(), total(fmtMoney))
	}
	p.put(9, end, nil, total(fmtMoney))
	p.check(p.f.SetConditionalFormat(p.name, fmt.Sprintf("D%d:D%d", first, last), []excelize.ConditionalFormatOptions{
		{Type: "data_bar", Criteria: "=", MinType: "num", MinValue: "0", MaxType: "max", BarColor: "#99F6E4", BarSolid: true}}))
	cats := ref(p.name, 1, first, last)
	p.chart("M4", 860, 320, "收款与退款", excelize.Col, "#,##0", []series{
		{headRef(p.name, 4, first), cats, ref(p.name, 4, first, last), cAccent}, {headRef(p.name, 5, first), cats, ref(p.name, 5, first, last), cOut}})
	p.chart("M21", 860, 320, "净收入与对比期", excelize.Line, "#,##0", []series{
		{headRef(p.name, 8, first), cats, ref(p.name, 8, first, last), cAccent}, {headRef(p.name, 11, first), cats, ref(p.name, 11, first, last), cGray}})
	p.chart("M38", 860, 320, "累计净收入", excelize.Area, "#,##0", []series{{headRef(p.name, 9, first), cats, ref(p.name, 9, first, last), cAccent}})
	return span{first, last}
}

const channelSheet = "渠道"

func (b *book) channels(r *financedomain.Report) span {
	p := b.page(channelSheet, "支付渠道", 22, 10, 10, 15, 15, 14, 15, 11, 11, 11, 13, 11, 13)
	p.head(4, []string{"渠道", "订单", "付费用户", "收款", "退款", "手续费", "净额", "占比", "退款率", "费率", "下单数", "支付成功率", "付款耗时(秒)"})
	first, last := 5, 4+len(r.Channels)
	var t financedomain.ChannelRow
	for i, x := range r.Channels {
		row := first + i
		p.put(1, row, x.Name, textCell)
		p.put(2, row, x.Orders, body(fmtInt))
		p.put(3, row, x.Payers, body(fmtInt))
		p.put(4, row, x.Collected.Float(), body(fmtMoney))
		p.put(5, row, x.Refunds.Float(), body(fmtMoney))
		p.put(6, row, x.Fees.Float(), body(fmtMoney))
		p.formula(7, row, fmt.Sprintf("D%d-E%d-F%d", row, row, row), x.Net.Float(), body(fmtMoney))
		p.formula(8, row, fmt.Sprintf(`IF($D$%d=0,"",D%d/$D$%d)`, last+1, row, last+1), optional(x.Share), body(fmtPct))
		p.formula(9, row, fmt.Sprintf(`IF(D%d=0,"",E%d/D%d)`, row, row, row), optional(x.RefundRate), body(fmtPct))
		p.formula(10, row, fmt.Sprintf(`IF(D%d=0,"",F%d/D%d)`, row, row, row), optional(x.FeeRate), body("0.00%"))
		p.put(11, row, x.Created, body(fmtInt))
		p.put(12, row, optional(x.SuccessRate), body(fmtPct))
		p.put(13, row, x.PaySeconds, body(fmtInt))
		t.Orders += x.Orders
		t.Created += x.Created
		t.Collected += x.Collected
		t.Refunds += x.Refunds
		t.Fees += x.Fees
		t.Net += x.Net
	}
	if len(r.Channels) == 0 {
		return span{}
	}
	end := last + 1
	p.put(1, end, "合计", totalText)
	for col := 2; col <= 13; col++ {
		p.put(col, end, nil, total(fmtInt))
	}
	for col, v := range map[int]any{2: t.Orders, 4: t.Collected, 5: t.Refunds, 6: t.Fees, 7: t.Net, 11: t.Created} {
		f := fmtInt
		if c, ok := v.(financedomain.Cents); ok {
			v, f = c.Float(), fmtMoney
		}
		c := colName(col)
		p.formula(col, end, fmt.Sprintf("SUM(%s%d:%s%d)", c, first, c, last), v, total(f))
	}
	at := end + 2
	cats := ref(p.name, 1, first, last)
	p.chart(cell(1, at), 520, 320, "收款占比", excelize.Doughnut, "#,##0", []series{{headRef(p.name, 4, first), cats, ref(p.name, 4, first, last), ""}})
	p.chart(cell(6, at), 720, 320, "退款与手续费", excelize.Bar, "#,##0", []series{
		{headRef(p.name, 5, first), cats, ref(p.name, 5, first, last), cOut}, {headRef(p.name, 6, first), cats, ref(p.name, 6, first, last), "D4A72C"}})
	return span{first, last}
}

func (b *book) products(r *financedomain.Report) {
	p := b.page("商品与优惠", "商品与优惠", 34, 14, 10, 10, 15, 15, 15, 11, 11)
	row := 4
	table := func(title string, rows []financedomain.BreakdownRow) span {
		p.heading(row, title)
		p.head(row+1, []string{"名称", "用途", "订单", "付费用户", "收款", "退款", "净额", "占比", "退款率"}, 1)
		row += 2
		first := row
		for _, x := range rows {
			p.put(1, row, x.Label, textCell)
			p.put(2, row, x.Purpose, textCell)
			p.put(3, row, x.Orders, body(fmtInt))
			p.put(4, row, x.Payers, body(fmtInt))
			p.put(5, row, x.Amount.Float(), body(fmtMoney))
			p.put(6, row, x.Refunds.Float(), body(fmtMoney))
			p.formula(7, row, fmt.Sprintf("E%d-F%d", row, row), x.Net.Float(), body(fmtMoney))
			p.put(8, row, optional(x.Share), body(fmtPct))
			p.formula(9, row, fmt.Sprintf(`IF(E%d=0,"",F%d/E%d)`, row, row, row), optional(x.RefundRate), body(fmtPct))
			row++
		}
		s := span{first, row - 1}
		if len(rows) > 0 {
			p.check(p.f.SetConditionalFormat(p.name, fmt.Sprintf("E%d:E%d", s.from, s.to), []excelize.ConditionalFormatOptions{
				{Type: "data_bar", Criteria: "=", MinType: "num", MinValue: "0", MaxType: "max", BarColor: "#99F6E4", BarSolid: true}}))
		}
		row++
		return s
	}
	purpose := table("按用途", r.Purposes)
	product := table("商品排行", r.Products)
	p.heading(row, "优惠效果")
	p.head(row+1, []string{"名称", "类型", "订单", "让利", "带来收款", "每元让利收款"}, 1)
	row += 2
	for _, x := range r.Promotions {
		kind := "活动"
		if x.Kind == "coupon" {
			kind = "优惠券"
		}
		p.put(1, row, x.Name, textCell)
		p.put(2, row, kind, textCell)
		p.put(3, row, x.Orders, body(fmtInt))
		p.put(4, row, x.Discount.Float(), body(fmtMoney))
		p.put(5, row, x.Amount.Float(), body(fmtMoney))
		p.formula(6, row, fmt.Sprintf(`IF(D%d=0,"",E%d/D%d)`, row, row, row), optional(x.Leverage), body("0.00"))
		row++
	}
	if len(r.Purposes) > 0 {
		p.chart("K4", 480, 300, "用途占比", excelize.Doughnut, "#,##0", []series{{headRef(p.name, 5, purpose.from), ref(p.name, 1, purpose.from, purpose.to), ref(p.name, 5, purpose.from, purpose.to), ""}})
	}
	if len(r.Products) > 0 {
		to := min(product.to, product.from+9)
		p.chart("K20", 640, 380, "商品收款前 10", excelize.Bar, "#,##0", []series{{headRef(p.name, 5, product.from), ref(p.name, 1, product.from, to), ref(p.name, 5, product.from, to), cAccent}})
	}
}

func (b *book) customers(r *financedomain.Report) {
	p := b.page("付费用户", "付费用户", 24, 16, 12, 15, 15, 12, 20, 10)
	c := r.Customers
	p.heading(4, "新老用户")
	p.head(5, []string{"类型", "付费用户", "收款", "人均"})
	for i, x := range []struct {
		label string
		n     int64
		v     financedomain.Cents
	}{{"首次付费", c.NewPayers, c.NewAmount}, {"再次付费", c.ReturningPayers, c.ReturningAmount}} {
		row := 6 + i
		avg := 0.0
		if x.n > 0 {
			avg = x.v.Float() / float64(x.n)
		}
		p.put(1, row, x.label, textCell)
		p.put(2, row, x.n, body(fmtInt))
		p.put(3, row, x.v.Float(), body(fmtMoney))
		p.formula(4, row, fmt.Sprintf("IF(B%d=0,0,C%d/B%d)", row, row, row), avg, body(fmtMoney))
	}
	p.heading(9, "用户分层")
	p.head(10, []string{"分层", "付费用户", "订单", "收款", "占比"})
	row := 11
	for _, s := range c.Segments {
		p.put(1, row, s.Label, textCell)
		p.put(2, row, s.Users, body(fmtInt))
		p.put(3, row, s.Orders, body(fmtInt))
		p.put(4, row, s.Amount.Float(), body(fmtMoney))
		p.put(5, row, optional(s.Share), body(fmtPct))
		row++
	}
	segEnd := row - 1
	row++
	p.heading(row, "收款集中度")
	p.head(row+1, []string{"付费最多的", "用户数", "贡献收款"})
	row += 2
	for _, x := range c.Concentration {
		sp := textCell
		sp.numFmt = `"前 "0%`
		p.put(1, row, x.TopShare, sp)
		p.put(2, row, x.Users, body(fmtInt))
		p.put(3, row, x.Share, body(fmtPct))
		row++
	}
	row++
	p.heading(row, "付费排行")
	p.head(row+1, []string{"账号", "昵称", "订单", "付款", "退款", "占比", "最近付款", "首次付费"}, 1, 6)
	row += 2
	for _, x := range c.Top {
		p.put(1, row, x.Account, textCell)
		p.put(2, row, x.Nickname, textCell)
		p.put(3, row, x.Orders, body(fmtInt))
		p.put(4, row, x.Amount.Float(), body(fmtMoney))
		p.put(5, row, x.Refunds.Float(), body(fmtMoney))
		p.put(6, row, optional(x.Share), body(fmtPct))
		sp := textCell
		sp.numFmt = fmtTime
		p.put(7, row, wallClock(x.LastPaidAt, b.meta.Loc), sp)
		mark := ""
		if x.New {
			mark = "是"
		}
		p.put(8, row, mark, body(""))
		row++
	}
	if segEnd >= 11 {
		p.chart("J4", 480, 300, "分层收款", excelize.Doughnut, "#,##0", []series{{headRef(p.name, 4, 11), ref(p.name, 1, 11, segEnd), ref(p.name, 4, 11, segEnd), ""}})
	}
}

var weekdays = []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}

func (b *book) rhythm(r *financedomain.Report) {
	widths := make([]float64, 26)
	widths[0] = 16
	for i := 1; i < len(widths); i++ {
		widths[i] = 6.5
	}
	p := b.page("付款时段", "付款时段与金额分布", widths...)
	p.heading(4, "各时段付款笔数")
	head := []string{"星期"}
	for h := range 24 {
		head = append(head, fmt.Sprintf("%02d", h))
	}
	p.head(5, append(head, "合计"))
	for d, cells := range r.Heatmap.Cells {
		row := 6 + d
		p.put(1, row, weekdays[d], textCell)
		var sum int64
		for h, n := range cells {
			sum += n
			p.put(h+2, row, n, spec{numFmt: `0;-0;""`, align: "center"})
		}
		p.formula(26, row, fmt.Sprintf("SUM(B%d:Y%d)", row, row), sum, body(fmtInt))
	}
	p.check(p.f.SetConditionalFormat(p.name, "B6:Y12", []excelize.ConditionalFormatOptions{
		{Type: "2_color_scale", Criteria: "=", MinType: "num", MinValue: "0", MaxType: "max", MinColor: "#FFFFFF", MaxColor: "#0F766E"}}))
	p.heading(15, "单笔金额分布")
	p.head(16, []string{"金额区间", "订单"})
	row := 17
	for _, x := range r.Histogram {
		p.put(1, row, x.Label, textCell)
		p.put(2, row, x.Count, body(fmtInt))
		row++
	}
	last := row - 1
	row++
	p.heading(row, "单笔金额")
	row++
	for _, x := range []struct {
		label string
		v     float64
	}{{"平均", r.Amounts.Mean}, {"中位数", r.Amounts.P50}, {"四分之三分位", r.Amounts.P75}, {"九成分位", r.Amounts.P90}, {"最大", r.Amounts.Max}} {
		p.put(1, row, x.label, textCell)
		p.check(p.f.MergeCell(p.name, cell(2, row), cell(4, row)))
		p.put(2, row, x.v, body(fmtMoney))
		row++
	}
	if len(r.Histogram) > 0 {
		p.chart("F15", 760, 300, "单笔金额分布", excelize.Col, "#,##0", []series{{headRef(p.name, 2, 17), ref(p.name, 1, 17, last), ref(p.name, 2, 17, last), cAccent}})
	}
}

func (b *book) wallet(r *financedomain.Report) {
	w := r.Wallet
	p := b.page("用户余额", "用户余额变动（"+w.Currency+"）", 24, 12, 17, 17, 17, 4, 14, 17)
	p.head(4, []string{"项目", "笔数", "本金", "赠送", "合计"})
	line := func(row int, x financedomain.WalletRow, label, num spec) {
		p.put(1, row, x.Label, label)
		n := num
		n.numFmt = fmtInt
		p.put(2, row, x.Count, n)
		p.put(3, row, x.Cash.Float(), num)
		p.put(4, row, x.Bonus.Float(), num)
		p.formula(5, row, fmt.Sprintf("C%d+D%d", row, row), x.Total.Float(), num)
	}
	line(5, w.Opening, totalText, total(fmtMoney))
	row := 6
	for _, x := range w.Rows {
		line(row, x, textCell, body(fmtMoney))
		row++
	}
	line(row, w.Closing, totalText, total(fmtMoney))
	// 期末 = 期初 + 各类变动，公式直接把这条恒等式写出来
	p.formula(3, row, fmt.Sprintf("SUM(C5:C%d)", row-1), w.Closing.Cash.Float(), total(fmtMoney))
	p.formula(4, row, fmt.Sprintf("SUM(D5:D%d)", row-1), w.Closing.Bonus.Float(), total(fmtMoney))

	p.put(7, 4, "日期", spec{size: 9, bold: true, color: cMuted, fill: cSoft, bottom: cLine, indent: 1, align: "left"})
	p.put(8, 4, "期末余额", spec{size: 9, bold: true, color: cMuted, fill: cSoft, bottom: cLine, align: "right"})
	for i, v := range w.Trend {
		p.put(7, 5+i, r.Window.Buckets[i], textCell)
		p.put(8, 5+i, v.Float(), body(fmtMoney))
	}
	if n := len(w.Trend); n > 0 {
		p.chart("J4", 760, 320, "用户余额", excelize.Area, "#,##0", []series{{headRef(p.name, 8, 5), ref(p.name, 7, 5, 4+n), ref(p.name, 8, 5, 4+n), "2563EB"}})
	}
}

func (b *book) forecast(r *financedomain.Report) {
	f := r.Forecast
	p := b.page("收入预测", "净收入预测", 16, 18, 18, 18)
	p.head(4, []string{"日期", "预测", "下限（80%）", "上限（80%）"})
	for i, x := range f.Points {
		row := 5 + i
		p.put(1, row, x.Date, textCell)
		p.put(2, row, x.Value.Float(), body(fmtMoney))
		p.put(3, row, x.Low.Float(), body(fmtMoney))
		p.put(4, row, x.High.Float(), body(fmtMoney))
	}
	last := 4 + len(f.Points)
	p.put(1, last+1, "合计", totalText)
	p.formula(2, last+1, fmt.Sprintf("SUM(B5:B%d)", last), f.Total.Float(), total(fmtMoney))
	// 各天的误差会互相抵消，合计的区间比逐天相加窄，所以是值不是公式
	p.put(3, last+1, f.Low.Float(), total(fmtMoney))
	p.put(4, last+1, f.High.Float(), total(fmtMoney))
	if f.Error != nil {
		p.put(1, last+3, "近 7 天回测误差", textCell)
		p.put(2, last+3, *f.Error, body(fmtPct))
	}
	cats := ref(p.name, 1, 5, last)
	p.chart("F4", 820, 360, "净收入预测", excelize.Line, "#,##0", []series{
		{headRef(p.name, 2, 5), cats, ref(p.name, 2, 5, last), cAccent}, {headRef(p.name, 3, 5), cats, ref(p.name, 3, 5, last), cGray}, {headRef(p.name, 4, 5), cats, ref(p.name, 4, 5, last), cGray}})
}

func (b *book) reconcile(c *financedomain.Reconciliation) {
	p := b.page("对账检查", "对账检查", 30, 28, 28, 20, 16, 16, 20)
	p.head(4, []string{"检查项", "数量", "涉及金额", "结果"}, 3)
	row := 5
	for _, x := range c.Checks {
		p.put(1, row, x.Label, textCell)
		p.put(2, row, x.Count, body(fmtInt))
		p.put(3, row, x.Amount.Float(), body(fmtMoney))
		sp, label := textCell, "正常"
		sp.color = cUp
		if x.Count > 0 {
			label, sp.color = "需处理", cDown
			if x.Severity == "warning" {
				sp.color = cOut
			}
		}
		p.put(4, row, label, sp)
		row++
	}
	row++
	p.heading(row, "明细")
	p.head(row+1, []string{"检查项", "订单号", "退款单号", "账号", "金额", "应为", "时间"}, 1, 2, 3, 6)
	row += 2
	for _, x := range c.Checks {
		for _, s := range x.Samples {
			p.put(1, row, x.Label, textCell)
			p.put(2, row, s.OrderNo, textCell)
			p.put(3, row, s.RefundNo, textCell)
			p.put(4, row, s.Account, textCell)
			p.put(5, row, s.Amount.Float(), body(fmtMoney))
			if s.Expected != nil {
				p.put(6, row, s.Expected.Float(), body(fmtMoney))
			}
			sp := textCell
			sp.numFmt = fmtTime
			p.put(7, row, wallClock(s.At, b.meta.Loc), sp)
			row++
		}
	}
}

// ── 概览 ──

func (p *page) overview(r *financedomain.Report, compare string, cash map[string]int, trend, channel span) {
	money := func(key string) (any, any) { m := r.Money[key]; return m.Value.Float(), optional(m.Change) }
	number := func(key string) (any, any) {
		k := r.Numbers[key]
		return k.Value, optional(k.Change)
	}
	type card struct {
		label, line, numFmt string
		sign                string
		get                 func(string) (any, any)
		key                 string
	}
	cards := []card{
		{"净收入", "net", fmtMoney, "", money, "net"}, {"收款合计", "collected", fmtMoney, "", money, "collected"},
		{"退款", "refunds", fmtMoney, "-", money, "refunds"}, {"渠道手续费", "fees", fmtMoney, "-", money, "fees"},
		{"已付款订单", "", fmtInt, "", number, "orders"}, {"付费用户", "", fmtInt, "", number, "payers"},
		{"客单价", "", fmtMoney, "", money, "avgOrder"}, {"退款率", "", "0.00%", "", number, "refundRate"},
	}
	for i, c := range cards {
		col, row := i%4*2+1, 4+i/4*4
		value, change := c.get(c.key)
		label := spec{size: 9, color: cMuted, fill: cSoft, indent: 1, align: "left"}
		big := spec{size: 16, bold: true, fill: cSoft, indent: 1, align: "left", numFmt: c.numFmt}
		chg := spec{size: 9, fill: cSoft, indent: 1, align: "left", numFmt: fmtChange}
		if i == 0 {
			big.color = cAccent
		}
		for k := range 3 {
			p.check(p.f.MergeCell(p.name, cell(col, row+k), cell(col+1, row+k)))
			p.check(p.f.SetCellStyle(p.name, cell(col+1, row+k), cell(col+1, row+k), p.style.id(label)))
		}
		p.height(row, 20)
		p.height(row+1, 28)
		p.height(row+2, 20)
		p.put(col, row, c.label, label)
		if c.line != "" {
			p.formula(col, row+1, fmt.Sprintf("%s'%s'!B%d", c.sign, statementSheet, cash[c.line]), value, big)
			p.formula(col, row+2, fmt.Sprintf(`IF('%[1]s'!C%[2]d=0,"",(ABS('%[1]s'!B%[2]d)-ABS('%[1]s'!C%[2]d))/ABS('%[1]s'!C%[2]d))`, statementSheet, cash[c.line]), change, chg)
			if c.line == "net" { // 净收入可能为负，不能取绝对值比
				p.formula(col, row+2, fmt.Sprintf(`IF('%[1]s'!C%[2]d=0,"",('%[1]s'!B%[2]d-'%[1]s'!C%[2]d)/ABS('%[1]s'!C%[2]d))`, statementSheet, cash[c.line]), change, chg)
			}
		} else {
			p.put(col, row+1, value, big)
			p.put(col, row+2, change, chg)
		}
	}
	p.print(p.name, "portrait", 1)
	row := 13
	if trend.to >= trend.from {
		cats := ref(trendSheet, 1, trend.from, trend.to)
		line := newChart("", excelize.Line, "#,##0", []series{{headRef(trendSheet, 8, trend.from), cats, ref(trendSheet, 8, trend.from, trend.to), "2563EB"}})
		p.chart(cell(1, row), 640, 330, "收款与净收入", excelize.Col, "#,##0", []series{{headRef(trendSheet, 4, trend.from), cats, ref(trendSheet, 4, trend.from, trend.to), cAccent}}, line)
	}
	if channel.to >= channel.from && channel.from > 0 {
		p.chart(cell(6, row), 390, 330, "渠道收款占比", excelize.Doughnut, "#,##0", []series{{headRef(channelSheet, 4, channel.from), ref(channelSheet, 1, channel.from, channel.to), ref(channelSheet, 4, channel.from, channel.to), ""}})
	}
	row += 20
	if len(r.Insights) > 0 {
		p.heading(row, "异常与变化")
		p.head(row+1, []string{"日期", "现象", "实际", "预期"}, 1)
		row += 2
		for _, x := range r.Insights {
			p.put(1, row, x.Bucket, textCell)
			p.put(2, row, InsightLabel(x), textCell)
			p.put(3, row, x.Value, body(fmtMoney))
			p.put(4, row, x.Expected, body(fmtMoney))
			row++
		}
		row++
	}
	if t := r.Target; t != nil {
		p.heading(row, t.Month+" 目标")
		p.head(row+1, []string{"目标", "已完成", "进度", "预计月末"})
		left := body(fmtMoney)
		left.align, left.indent = "left", 1
		p.put(1, row+2, t.Target.Float(), left)
		p.put(2, row+2, t.Achieved.Float(), body(fmtMoney))
		p.formula(3, row+2, fmt.Sprintf("IF(A%d=0,0,B%d/A%d)", row+2, row+2, row+2), t.Progress, body(fmtPct))
		p.put(4, row+2, t.Projected.Float(), body(fmtMoney))
		row += 4
	}
	p.heading(row, "计算说明")
	for _, s := range Notes(r) {
		row++
		p.check(p.f.MergeCell(p.name, cell(1, row), cell(8, row)))
		p.put(1, row, s, spec{size: 9, color: cMuted, indent: 1, align: "left"})
	}
}

// InsightLabel 异常的叫法
func InsightLabel(x reportdomain.Insight) string {
	switch x.Kind {
	case "spike":
		return "净收入突增"
	case "drop":
		return "净收入骤降"
	case "growth":
		return "净收入持续上升"
	case "decline":
		return "净收入持续下降"
	}
	return x.Kind
}

// Notes 文件离开控制台后仍要说得清数字怎么来的，Excel 与 PDF 共用
func Notes(r *financedomain.Report) []string {
	out := []string{
		"收款按到账时间、退款按退款成功时间计入，日期以 " + r.Window.TimeZone + " 时区为准。",
		"用余额支付的订单不计入收款：这笔钱在充值时已计入。",
		"收入确认表把充值视为预收款，用户花掉本金时才确认收入；赠送余额不产生收入。",
	}
	if len(r.Settings.Fees) == 0 {
		out = append(out, "未设置渠道费率，手续费按 0 计算。")
	} else {
		out = append(out, "手续费按设置的渠道费率估算，以渠道结算单为准。")
	}
	if r.Settings.TaxRate > 0 {
		out = append(out, fmt.Sprintf("税费按 %s%% 的综合税率从含税金额中反算。", strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", r.Settings.TaxRate), "0"), ".")))
	}
	if !r.WalletIncluded {
		out = append(out, "用户余额使用 "+r.Wallet.Currency+" 记账，与本报表币种不同，收入确认表不含余额消费。")
	}
	if len(r.Currencies) > 1 {
		out = append(out, "本报表只含 "+r.Currency+"，其他币种需分别导出。")
	}
	return out
}
