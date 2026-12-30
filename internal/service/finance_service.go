package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
	financedomain "aegis/internal/domain/finance"
	paymentdomain "aegis/internal/domain/payment"
	walletdomain "aegis/internal/domain/wallet"
	pgrepo "aegis/internal/repository/postgres"
	"aegis/internal/service/financebook"
	"aegis/internal/service/financeengine"
	"aegis/internal/service/reportengine"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

// FinanceService 交易中心的财务报表、导出与对账（docs/finance.md）。
//
// 数据取自订单、退款、钱包流水三本账，不另存汇总：报表上的数字任何时候都能从明细重新算出来。
type FinanceService struct {
	log     *zap.Logger
	pg      *pgrepo.Repository
	apps    *AppService
	payment *PaymentService
	reports *ReportService // 共用报表中心的一分钟缓存与并发合并
	now     func() time.Time
}

const (
	financeSheetRows = 200_000
	financeCSVRows   = 1_000_000
	// reconcileMaxDays 对账检查最多回看的天数
	reconcileMaxDays = 366
)

// NewFinanceService 创建财务服务
func NewFinanceService(log *zap.Logger, pg *pgrepo.Repository, apps *AppService, payment *PaymentService, reports *ReportService) *FinanceService {
	return &FinanceService{log: log, pg: pg, apps: apps, payment: payment, reports: reports, now: time.Now}
}

// FinanceParams 一次财务报表请求
type FinanceParams struct {
	ReportParams
	Currency string // 空则自动选
	Compare  string // previous（默认）/ year
}

func (s *FinanceService) app(ctx context.Context, appID int64) (*appdomain.App, error) {
	app, err := s.apps.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, apperrors.New(40410, 404, "应用不存在")
	}
	return app, nil
}

// ── 设置 ──

func financeSettings(app *appdomain.App) financedomain.Settings {
	out := financedomain.Settings{Fees: map[string]financedomain.FeeRule{}}
	raw := lookupMap(app.Settings, financedomain.SettingsKey)
	if raw == nil {
		return out
	}
	data, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(data, &out) != nil || out.Validate() != nil {
		return financedomain.Settings{Fees: map[string]financedomain.FeeRule{}}
	}
	return out
}

// FinanceMethod 可以设置费率的支付渠道
type FinanceMethod struct {
	Method string `json:"method"`
	Name   string `json:"name"`
}

// FinanceSettingsView 财务设置与应用用得到的渠道
type FinanceSettingsView struct {
	Settings financedomain.Settings `json:"settings"`
	Methods  []FinanceMethod        `json:"methods"`
}

// GetSettings 读取财务设置
func (s *FinanceService) GetSettings(ctx context.Context, appID int64) (*FinanceSettingsView, error) {
	app, err := s.app(ctx, appID)
	if err != nil {
		return nil, err
	}
	return s.settingsView(ctx, appID, financeSettings(app))
}

func (s *FinanceService) settingsView(ctx context.Context, appID int64, settings financedomain.Settings) (*FinanceSettingsView, error) {
	configs, err := s.pg.ListPaymentConfigs(ctx, appID, "", false)
	if err != nil {
		return nil, err
	}
	view := &FinanceSettingsView{Settings: settings, Methods: []FinanceMethod{}}
	seen := map[string]bool{paymentdomain.MethodBalance: true}
	add := func(method string) {
		if !seen[method] {
			seen[method] = true
			view.Methods = append(view.Methods, FinanceMethod{Method: method, Name: s.payment.MethodLabel(method)})
		}
	}
	for _, c := range configs {
		add(c.PaymentMethod)
	}
	// 渠道配置删掉之后，设过的费率仍作用于历史订单，因此也要列出来
	extra := make([]string, 0, len(settings.Fees))
	for method := range settings.Fees {
		extra = append(extra, method)
	}
	slices.Sort(extra)
	for _, method := range extra {
		add(method)
	}
	return view, nil
}

// UpdateSettings 保存财务设置
func (s *FinanceService) UpdateSettings(ctx context.Context, appID int64, in financedomain.Settings) (*FinanceSettingsView, error) {
	if err := in.Validate(); err != nil {
		return nil, apperrors.New(40032, 400, err.Error())
	}
	app, err := s.app(ctx, appID)
	if err != nil {
		return nil, err
	}
	settings := cloneSettingsMap(app.Settings)
	settings[financedomain.SettingsKey] = in
	if _, err := s.apps.SaveApp(ctx, appdomain.AppMutation{ID: appID, Settings: settings}); err != nil {
		return nil, err
	}
	return s.settingsView(ctx, appID, in)
}

// ── 报表 ──

func (s *FinanceService) windows(p FinanceParams) (*reportengine.Window, *reportengine.Window, error) {
	w, err := s.reports.window(p.ReportParams)
	if err != nil {
		return nil, nil, err
	}
	from, to := w.PrevStart(), w.DayStart(-1)
	switch p.Compare {
	case "", financedomain.ComparePrevious:
	case financedomain.CompareYear:
		from, to = w.Start.AddDate(-1, 0, 0), w.DayStart(w.Days-1).AddDate(-1, 0, 0)
	default:
		return nil, nil, apperrors.New(40000, 400, "compare 只能是 previous 或 year")
	}
	c, err := reportengine.NewWindow(from, to, w.TZ, w.Granularity)
	if err != nil {
		return nil, nil, apperrors.New(40000, 400, err.Error())
	}
	return w, c, nil
}

// Report 财务报表
func (s *FinanceService) Report(ctx context.Context, appID int64, p FinanceParams) (*financedomain.Report, error) {
	app, err := s.app(ctx, appID)
	if err != nil {
		return nil, err
	}
	w, c, err := s.windows(p)
	if err != nil {
		return nil, err
	}
	settings := financeSettings(app)
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	if p.Currency != "" && !isCurrencyCode(p.Currency) {
		return nil, apperrors.New(40000, 400, "currency 必须是 3 位币种代码")
	}
	compare := p.Compare
	if compare == "" {
		compare = financedomain.ComparePrevious
	}
	wallet := resolveCommerceSettings(app).WalletCurrency
	stamp, _ := json.Marshal(settings)
	key := fmt.Sprintf("finance:%d:%s:%d:%s:%s:%s:%s:%s:%s", appID, w.DayLabel(0), w.Days, w.TZ, w.Granularity, p.Currency, compare, wallet, stamp)
	return reportCached(s.reports, key, func() (*financedomain.Report, error) {
		// 结果由同一时刻的多个请求共用，不能因为其中一个人关掉页面就中断
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		return s.build(ctx, appID, w, c, compare, p.Currency, wallet, settings)
	})
}

// facts 一个窗口里按币种分好的数据
type financeFacts struct {
	byCurrency  map[string]*financeengine.Facts
	balancePaid financedomain.Cents
	wallet      []financeengine.WalletFlow
}

func (f *financeFacts) at(code string) *financeengine.Facts {
	x := f.byCurrency[code]
	if x == nil {
		x = &financeengine.Facts{Created: map[string]financeengine.CreatedOrders{}, Returning: map[int64]bool{}}
		f.byCurrency[code] = x
	}
	return x
}

// currencyResolver 订单币种：订单上写明的 → 支付配置里的 → 渠道默认。与凭证上印的币种同一套规则
func (s *FinanceService) currencyResolver(ctx context.Context, appID int64) (func(code, method string, configID int64) string, error) {
	configs, err := s.pg.FinanceConfigCurrencies(ctx, appID)
	if err != nil {
		return nil, err
	}
	return func(code, method string, configID int64) string {
		if code != "" {
			return code
		}
		if c := configs[configID]; c != "" {
			return c
		}
		return s.payment.defaultCurrencyForMethod(method)
	}, nil
}

func (s *FinanceService) loadFacts(ctx context.Context, appID int64, w *reportengine.Window, currency func(string, string, int64) string) (*financeFacts, error) {
	out := &financeFacts{byCurrency: map[string]*financeengine.Facts{}}
	start, end := w.Start, w.End()
	var refunds []pgrepo.FinanceRefund
	var created []pgrepo.FinanceCreated
	var flows []pgrepo.FinanceWalletDay
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(reportParallel / 2)
	g.Go(func() error {
		return s.pg.FinanceOrders(gctx, appID, start, end, func(o pgrepo.FinanceOrder) error {
			if o.Method == paymentdomain.MethodBalance {
				out.balancePaid += o.Amount
				return nil
			}
			f := out.at(currency(o.Currency, o.Method, o.ConfigID))
			f.Orders = append(f.Orders, financeengine.Order{
				UserID: o.UserID, Method: o.Method, Purpose: o.Purpose, Subject: o.Subject, Amount: o.Amount, Excess: o.Paid - o.Amount,
				PromotionName: o.PromotionName, PromotionCents: o.PromotionCents, CouponName: o.CouponName, CouponCents: o.CouponCents,
				CreatedAt: o.CreatedAt, PaidAt: o.PaidAt,
			})
			return nil
		})
	})
	g.Go(func() error {
		return s.pg.FinanceRefunds(gctx, appID, start, end, func(x pgrepo.FinanceRefund) error {
			if x.Method != paymentdomain.MethodBalance {
				refunds = append(refunds, x)
			}
			return nil
		})
	})
	g.Go(func() (err error) {
		created, err = s.pg.FinanceCreatedOrders(gctx, appID, start, end)
		return
	})
	g.Go(func() (err error) {
		flows, err = s.pg.FinanceWalletFlows(gctx, appID, start, end, w.TZ)
		return
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}
	for _, x := range refunds {
		f := out.at(currency(x.Currency, x.Method, x.ConfigID))
		f.Refunds = append(f.Refunds, financeengine.Refund{UserID: x.UserID, Method: x.Method, Purpose: x.Purpose, Subject: x.Subject, Amount: x.Amount, At: x.At})
	}
	for _, x := range created {
		f := out.at(currency(x.Currency, x.Method, x.ConfigID))
		c := f.Created[x.Method]
		f.Created[x.Method] = financeengine.CreatedOrders{Created: c.Created + x.Created, Paid: c.Paid + x.Paid}
	}
	for _, x := range flows {
		out.wallet = append(out.wallet, financeengine.WalletFlow{Day: w.DayIndex(x.Date), Type: x.Type, Out: x.Out, Count: x.Count, Cash: x.Cash, Bonus: x.Bonus})
	}
	return out, nil
}

func (s *FinanceService) returning(ctx context.Context, appID int64, before time.Time, f *financeengine.Facts) error {
	seen := map[int64]struct{}{}
	users := make([]int64, 0, len(f.Orders))
	for _, o := range f.Orders {
		if _, ok := seen[o.UserID]; !ok && o.UserID > 0 {
			seen[o.UserID] = struct{}{}
			users = append(users, o.UserID)
		}
	}
	found, err := s.pg.FinanceReturningPayers(ctx, appID, before, users)
	f.Returning = found
	return err
}

// pickCurrency 默认币种：钱包币种有交易就用它，否则取订单最多的
func pickCurrency(list []financedomain.CurrencyShare, wallet string) string {
	for _, c := range list {
		if c.Code == wallet && c.Orders > 0 {
			return wallet
		}
	}
	if len(list) > 0 {
		return list[0].Code
	}
	return wallet
}

func (s *FinanceService) build(ctx context.Context, appID int64, w, c *reportengine.Window, compare, code, wallet string, settings financedomain.Settings) (*financedomain.Report, error) {
	resolve, err := s.currencyResolver(ctx, appID)
	if err != nil {
		return nil, err
	}
	var cur, prev *financeFacts
	in := financeengine.Input{Window: w, Compare: c, Settings: settings, Now: s.now(), MethodName: s.payment.MethodLabel}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { cur, err = s.loadFacts(gctx, appID, w, resolve); return })
	g.Go(func() (err error) { prev, err = s.loadFacts(gctx, appID, c, resolve); return })
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if in.ClosingCash, in.ClosingBonus, in.WalletUsers, err = s.pg.FinanceWalletClosing(ctx, appID, w.End()); err != nil {
		return nil, err
	}

	currencies := make([]financedomain.CurrencyShare, 0, len(cur.byCurrency))
	for k, f := range cur.byCurrency {
		share := financedomain.CurrencyShare{Code: k, Orders: int64(len(f.Orders))}
		for _, o := range f.Orders {
			share.Amount += o.Amount + o.Excess
		}
		currencies = append(currencies, share)
	}
	slices.SortFunc(currencies, func(a, b financedomain.CurrencyShare) int {
		if a.Orders != b.Orders {
			return int(b.Orders - a.Orders)
		}
		return strings.Compare(a.Code, b.Code)
	})
	if code == "" {
		code = pickCurrency(currencies, wallet)
	}
	in.Current, in.Previous = cur.at(code), prev.at(code)
	in.Current.Wallet, in.Previous.Wallet = cur.wallet, prev.wallet
	in.WalletIncluded = code == wallet
	if in.WalletIncluded {
		in.Current.BalancePaid, in.Previous.BalancePaid = cur.balancePaid, prev.balancePaid
	}
	if err := s.returning(ctx, appID, w.Start, in.Current); err != nil {
		return nil, err
	}
	if err := s.returning(ctx, appID, c.Start, in.Previous); err != nil {
		return nil, err
	}

	r := financeengine.Compute(in)
	r.Compare, r.Currency, r.Currencies, r.Wallet.Currency = compare, code, currencies, wallet
	users := make([]int64, len(r.Customers.Top))
	for i, x := range r.Customers.Top {
		users[i] = x.UserID
	}
	accounts, err := s.pg.FinanceAccounts(ctx, appID, users)
	if err != nil {
		return nil, err
	}
	for i := range r.Customers.Top {
		a := accounts[r.Customers.Top[i].UserID]
		r.Customers.Top[i].Account, r.Customers.Top[i].Nickname = a[0], a[1]
	}
	if settings.MonthlyTarget > 0 {
		if r.Target, err = s.target(ctx, appID, w.TZ, code, settings, resolve); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// target 本月目标进度。总是看当前自然月，与所选区间无关
func (s *FinanceService) target(ctx context.Context, appID int64, tz, code string, settings financedomain.Settings, resolve func(string, string, int64) string) (*financedomain.Target, error) {
	now := s.now()
	today, err := reportengine.NewWindow(now, now, tz, "")
	if err != nil {
		return nil, err
	}
	first := today.Start.AddDate(0, 0, 1-today.Start.Day())
	w, err := reportengine.NewWindow(first, first.AddDate(0, 1, -1), tz, "")
	if err != nil {
		return nil, err
	}
	facts, err := s.loadFacts(ctx, appID, w, resolve)
	if err != nil {
		return nil, err
	}
	return financeengine.Progress(w, financeengine.NetDaily(w, facts.at(code), settings), financedomain.FromFloat(settings.MonthlyTarget), now), nil
}

// ── 对账检查 ──

// Reconcile 逐项核对订单、退款与钱包流水。days 为回看天数，默认 90
func (s *FinanceService) Reconcile(ctx context.Context, appID int64, days int) (*financedomain.Reconciliation, error) {
	if days <= 0 {
		days = 90
	}
	now := s.now()
	since := now.AddDate(0, 0, -min(days, reconcileMaxDays))
	out := &financedomain.Reconciliation{CheckedAt: now, Checks: make([]financedomain.CheckResult, len(financedomain.CheckLabels))}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(reportParallel)
	for i, item := range financedomain.CheckLabels {
		g.Go(func() error {
			count, amount, samples, err := s.pg.FinanceReconcile(gctx, appID, item.Key, since)
			if err != nil {
				return fmt.Errorf("reconcile %s: %w", item.Key, err)
			}
			out.Checks[i] = financedomain.CheckResult{Key: item.Key, Label: item.Label, Severity: item.Severity, Count: count, Amount: amount, Samples: samples}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	for _, c := range out.Checks {
		out.Issues += c.Count
	}
	return out, nil
}

// ── 导出 ──

// 导出格式
const (
	FinanceXLSX = "xlsx"
	FinanceCSV  = "csv"
	FinancePDF  = "pdf"
)

// 明细数据集
const (
	DatasetOrders  = "orders"
	DatasetRefunds = "refunds"
	DatasetWallet  = "wallet"
	DatasetVip     = "vip"
	// SectionReconcile 只在财务报表里可选
	SectionReconcile = "reconcile"
)

// FinanceFile 一份待下载的文件
type FinanceFile struct {
	Name        string
	ContentType string
	Write       func(io.Writer) error
}

var financeContentTypes = map[string]string{
	FinanceXLSX: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	FinanceCSV:  "text/csv; charset=utf-8",
	FinancePDF:  "application/pdf",
}

func financeFormat(format string, allowed ...string) (string, error) {
	if format == "" {
		format = FinanceXLSX
	}
	if !slices.Contains(allowed, format) {
		return "", apperrors.New(40000, 400, "不支持的导出格式: "+format)
	}
	return format, nil
}

// ExportReport 导出财务报表。sections 为附带的明细，PDF 只含报表与对账结果
func (s *FinanceService) ExportReport(ctx context.Context, appID int64, p FinanceParams, format string, sections []string) (*FinanceFile, error) {
	format, err := financeFormat(format, FinanceXLSX, FinanceCSV, FinancePDF)
	if err != nil {
		return nil, err
	}
	for _, x := range sections {
		if !slices.Contains([]string{DatasetOrders, DatasetRefunds, DatasetWallet, DatasetVip, SectionReconcile}, x) {
			return nil, apperrors.New(40000, 400, "不支持的导出内容: "+x)
		}
	}
	app, err := s.app(ctx, appID)
	if err != nil {
		return nil, err
	}
	w, _, err := s.windows(p)
	if err != nil {
		return nil, err
	}
	r, err := s.Report(ctx, appID, p)
	if err != nil {
		return nil, err
	}
	meta := s.bookMeta(ctx, app, w.Loc, r.Currency)
	var check *financedomain.Reconciliation
	if slices.Contains(sections, SectionReconcile) {
		if check, err = s.Reconcile(ctx, appID, int(s.now().Sub(w.Start).Hours()/24)+1); err != nil {
			return nil, err
		}
	}
	file := &FinanceFile{ContentType: financeContentTypes[format],
		Name: fmt.Sprintf("%s-财务报表-%s-%s.%s", safeFileName(app.Name), compactDate(r.Window.From), compactDate(r.Window.To), format)}
	switch format {
	case FinancePDF:
		if s.payment.receipts == nil {
			return nil, apperrors.New(50390, 503, "PDF 暂时无法生成，请改用 Excel")
		}
		file.Write = func(out io.Writer) error {
			data, err := s.payment.receipts.RenderReport(financePDF(meta, r, check))
			if err != nil {
				return err
			}
			_, err = out.Write(data)
			return err
		}
	case FinanceCSV:
		file.Write = func(out io.Writer) error {
			return financebook.WriteCSV(out, w.Loc, financebook.ReportDatasets(r)...)
		}
	default:
		start, end := w.Start, w.End()
		last := end.Add(-time.Microsecond) // 流水筛选是闭区间
		var details []financebook.Dataset
		for _, x := range sections {
			var d financebook.Dataset
			switch x {
			case DatasetOrders:
				d, err = s.orderDataset(ctx, appID, paymentdomain.OrderFilter{Status: "paid", Start: &start, End: &end, ByPaidAt: true}, financeSheetRows)
			case DatasetRefunds:
				d, err = s.refundDataset(ctx, appID, paymentdomain.RefundListQuery{Status: paymentdomain.RefundSuccess, Start: &start, End: &end, BySettledAt: true}, financeSheetRows)
			case DatasetWallet:
				d = s.walletDataset(ctx, appID, walletdomain.AdminListQuery{Start: &start, End: &last}, financeSheetRows)
			case DatasetVip:
				d = s.vipDataset(ctx, appID, 0, &start, &end, financeSheetRows)
			default:
				continue
			}
			if err != nil {
				return nil, err
			}
			details = append(details, d)
		}
		file.Write = func(out io.Writer) error {
			return financebook.Write(out, financebook.Report{Meta: meta, Report: r, Reconciliation: check, Details: details})
		}
	}
	return file, nil
}

func (s *FinanceService) bookMeta(ctx context.Context, app *appdomain.App, loc *time.Location, currency string) financebook.Meta {
	return financebook.Meta{App: app.Name, Brand: s.payment.platformBrand(ctx), Currency: currency, GeneratedAt: s.now(), Loc: loc}
}

// FinanceListQuery 明细导出的筛选，与各列表页同一套
type FinanceListQuery struct {
	Dataset   string
	Format    string
	TimeZone  string
	Status    string
	Method    string
	Keyword   string
	Type      string
	Direction string
	UserID    int64
	Start     *time.Time // 含
	End       *time.Time // 不含
}

// ExportList 按列表页的筛选导出明细
func (s *FinanceService) ExportList(ctx context.Context, appID int64, q FinanceListQuery) (*FinanceFile, error) {
	format, err := financeFormat(q.Format, FinanceXLSX, FinanceCSV)
	if err != nil {
		return nil, err
	}
	app, err := s.app(ctx, appID)
	if err != nil {
		return nil, err
	}
	tz := q.TimeZone
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, apperrors.New(40000, 400, "无效的时区: "+tz)
	}
	limit := financeSheetRows
	if format == FinanceCSV {
		limit = financeCSVRows
	}
	var d financebook.Dataset
	switch q.Dataset {
	case DatasetOrders:
		d, err = s.orderDataset(ctx, appID, paymentdomain.OrderFilter{Status: q.Status, Method: q.Method, Keyword: q.Keyword, UserID: q.UserID, Start: q.Start, End: q.End}, limit)
	case DatasetRefunds:
		d, err = s.refundDataset(ctx, appID, paymentdomain.RefundListQuery{Status: q.Status, Method: q.Method, Keyword: q.Keyword, Start: q.Start, End: q.End}, limit)
	case DatasetWallet:
		var last *time.Time
		if q.End != nil {
			t := q.End.Add(-time.Microsecond)
			last = &t
		}
		d = s.walletDataset(ctx, appID, walletdomain.AdminListQuery{UserID: q.UserID, Type: q.Type, Direction: q.Direction, Keyword: q.Keyword, Start: q.Start, End: last}, limit)
	case DatasetVip:
		d = s.vipDataset(ctx, appID, q.UserID, q.Start, q.End, limit)
	default:
		return nil, apperrors.New(40000, 400, "不支持的导出内容: "+q.Dataset)
	}
	if err != nil {
		return nil, err
	}
	now := s.now().In(loc)
	period := "全部时间"
	if q.Start != nil || q.End != nil {
		from, to := "最早", "至今"
		if q.Start != nil {
			from = q.Start.In(loc).Format(time.DateOnly)
		}
		if q.End != nil {
			to = q.End.Add(-time.Microsecond).In(loc).Format(time.DateOnly)
		}
		period = from + " 至 " + to
	}
	return &FinanceFile{
		ContentType: financeContentTypes[format],
		Name:        fmt.Sprintf("%s-%s-%s.%s", safeFileName(app.Name), d.Name, now.Format("20060102-1504"), format),
		Write: func(out io.Writer) error {
			if format == FinanceCSV {
				return financebook.WriteCSV(out, loc, d)
			}
			return financebook.WriteDatasets(out, s.bookMeta(ctx, app, loc, ""), fmt.Sprintf("%s    %s    %s", app.Name, period, tz), d)
		},
	}, nil
}

func (s *FinanceService) orderDataset(ctx context.Context, appID int64, f paymentdomain.OrderFilter, limit int) (financebook.Dataset, error) {
	resolve, err := s.currencyResolver(ctx, appID)
	return financebook.Dataset{
		Name: "订单明细", Title: "订单明细", Limit: limit,
		Columns: []financebook.Column{
			{Title: "订单号", Width: 28}, {Title: "渠道单号", Width: 30}, {Title: "账号", Width: 18}, {Title: "用户 ID", Width: 10, Kind: financebook.Int},
			{Title: "商品", Width: 26}, {Title: "用途", Width: 11}, {Title: "支付方式", Width: 14}, {Title: "币种", Width: 7}, {Title: "状态", Width: 10},
			{Title: "原价", Width: 13, Kind: financebook.Money, Sum: true}, {Title: "优惠", Width: 12, Kind: financebook.Money, Sum: true},
			{Title: "订单金额", Width: 13, Kind: financebook.Money, Sum: true}, {Title: "实付", Width: 13, Kind: financebook.Money, Sum: true},
			{Title: "已退款", Width: 12, Kind: financebook.Money, Sum: true}, {Title: "手续费（估算）", Width: 14, Kind: financebook.Money, Sum: true},
			{Title: "下单时间", Width: 20, Kind: financebook.Time}, {Title: "付款时间", Width: 20, Kind: financebook.Time},
		},
		Each: func(yield func([]any) error) error {
			app, err := s.app(ctx, appID)
			if err != nil {
				return err
			}
			settings := financeSettings(app)
			return s.pg.FinanceOrderRecords(ctx, appID, f, limit+1, func(x financedomain.OrderRecord) error {
				status := financedomain.StatusLabel(x.Status)
				if x.RefundStatus != "none" && x.RefundStatus != "" {
					status = financedomain.StatusLabel(x.RefundStatus)
				}
				var fee financedomain.Cents
				if x.Status == "paid" {
					fee = settings.Fee(x.Method, x.Paid)
				}
				return yield([]any{x.OrderNo, x.ProviderOrderNo, x.Account, x.UserID, x.Subject, financedomain.PurposeLabel(x.Purpose),
					s.payment.MethodLabel(x.Method), resolve(x.Currency, x.Method, x.ConfigID), status, x.Original, x.Discount, x.Amount, x.Paid, x.Refunded, fee, x.CreatedAt, x.PaidAt})
			})
		},
	}, err
}

func (s *FinanceService) refundDataset(ctx context.Context, appID int64, q paymentdomain.RefundListQuery, limit int) (financebook.Dataset, error) {
	resolve, err := s.currencyResolver(ctx, appID)
	return financebook.Dataset{
		Name: "退款明细", Title: "退款明细", Limit: limit,
		Columns: []financebook.Column{
			{Title: "退款单号", Width: 28}, {Title: "订单号", Width: 28}, {Title: "渠道退款单号", Width: 28}, {Title: "账号", Width: 18},
			{Title: "支付方式", Width: 14}, {Title: "币种", Width: 7}, {Title: "金额", Width: 13, Kind: financebook.Money, Sum: true},
			{Title: "状态", Width: 10}, {Title: "权益回收", Width: 11}, {Title: "原因", Width: 28}, {Title: "操作人", Width: 16},
			{Title: "申请时间", Width: 20, Kind: financebook.Time}, {Title: "退款时间", Width: 20, Kind: financebook.Time},
		},
		Each: func(yield func([]any) error) error {
			reversal := map[string]string{"none": "无需回收", "done": "已回收", "skipped": "未回收", "failed": "回收失败"}
			return s.pg.FinanceRefundRecords(ctx, appID, q, limit+1, func(x financedomain.RefundRecord) error {
				return yield([]any{x.RefundNo, x.OrderNo, x.ProviderRefundNo, x.Account, s.payment.MethodLabel(x.Method), resolve(x.Currency, x.Method, x.ConfigID),
					x.Amount, financedomain.RefundLabel(x.Status), reversal[x.Reversal], x.Reason, x.Operator, x.CreatedAt, x.RefundedAt})
			})
		},
	}, err
}

func (s *FinanceService) walletDataset(ctx context.Context, appID int64, q walletdomain.AdminListQuery, limit int) financebook.Dataset {
	return financebook.Dataset{
		Name: "钱包流水", Title: "钱包流水", Limit: limit,
		Columns: []financebook.Column{
			{Title: "流水号", Width: 28}, {Title: "账号", Width: 18}, {Title: "用户 ID", Width: 10, Kind: financebook.Int}, {Title: "类型", Width: 14}, {Title: "标题", Width: 24},
			{Title: "变动", Width: 13, Kind: financebook.Money, Sum: true}, {Title: "其中赠送", Width: 12, Kind: financebook.Money, Sum: true},
			{Title: "变动前", Width: 13, Kind: financebook.Money}, {Title: "变动后", Width: 13, Kind: financebook.Money},
			{Title: "关联订单", Width: 28}, {Title: "操作人", Width: 16}, {Title: "备注", Width: 28}, {Title: "时间", Width: 20, Kind: financebook.Time},
		},
		Each: func(yield func([]any) error) error {
			return s.pg.FinanceWalletRecords(ctx, appID, q, limit+1, func(x financedomain.WalletRecord) error {
				return yield([]any{x.TransactionNo, x.Account, x.UserID, financedomain.WalletLabel(x.Type, x.Amount < 0), x.Title, x.Amount, x.Bonus,
					x.Before, x.After, x.OrderNo, x.Operator, x.Remark, x.CreatedAt})
			})
		},
	}
}

func (s *FinanceService) vipDataset(ctx context.Context, appID, userID int64, start, end *time.Time, limit int) financebook.Dataset {
	return financebook.Dataset{
		Name: "会员开通", Title: "会员开通记录", Limit: limit,
		Columns: []financebook.Column{
			{Title: "记录号", Width: 28}, {Title: "账号", Width: 18}, {Title: "用户 ID", Width: 10, Kind: financebook.Int}, {Title: "套餐", Width: 20}, {Title: "时长（天）", Width: 11},
			{Title: "来源", Width: 14}, {Title: "金额", Width: 13, Kind: financebook.Money, Sum: true}, {Title: "关联订单", Width: 28},
			{Title: "开通时间", Width: 20, Kind: financebook.Time}, {Title: "撤销时间", Width: 20, Kind: financebook.Time},
		},
		Each: func(yield func([]any) error) error {
			return s.pg.FinanceVipRecords(ctx, appID, userID, start, end, limit+1, func(x financedomain.VipRecord) error {
				days := fmt.Sprint(x.Days)
				if x.Lifetime {
					days = "永久"
				}
				return yield([]any{x.TransactionNo, x.Account, x.UserID, x.Plan, days, s.vipChannelLabel(x.Channel), x.Amount, x.OrderNo, x.CreatedAt, x.RevokedAt})
			})
		},
	}
}

// vipChannelLabel 会员来源：发放渠道有固定叫法，其余是支付方式
func (s *FinanceService) vipChannelLabel(channel string) string {
	if v := financedomain.VipChannelLabel(channel); v != "" {
		return v
	}
	return s.payment.MethodLabel(channel)
}

func compactDate(s string) string { return strings.ReplaceAll(s, "-", "") }

// safeFileName 去掉文件名里各系统不允许的字符
func safeFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" {
		return "应用"
	}
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	return name
}
