package receipt

import (
	"bytes"
	"fmt"
	"math"
	"time"

	"github.com/signintech/gopdf"
)

// 报表排版：与凭证共用字体、配色与图元，内容由调用方给成一段段的指标、图表与表格。
// 这里不认识任何业务字段，数字也都是调用方格式化好的文字。

// Report 一份 PDF 报表
type Report struct {
	Title    string
	Brand    string
	Subtitle []string // 标题下的几行说明
	Figures  []Figure
	Blocks   []Block
	Notes    []string
	Footer   string
	IssuedAt time.Time
}

// Figure 一个指标。Trend > 0 为向好、< 0 为向差、0 为中性，只影响变化文字的颜色
type Figure struct {
	Label  string
	Value  string
	Change string
	Trend  int
}

// Block 一段内容：图表或表格
type Block struct {
	Title string
	Chart *Chart
	Table *Table
}

// Chart 按类目的柱状图，Line 非空时叠加一条折线。单位相同，共用一根纵轴
type Chart struct {
	Labels []string
	Bars   []float64
	Line   []float64
	// BarName / LineName 图例
	BarName, LineName string
}

// Table 表格。Widths 为相对宽度；第一列左对齐，其余默认右对齐，Left 指定的列左对齐
type Table struct {
	Head   []string
	Widths []float64
	Left   []int
	Rows   []Row
}

// Row 一行。Strong 为小计，Total 为合计
type Row struct {
	Cells  []string
	Strong bool
	Total  bool
	// Bar 第一列下面画一条占比条，0~1；0 不画
	Bar float64
}

var (
	colorBar     = rgb{0x7F, 0xA3, 0xC7}
	colorLine    = rgb{0xC8, 0x6A, 0x1B}
	colorPanel   = rgb{0xF5, 0xF7, 0xFA}
	reportGood   = rgb{0x17, 0x66, 0x40}
	reportBad    = rgb{0xA3, 0x2C, 0x22}
	reportRowH   = 21.0
	reportCell   = textStyle{8.5, false, colorInk}
	reportStrong = textStyle{8.5, true, colorInk}
	reportHead   = textStyle{8, true, colorMuted}
)

// RenderReport 渲染报表，返回 PDF 字节
func (r *Renderer) RenderReport(doc Report) ([]byte, error) {
	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4, Unit: gopdf.UnitPT})
	c := newCanvas(pdf, r.fonts)
	brand := firstNonEmpty(c.printable(doc.Brand), "Aegis")
	pdf.SetInfo(gopdf.PdfInfo{Title: c.printable(doc.Title), Author: brand, Creator: brand, Producer: brand, CreationDate: doc.IssuedAt})
	c.onNewPage = func() {
		c.text(contentLeft, 56, c.fit(doc.Title, contentWidth*0.6, styleHeading), styleHeading)
		c.textRight(contentRight, 56, c.fit(doc.Footer, contentWidth*0.38, styleLabel), styleLabel)
		c.rule(contentLeft, contentRight, 68, 0.6, colorHairline)
		c.y = continuationTop
	}
	c.newPage()
	c.reportHeader(doc, brand)
	c.figures(doc.Figures)
	for _, b := range doc.Blocks {
		if b.Chart != nil {
			c.chart(b.Title, b.Chart)
		}
		if b.Table != nil {
			c.table(b.Title, b.Table)
		}
	}
	if len(doc.Notes) > 0 {
		c.need(60)
		c.y += 8
		c.rule(contentLeft, contentRight, c.y, 0.6, colorHairline)
		c.y += 16
		for _, note := range doc.Notes {
			for _, line := range c.wrap(note, contentWidth, styleLabel) {
				c.need(leadSmall)
				c.text(contentLeft, c.y, line, styleLabel)
				c.y += leadSmall
			}
		}
	}
	for page := 1; page <= c.page; page++ {
		if err := pdf.SetPage(page); err != nil {
			return nil, fmt.Errorf("receipt: 写页脚失败：%w", err)
		}
		c.rule(contentLeft, contentRight, footerRule, 0.6, colorHairline)
		c.text(contentLeft, footerRule+16, c.fit(doc.Footer, contentWidth*0.7, styleFooter), styleFooter)
		c.textRight(contentRight, footerRule+16, fmt.Sprintf("%d / %d", page, c.page), styleFooter)
	}
	if c.err != nil {
		return nil, fmt.Errorf("receipt: 排版失败：%w", c.err)
	}
	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return nil, fmt.Errorf("receipt: 输出 PDF 失败：%w", err)
	}
	return buf.Bytes(), nil
}

// fit 单行显示，放不下以省略号收尾
func (c *canvas) fit(s string, width float64, st textStyle) string {
	if lines := c.clip(s, width, 1, st); len(lines) > 0 {
		return lines[0]
	}
	return ""
}

func (c *canvas) reportHeader(doc Report, brand string) {
	const mark = 22.0
	st := textStyle{mark * 0.54, true, colorWhite}
	c.fillRounded(contentLeft, 46, mark, mark, mark*0.26, colorAccent)
	c.textCenter(contentLeft+mark/2, 46+mark/2+capCenter(st), brandInitial(brand), st)
	c.text(contentLeft+mark+9, 46+mark/2+capCenter(styleBrand), c.fit(brand, contentWidth-mark-9, styleBrand), styleBrand)
	title := textStyle{23, true, colorInk}
	c.text(contentLeft-1, 108, c.fit(doc.Title, contentWidth, title), title)
	c.y = 128
	for _, s := range doc.Subtitle {
		c.text(contentLeft, c.y, c.fit(s, contentWidth, styleNote), styleNote)
		c.y += leadSmall
	}
	c.y += 8
}

func (c *canvas) figures(list []Figure) {
	const perRow, gap, h = 4, 8.0, 62.0
	w := (contentWidth - gap*(perRow-1)) / perRow
	for i, f := range list {
		if i%perRow == 0 {
			if i > 0 {
				c.y += h + gap
			}
			c.need(h + gap)
		}
		x := contentLeft + float64(i%perRow)*(w+gap)
		c.fillRounded(x, c.y, w, h, 5, colorPanel)
		c.text(x+10, c.y+17, c.fit(f.Label, w-20, styleLabel), styleLabel)
		value := textStyle{14, true, colorInk}
		for value.size > 8 && c.width(f.Value, value) > w-20 { // 长金额缩小字号，不截断
			value.size -= 0.5
		}
		c.text(x+10, c.y+36, f.Value, value)
		change := textStyle{8, false, colorMuted}
		if f.Trend > 0 {
			change.color = reportGood
		} else if f.Trend < 0 {
			change.color = reportBad
		}
		c.text(x+10, c.y+52, c.fit(f.Change, w-20, change), change)
	}
	if len(list) > 0 {
		c.y += h + 26
	}
}

func (c *canvas) blockTitle(title string) {
	c.text(contentLeft, c.y, title, styleName)
	c.y += 12
}

// niceTicks 覆盖 [lo, hi] 的整齐刻度
func niceTicks(lo, hi float64) []float64 {
	if hi <= lo {
		hi = lo + 1
	}
	raw := (hi - lo) / 4
	unit := math.Pow(10, math.Floor(math.Log10(raw)))
	step := unit * 10
	for _, m := range []float64{1, 2, 2.5, 5} {
		if unit*m >= raw {
			step = unit * m
			break
		}
	}
	var out []float64
	for v := math.Floor(lo/step) * step; ; v += step {
		out = append(out, v)
		if v >= hi {
			return out
		}
	}
}

func axisLabel(v float64) string {
	switch a := math.Abs(v); {
	case a >= 1e8:
		return fmt.Sprintf("%.4g亿", v/1e8)
	case a >= 1e4:
		return fmt.Sprintf("%.4g万", v/1e4)
	}
	return fmt.Sprintf("%.4g", v)
}

func (c *canvas) chart(title string, ch *Chart) {
	const h, axis = 168.0, 40.0
	n := len(ch.Bars)
	if n == 0 {
		return
	}
	c.need(h + 56)
	top := c.y
	c.blockTitle(title)
	// 图例放标题右侧
	x := contentRight
	legend := func(name string, color rgb) {
		if name == "" {
			return
		}
		x -= c.width(name, styleLabel)
		c.text(x, top, name, styleLabel)
		x -= 11
		c.fillRounded(x, top-6, 7, 7, 1.5, color)
		x -= 14
	}
	legend(ch.LineName, colorLine)
	legend(ch.BarName, colorBar)

	lo, hi := 0.0, 0.0
	for _, v := range append(append([]float64{}, ch.Bars...), ch.Line...) {
		lo, hi = min(lo, v), max(hi, v)
	}
	ticks := niceTicks(lo, hi)
	lo, hi = ticks[0], ticks[len(ticks)-1]
	y0 := c.y + 6
	at := func(v float64) float64 { return y0 + h*(hi-v)/(hi-lo) }
	for _, t := range ticks {
		c.rule(contentLeft+axis, contentRight, at(t), 0.4, colorHairline)
		c.textRight(contentLeft+axis-6, at(t)+capCenter(styleFooter), axisLabel(t), styleFooter)
	}
	left, width := contentLeft+axis, contentWidth-axis
	slot := width / float64(n)
	bar := min(slot*0.66, 26)
	center := func(i int) float64 { return left + slot*(float64(i)+0.5) }
	for i, v := range ch.Bars {
		a, b := at(max(v, 0)), at(min(v, 0))
		if b-a > 0.05 {
			c.fillRect(center(i)-bar/2, a, bar, b-a, colorBar)
		}
	}
	if len(ch.Line) == n && n > 1 {
		c.pdf.SetStrokeColor(colorLine.r, colorLine.g, colorLine.b)
		c.pdf.SetLineWidth(1.4)
		for i := 1; i < n; i++ {
			c.pdf.Line(center(i-1), at(ch.Line[i-1]), center(i), at(ch.Line[i]))
		}
	}
	every := max(1, int(math.Ceil(float64(n)/8)))
	for i := 0; i < n; i += every {
		c.textCenter(center(i), y0+h+13, ch.Labels[i], styleFooter)
	}
	c.y = y0 + h + 42
}

func (c *canvas) table(title string, t *Table) {
	total := 0.0
	for _, w := range t.Widths {
		total += w
	}
	edges := make([]float64, len(t.Widths)+1)
	edges[0] = contentLeft
	for i, w := range t.Widths {
		edges[i+1] = edges[i] + contentWidth*w/total
	}
	left := map[int]bool{0: true}
	for _, i := range t.Left {
		left[i] = true
	}
	cells := func(values []string, st textStyle) {
		base := c.y + reportRowH/2 + capCenter(st)
		for i, v := range values {
			if i >= len(t.Widths) || v == "" {
				continue
			}
			room := edges[i+1] - edges[i] - 10
			cell := st
			if !left[i] { // 数字宁可缩小也不能截断
				for cell.size > 6 && c.width(v, cell) > room {
					cell.size -= 0.25
				}
				c.textRight(edges[i+1]-5, base, v, cell)
				continue
			}
			c.text(edges[i]+5, base, c.fit(v, room, cell), cell)
		}
	}
	head := func() {
		c.fillRect(contentLeft, c.y, contentWidth, reportRowH, colorPanel)
		cells(t.Head, reportHead)
		c.y += reportRowH
	}
	c.need(12 + reportRowH*float64(min(len(t.Rows), 3)+1) + 10)
	c.blockTitle(title)
	head()
	for _, row := range t.Rows {
		if c.need(reportRowH) {
			head()
		}
		st := reportCell
		if row.Strong || row.Total {
			st = reportStrong
			c.rule(contentLeft, contentRight, c.y, 0.8, colorRule)
			if row.Total {
				c.fillRect(contentLeft, c.y+0.4, contentWidth, reportRowH-0.4, colorTicket)
				st.color = colorAccent
			}
		}
		cells(row.Cells, st)
		if row.Bar > 0 {
			c.fillRect(edges[0]+5, c.y+reportRowH-2.6, (edges[1]-edges[0]-15)*min(row.Bar, 1), 1.6, colorBar)
		}
		c.y += reportRowH
		c.rule(contentLeft, contentRight, c.y, 0.4, colorHairline)
	}
	c.y += 28
}
