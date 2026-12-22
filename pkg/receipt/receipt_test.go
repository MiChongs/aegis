package receipt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// money / qty / one 让上面的明细表读起来是一张账单，而不是一屏 decimal.RequireFromString。
func money(value string) decimal.Decimal { return decimal.RequireFromString(value) }
func qty(value int64) decimal.Decimal    { return decimal.NewFromInt(value) }

var one = decimal.NewFromInt(1)

func sampleDocument() Document {
	paidAt := time.Date(2026, 3, 21, 10, 30, 0, 0, time.UTC)
	refundAt := time.Date(2026, 3, 25, 9, 0, 0, 0, time.UTC)
	refundAt2 := time.Date(2026, 3, 27, 14, 20, 0, 0, time.UTC)
	return Document{
		Type:     TypeReceipt,
		Status:   StatusPartiallyRefunded,
		Number:   "R-2026-000128",
		OrderNo:  "P120260321103000123456",
		IssuedAt: time.Date(2026, 3, 26, 8, 0, 0, 0, time.UTC),
		Brand:    "Aegis",
		Issuer: Party{
			Name:  "示例商户 Example Merchant",
			Lines: []string{"上海市浦东新区世纪大道 100 号", "support@example.com"},
		},
		Customer: Party{
			Name:       "张三 Zhang San",
			Subtitle:   "z***n",
			Email:      "z***n@example.com",
			CustomerID: "8421907356120934",
		},
		Currency: "CNY",
		// 明细刻意做出差异，让样张能压到版式的各个角落：
		// 数量为 1 与不为 1、有描述与无描述、超长品名（触发折行）、
		// 中英混排（触发字体选择）、小数与整数单价。
		Items: []LineItem{
			{Name: "黄金会员 12 个月", Description: "Gold membership · 365 days · 含 2000 赠送积分",
				Quantity: one, UnitPrice: money("1288.00"), Amount: money("1288.00")},
			{Name: "积分补充包 500 分", Description: "Points top-up pack · 500 points each",
				Quantity: qty(3), UnitPrice: money("99.90"), Amount: money("299.70")},
			{Name: "短信通知包 10,000 条", Description: "SMS notification bundle · 有效期 12 个月",
				Quantity: qty(2), UnitPrice: money("168.00"), Amount: money("336.00")},
			{Name: "对象存储扩容 100 GB", Description: "Object storage add-on · 按月计费",
				Quantity: qty(6), UnitPrice: money("29.00"), Amount: money("174.00")},
			{Name: "独立应用坐席", Description: "Additional application seat",
				Quantity: qty(5), UnitPrice: money("49.90"), Amount: money("249.50")},
			// 无描述：验证行高按实际内容收缩，而不是恒定两行
			{Name: "自定义域名与证书托管",
				Quantity: one, UnitPrice: money("128.00"), Amount: money("128.00")},
			// 超长品名：验证描述列折行且不挤压右侧金额列
			{Name: "优先技术支持服务（季度）· 7×24 小时响应 · 专属技术顾问 · 季度架构评审",
				Description: "Priority support (quarterly) · 24/7 response · dedicated solution architect",
				Quantity:    one, UnitPrice: money("899.00"), Amount: money("899.00")},
			{Name: "数据导出与合规报表", Description: "Data export & compliance report",
				Quantity: one, UnitPrice: money("259.00"), Amount: money("259.00")},
		},
		// 以下四个数字必须与明细自洽：
		// 小计 3633.20 − 优惠 333.20 + 税额 198.00 = 合计 3498.00。
		// 一份加不起来的样张会让整个版式评审失去意义，改明细时务必一起改。
		Discount:      money("333.20"),
		TaxRate:       decimal.RequireFromString("0.06"),
		TaxAmount:     money("198.00"),
		Total:         money("3498.00"),
		RefundedTotal: money("435.90"),
		Payment: PaymentInfo{
			MethodKey:       "alipay_native",
			ProviderOrderNo: "2026032122001489121234567890",
			PaidAt:          &paidAt,
		},
		// 两笔退款：验证退款表的多行渲染
		Refunds: []RefundInfo{
			{Number: "RF20260325000001", Amount: money("336.00"), Status: "success", At: &refundAt},
			{Number: "RF20260325000002", Amount: money("99.90"), Status: "success", At: &refundAt2},
		},
		Metadata: []KeyValue{
			{Key: "meta.purpose", ValueKey: "purpose.vip_purchase"},
			{Key: "meta.plan", Value: "黄金会员"},
			{Key: "meta.duration", CountKey: "meta.days", Count: 365},
		},
		Notes:     []Note{{Key: "notes.partiallyRefunded"}},
		VerifyURL: "https://example.com/receipts/R-2026-000128",
	}
}

func newTestRenderer(t *testing.T, cfg FontConfig) *Renderer {
	t.Helper()
	r, err := NewRenderer(Config{Fonts: cfg})
	if err != nil {
		t.Fatalf("构造渲染器失败：%v", err)
	}
	return r
}

// 样张上的数字必须真的加得起来。
//
// 这是给「以后有人往明细里加一行却忘了改合计」准备的：
// 一份自己都对不上账的样张会让整个版式评审失去意义 —— 评审的人会先怀疑代码算错了。
func TestSampleDocumentArithmeticIsConsistent(t *testing.T) {
	doc := sampleDocument()

	sum := decimal.Zero
	for _, item := range doc.Items {
		// 每行自身也要自洽：数量 × 单价 = 金额
		if want := item.UnitPrice.Mul(item.Quantity); !want.Equal(item.Amount) {
			t.Errorf("明细「%s」：%s × %s = %s，但金额写的是 %s",
				item.Name, item.UnitPrice, item.Quantity, want, item.Amount)
		}
		sum = sum.Add(item.Amount)
	}
	if !sum.Equal(doc.Subtotal()) {
		t.Fatalf("小计 %s 与明细合计 %s 不符", doc.Subtotal(), sum)
	}

	want := sum.Sub(doc.Discount).Add(doc.TaxAmount)
	if !want.Equal(doc.Total) {
		t.Errorf("小计 %s − 优惠 %s + 税额 %s = %s，但合计写的是 %s",
			sum, doc.Discount, doc.TaxAmount, want, doc.Total)
	}
	if rate := doc.TaxAmount.Div(sum.Sub(doc.Discount)); rate.Round(4).Cmp(doc.TaxRate.Round(4)) != 0 {
		t.Errorf("税额对应的税率是 %s，与标注的 %s 不符", rate.Round(4), doc.TaxRate)
	}

	refunded := decimal.Zero
	for _, refund := range doc.Refunds {
		refunded = refunded.Add(refund.Amount)
	}
	if !refunded.Equal(doc.RefundedTotal) {
		t.Errorf("退款明细合计 %s 与已退款总额 %s 不符", refunded, doc.RefundedTotal)
	}
	if doc.NetPaid().IsNegative() {
		t.Error("实收净额为负")
	}
}

// 每个内置语言都必须渲染得出来。这条用例是新增语言时的守门人：
// 目录里写错一个键、缺一条复数形式，都会在这里当场失败。
func TestRendersEveryBundledLocale(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	doc := sampleDocument()
	for _, info := range r.Locales() {
		res, err := r.Render(doc, Options{LocalePrefs: []string{info.Tag}, Timezone: time.UTC})
		if err != nil {
			t.Fatalf("%s 渲染失败：%v", info.Tag, err)
		}
		if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) {
			t.Fatalf("%s 输出不是 PDF", info.Tag)
		}
		if res.Pages < 1 {
			t.Fatalf("%s 页数异常：%d", info.Tag, res.Pages)
		}
		assertWithinMargins(t, r, info.Tag, res.PDF)
	}
}

// 默认语言必须是英文：凭证可能寄往任何地方，也可能在没有中日韩字体的容器里生成。
func TestDefaultsToEnglish(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	for _, prefs := range [][]string{nil, {""}, {"xx-YY"}, {"  "}} {
		res, err := r.Render(sampleDocument(), Options{LocalePrefs: prefs})
		if err != nil {
			t.Fatal(err)
		}
		if res.Locale != "en" {
			t.Fatalf("偏好 %q 应回落到 en，实得 %s", prefs, res.Locale)
		}
	}
}

// 内容超过一页时必须自动分页，并且页码占位得到回填。
func TestPaginatesLongDocument(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	doc := sampleDocument()
	doc.Items = nil
	for i := range 40 {
		doc.Items = append(doc.Items, LineItem{
			Name:        fmt.Sprintf("Service subscription line %d", i+1),
			Description: "A deliberately long description used to force the item table across several pages of the document.",
			Quantity:    decimal.NewFromInt(int64(i%3 + 1)),
			UnitPrice:   decimal.RequireFromString("19.90"),
			Amount:      decimal.RequireFromString("19.90").Mul(decimal.NewFromInt(int64(i%3 + 1))),
		})
	}
	res, err := r.Render(doc, Options{LocalePrefs: []string{"en"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages < 2 {
		t.Fatalf("40 行明细应当分页，实得 %d 页", res.Pages)
	}
	assertWithinMargins(t, r, "en/long", res.PDF)
}

// 未支付订单出的是账单而不是收据 —— 给一笔没收到的钱开收据是在伪造凭证。
// 这里验证抬头确实换成了「Invoice」，而不是只看它渲染没报错。
func TestUnpaidOrderRendersAsInvoice(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	doc := sampleDocument()
	doc.Type = TypeInvoice
	doc.Status = StatusPending
	doc.Payment.PaidAt = nil
	doc.Refunds = nil
	doc.RefundedTotal = decimal.Zero
	res, err := r.Render(doc, Options{LocalePrefs: []string{"en"}})
	if err != nil {
		t.Fatal(err)
	}
	text := allText(res.PDF)
	if !strings.Contains(text, "Invoice") {
		t.Error("抬头未换成账单")
	}
	if strings.Contains(text, "Receipt") {
		t.Error("未支付的单子上不该出现「收据」字样")
	}
	if !strings.Contains(text, "Unpaid") {
		t.Error("状态徽标未标出未支付")
	}
}

// 一份典型收据（单条明细、无退款无附注）必须一页装得下。
// 这是版式松紧的下限：常见场景多印一张纸，成本会乘以订单量。
func TestTypicalReceiptFitsOnePage(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	doc := typicalDocument()

	for _, tag := range []string{"en", "zh-Hans", "ru", "ja"} {
		res, err := r.Render(doc, Options{LocalePrefs: []string{tag}, Timezone: time.UTC})
		if err != nil {
			t.Fatalf("%s：%v", tag, err)
		}
		if res.Pages != 1 {
			t.Errorf("%s：典型收据用了 %d 页", tag, res.Pages)
		}
	}
}

// 语言目录必须键完整：以英文为基准，任何一个语言少一条键都会在凭证上露出原始 key。
func TestLocaleCatalogsAreKeyComplete(t *testing.T) {
	base := loadCatalogKeys(t, "en")
	entries, err := localeFS.ReadDir("locales")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		tag := strings.TrimSuffix(entry.Name(), ".json")
		if tag == "en" {
			continue
		}
		keys := loadCatalogKeys(t, tag)
		var missing, extra []string
		for key := range base {
			if _, ok := keys[key]; !ok {
				missing = append(missing, key)
			}
		}
		for key := range keys {
			if _, ok := base[key]; !ok {
				extra = append(extra, key)
			}
		}
		if len(missing) > 0 {
			t.Errorf("%s 缺少 %d 条译文：%v", tag, len(missing), missing)
		}
		if len(extra) > 0 {
			t.Errorf("%s 有 %d 条英文目录里没有的键（多半是拼写错误）：%v", tag, len(extra), extra)
		}
	}
}

func loadCatalogKeys(t *testing.T, tag string) map[string]struct{} {
	t.Helper()
	raw, err := localeFS.ReadFile("locales/" + tag + ".json")
	if err != nil {
		t.Fatalf("读取 %s 目录失败：%v", tag, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析 %s 目录失败：%v", tag, err)
	}
	keys := make(map[string]struct{}, len(doc))
	for key := range doc {
		if strings.HasPrefix(key, "$") {
			continue
		}
		keys[key] = struct{}{}
	}
	return keys
}

// allText 把整份 PDF 上画出来的文字拼成一段，供内容断言使用。
func allText(pdf []byte) string {
	var b strings.Builder
	for _, runs := range extractPages(pdf) {
		b.WriteString(pageText(runs))
		b.WriteByte('\n')
	}
	return b.String()
}

// ── 版式守卫 ──

func TestNegotiatesFromAcceptLanguageHeader(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	cases := map[string]string{
		"zh-CN,zh;q=0.9,en;q=0.8": "zh-Hans",
		"zh-TW":                   "zh-Hant",
		"ja-JP":                   "ja",
		"pt-BR,pt;q=0.9":          "pt-BR",
		"de-AT":                   "de",
		"xx-YY":                   "en",
	}
	for header, want := range cases {
		// 真实调用的优先级链里夹着空项
		prefs := []string{"", header, "en"}
		res, err := r.Render(sampleDocument(), Options{LocalePrefs: prefs})
		if err != nil {
			t.Fatal(err)
		}
		if res.Locale != want {
			t.Errorf("Accept-Language %q → %s，期望 %s", header, res.Locale, want)
		}
		// 订单列表用 EffectiveLocale 预告语言，必须与真正渲染出来的一致
		if got := r.EffectiveLocale(prefs...); got != res.Locale {
			t.Errorf("%q：预告 %s，实际渲染 %s", header, got, res.Locale)
		}
	}
}

// 没有译文的渠道键显示为「在线支付」：印出原始标识等于公开平台接了哪家通道。
func TestUnknownPaymentMethodIsNotDisclosed(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	doc := sampleDocument()
	doc.Payment.MethodKey = "rainbow_epay"
	res, err := r.Render(doc, Options{LocalePrefs: []string{"zh-Hans"}})
	if err != nil {
		t.Fatal(err)
	}
	text := allText(res.PDF)
	if strings.Contains(text, "rainbow") || !strings.Contains(text, "在线支付") {
		t.Errorf("渠道标识泄漏或缺少兜底文案：%s", text)
	}
}

// ── 版式守卫 ──

// assertWithinMargins 每一段文字都必须完整落在页边距之内，且同一行上的文字互不重叠。
//
// 排版 bug 最常见的两种形态就是「跑到页边外」和「两栏叠在一起」，它们在代码里看不出来，
// 在 PDF 里也不会报错。这里从产物里反解坐标与文字，按真实字宽计算右边缘。
func assertWithinMargins(t *testing.T, r *Renderer, label string, pdf []byte) {
	t.Helper()
	pages := extractPages(pdf)
	if len(pages) == 0 {
		t.Fatalf("%s：没有还原出任何文字", label)
	}
	c := newCanvas(nil, r.fonts)
	for i, runs := range pages {
		for j, run := range runs {
			right := run.x + c.width(run.text, textStyle{size: run.size, bold: run.bold})
			if run.x < contentLeft-2 || right > contentRight+1 {
				t.Errorf("%s 第 %d 页：%q 横向越界 [%.1f, %.1f]", label, i+1, run.text, run.x, right)
			}
			if run.y < 25 || run.y > pageH-40 {
				t.Errorf("%s 第 %d 页：%q 纵向越界 %.1f", label, i+1, run.text, run.y)
			}
			if j+1 < len(runs) && runs[j+1].y == run.y && runs[j+1].x < right-0.5 {
				t.Errorf("%s 第 %d 页：%q 与 %q 重叠", label, i+1, run.text, runs[j+1].text)
			}
		}
	}
}

// TestWriteSamples 把样张写到 RECEIPT_SAMPLE_DIR，便于人工核对版式。
// 默认跳过 —— 它产出的是给人看的文件，不是断言。
func TestWriteSamples(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("RECEIPT_SAMPLE_DIR"))
	if dir == "" {
		t.Skip("未设置 RECEIPT_SAMPLE_DIR")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := newTestRenderer(t, FontConfig{})
	shanghai := time.FixedZone("CST", 8*3600)
	write := func(name, tag string, doc Document) {
		start := time.Now()
		res, err := r.Render(doc, Options{LocalePrefs: []string{tag}, Timezone: shanghai})
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		path := filepath.Join(dir, name+"_"+tag+".pdf")
		if err := os.WriteFile(path, res.PDF, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s（%d 页，%d 字节，%s）", path, res.Pages, len(res.PDF), time.Since(start).Round(time.Millisecond))
	}

	invoice, credit := typicalDocument(), typicalDocument()
	invoice.Type, invoice.Status, invoice.Payment.PaidAt = TypeInvoice, StatusPending, nil
	invoice.Notes = []Note{{Key: "notes.unpaid"}}
	credit.Type, credit.Status, credit.RefundedTotal = TypeCreditNote, StatusRefunded, credit.Total
	credit.Refunds = []RefundInfo{{Number: "RF20260325000001", Amount: credit.Total, Status: "success", At: credit.Payment.PaidAt}}
	for _, tag := range []string{"en", "zh-Hans"} {
		write("typical", tag, typicalDocument())
		write("invoice", tag, invoice)
		write("credit", tag, credit)
	}
	for _, info := range r.Locales() {
		write("full", info.Tag, sampleDocument())
	}
}

// typicalDocument 日常最常见的一份收据：单条明细、无退款无附注。
func typicalDocument() Document {
	doc := sampleDocument()
	doc.Number = "RCP-P1220260321103000123456"
	doc.Items = doc.Items[:1]
	doc.Discount, doc.TaxAmount, doc.TaxRate = decimal.Zero, decimal.Zero, decimal.Zero
	doc.Total = doc.Items[0].Amount
	doc.Status = StatusPaid
	doc.Refunds, doc.RefundedTotal = nil, decimal.Zero
	doc.Notes, doc.VerifyURL = nil, ""
	return doc
}
