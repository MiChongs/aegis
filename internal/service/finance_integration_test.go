package service

import (
	"bytes"
	"strings"
	"testing"
	"time"

	financedomain "aegis/internal/domain/finance"
	pgrepo "aegis/internal/repository/postgres"
	"aegis/pkg/receipt"

	"github.com/go-resty/resty/v2"
	"github.com/xuri/excelize/v2"
	"go.uber.org/zap"
)

// 报表、导出与对账对着真实的库跑一遍：SQL 口径、币种分开、时区归日都只有这里能验证
func TestFinanceEndToEnd(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatalf("%v\n%s", err, query)
		}
	}
	const app = int64(7001)
	exec(`INSERT INTO apps (id, name) VALUES ($1, '财务/测试'), ($1 + 1, 'other')`, app)
	user := func(appID int64, account string) (id int64) {
		if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account, enabled) VALUES ($1, $2, TRUE) RETURNING id`, appID, account).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}
	u1, u2, other := user(app, "alice"), user(app, "bob"), user(app+1, "eve")
	config := func(appID int64, method, data string) (id int64) {
		if err := pool.QueryRow(ctx, `INSERT INTO payment_configs (appid, payment_method, config_name, config_data) VALUES ($1, $2, $2, $3::jsonb) RETURNING id`, appID, method, data).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}
	alipay, stripe, otherCfg := config(app, "alipay_native", `{}`), config(app, "stripe", `{"currency":"usd"}`), config(app+1, "alipay_native", `{}`)
	sh, _ := time.LoadLocation("Asia/Shanghai")
	at := func(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, sh) }
	order := func(appID, userID, cfg int64, no, method, subject, amount, meta, fulfillment string, paid time.Time) {
		exec(`INSERT INTO payment_orders (appid, user_id, config_id, order_no, provider_order_no, subject, amount, payment_method, provider_type, status, metadata, fulfillment_status, paid_at, created_at)
VALUES ($1, $2, $3, $4::text, 'T' || $4::text, $5, $6::numeric, $7, 'x', 'paid', $8::jsonb, $9, $10::timestamptz, $10::timestamptz - INTERVAL '1 minute')`, appID, userID, cfg, no, subject, amount, method, meta, fulfillment, paid)
	}
	order(app, u1, alipay, "old", "alipay_native", "月卡", "10.00", `{}`, "none", at(1, 0).AddDate(0, 0, -5))
	order(app, u1, alipay, "vip", "alipay_native", "年卡", "80.00", `{"purpose":"vip_purchase","originalAmount":"100.00","promotionName":"双十一","promotionDiscount":"15.00","couponName":"券","couponDiscount":"5.00"}`, "done", at(1, 0))
	order(app, u2, alipay, "charge", "alipay_native", "充值", "50.00", `{"purpose":"wallet_recharge"}`, "done", at(2, 9))
	order(app, u2, alipay, "charge2", "alipay_native", "充值", "50.00", `{"purpose":"wallet_recharge"}`, "done", at(2, 9).Add(time.Minute))
	order(app, u2, alipay, "balance", "balance", "月卡", "30.00", `{"purpose":"vip_purchase"}`, "done", at(2, 10))
	order(app, u2, stripe, "usd", "stripe", "Pro", "9.99", `{"planId":"3"}`, "none", at(3, 23))
	order(app, u2, alipay, "late", "alipay_native", "外", "1.00", `{}`, "none", at(4, 0)) // 区间外
	order(app+1, other, otherCfg, "other", "alipay_native", "别家", "999.00", `{}`, "none", at(2, 1))
	exec(`UPDATE payment_orders SET paid_amount = 81 WHERE order_no = 'vip'`)
	exec(`INSERT INTO payment_orders (appid, user_id, config_id, order_no, subject, amount, payment_method, provider_type, status, created_at) VALUES ($1, $2, $3, 'unpaid', 'x', 5, 'alipay_native', 'x', 'expired', $4)`, app, u1, alipay, at(2, 2))
	refund := func(no, method, amount, status, reversal string, when time.Time) {
		exec(`INSERT INTO payment_refunds (appid, order_id, order_no, refund_no, user_id, payment_method, amount, status, reversal_status, refunded_at, created_at)
SELECT appid, id, order_no, 'r' || order_no, user_id, $2, $3::numeric, $4, $5, $6::timestamptz, $6::timestamptz FROM payment_orders WHERE order_no = $1`, no, method, amount, status, reversal, when)
	}
	refund("vip", "alipay_native", "20.00", "success", "failed", at(3, 1))
	refund("balance", "balance", "30.00", "success", "done", at(3, 2))
	refund("charge", "alipay_native", "50.00", "processing", "none", at(2, 12))
	// vip 的 refunded_amount 故意不写，对账要能发现
	exec(`UPDATE payment_orders SET refunded_amount = 30, refund_status = 'full' WHERE order_no = 'balance'`)
	txn := func(no string, userID int64, kind, amount, bonus, before, after, order string, when time.Time) {
		exec(`INSERT INTO wallet_transactions (transaction_no, user_id, appid, type, amount, bonus_amount, balance_before, balance_after, related_order_no, title, created_at)
VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8::numeric, NULLIF($9, ''), $4, $10)`, no, userID, app, kind, amount, bonus, before, after, order, when)
	}
	txn("w1", u2, "recharge", "50.00", "0", "0", "50.00", "charge", at(2, 9))
	txn("w2", u2, "recharge_bonus", "5.00", "5.00", "50.00", "55.00", "charge", at(2, 9))
	txn("w3", u2, "order_pay", "-30.00", "-5.00", "55.00", "25.00", "balance", at(2, 10))
	txn("w4", u2, "refund", "30.00", "5.00", "25.00", "55.00", "balance", at(3, 2))
	txn("w5", u2, "consume", "-15.00", "-5.00", "55.00", "40.00", "", at(5, 0)) // 区间之后
	exec(`INSERT INTO user_wallets (user_id, appid, balance, bonus_balance, frozen, frozen_bonus) VALUES ($1, $3, 36, 0, 4, 0), ($2, $3, 7, 0, 0, 0)`, u2, u1, app)

	log := zap.NewNop()
	pg := pgrepo.New(pool)
	apps := NewAppService(log, pg, nil)
	renderer, err := receipt.NewRenderer(receipt.Config{})
	if err != nil {
		t.Fatal(err)
	}
	payment := &PaymentService{log: log, pg: pg, providers: map[string]paymentProvider{}, receipts: renderer, apps: apps}
	payment.registerBuiltinProviders(resty.New())
	s := NewFinanceService(log, pg, apps, payment, NewReportService(log, pg))
	s.now = func() time.Time { return at(6, 12) }

	view, err := s.UpdateSettings(ctx, app, financedomain.Settings{Fees: map[string]financedomain.FeeRule{"alipay_native": {Rate: 1}}, MonthlyTarget: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Methods) != 2 || view.Methods[0].Name == "alipay_native" {
		t.Fatalf("methods %+v", view.Methods)
	}
	if _, err := s.UpdateSettings(ctx, app, financedomain.Settings{TaxRate: 200}); err == nil {
		t.Fatal("应拒绝超出范围的税率")
	}
	params := FinanceParams{ReportParams: ReportParams{From: at(1, 0), To: at(3, 0), TimeZone: "Asia/Shanghai"}}
	r, err := s.Report(ctx, app, params)
	if err != nil {
		t.Fatal(err)
	}
	if r.Currency != "CNY" || len(r.Currencies) != 2 || !r.WalletIncluded {
		t.Fatalf("币种 %s %+v", r.Currency, r.Currencies)
	}
	for key, want := range map[string]string{"gross": "180.00", "collected": "181.00", "refunds": "20.00", "fees": "1.81", "net": "159.19", "discount": "20.00", "balancePaid": "30.00"} {
		if got := r.Money[key].Value.String(); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	accrual := r.Statement("accrual")
	if accrual.Line("wallet_consume").Current != 2500 || accrual.Line("wallet_refunds").Current != -2500 || accrual.Line("direct_vip_purchase").Current != 8000 {
		t.Errorf("权责口径 %+v", accrual.Lines)
	}
	if r.Periods[0].Collected != 8100 || r.Periods[1].Collected != 10000 || r.Periods[2].Refunds != 2000 {
		t.Errorf("归日 %+v", r.Periods)
	}
	// 期末 = 现在的 47（含冻结）+ 之后花掉的 15 = 62；本期流水净增 55
	if r.Wallet.Closing.Total != 6200 || r.Wallet.Opening.Total != 700 || r.Wallet.Closing.Bonus != 500 {
		t.Errorf("余额 %+v", r.Wallet)
	}
	if r.Customers.NewPayers != 1 || r.Customers.ReturningPayers != 1 || r.Customers.Top[0].Account != "bob" {
		t.Errorf("付费用户 %+v", r.Customers)
	}
	if r.Target == nil || r.Target.Month != "2026-11" || r.Target.Achieved != 15919+99 {
		t.Errorf("目标 %+v", r.Target)
	}
	usd, err := s.Report(ctx, app, FinanceParams{ReportParams: params.ReportParams, Currency: "usd", Compare: "year"})
	if err != nil {
		t.Fatal(err)
	}
	if usd.Money["collected"].Value != 999 || usd.WalletIncluded || usd.Purposes[0].Key != "vip_purchase" || usd.Window.PreviousFrom != "2025-11-01" {
		t.Errorf("美元报表 %+v %+v", usd.Money["collected"], usd.Purposes)
	}

	// 导出
	run := func(f *FinanceFile, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(f.Name, `/\`) {
			t.Errorf("文件名 %q", f.Name)
		}
		return buf.Bytes()
	}
	book := run(s.ExportReport(ctx, app, params, "xlsx", []string{"orders", "refunds", "wallet", "vip", "reconcile"}))
	f, err := excelize.OpenReader(bytes.NewReader(book))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for sheet, n := range map[string]int{"订单明细": 4 + 5, "退款明细": 4 + 2, "钱包流水": 4 + 4} {
		if rows, err := f.GetRows(sheet); err != nil || len(rows) != n {
			t.Errorf("%s %d 行，应为 %d（%v）", sheet, len(rows), n, err)
		}
	}
	if data := run(s.ExportReport(ctx, app, params, "pdf", []string{"reconcile"})); !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Error("不是 PDF")
	}
	if data := run(s.ExportReport(ctx, app, params, "csv", nil)); !strings.Contains(string(data), "净收入,159.19") {
		t.Error("CSV 内容")
	}
	from, to := at(2, 0), at(3, 0)
	for dataset, want := range map[string]string{"orders": "unpaid", "refunds": "rcharge", "wallet": "w3", "vip": "记录号"} {
		data := string(run(s.ExportList(ctx, app, FinanceListQuery{Dataset: dataset, Format: "csv", Start: &from, End: &to})))
		if !strings.Contains(data, want) || strings.Contains(data, "other") || strings.Contains(data, "w4") {
			t.Errorf("%s 导出：%s", dataset, data)
		}
	}
	if _, err := s.ExportList(ctx, app, FinanceListQuery{Dataset: "nope"}); err == nil {
		t.Error("应拒绝未知数据集")
	}
	run(s.ExportList(ctx, app, FinanceListQuery{Dataset: "orders", Status: "unfulfilled"}))

	// 对账检查
	exec(`UPDATE wallet_transactions SET balance_after = 41 WHERE transaction_no = 'w5'`)
	check, err := s.Reconcile(ctx, app, 366)
	if err != nil {
		t.Fatal(err)
	}
	hits := map[string]int64{}
	for _, c := range check.Checks {
		hits[c.Key] = c.Count
	}
	for key, want := range map[string]int64{"wallet_balance": 1, "wallet_chain": 1, "refund_mismatch": 1, "recharge_missing": 1, "reversal_failed": 1,
		"unfulfilled": 1, "excess": 1, "refund_stuck": 1, "refund_failed": 0, "duplicate": 1, "review": 0} {
		if hits[key] != want {
			t.Errorf("检查 %s 命中 %d，应为 %d", key, hits[key], want)
		}
	}

	// 渠道账单
	bill := "商户订单号,支付宝交易号,订单金额,服务费,完成时间\nvip,,81.00,0.81,2026-11-01 00:00:00\n,Tcharge,49.00,0.49,2026-11-02 09:00:00\nghost,,5.00,0,2026-11-03 10:00:00\nother,,999,0,2026-11-02 01:00:00\n"
	res, err := s.ReconcileStatement(ctx, app, StatementInput{Method: "alipay_native", FileName: "a.csv", Data: []byte(bill)})
	if err != nil {
		t.Fatal(err)
	}
	// 别的应用的订单不能被认出来
	if res.Counts["matched"] != 1 || res.Counts["amount_mismatch"] != 1 || res.Counts["missing_platform"] != 2 || res.Counts["missing_channel"] != 1 {
		t.Errorf("账单对账 %+v", res.Counts)
	}
	run(s.ExportStatement(ctx, app, res, ""))
}
