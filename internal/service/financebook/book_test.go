package financebook

import (
	"bytes"
	"strings"
	"testing"
	"time"

	financedomain "aegis/internal/domain/finance"
	reportdomain "aegis/internal/domain/report"

	"github.com/xuri/excelize/v2"
)

func ptr(v float64) *float64 { return &v }

func testReport() *financedomain.Report {
	r := &financedomain.Report{
		Window:   reportdomain.Window{From: "2026-11-01", To: "2026-11-02", PreviousFrom: "2026-10-30", PreviousTo: "2026-10-31", TimeZone: "Asia/Shanghai", Buckets: []string{"2026-11-01", "2026-11-02"}},
		Currency: "CNY", Compare: "previous", WalletIncluded: true,
		Money: map[string]financedomain.MoneyMetric{"net": financedomain.NewMoneyMetric(8000, 5000, nil), "collected": financedomain.NewMoneyMetric(10000, 5000, nil),
			"refunds": financedomain.NewMoneyMetric(2000, 0, nil)},
		Numbers: map[string]reportdomain.KPI{"orders": {Value: 2}},
		Statements: []financedomain.Statement{{Key: "cash", Title: "收支表", Base: "collected", Lines: []financedomain.StatementLine{
			{Key: "sale_goods", Label: "商品", Kind: "item", Current: 11000, Previous: 5000}, {Key: "discount", Label: "优惠", Kind: "item", Current: -1000},
			{Key: "collected", Label: "收款合计", Kind: "subtotal", Current: 10000, Previous: 5000, Share: ptr(1)},
			{Key: "refunds", Label: "退款", Kind: "item", Current: -2000}, {Key: "fees", Label: "手续费", Kind: "item"},
			{Key: "net", Label: "净收入", Kind: "total", Current: 8000, Previous: 5000, Share: ptr(0.8)}}}},
		Periods:  []financedomain.PeriodRow{{Bucket: "2026-11-01", Orders: 1, Collected: 6000, Net: 6000, Cumulative: 6000}, {Bucket: "2026-11-02", Orders: 1, Collected: 4000, Refunds: 2000, Net: 2000, Cumulative: 8000}},
		Channels: []financedomain.ChannelRow{{Method: "alipay", Name: "支付宝", Orders: 2, Collected: 10000, Refunds: 2000, Net: 8000, Share: ptr(1)}},
		Products: []financedomain.BreakdownRow{{Key: "a", Label: "年卡", Amount: 10000, Net: 10000}},
		Wallet:   financedomain.WalletRoll{Currency: "CNY", Opening: financedomain.WalletRow{Cash: 100, Total: 100}, Rows: []financedomain.WalletRow{{Label: "充值", Cash: 900, Total: 900}}, Closing: financedomain.WalletRow{Cash: 1000, Total: 1000}, Trend: []financedomain.Cents{500, 1000}},
		Forecast: &financedomain.Forecast{Points: []financedomain.ForecastPoint{{Date: "2026-11-03", Value: 100}}, Total: 100},
		Target:   &financedomain.Target{Month: "2026-11", Target: 100, Achieved: 50, Progress: 0.5},
	}
	for i := range r.Statements[0].Lines {
		l := &r.Statements[0].Lines[i]
		l.Change, l.Share = financedomain.Change(l.Current, l.Previous), financedomain.Share(l.Current, 10000)
	}
	r.Channels[0].RefundRate = ptr(0.2)
	return r
}

func details(n, limit int) Dataset {
	return Dataset{Name: "订单明细", Title: "订单明细", Limit: limit,
		Columns: []Column{{Title: "单号", Width: 20}, {Title: "金额", Width: 12, Kind: Money, Sum: true}, {Title: "时间", Width: 20, Kind: Time}},
		Each: func(yield func([]any) error) error {
			for i := range n {
				if err := yield([]any{"=1+1", financedomain.Cents(150 + i), time.Date(2026, 11, 1, 16, 30, 0, 0, time.UTC)}); err != nil {
					return err
				}
			}
			return nil
		}}
}

// 公式由 excelize 自己的计算引擎重算一遍，结果必须与写进单元格的值一致
func TestWorkbookFormulasMatchValues(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	var buf bytes.Buffer
	err := Write(&buf, Report{Meta: Meta{App: "A&B", Brand: "Aegis", GeneratedAt: time.Now(), Loc: loc}, Report: testReport(),
		Reconciliation: &financedomain.Reconciliation{Checks: []financedomain.CheckResult{{Label: "x", Count: 1, Severity: "error", Samples: []financedomain.CheckSample{{OrderNo: "o"}}}}},
		Details:        []Dataset{details(3, 100)}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	checked := 0
	for _, sheet := range f.GetSheetList() {
		if sheet == "订单明细" {
			continue
		}
		rows, _ := f.GetRows(sheet, excelize.Options{RawCellValue: true})
		for r := range rows {
			for c := range 26 {
				at := cell(c+1, r+1)
				formula, _ := f.GetCellFormula(sheet, at)
				if formula == "" {
					continue
				}
				stored, _ := f.GetCellValue(sheet, at, excelize.Options{RawCellValue: true})
				got, err := f.CalcCellValue(sheet, at, excelize.Options{RawCellValue: true})
				if err != nil {
					t.Errorf("%s!%s =%s: %v", sheet, at, formula, err)
				}
				if got != stored && !(got == "0" && stored == "") {
					// 占比按四位小数存，公式给出的是全精度
					if len(got) < 8 || !strings.HasPrefix(got, stored[:min(len(stored), 5)]) {
						t.Errorf("%s!%s =%s: 公式 %q，写入 %q", sheet, at, formula, got, stored)
					}
				}
				checked++
			}
		}
	}
	if checked < 40 {
		t.Fatalf("只核对到 %d 个公式", checked)
	}
	if v, _ := f.CalcCellValue("订单明细", "B3", excelize.Options{RawCellValue: true}); v != "4.53" {
		t.Errorf("明细合计 %q", v)
	}
	// 时间按报表时区写成墙上时间；文字不会变成公式
	if v, _ := f.GetCellValue("订单明细", "C5"); v != "2026-11-02 00:30:00" {
		t.Errorf("时间 %q", v)
	}
	if v, _ := f.GetCellFormula("订单明细", "A5"); v != "" {
		t.Errorf("文字被写成公式 %q", v)
	}
}

func TestDatasetLimit(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteDatasets(&buf, Meta{Loc: time.UTC, GeneratedAt: time.Now()}, "s", details(10, 4)); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, _ := f.GetRows("订单明细")
	if len(rows) != 8 || !strings.Contains(rows[1][0], "最多 4 行") {
		t.Fatalf("%d 行，说明 %q", len(rows), rows[1])
	}
	if err := WriteDatasets(&bytes.Buffer{}, Meta{Loc: time.UTC, GeneratedAt: time.Now()}, "s", details(0, 4)); err != nil {
		t.Fatal(err)
	}
}

func TestCSV(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCSV(&buf, time.UTC, details(3, 2)); err != nil {
		t.Fatal(err)
	}
	want := "\xEF\xBB\xBF单号,金额,时间\n'=1+1,1.50,2026-11-01 16:30:00\n'=1+1,1.51,2026-11-01 16:30:00\n仅含前 2 行\n"
	if buf.String() != want {
		t.Fatalf("%q", buf.String())
	}
	buf.Reset()
	if err := WriteCSV(&buf, time.UTC, ReportDatasets(testReport())...); err != nil || !strings.Contains(buf.String(), "收款合计,100.00,50.00") {
		t.Fatalf("%v %s", err, buf.String())
	}
}
