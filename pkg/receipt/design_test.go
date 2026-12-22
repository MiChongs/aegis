package receipt

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// 穷举渲染器真正画出来的每一组「文字色 / 底色」，逐组核对 WCAG 小字门槛 4.5:1。
// 新增一处上色时这里也要补一行。
func TestPaletteMeetsContrastRequirements(t *testing.T) {
	pairs := map[string][2]rgb{
		"正文 / 白底":       {colorInk, colorWhite},
		"说明 / 白底":       {colorMuted, colorWhite},
		"正文 / 票头":       {colorInk, colorTicket},
		"标签 / 票头":       {colorMuted, colorTicket},
		"主金额 / 票头":      {colorAccent, colorTicket},
		"品牌首字 / 品牌标记":   {colorWhite, colorAccent},
		"徽标 已支付":        {tonePaid.text, tonePaid.fill},
		"徽标 退款":         {toneRefund.text, toneRefund.fill},
		"徽标 失败":         {toneFailed.text, toneFailed.fill},
		"徽标 待处理":        {toneNeutral.text, toneNeutral.fill},
		"退款状态 已退款 / 白底": {toneRefund.text, colorWhite},
		"退款状态 失败 / 白底":  {toneFailed.text, colorWhite},
		"退款状态 处理中 / 白底": {toneNeutral.text, colorWhite},
	}
	for name, pair := range pairs {
		if ratio := contrastRatio(pair[0], pair[1]); ratio < 4.5 {
			t.Errorf("%s 对比度 %.2f，低于 4.5", name, ratio)
		}
	}
}

// contrastRatio WCAG 相对对比度（1:1 ~ 21:1）。
func contrastRatio(a, b rgb) float64 {
	luminance := func(c rgb) float64 {
		channel := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(c.r) + 0.7152*channel(c.g) + 0.0722*channel(c.b)
	}
	hi, lo := luminance(a), luminance(b)
	return (max(hi, lo) + 0.05) / (min(hi, lo) + 0.05)
}

func TestTicketPathStaysInsideBounds(t *testing.T) {
	const x, y, w, h = 40.0, 100.0, 300.0, 150.0
	for _, radius := range []float64{0, 12, 400} {
		for _, p := range ticketPath(x, y, w, h, radius, y+80, 6.5) {
			if p.X < x-0.01 || p.X > x+w+0.01 || p.Y < y-0.01 || p.Y > y+h+0.01 {
				t.Fatalf("半径 %.0f：顶点 (%.2f, %.2f) 越界", radius, p.X, p.Y)
			}
		}
	}
}

// 有核验地址就必须真的画出二维码。只断言「没报错」不够：画了零个模块同样不会报错。
func TestVerifyURLProducesVectorQRCode(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	rects := func(url string) int {
		doc := sampleDocument()
		doc.VerifyURL = url
		res, err := r.Render(doc, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(strings.Join(pdfStreams(res.PDF), "\n"), " re ")
	}
	// 装得下核验地址的二维码至少 29×29 模块，暗模块通常在 300 个以上
	if delta := rects("https://example.com/receipts/R-2026-000128") - rects(""); delta < 200 {
		t.Fatalf("二维码只多画了 %d 个矩形", delta)
	}
}

func TestBrandInitial(t *testing.T) {
	for input, want := range map[string]string{"Aegis": "A", "  acme": "A", "示例商户": "示", "": "", "Ωmega": "Ω"} {
		if got := brandInitial(input); got != want {
			t.Errorf("brandInitial(%q) = %q，期望 %q", input, got, want)
		}
	}
}

// 避头尾：标点不落在行首，前括号不落在行尾，拉丁单词不从中间断开。
func TestWrapFollowsCJKLineBreakRules(t *testing.T) {
	c := newCanvas(nil, newTestRenderer(t, FontConfig{}).fonts)
	st := styleBody
	const text = "优先技术支持服务（季度），含「专属顾问」与 dedicated architect 评审；全年有效。"
	for width := 40.0; width < 260; width += 3 {
		lines := c.wrap(text, width, st)
		if got := strings.ReplaceAll(strings.Join(lines, ""), " ", ""); got != strings.ReplaceAll(text, " ", "") {
			t.Fatalf("宽 %.0f：折行丢字 %q", width, got)
		}
		for _, line := range lines {
			if w := c.width(line, st); w > width+0.01 {
				t.Errorf("宽 %.0f：%q 实宽 %.1f", width, line, w)
			}
			runes := []rune(line)
			if strings.ContainsRune(noLineStart, runes[0]) || (len(runes) > 1 && strings.ContainsRune(noLineEnd, runes[len(runes)-1])) {
				t.Errorf("宽 %.0f：%q 违反避头尾", width, line)
			}
		}
		if width > 60 && !strings.Contains(strings.Join(lines, "|"), "dedicated") {
			t.Errorf("宽 %.0f：单词被劈开 %q", width, lines)
		}
	}
	// 超长单号没有可断点，必须硬断而不是溢出
	if lines := c.wrap(strings.Repeat("9", 80), 100, st); len(lines) < 4 {
		t.Errorf("长单号未硬断：%q", lines)
	}
}

// 用户数据会原样走到排版层：控制字符、双向覆盖符与表情不能影响版面，也不能印成占位符。
func TestShapeSanitizesUserText(t *testing.T) {
	c := newCanvas(nil, newTestRenderer(t, FontConfig{DisableSystemScan: true}).fonts)
	for input, want := range map[string]string{
		"小明🎉":              "小明",
		"👨‍👩‍👧":            "",
		"a\u202Ecba\u202C": "acba",
		"第一行\n第二行\x00":     "第一行 第二行",
		"e\u0301":          "é",
	} {
		if got := c.printable(input); got != want {
			t.Errorf("printable(%q) = %q，期望 %q", input, got, want)
		}
	}
	if len(c.missing) != 0 {
		t.Errorf("符号不该计入缺字：%q", c.missing)
	}
	// 真正画不出来的文字要看得见，并如实上报
	if got := c.printable("ก"); got != string(missingMark) || len(c.missing) != 1 {
		t.Errorf("缺字处理异常：%q %v", got, c.missing)
	}
}

// 全是表情的昵称等于没有昵称，付款方应显示「访客」而不是空白。
func TestEmojiOnlyNameFallsBackToGuest(t *testing.T) {
	r := newTestRenderer(t, FontConfig{DisableSystemScan: true})
	doc := typicalDocument()
	doc.Customer = Party{Name: "🎉🎉"}
	res, err := r.Render(doc, Options{LocalePrefs: []string{"zh-Hans"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(allText(res.PDF), "访客") {
		t.Error("付款方留成了空白")
	}
}

// 极端金额与超长名称在每种语言下都不能越界或互相压住。
func TestExtremeContentStaysInLayout(t *testing.T) {
	r := newTestRenderer(t, FontConfig{DisableSystemScan: true})
	doc := sampleDocument()
	doc.Brand = strings.Repeat("超长品牌名称", 20)
	doc.Issuer.Name = strings.Repeat("LongMerchantName", 20)
	doc.Customer.Name = strings.Repeat("很长的昵称", 30)
	doc.Items[0].Name = strings.Repeat("W", 200)
	doc.OrderNo = strings.Repeat("9", 120)
	doc.Payment.ProviderOrderNo = strings.Repeat("ABC", 60)
	doc.Total = money("98765432109876.50")
	doc.Notes = []Note{{Text: strings.Repeat("备注内容。", 400)}}
	for _, info := range r.Locales() {
		res, err := r.Render(doc, Options{LocalePrefs: []string{info.Tag}})
		if err != nil {
			t.Fatal(err)
		}
		assertWithinMargins(t, r, info.Tag, res.PDF)
	}
}

// 文件属性是最容易被忽略的泄漏点：只允许出现凭证自身的信息。
func TestPDFMetadataCarriesOnlyReceiptIdentity(t *testing.T) {
	r := newTestRenderer(t, FontConfig{})
	doc := typicalDocument()
	doc.Brand = "Acme"
	res, err := r.Render(doc, Options{LocalePrefs: []string{"en"}})
	if err != nil {
		t.Fatal(err)
	}
	raw := string(res.PDF)
	info := raw[strings.LastIndex(raw, "/Info"):]
	hex := func(s string) string {
		var b strings.Builder
		for _, ch := range s {
			fmt.Fprintf(&b, "%04X", ch)
		}
		return b.String()
	}
	upper := strings.ToUpper(info)
	if !strings.Contains(upper, hex("Acme")) {
		t.Errorf("缺少品牌：%s", info)
	}
	for _, leaked := range []string{"Aegis", "gopdf", doc.Payment.ProviderOrderNo} {
		if strings.Contains(upper, hex(leaked)) || strings.Contains(strings.ToLower(info), strings.ToLower(leaked)) {
			t.Errorf("文件属性里出现了 %q：%s", leaked, info)
		}
	}
	// 内嵌字体的族名也会写进文件
	for _, match := range baseFontPattern.FindAllStringSubmatch(raw, -1) {
		if strings.Contains(strings.ToLower(match[1]), "aegis") {
			t.Errorf("字体名带有系统名称：%s", match[1])
		}
	}
}
