package financebook

import (
	"github.com/xuri/excelize/v2"
)

// page 一张普通工作表（非流式）
type page struct {
	*book
	name string
}

func (b *book) page(name, title string, widths ...float64) *page {
	b.sheets++
	if b.sheets == 1 {
		b.check(b.f.SetSheetName("Sheet1", name))
	} else {
		_, err := b.f.NewSheet(name)
		b.check(err)
	}
	p := &page{book: b, name: name}
	off := false
	b.check(b.f.SetSheetView(name, 0, &excelize.ViewOptions{ShowGridLines: &off}))
	for i, w := range widths {
		b.check(b.f.SetColWidth(name, colName(i+1), colName(i+1), w))
	}
	last := max(len(widths), 2)
	b.check(b.f.SetRowHeight(name, 1, 34))
	for c := 1; c <= last; c++ {
		b.check(b.f.SetCellStyle(name, cell(c, 1), cell(c, 1), b.style.id(spec{size: 16, bold: true, color: cWhite, fill: cInk, indent: 1})))
		b.check(b.f.SetCellStyle(name, cell(c, 2), cell(c, 2), b.style.id(spec{size: 9, color: cMuted, fill: cSoft, indent: 1})))
	}
	b.check(b.f.SetRowHeight(name, 2, 22))
	b.check(b.f.SetCellValue(name, "A1", title))
	b.check(b.f.SetCellValue(name, "A2", b.subtitle))
	b.check(b.f.SetPanes(name, &excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}))
	b.layout(name)
	return p
}

func (b *book) layout(sheet string) {
	b.print(sheet, "landscape", 0)
	b.check(b.f.SetHeaderFooter(sheet, &excelize.HeaderFooterOptions{OddFooter: "&L&8" + escapeFooter(b.meta.App) + "&C&8&A&R&8&P / &N"}))
}

// print A4 纸，宽度恒压到一页；pages 为高度最多几页，0 不限
func (b *book) print(sheet, orientation string, pages int) {
	size, width, fit := 9, 1, true
	b.check(b.f.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: &fit}))
	b.check(b.f.SetPageLayout(sheet, &excelize.PageLayoutOptions{Size: &size, Orientation: &orientation, FitToWidth: &width, FitToHeight: &pages}))
}

// escapeFooter 页脚里 & 是控制符
func escapeFooter(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		out = append(out, r)
		if r == '&' {
			out = append(out, r)
		}
	}
	return string(out)
}

// put 写一个值
func (p *page) put(col, row int, value any, sp spec) {
	at := cell(col, row)
	p.check(p.f.SetCellValue(p.name, at, value))
	p.check(p.f.SetCellStyle(p.name, at, at, p.style.id(sp)))
}

// formula 写公式与它当前的计算结果
func (p *page) formula(col, row int, expr string, value any, sp spec) {
	p.put(col, row, value, sp)
	p.check(p.f.SetCellFormula(p.name, cell(col, row), expr))
}

func (p *page) height(row int, h float64) { p.check(p.f.SetRowHeight(p.name, row, h)) }

// heading 小节标题
func (p *page) heading(row int, text string) {
	p.height(row, 24)
	p.put(1, row, text, spec{size: 12, bold: true})
}

// head 表头。第一列左对齐，其余右对齐，text 指定的列也左对齐
func (p *page) head(row int, titles []string, left ...int) {
	p.height(row, 22)
	for i, t := range titles {
		sp := spec{size: 9, bold: true, color: cMuted, fill: cSoft, bottom: cLine, align: "right"}
		if i == 0 || contains(left, i) {
			sp.align, sp.indent = "left", 1
		}
		p.put(i+1, row, t, sp)
	}
}

func contains(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func optional(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func body(numFmt string) spec { return spec{numFmt: numFmt, align: "right", bottom: cLine} }

var (
	textCell  = spec{align: "left", indent: 1, bottom: cLine}
	totalText = spec{bold: true, align: "left", indent: 1, top: cInk, fill: cSoft}
)

func total(numFmt string) spec {
	return spec{bold: true, numFmt: numFmt, align: "right", top: cInk, fill: cSoft}
}

// ── 图表 ──

type series struct {
	name, cats, vals string
	color            string
}

func solid(color string) excelize.Fill {
	return excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{color}}
}

func axisFont() excelize.Font { return excelize.Font{Family: fontName, Size: 9, Color: cMuted} }

func (p *page) chart(at string, w, h uint, title string, kind excelize.ChartType, numFmt string, list []series, combo ...*excelize.Chart) {
	c := newChart(title, kind, numFmt, list)
	c.Dimension = excelize.ChartDimension{Width: w, Height: h}
	p.check(p.f.AddChart(p.name, at, c, combo...))
}

func newChart(title string, kind excelize.ChartType, numFmt string, list []series) *excelize.Chart {
	font := axisFont()
	c := &excelize.Chart{
		Type:   kind,
		Title:  excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: title, Font: &excelize.Font{Family: fontName, Size: 11, Bold: true, Color: cInk}}}},
		Legend: excelize.ChartLegend{Position: "bottom", Font: &font},
		XAxis:  excelize.ChartAxis{Font: axisFont()},
		YAxis:  excelize.ChartAxis{Font: axisFont(), MajorGridLines: true, NumFmt: excelize.ChartNumFmt{CustomNumFmt: numFmt}},
		Border: excelize.LineOptions{Type: excelize.LineSolid, Fill: solid(cLine), Width: 0.75},
		Fill:   solid(cWhite),
	}
	if len(list) == 1 && kind != excelize.Doughnut {
		c.Legend.Position = "none"
	}
	vary := kind == excelize.Doughnut
	c.VaryColors = &vary
	for i, s := range list {
		color := s.color
		if color == "" {
			color = seriesColors[i%len(seriesColors)]
		}
		cs := excelize.ChartSeries{Name: s.name, Categories: s.cats, Values: s.vals, Fill: solid(color)}
		if kind == excelize.Area {
			cs.Fill.Transparency = 55
		}
		if kind == excelize.Line {
			cs.Line = excelize.LineOptions{Type: excelize.LineSolid, Width: 2, Fill: solid(color)}
			cs.Marker = excelize.ChartMarker{Symbol: "none"}
		}
		if kind == excelize.Doughnut {
			for j := range 12 {
				cs.DataPoint = append(cs.DataPoint, excelize.ChartDataPoint{Index: j, Fill: solid(seriesColors[j%len(seriesColors)])})
			}
		}
		c.Series = append(c.Series, cs)
	}
	if kind == excelize.Doughnut {
		c.HoleSize = 62
		c.Legend.Position = "right"
		c.PlotArea = excelize.ChartPlotArea{ShowPercent: true}
	}
	return c
}
