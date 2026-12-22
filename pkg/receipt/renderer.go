package receipt

import (
	"bytes"
	"embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"aegis/pkg/i18n"

	"github.com/shopspring/decimal"
	"github.com/signintech/gopdf"
	"golang.org/x/text/language"
)

//go:embed locales/*.json
var localeFS embed.FS

// DefaultLocale 没有任何语言线索时使用的语言。
var DefaultLocale = language.English

// bundleOnce 消息目录全局装配一次。目录是编译期内嵌的只读数据，没有必要每个渲染器一份。
var (
	bundleOnce sync.Once
	sharedBun  *i18n.Bundle
	bundleErr  error
)

// Bundle 凭证消息目录。对外暴露是为了让接口层能下发「支持哪些语言」。
func Bundle() (*i18n.Bundle, error) {
	bundleOnce.Do(func() {
		sharedBun, bundleErr = i18n.LoadFS(localeFS, "locales", DefaultLocale)
	})
	return sharedBun, bundleErr
}

// Config 渲染器配置。
type Config struct {
	Fonts FontConfig
}

// Renderer 凭证渲染器。构造一次全局复用，可并发调用。
type Renderer struct {
	bundle *i18n.Bundle
	fonts  *fontLibrary
}

// NewRenderer 构造渲染器。字体在第一次用到时才解压，构造本身不占内存。
func NewRenderer(cfg Config) (*Renderer, error) {
	bundle, err := Bundle()
	if err != nil {
		return nil, fmt.Errorf("receipt: 装配消息目录失败：%w", err)
	}
	return &Renderer{bundle: bundle, fonts: &fontLibrary{cfg: cfg.Fonts}}, nil
}

// Locales 支持的语言列表，供接口下发给客户端做语言选择。
func (r *Renderer) Locales() []i18n.LocaleInfo { return r.bundle.Locales() }

// Localizer 取某个语言的本地化器。
//
// 对外暴露是为了让凭证的**周边文案**（邮件正文、通知）复用同一份译文与金额格式：
// 一封写着「您的收据已生成」的中文邮件配一份英文 PDF，是最容易出现也最难解释的错位。
func (r *Renderer) Localizer(tag string) *i18n.Localizer { return r.bundle.For(tag) }

// EffectiveLocale 按偏好协商出凭证将使用的语言，与 Render 的结果恒一致。
func (r *Renderer) EffectiveLocale(prefs ...string) string { return r.bundle.Match(prefs...).String() }

// TitleKey 凭证类型对应的译文键，供外部文案引用同一个标题。
func TitleKey(docType DocType) string { return "doc.type." + string(docType) }

// StatusKey 交易状态对应的译文键。
func StatusKey(status Status) string { return "status." + string(status) }

// MethodLabel 支付方式的展示名。没有译文的键显示为「在线支付」，绝不印出原始渠道标识。
func MethodLabel(loc *i18n.Localizer, methodKey string) string {
	if key := "method." + strings.TrimSpace(methodKey); loc.Has(key) {
		return loc.T(key)
	}
	return loc.T("method.online")
}

// FontStatus 当前字体能力的一行描述，用于启动日志与管理端自检。
func (r *Renderer) FontStatus() string { return r.fonts.describe() }

// CheckFonts 验证显式配置的补充字体能不能用，返回每个问题。没有配置时返回空。
func (r *Renderer) CheckFonts() []error { return r.fonts.checkConfigured() }

// Options 单次渲染的选项。
type Options struct {
	// LocalePrefs 语言偏好，按优先级排列。每一项都按 Accept-Language 语法解析，
	// 因此可以把请求头整段塞进来。全不认识时用默认语言。
	LocalePrefs []string
	// Timezone 凭证上时间的展示时区，nil 为 UTC
	Timezone *time.Location
}

// Result 渲染结果。
type Result struct {
	PDF    []byte
	Locale string
	Pages  int
	// MissingGlyphs 画不出来、被替换成 □ 的字符（已排序）。非空时调用方应当记一条告警。
	MissingGlyphs []rune
}

// sheet 一次渲染的全部上下文。
type sheet struct {
	*canvas
	doc *Document
	loc *i18n.Localizer
	tz  *time.Location
}

// Render 渲染一份凭证。
func (r *Renderer) Render(doc Document, opts Options) (*Result, error) {
	doc.normalize()
	loc := r.bundle.Localizer(r.bundle.Match(opts.LocalePrefs...))
	tz := opts.Timezone
	if tz == nil {
		tz = time.UTC
	}

	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4, Unit: gopdf.UnitPT})

	s := &sheet{canvas: newCanvas(pdf, r.fonts), doc: &doc, loc: loc, tz: tz}
	s.onNewPage = s.drawContinuationHeader

	// 文件属性里同样只放凭证自身的信息：不写生成软件、版本与订单号
	brand := s.brand()
	pdf.SetInfo(gopdf.PdfInfo{
		Title:        s.printable(loc.T(TitleKey(doc.Type)) + " " + doc.Number),
		Author:       brand,
		Creator:      brand,
		Producer:     brand,
		CreationDate: doc.IssuedAt,
	})

	s.newPage()
	s.drawHeader()
	s.drawTicket()
	s.drawParties()
	s.drawItems()
	s.drawTotals()
	s.drawRefunds()
	s.drawDetails()
	s.drawNotes()
	s.drawFooters()
	if s.err != nil {
		return nil, fmt.Errorf("receipt: 排版失败：%w", s.err)
	}

	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return nil, fmt.Errorf("receipt: 输出 PDF 失败：%w", err)
	}
	missing := make([]rune, 0, len(s.missing))
	for ch := range s.missing {
		missing = append(missing, ch)
	}
	slices.Sort(missing)
	return &Result{PDF: buf.Bytes(), Locale: loc.Tag().String(), Pages: s.page, MissingGlyphs: missing}, nil
}

// ── 页首 ──

// brand 抬头处的名字：品牌 → 收款方 → 「商户」。
func (s *sheet) brand() string {
	return firstNonEmpty(s.printable(s.doc.Brand), s.printable(s.doc.Issuer.Name), s.loc.T("party.merchant"))
}

// drawHeader 品牌一行，凭证标题一行，状态徽标与标题同高。
func (s *sheet) drawHeader() {
	const mark = 22.0
	const brandLine = 65.0
	brand := s.brand()
	s.brandMark(contentLeft, brandLine-capCenter(styleBrand)-mark/2, mark, brand)
	s.text(contentLeft+mark+9, brandLine, s.clip(brand, contentWidth-mark-9, 1, styleBrand)[0], styleBrand)

	const titleLine = 122.0
	s.text(contentLeft-1, titleLine, s.loc.T(TitleKey(s.doc.Type)), styleTitle)
	s.pill(contentRight, titleLine-capCenter(styleTitle), s.loc.T(StatusKey(s.doc.Status)), statusTone(s.doc.Status))
	s.y = titleLine + 24
}

// brandMark 品牌首字的圆角方块。只用使用方自己的名字，不复刻任何商标图形。
func (s *sheet) brandMark(x, y, size float64, brand string) {
	st := textStyle{size * 0.54, true, colorWhite}
	s.fillRounded(x, y, size, size, size*0.26, colorAccent)
	s.textCenter(x+size/2, y+size/2+capCenter(st), brandInitial(brand), st)
}

// drawContinuationHeader 续页页眉：说清这是谁的哪份凭证，不重复抬头。
func (s *sheet) drawContinuationHeader() {
	const line = 56.0
	right := s.loc.T("header.continued", i18n.Args{"title": s.loc.T(TitleKey(s.doc.Type)), "number": s.doc.Number})
	s.textRight(contentRight, line, right, styleLabel)
	room := contentWidth - s.width(right, styleLabel) - 20
	s.text(contentLeft, line, s.clip(s.brand(), room, 1, styleHeading)[0], styleHeading)
	s.rule(contentLeft, contentRight, line+12, 0.6, colorHairline)
	s.y = continuationTop
}

// fact 一个「标签在上、值在下」的字段。
type fact struct{ label, value string }

// heroAmount 票头上的主金额：这份文件证明的那一笔钱。
//
// 账单证明的是「该付多少」，退款凭证证明的是「退了多少」，收据是「收了多少」。
func (s *sheet) heroAmount() (string, decimal.Decimal) {
	switch s.doc.Type {
	case TypeInvoice:
		if s.doc.Status == StatusPending {
			return s.loc.T("hero.due"), s.doc.Total
		}
	case TypeCreditNote:
		if s.doc.RefundedTotal.IsPositive() {
			return s.loc.T("hero.refunded"), s.doc.RefundedTotal
		}
		return s.loc.T("hero.refunded"), s.doc.Total
	}
	return s.loc.T("totals.total"), s.doc.Total
}

// drawTicket 票头：上联是金额，撕线以下是对账要用的四个字段。
//
// 扫一眼凭证的人只找这几样东西，因此全部集中在一块有边界的区域里，
// 不必到正文的表格中去找。
func (s *sheet) drawTicket() {
	const padX, stub, gap = 22.0, 78.0, 16.0
	top := s.y

	facts := []fact{
		{s.loc.T("header.number"), s.doc.Number},
		{s.loc.T("header.issuedAt"), s.loc.Date(s.doc.IssuedAt, s.tz)},
	}
	if s.doc.Payment.PaidAt != nil {
		facts = append(facts, fact{s.loc.T("payment.paidAt"), s.loc.DateTime(*s.doc.Payment.PaidAt, s.tz)})
	}
	if s.doc.Payment.MethodKey != "" {
		facts = append(facts, fact{s.loc.T("payment.method"), MethodLabel(s.loc, s.doc.Payment.MethodKey)})
	}

	// 编号最长，独占较宽的一列，其余均分
	inner := contentWidth - 2*padX - gap*float64(len(facts)-1)
	first := inner * 0.36
	rest := (inner - first) / float64(len(facts)-1)
	labels, values := make([][]string, len(facts)), make([][]string, len(facts))
	labelRows, valueRows := 1, 1
	for i, f := range facts {
		w := rest
		if i == 0 {
			w = first
		}
		labels[i], values[i] = s.wrap(f.label, w, styleLabel), s.wrap(f.value, w, styleValue)
		labelRows, valueRows = max(labelRows, len(labels[i])), max(valueRows, len(values[i]))
	}
	const labelLead = 10.0
	facesHeight := 20 + float64(labelRows)*labelLead + 5 + float64(valueRows)*leadSmall + 8
	perf := top + stub
	s.fillPath(ticketPath(contentLeft, top, contentWidth, stub+facesHeight, 12, perf, 6.5), colorTicket)
	s.perforation(contentLeft+18, contentRight-18, perf, colorPerf)

	label, amount := s.heroAmount()
	s.text(contentLeft+padX, top+25, label, styleNote)
	room := contentWidth - 2*padX

	// 部分退款的收据，光看总额会误以为钱都留下了
	if s.doc.Type != TypeCreditNote && s.doc.RefundedTotal.IsPositive() {
		right := contentRight - padX
		s.textRight(right, top+25, s.loc.T("totals.netPaid"), styleNote)
		net, st := s.loc.Money(s.doc.NetPaid(), s.doc.Currency), textStyle{15, true, colorInk}
		s.textRight(right, top+58, net, st)
		room -= s.width(net, st) + 20
	}

	// 符号本身有歧义（¥ 既是人民币也是日元），因此 ISO 代码必须在，但不该与数字抢视线
	money, code := s.loc.Money(amount, s.doc.Currency), ""
	if !strings.Contains(money, s.doc.Currency) {
		code = s.doc.Currency
	}
	hero, unit := styleHero, textStyle{11, true, colorMuted}
	room -= s.width(code, unit) + 7
	if w := s.width(money, hero); w > room {
		hero.size *= room / w
	}
	s.text(contentLeft+padX-1, top+58, money, hero)
	s.text(contentLeft+padX+s.width(money, hero)+7, top+58, code, unit)

	x := contentLeft + padX
	for i := range facts {
		s.lines(x, perf+21, labels[i], labelLead, styleLabel)
		s.lines(x, perf+21+float64(labelRows)*labelLead+5, values[i], leadSmall, styleValue)
		if i == 0 {
			x += first + gap
		} else {
			x += rest + gap
		}
	}
	s.y = top + stub + facesHeight + 32
}

// ── 双方 ──

func (s *sheet) drawParties() {
	const gap = 28.0
	colW := (contentWidth - gap) / 2
	issuer, customer := s.doc.Issuer, s.doc.Customer
	// 名字可能缺（后台建的订单没有用户），也可能净化后什么都不剩（昵称全是表情）
	issuer.Name = firstNonEmpty(s.printable(issuer.Name), s.loc.T("party.merchant"))
	customer.Name = firstNonEmpty(s.printable(customer.Name), s.loc.T("party.guest"))
	left := s.drawParty(contentLeft, colW, s.loc.T("party.issuer"), issuer)
	right := s.drawParty(contentLeft+colW+gap, colW, s.loc.T("party.customer"), customer)
	s.y = max(left, right) + 20
}

func (s *sheet) drawParty(x, width float64, label string, party Party) float64 {
	s.text(x, s.y, label, styleLabel)
	y := s.lines(x, s.y+17, s.clip(party.Name, width, 3, styleName), leadBody, styleName)
	details := append([]string{party.Subtitle, party.Email}, party.Lines...)
	if party.CustomerID != "" {
		details = append(details, s.loc.T("party.customerId", i18n.Args{"id": party.CustomerID}))
	}
	for _, line := range details {
		y = s.lines(x, y, s.wrap(line, width, styleNote), leadSmall, styleNote)
	}
	return y
}

// ── 明细 ──

// itemColumns 明细表的列。全部数量为 1 时不出数量与单价两列：
// 「数量 1 单价 100 金额 100」是把同一件事说三遍。
type itemColumns struct {
	desc, qty, unit float64
	detailed        bool
}

func (s *sheet) itemColumns() itemColumns {
	detailed := slices.ContainsFunc(s.doc.Items, func(item LineItem) bool {
		return !item.Quantity.IsZero() && !item.Quantity.Equal(decimal.NewFromInt(1))
	})
	const amount = 100.0
	if !detailed {
		return itemColumns{desc: contentWidth - amount - 16}
	}
	const qty, unit = 56.0, 96.0
	return itemColumns{desc: contentWidth - amount - qty - unit - 16, qty: contentRight - amount - unit, unit: contentRight - amount, detailed: true}
}

func (s *sheet) drawItems() {
	if len(s.doc.Items) == 0 {
		return
	}
	cols := s.itemColumns()
	s.need(70)
	s.drawItemsHead(cols)
	for i, item := range s.doc.Items {
		name := s.wrap(s.itemName(item), cols.desc, styleBody)
		desc := s.wrap(item.Description, cols.desc, styleNote)
		// 上留白 + 文字 + 下留白；行线画在上一行的底部
		height := 16 + float64(max(len(name), 1)-1)*leadBody + float64(len(desc))*leadSmall + 9
		if s.need(height) {
			s.drawItemsHead(cols)
		} else if i > 0 {
			s.rule(contentLeft, contentRight, s.y, 0.6, colorHairline)
		}
		y := s.y + 16
		s.textRight(contentRight, y, s.loc.Money(item.Amount, s.doc.Currency), styleBody)
		if cols.detailed {
			s.textRight(cols.unit, y, s.loc.Money(item.UnitPrice, s.doc.Currency), styleNote)
			s.textRight(cols.qty, y, trimDecimal(item.Quantity), styleNote)
		}
		next := s.lines(contentLeft, y, name, leadBody, styleBody)
		s.lines(contentLeft, next-leadBody+leadSmall+1, desc, leadSmall, styleNote)
		s.y += height
	}
}

func (s *sheet) drawItemsHead(cols itemColumns) {
	s.text(contentLeft, s.y, s.loc.T("table.description"), styleLabel)
	s.textRight(contentRight, s.y, s.loc.T("table.amount"), styleLabel)
	if cols.detailed {
		s.textRight(cols.unit, s.y, s.loc.T("table.unitPrice"), styleLabel)
		s.textRight(cols.qty, s.y, s.loc.T("table.quantity"), styleLabel)
	}
	s.y += 8
	s.rule(contentLeft, contentRight, s.y, 1, colorRule)
}

// itemName 品名：平台生成的品名走译文键，用户填的走字面值。
// 键存在但没译文时退回字面值 —— 漏一条翻译不该让商品栏变成空白。
func (s *sheet) itemName(item LineItem) string {
	if key := strings.TrimSpace(item.NameKey); key != "" && s.loc.Has(key) {
		return s.loc.T(key)
	}
	return item.Name
}

// ── 汇总 ──

type totalsRow struct {
	label, value string
	color        rgb
	strong       bool
}

func (s *sheet) totalsRows() []totalsRow {
	doc, loc := s.doc, s.loc
	var rows []totalsRow
	if len(doc.Items) > 1 || doc.Discount.IsPositive() || doc.TaxAmount.IsPositive() {
		rows = append(rows, totalsRow{loc.T("totals.subtotal"), loc.Money(doc.Subtotal(), doc.Currency), colorMuted, false})
	}
	if doc.Discount.IsPositive() {
		rows = append(rows, totalsRow{loc.T("totals.discount"), loc.Money(doc.Discount.Neg(), doc.Currency), colorMuted, false})
	}
	if doc.TaxAmount.IsPositive() {
		label := loc.T("totals.tax")
		if doc.TaxRate.IsPositive() {
			label = loc.T("totals.taxWithRate", i18n.Args{"rate": trimDecimal(doc.TaxRate.Shift(2).Round(2))})
		}
		rows = append(rows, totalsRow{label, loc.Money(doc.TaxAmount, doc.Currency), colorMuted, false})
	}
	rows = append(rows, totalsRow{loc.T("totals.total"), loc.MoneyWithCode(doc.Total, doc.Currency), colorInk, true})
	if doc.RefundedTotal.IsPositive() {
		rows = append(rows,
			totalsRow{loc.T("totals.refunded"), loc.Money(doc.RefundedTotal.Neg(), doc.Currency), toneRefund.text, false},
			totalsRow{loc.T("totals.netPaid"), loc.MoneyWithCode(doc.NetPaid(), doc.Currency), colorInk, true})
	}
	return rows
}

func (s *sheet) drawTotals() {
	const width, plain, strong = 250.0, 18.0, 27.0
	const qrSize = 66.0
	rows := s.totalsRows()
	height := 6.0
	for _, row := range rows {
		if row.strong {
			height += strong
		} else {
			height += plain
		}
	}
	url := strings.TrimSpace(s.doc.VerifyURL)
	if url != "" {
		height = max(height, qrSize+26)
	}
	// 表体与汇总之间的分界线跟着汇总走：翻页时不会在上一页留下一条孤线
	s.need(height)
	s.rule(contentLeft, contentRight, s.y, 1, colorRule)
	top := s.y

	if url != "" && s.drawQRCode(contentLeft, top+14, qrSize, url, colorInk) {
		s.text(contentLeft, top+14+qrSize+12, s.loc.T("footer.scanToVerify"), styleFooter)
	}

	left := contentRight - width
	y := top + 1
	for i, row := range rows {
		st, step := textStyle{styleBody.size, false, row.color}, plain
		if row.strong {
			st, step = styleTotal, strong
			if i > 0 {
				s.rule(left, contentRight, y+7, 0.6, colorHairline)
			}
		}
		y += step
		value := s.width(row.value, st)
		s.textRight(contentRight, y, row.value, st)
		// 标签与金额同一行。个别语言的标签偏长，给金额让位
		s.text(left, y, s.clip(row.label, width-value-12, 1, st)[0], st)
	}
	s.y = top + height + 30
}

// ── 退款记录 ──

func (s *sheet) drawRefunds() {
	if !s.doc.HasRefunds() {
		return
	}
	if len(s.doc.Refunds) == 0 {
		s.heading(s.loc.T("refunds.section"), 20)
		text := s.loc.T("refunds.summaryOnly", i18n.Args{"amount": s.loc.Money(s.doc.RefundedTotal, s.doc.Currency)})
		s.y = s.lines(contentLeft, s.y, s.wrap(text, contentWidth, styleValue), leadSmall, styleValue) + 18
		return
	}
	const statusX, dateX = contentLeft + 200, contentLeft + 300
	head := func() {
		s.text(contentLeft, s.y, s.loc.T("refunds.number"), styleLabel)
		s.text(statusX, s.y, s.loc.T("refunds.status"), styleLabel)
		s.text(dateX, s.y, s.loc.T("refunds.at"), styleLabel)
		s.textRight(contentRight, s.y, s.loc.T("refunds.amount"), styleLabel)
		s.y += 8
		s.rule(contentLeft, contentRight, s.y, 0.6, colorRule)
	}
	s.heading(s.loc.T("refunds.section"), 40)
	head()
	for i, refund := range s.doc.Refunds {
		number := s.wrap(refund.Number, statusX-contentLeft-12, styleValue)
		status := s.wrap(s.loc.T("refund.status."+refund.Status), dateX-statusX-8, styleValue)
		height := 23 + float64(max(len(number), len(status), 1)-1)*leadSmall
		if s.need(height) {
			head()
		} else if i > 0 {
			s.rule(contentLeft, contentRight, s.y, 0.6, colorHairline)
		}
		y := s.y + 15
		s.lines(contentLeft, y, number, leadSmall, styleValue)
		s.lines(statusX, y, status, leadSmall, textStyle{styleValue.size, false, refundTone(refund.Status).text})
		if refund.At != nil {
			s.text(dateX, y, s.loc.Date(*refund.At, s.tz), styleValue)
		}
		s.textRight(contentRight, y, s.loc.Money(refund.Amount.Neg(), s.doc.Currency), styleValue)
		s.y += height
	}
	s.y += 28
}

// refundTone 退款单状态 → 配色，与徽标同一套语义。
func refundTone(status string) tone {
	switch status {
	case "success":
		return toneRefund
	case "failed", "closed":
		return toneFailed
	default:
		return toneNeutral
	}
}

// ── 交易信息与备注 ──

func (s *sheet) factValue(kv KeyValue) string {
	switch {
	case kv.CountKey != "":
		return s.loc.Plural(kv.CountKey, int(kv.Count))
	case kv.ValueKey != "":
		return s.loc.T(kv.ValueKey)
	default:
		return kv.Value
	}
}

// drawDetails 两栏的「标签在上、值在下」。
//
// 上下排而不是左右排：俄语、德语的标签比中文长一倍，左右排要么截断标签要么挤压单号，
// 而单号是对账的关键字段，一个字符都不能少。
func (s *sheet) drawDetails() {
	facts := []fact{
		{s.loc.T("payment.orderNo"), s.doc.OrderNo},
		{s.loc.T("payment.transactionId"), s.doc.Payment.ProviderOrderNo},
	}
	for _, kv := range s.doc.Metadata {
		facts = append(facts, fact{s.loc.T(kv.Key), s.factValue(kv)})
	}
	facts = slices.DeleteFunc(facts, func(f fact) bool { return s.printable(f.value) == "" })
	if len(facts) == 0 {
		return
	}
	const gap = 28.0
	colW := (contentWidth - gap) / 2
	s.heading(s.loc.T("payment.section"), 32)
	for row := range slices.Chunk(facts, 2) {
		values := make([][]string, len(row))
		most := 1
		for i, f := range row {
			values[i] = s.wrap(f.value, colW, styleValue)
			most = max(most, len(values[i]))
		}
		height := 13 + float64(most)*leadSmall + 9
		// 最后一行的下留白不参与翻页判断
		s.need(height - 12)
		for i, f := range row {
			x := contentLeft + float64(i)*(colW+gap)
			s.text(x, s.y, s.clip(f.label, colW, 1, styleLabel)[0], styleLabel)
			s.lines(x, s.y+13, values[i], leadSmall, styleValue)
		}
		s.y += height
	}
	s.y += 14
}

func (s *sheet) drawNotes() {
	var lines []string
	for _, note := range s.doc.Notes {
		text := note.Text
		if note.Key != "" {
			text = s.loc.T(note.Key)
		}
		lines = append(lines, s.wrap(text, contentWidth, styleValue)...)
	}
	if len(lines) == 0 {
		return
	}
	s.heading(s.loc.T("notes.section"), 6)
	for _, line := range lines {
		s.need(0)
		s.text(contentLeft, s.y, line, styleValue)
		s.y += leadSmall
	}
}

// heading 区块标题。follow 是标题之后至少要留在同一页的高度，避免标题孤零零落在页尾。
func (s *sheet) heading(title string, follow float64) {
	s.need(20 + follow)
	s.text(contentLeft, s.y, title, styleHeading)
	s.y += 20
}

// ── 页脚 ──

// drawFooters 给每一页补上页脚。总页数在排完之前未知，因此放在最后回到各页去画。
func (s *sheet) drawFooters() {
	note := firstNonEmpty(s.printable(s.doc.FooterNote), s.loc.T("footer.disclaimer"))
	for page := 1; page <= s.page; page++ {
		if err := s.pdf.SetPage(page); err != nil {
			s.fail(err)
			return
		}
		number := s.loc.T("footer.page", i18n.Args{"page": page, "total": s.page})
		s.rule(contentLeft, contentRight, footerRule, 0.6, colorHairline)
		s.textRight(contentRight, footerRule+16, number, styleFooter)
		room := contentWidth - s.width(number, styleFooter) - 24
		s.lines(contentLeft, footerRule+16, s.clip(note, room, 2, styleFooter), 10.5, styleFooter)
	}
}

// ── 小工具 ──

// brandInitial 取品牌名的首字作为标记内容，拉丁字母转大写。
func brandInitial(brand string) string {
	for _, r := range strings.TrimSpace(brand) {
		return strings.ToUpper(string(r))
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// trimDecimal 去掉无意义的尾随零：数量列上「2」比「2.00」好读。
func trimDecimal(value decimal.Decimal) string {
	if value.IsZero() {
		return ""
	}
	return value.String()
}
