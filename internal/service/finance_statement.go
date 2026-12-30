package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	financedomain "aegis/internal/domain/finance"
	paymentdomain "aegis/internal/domain/payment"
	"aegis/internal/service/financebook"
	apperrors "aegis/pkg/errors"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 渠道账单对账：上传渠道后台下载的账单，与平台订单逐笔比对。账单不落库。
//
// 各家账单的列名、表头位置、编码都不一样（支付宝、微信的 CSV 前面有十几行说明，支付宝是 GBK），
// 所以按列名的常见叫法找表头，认不出时明确报错并说明缺哪一列。

const (
	statementMaxRows = 200_000
	statementMaxView = 2_000 // 页面最多返回的差异行数，完整结果在导出文件里
)

// statementColumns 每个字段可能的列名，越靠前越优先。比较前去掉空格、括号里的单位与大小写
var statementColumns = map[string][]string{
	"orderNo": {"商户订单号", "商户订单", "商家订单号", "外部订单号", "商户单号", "订单号", "out_trade_no", "merchant_order_id", "client_reference_id", "order_no", "invoice number", "reference", "order id"},
	"providerNo": {"支付宝交易号", "微信订单号", "微信支付订单号", "平台订单号", "交易订单号", "交易流水号", "渠道订单号", "交易单号", "交易号", "流水号", "trade_no", "transaction_id", "transaction id",
		"payment_intent_id", "source_id", "id"},
	"amount": {"商家实收", "订单金额", "交易金额", "收入金额", "实收金额", "应结订单金额", "支付金额", "总金额", "收入", "金额", "gross", "amount", "total", "money"},
	"fee":    {"服务费", "手续费", "交易手续费", "fee", "fees"},
	"status": {"交易状态", "订单状态", "支付状态", "状态", "status"},
	"kind":   {"业务类型", "交易类型", "账务类型", "类型", "type", "reporting_category"},
	"paidAt": {"交易完成时间", "完成时间", "支付时间", "交易时间", "付款时间", "入账时间", "发生时间", "时间", "created (utc)", "created", "date", "paid_at"},
}

var statementLabels = map[string]string{"orderNo": "商户订单号", "providerNo": "渠道单号", "amount": "金额", "fee": "手续费", "status": "状态", "kind": "类型", "paidAt": "时间"}

type statementLine struct {
	line       int
	orderNo    string
	providerNo string
	amount     financedomain.Cents
	fee        financedomain.Cents
	status     string
	at         *time.Time
}

type statementFile struct {
	columns map[string]string
	lines   []statementLine
	skipped int
}

var bracketed = regexp.MustCompile(`[（(\[].*?[)）\]]`)

func normalizeHeader(s string) string {
	s = strings.ToLower(cleanCell(s))
	if plain := strings.TrimSpace(bracketed.ReplaceAllString(s, "")); plain != "" {
		return plain
	}
	return s
}

// cleanCell 去掉账单里常见的装饰：制表符、微信账单每格前的反引号、Excel 防转义的 ="..."
func cleanCell(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "\ufeff\t `"))
	if strings.HasPrefix(s, `="`) && strings.HasSuffix(s, `"`) {
		s = s[2 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

// locateHeader 在一行里找各字段所在的列
func locateHeader(row []string) map[string]int {
	names := make([]string, len(row))
	for i, c := range row {
		names[i] = normalizeHeader(c)
	}
	out := map[string]int{}
	for field, aliases := range statementColumns {
		for _, alias := range aliases {
			if i := slices.Index(names, alias); i >= 0 {
				out[field] = i
				break
			}
		}
	}
	return out
}

func usableHeader(at map[string]int) bool {
	_, amount := at["amount"]
	_, order := at["orderNo"]
	_, provider := at["providerNo"]
	return amount && (order || provider)
}

func parseCents(raw string) (financedomain.Cents, bool) {
	raw = strings.NewReplacer(",", "", "¥", "", "￥", "", "$", "", "€", "", "£", "", "元", "", " ", "", "+", "").Replace(cleanCell(raw))
	if raw == "" || raw == "/" || raw == "-" {
		return 0, false
	}
	d, err := decimal.NewFromString(raw)
	// 指数写法能用几个字符表示天文数字，换算时会耗尽内存
	if err != nil || d.Exponent() > 12 || d.Exponent() < -30 || d.NumDigits() > 30 {
		return 0, false
	}
	return financedomain.FromDecimal(d), true
}

var statementTimeLayouts = []string{time.DateTime, "2006/1/2 15:04:05", "2006/1/2 15:04", "2006-01-02 15:04", "2006-01-02T15:04:05", time.RFC3339,
	"2006年01月02日 15:04:05", "20060102150405", "01-02-06 15:04", "1/2/06 15:04", "2006-01-02", "2006/1/2"}

func parseStatementTime(raw string, loc *time.Location) *time.Time {
	raw = cleanCell(raw)
	for _, layout := range statementTimeLayouts {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return &t
		}
	}
	return nil
}

// refundLine 退款与手续费行不是收款，跳过
func refundLine(kind, status string, amount financedomain.Cents) bool {
	text := strings.ToLower(kind + " " + status)
	if amount <= 0 {
		return true
	}
	for _, word := range []string{"退款", "手续费", "服务费", "提现", "refund", "payout", "stripe_fee", "关闭", "未支付", "待支付", "失败", "closed", "failed", "unpaid", "canceled", "cancelled"} {
		// 微信账单里「转入退款」是原订单的状态，那一行仍是当初的收款
		if strings.Contains(text, word) && !strings.Contains(status, "转入退款") && !strings.Contains(status, "部分退款") {
			return true
		}
	}
	return false
}

func parseStatement(name string, data []byte, loc *time.Location) (*statementFile, error) {
	next, done, err := statementRows(name, data)
	if err != nil {
		return nil, err
	}
	defer done()
	out := &statementFile{columns: map[string]string{}}
	var at map[string]int
	best := map[string]int{}
	for n := 1; ; n++ {
		row, err := next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, apperrors.New(40033, 400, fmt.Sprintf("账单第 %d 行无法读取", n))
		}
		if at == nil {
			found := locateHeader(row)
			if usableHeader(found) {
				at = found
				for field, i := range found {
					out.columns[field] = cleanCell(row[i])
				}
			} else if len(found) > len(best) {
				best = found
			}
			continue
		}
		get := func(field string) string {
			if i, ok := at[field]; ok && i < len(row) {
				return cleanCell(row[i])
			}
			return ""
		}
		amount, ok := parseCents(get("amount"))
		line := statementLine{line: n, orderNo: get("orderNo"), providerNo: get("providerNo"), amount: amount, status: get("status")}
		if !ok || (line.orderNo == "" && line.providerNo == "") || refundLine(get("kind"), line.status, amount) {
			out.skipped++
			continue
		}
		if fee, ok := parseCents(get("fee")); ok {
			line.fee = max(fee, -fee)
		}
		line.at = parseStatementTime(get("paidAt"), loc)
		out.lines = append(out.lines, line)
		if len(out.lines) > statementMaxRows {
			return nil, apperrors.New(40033, 400, fmt.Sprintf("账单超过 %d 行，请按日期拆分后上传", statementMaxRows))
		}
	}
	if at == nil {
		missing := statementLabels["amount"]
		if _, ok := best["amount"]; ok {
			missing = "商户订单号或渠道单号"
		}
		return nil, apperrors.New(40033, 400, "没有在账单里找到「"+missing+"」列")
	}
	if len(out.lines) == 0 {
		return nil, apperrors.New(40033, 400, "账单里没有收款记录")
	}
	return out, nil
}

// statementRows 按文件内容（不看扩展名）逐行读取 CSV 或 xlsx 的第一张表
func statementRows(name string, data []byte) (next func() ([]string, error), done func(), err error) {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 32 << 20})
		if err != nil {
			return nil, nil, apperrors.New(40033, 400, "无法打开这个 Excel 文件")
		}
		rows, err := f.Rows(f.GetSheetName(0))
		if err != nil {
			_ = f.Close()
			return nil, nil, apperrors.New(40033, 400, "无法读取 Excel 的第一张表")
		}
		return func() ([]string, error) {
			if !rows.Next() {
				if err := rows.Error(); err != nil {
					return nil, err
				}
				return nil, io.EOF
			}
			return rows.Columns()
		}, func() { _ = rows.Close(); _ = f.Close() }, nil
	}
	if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
		return nil, nil, apperrors.New(40033, 400, "不支持 .xls，请另存为 .xlsx 或 .csv")
	}
	if !utf8.Valid(data) {
		if data, err = simplifiedchinese.GB18030.NewDecoder().Bytes(data); err != nil {
			return nil, nil, apperrors.New(40033, 400, "无法识别账单的文字编码")
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	head := string(data[:min(len(data), 4096)])
	if strings.Count(head, "\t") > strings.Count(head, ",") {
		r.Comma = '\t'
	}
	return r.Read, func() {}, nil
}

// StatementInput 一次渠道账单对账
type StatementInput struct {
	Method   string
	FileName string
	Data     []byte
	TimeZone string
	Start    *time.Time // 含；空则取账单里最早的时间
	End      *time.Time // 不含
}

// ReconcileStatement 把账单与平台订单逐笔比对，返回全部比对行（有差异的在前）
func (s *FinanceService) ReconcileStatement(ctx context.Context, appID int64, in StatementInput) (*financedomain.StatementResult, error) {
	in.Method = strings.TrimSpace(in.Method)
	if _, err := s.payment.resolveProvider(in.Method); err != nil {
		return nil, err
	}
	if in.Method == paymentdomain.MethodBalance {
		return nil, apperrors.New(40000, 400, "余额支付没有渠道账单")
	}
	if in.TimeZone == "" {
		in.TimeZone = "Asia/Shanghai"
	}
	loc, err := time.LoadLocation(in.TimeZone)
	if err != nil {
		return nil, apperrors.New(40000, 400, "无效的时区: "+in.TimeZone)
	}
	bill, err := parseStatement(in.FileName, in.Data, loc)
	if err != nil {
		return nil, err
	}
	start, end := statementRange(bill.lines, in.Start, in.End)
	numbers := make([]string, 0, len(bill.lines)*2)
	for _, l := range bill.lines {
		for _, n := range []string{l.orderNo, l.providerNo} {
			if n != "" {
				numbers = append(numbers, n)
			}
		}
	}
	var orders []financedomain.OrderRecord
	if err := s.pg.FinanceStatementOrders(ctx, appID, in.Method, start, end, numbers, func(o financedomain.OrderRecord) error {
		orders = append(orders, o)
		return nil
	}); err != nil {
		return nil, err
	}
	out := matchStatement(bill, orders, start, end)
	out.Method, out.FileName = in.Method, in.FileName
	return out, nil
}

// statementRange 平台侧参与比对的时间范围。没有指定时覆盖账单里出现的时间，
// 账单没有时间列就只核对账单点名的订单
func statementRange(lines []statementLine, start, end *time.Time) (time.Time, time.Time) {
	if start != nil && end != nil {
		return *start, *end
	}
	var lo, hi time.Time
	for _, l := range lines {
		if l.at == nil {
			continue
		}
		if lo.IsZero() || l.at.Before(lo) {
			lo = *l.at
		}
		if l.at.After(hi) {
			hi = *l.at
		}
	}
	if !hi.IsZero() {
		hi = hi.Add(time.Second)
	}
	return lo, hi
}

func matchStatement(bill *statementFile, orders []financedomain.OrderRecord, start, end time.Time) *financedomain.StatementResult {
	byNo, byProvider := map[string]int{}, map[string]int{}
	for i, o := range orders {
		byNo[o.OrderNo] = i
		if o.ProviderOrderNo != "" {
			byProvider[o.ProviderOrderNo] = i
		}
	}
	out := &financedomain.StatementResult{Columns: map[string]string{}, SkippedLines: bill.skipped,
		Counts: map[string]int64{financedomain.MatchOK: 0, financedomain.MatchAmount: 0, financedomain.MatchStatus: 0, financedomain.MatchMissingPlatform: 0, financedomain.MatchMissingChannel: 0}}
	for field, name := range bill.columns {
		out.Columns[statementLabels[field]] = name
	}
	// 同一订单在账单里分几行（例如分次结算）时先合并
	type merged struct {
		statementLine
		order int
	}
	var list []*merged
	seen := map[string]*merged{}
	for _, l := range bill.lines {
		idx, ok := byNo[l.orderNo]
		if !ok || l.orderNo == "" {
			// 有的渠道把平台订单号放在自己的单号列里，两边交叉找一遍
			if idx, ok = byProvider[l.providerNo]; !ok || l.providerNo == "" {
				if idx, ok = byNo[l.providerNo]; !ok {
					idx, ok = byProvider[l.orderNo]
				}
			}
		}
		if !ok {
			idx = -1
		}
		key := "bill:" + l.orderNo + "|" + l.providerNo
		if idx >= 0 {
			key = "order:" + orders[idx].OrderNo
		}
		if m := seen[key]; m != nil {
			m.amount += l.amount
			m.fee += l.fee
			continue
		}
		m := &merged{l, idx}
		seen[key] = m
		list = append(list, m)
	}
	add := func(r financedomain.StatementRow) {
		out.Counts[r.Result]++
		if r.PlatformAmount != nil {
			out.PlatformTotal += *r.PlatformAmount
		}
		if r.ChannelAmount != nil {
			out.ChannelTotal += *r.ChannelAmount
		}
		out.FeeTotal += r.Fee
		out.Rows = append(out.Rows, r)
	}
	used := map[int]bool{}
	for _, m := range list {
		amount := m.amount
		r := financedomain.StatementRow{Result: financedomain.MatchMissingPlatform, OrderNo: m.orderNo, ProviderOrderNo: m.providerNo,
			ChannelAmount: &amount, Difference: amount, Fee: m.fee, Status: m.status, PaidAt: m.at, Line: m.line}
		if m.order >= 0 {
			used[m.order] = true
			o := orders[m.order]
			r.OrderNo, r.Subject, r.Status = o.OrderNo, o.Subject, o.Status
			if o.ProviderOrderNo != "" {
				r.ProviderOrderNo = o.ProviderOrderNo
			}
			if o.PaidAt != nil {
				r.PaidAt = o.PaidAt
			}
			switch {
			case o.Status != "paid":
				r.Result = financedomain.MatchStatus
			default:
				paid := o.Paid
				r.PlatformAmount, r.Difference = &paid, amount-paid
				r.Result = financedomain.MatchOK
				if r.Difference != 0 {
					r.Result = financedomain.MatchAmount
				}
			}
		}
		add(r)
	}
	for i, o := range orders {
		if used[i] || o.Status != "paid" || o.PaidAt == nil || o.PaidAt.Before(start) || !o.PaidAt.Before(end) {
			continue
		}
		paid := o.Paid
		add(financedomain.StatementRow{Result: financedomain.MatchMissingChannel, OrderNo: o.OrderNo, ProviderOrderNo: o.ProviderOrderNo,
			Subject: o.Subject, PlatformAmount: &paid, Difference: -paid, Status: o.Status, PaidAt: o.PaidAt})
	}
	out.Difference = out.ChannelTotal - out.PlatformTotal
	rank := map[string]int{financedomain.MatchStatus: 0, financedomain.MatchAmount: 1, financedomain.MatchMissingPlatform: 2, financedomain.MatchMissingChannel: 3, financedomain.MatchOK: 4}
	slices.SortStableFunc(out.Rows, func(a, b financedomain.StatementRow) int { return rank[a.Result] - rank[b.Result] })
	return out
}

// TrimStatement 页面用的结果：只留前若干行
func TrimStatement(r *financedomain.StatementResult) {
	if len(r.Rows) > statementMaxView {
		r.Rows, r.Truncated = r.Rows[:statementMaxView], true
	}
}

// ExportStatement 把比对结果写成 Excel
func (s *FinanceService) ExportStatement(ctx context.Context, appID int64, r *financedomain.StatementResult, tz string) (*FinanceFile, error) {
	app, err := s.app(ctx, appID)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" {
		loc, _ = time.LoadLocation("Asia/Shanghai")
	}
	optional := func(c *financedomain.Cents) any {
		if c == nil {
			return nil
		}
		return *c
	}
	columns := []financebook.Column{
		{Title: "结果", Width: 12}, {Title: "订单号", Width: 28}, {Title: "渠道单号", Width: 30}, {Title: "商品", Width: 26},
		{Title: "平台金额", Width: 14, Kind: financebook.Money, Sum: true}, {Title: "账单金额", Width: 14, Kind: financebook.Money, Sum: true},
		{Title: "差额", Width: 13, Kind: financebook.Money, Sum: true}, {Title: "账单手续费", Width: 13, Kind: financebook.Money, Sum: true},
		{Title: "付款时间", Width: 20, Kind: financebook.Time}, {Title: "账单行号", Width: 10, Kind: financebook.Int},
	}
	set := func(name string, keep func(financedomain.StatementRow) bool) financebook.Dataset {
		return financebook.Dataset{Name: name, Title: "渠道账单对账 · " + name, Columns: columns, Each: func(yield func([]any) error) error {
			for _, x := range r.Rows {
				if !keep(x) {
					continue
				}
				if err := yield([]any{financedomain.MatchLabel(x.Result), x.OrderNo, x.ProviderOrderNo, x.Subject, optional(x.PlatformAmount), optional(x.ChannelAmount),
					x.Difference, x.Fee, x.PaidAt, int64(x.Line)}); err != nil {
					return err
				}
			}
			return nil
		}}
	}
	label := s.payment.MethodLabel(r.Method)
	sub := fmt.Sprintf("%s    %s    %s    一致 %d    金额不符 %d    平台没有 %d    账单没有 %d    平台未收款 %d", app.Name, label, r.FileName,
		r.Counts[financedomain.MatchOK], r.Counts[financedomain.MatchAmount], r.Counts[financedomain.MatchMissingPlatform], r.Counts[financedomain.MatchMissingChannel], r.Counts[financedomain.MatchStatus])
	return &FinanceFile{
		ContentType: financeContentTypes[FinanceXLSX],
		Name:        fmt.Sprintf("%s-%s-账单对账-%s.xlsx", safeFileName(app.Name), safeFileName(label), s.now().In(loc).Format("20060102-1504")),
		Write: func(out io.Writer) error {
			return financebook.WriteDatasets(out, s.bookMeta(ctx, app, loc, ""), sub,
				set("差异", func(x financedomain.StatementRow) bool { return x.Result != financedomain.MatchOK }),
				set("全部", func(financedomain.StatementRow) bool { return true }))
		},
	}, nil
}
