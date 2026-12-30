package service

import (
	"strings"
	"testing"
	"time"

	financedomain "aegis/internal/domain/finance"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestParseStatementAlipayGBK(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	raw := "#支付宝业务明细查询\n#账号：[2088]\n支付宝交易号,商户订单号,业务类型,商品名称,完成时间,订单金额（元）,商家实收（元）,服务费（元）\n" +
		"2026110122001\t,P1\t,交易,年卡,2026-11-01 10:00:00,100.00,98.00,-0.59\n" +
		"2026110122002\t,P2\t,退款,年卡,2026-11-01 11:00:00,-100.00,-98.00,0.59\n" +
		"#合计：,,,,,0.00,0.00,0\n"
	data, _ := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(raw))
	f, err := parseStatement("a.csv", data, loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.lines) != 1 || f.lines[0].orderNo != "P1" || f.lines[0].providerNo != "2026110122001" || f.lines[0].fee != 59 || f.lines[0].at == nil {
		t.Fatalf("%+v", f.lines)
	}
}

func TestParseStatementWechat(t *testing.T) {
	raw := "交易时间,公众账号ID,微信订单号,商户订单号,交易状态,应结订单金额,手续费\n" +
		"`2026-11-01 10:00:00,`wx1,`4200001,`P1,`SUCCESS,`6.00,`0.04\n`2026-11-01 10:00:00,`wx1,`4200002,`P2,`REFUND,`6.00,`0.04\n总交易单数,应结订单总金额\n`2,`12.00\n"
	f, err := parseStatement("w.csv", []byte(raw), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.lines) != 1 || f.lines[0].amount != 600 || f.lines[0].providerNo != "4200001" {
		t.Fatalf("%+v", f.lines)
	}
}

func TestParseStatementErrors(t *testing.T) {
	for raw, want := range map[string]string{"a,b\n1,2\n": "金额", "金额,备注\n1,2\n": "商户订单号", "订单号,金额\n,1\n": "没有收款记录", "\xD0\xCF\x11\xE0": ".xls"} {
		if _, err := parseStatement("x", []byte(raw), time.UTC); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if _, ok := parseCents("1e999999999"); ok {
		t.Error("天文数字应当拒绝")
	}
}

func TestMatchStatement(t *testing.T) {
	at := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	order := func(no, provider, status string, paid financedomain.Cents) financedomain.OrderRecord {
		return financedomain.OrderRecord{OrderNo: no, ProviderOrderNo: provider, Status: status, Paid: paid, PaidAt: &at}
	}
	bill := &statementFile{columns: map[string]string{"amount": "金额"}, lines: []statementLine{
		{line: 2, orderNo: "P1", amount: 100}, {line: 3, providerNo: "c2", amount: 40}, {line: 4, providerNo: "c2", amount: 60},
		{line: 5, orderNo: "P3", amount: 90}, {line: 6, orderNo: "P4", amount: 10}, {line: 7, orderNo: "X", amount: 5}}}
	r := matchStatement(bill, []financedomain.OrderRecord{order("P1", "", "paid", 100), order("P2", "c2", "paid", 100), order("P3", "", "paid", 100),
		order("P4", "", "expired", 10), order("P5", "", "paid", 70)}, at.Add(-time.Hour), at.Add(time.Hour))
	want := map[string]int64{financedomain.MatchOK: 2, financedomain.MatchAmount: 1, financedomain.MatchStatus: 1, financedomain.MatchMissingPlatform: 1, financedomain.MatchMissingChannel: 1}
	for k, n := range want {
		if r.Counts[k] != n {
			t.Errorf("%s = %d, want %d", k, r.Counts[k], n)
		}
	}
	var diff financedomain.Cents
	for _, x := range r.Rows {
		diff += x.Difference
	}
	if diff != r.Difference || r.Difference != 305-370 {
		t.Errorf("差额 %s，逐行合计 %s", r.Difference, diff)
	}
	if r.Rows[0].Result != financedomain.MatchStatus || r.Rows[len(r.Rows)-1].Result != financedomain.MatchOK {
		t.Error("有差异的应排在前面")
	}
}
