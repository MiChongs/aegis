package financebook

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	financedomain "aegis/internal/domain/finance"

	"github.com/xuri/excelize/v2"
)

// Kind 列的数据类型，决定单元格格式与对齐
type Kind int

const (
	Text Kind = iota
	Money
	Int
	Time
	Percent
)

// Column 一列
type Column struct {
	Title string
	Width float64
	Kind  Kind
	// Sum 在表头上方给出合计
	Sum bool
}

// Dataset 一张明细表。Each 逐行产出，值的类型：string / financedomain.Cents / int64 / time.Time / *time.Time / *float64 / nil
type Dataset struct {
	Name    string // 工作表名
	Title   string
	Columns []Column
	Each    func(yield func([]any) error) error
	// Limit 最多写入的行数；Each 产出更多时截断并在表头注明
	Limit int
}

var errStop = fmt.Errorf("financebook: row limit reached")

// each 逐行走一遍，返回行数与是否截断
func (d Dataset) each(fn func([]any) error) (int, bool, error) {
	n := 0
	err := d.Each(func(row []any) error {
		if d.Limit > 0 && n >= d.Limit {
			return errStop
		}
		n++
		return fn(row)
	})
	if err == errStop {
		return n, true, nil
	}
	return n, false, err
}

// dataset 用流式写入器写明细：几十万行也不会把整张表留在内存里
func (b *book) dataset(d Dataset) {
	if b.err != nil {
		return
	}
	b.sheets++
	if b.sheets == 1 {
		b.check(b.f.SetSheetName("Sheet1", d.Name))
	} else {
		_, err := b.f.NewSheet(d.Name)
		b.check(err)
	}
	off := false
	b.check(b.f.SetSheetView(d.Name, 0, &excelize.ViewOptions{ShowGridLines: &off}))
	b.layout(d.Name)
	sw, err := b.f.NewStreamWriter(d.Name)
	if err != nil {
		b.check(err)
		return
	}
	for i, c := range d.Columns {
		b.check(sw.SetColWidth(i+1, i+1, c.Width))
	}
	const headRow = 4
	b.check(sw.SetPanes(&excelize.Panes{Freeze: true, XSplit: 1, YSplit: headRow, TopLeftCell: cell(2, headRow+1), ActivePane: "bottomRight"}))
	fill := func(sp spec, first any) []any {
		row := make([]any, len(d.Columns))
		id := b.style.id(sp)
		for i := range row {
			row[i] = excelize.Cell{StyleID: id}
		}
		row[0] = excelize.Cell{StyleID: id, Value: first}
		return row
	}
	b.check(sw.SetRow("A1", fill(spec{size: 16, bold: true, color: cWhite, fill: cInk, indent: 1}, d.Title), excelize.RowOpts{Height: 34}))
	note := b.subtitle
	if d.Limit > 0 {
		note += fmt.Sprintf("    最多 %s 行", thousands(int64(d.Limit)))
	}
	b.check(sw.SetRow("A2", fill(spec{size: 9, color: cMuted, fill: cSoft, indent: 1}, note), excelize.RowOpts{Height: 22}))
	// 合计放在表头上方并用 SUBTOTAL：筛选之后显示的就是筛选结果的合计
	sums := make([]any, len(d.Columns))
	sums[0] = excelize.Cell{StyleID: b.style.id(spec{bold: true, indent: 1}), Value: "合计"}
	lastRow := excelize.TotalRows
	if d.Limit > 0 {
		lastRow = headRow + d.Limit
	}
	for i, c := range d.Columns {
		if c.Sum {
			sums[i] = excelize.Cell{StyleID: b.style.id(spec{bold: true, align: "right", numFmt: numFmtOf(c.Kind)}),
				Formula: fmt.Sprintf("SUBTOTAL(109,%s%d:%s%d)", colName(i+1), headRow+1, colName(i+1), lastRow)}
		}
	}
	b.check(sw.SetRow(cell(1, 3), sums, excelize.RowOpts{Height: 22}))
	head := make([]any, len(d.Columns))
	styles := make([]int, len(d.Columns))
	for i, c := range d.Columns {
		align := "left"
		if c.Kind == Money || c.Kind == Int || c.Kind == Percent {
			align = "right"
		}
		head[i] = excelize.Cell{Value: c.Title, StyleID: b.style.id(spec{bold: true, color: cWhite, fill: cAccent, align: align})}
		styles[i] = b.style.id(spec{align: align, numFmt: numFmtOf(c.Kind), bottom: cLine})
	}
	b.check(sw.SetRow(cell(1, headRow), head, excelize.RowOpts{Height: 24}))
	n := 0
	_, _, err = d.each(func(values []any) error {
		n++
		row := make([]any, len(values))
		for i, v := range values {
			row[i] = excelize.Cell{StyleID: styles[i], Value: b.native(v)}
		}
		return sw.SetRow(cell(1, headRow+n), row)
	})
	b.check(err)
	if n > 0 {
		b.tables++
		stripes := false
		b.check(sw.AddTable(&excelize.Table{Range: fmt.Sprintf("A%d:%s", headRow, cell(len(d.Columns), headRow+n)),
			Name: fmt.Sprintf("Detail%d", b.tables), StyleName: "", ShowRowStripes: &stripes}))
	}
	b.check(sw.Flush())
}

func numFmtOf(k Kind) string {
	switch k {
	case Money:
		return fmtMoney
	case Int:
		return fmtInt
	case Time:
		return fmtTime
	case Percent:
		return fmtPct
	}
	return ""
}

// native 转成 Excel 的原生类型。时间按报表时区写成墙上时间
func (b *book) native(v any) any {
	switch x := v.(type) {
	case financedomain.Cents:
		return x.Float()
	case time.Time:
		return wallClock(x, b.meta.Loc)
	case *time.Time:
		if x == nil {
			return nil
		}
		return wallClock(*x, b.meta.Loc)
	case *float64:
		return optional(x)
	case string:
		// 单元格最多 32767 个字符
		if r := []rune(x); len(r) > 32000 {
			return string(r[:32000])
		}
		return x
	}
	return v
}

func wallClock(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// WriteCSV 写成 CSV（UTF-8 带 BOM，Excel 直接打开不乱码）。多张表之间空一行，每张表前一行是表名
func WriteCSV(w io.Writer, loc *time.Location, sets ...Dataset) error {
	if _, err := io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return err
	}
	out := csv.NewWriter(w)
	for i, d := range sets {
		if len(sets) > 1 {
			if i > 0 {
				_ = out.Write([]string{""})
			}
			_ = out.Write([]string{d.Title})
		}
		head := make([]string, len(d.Columns))
		for j, c := range d.Columns {
			head[j] = c.Title
		}
		_ = out.Write(head)
		record := make([]string, len(d.Columns))
		_, cut, err := d.each(func(values []any) error {
			for j, v := range values {
				record[j] = csvValue(v, loc)
			}
			return out.Write(record)
		})
		if err != nil {
			return err
		}
		if cut {
			_ = out.Write([]string{fmt.Sprintf("仅含前 %s 行", thousands(int64(d.Limit)))})
		}
	}
	out.Flush()
	return out.Error()
}

func csvValue(v any, loc *time.Location) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		// 以 = + - @ 开头的文字会被表格软件当公式执行，昵称、备注都是用户能写的
		if x != "" && strings.ContainsRune("=+-@\t\r", rune(x[0])) {
			return "'" + x
		}
		return x
	case financedomain.Cents:
		return x.String()
	case int64:
		return strconv.FormatInt(x, 10)
	case time.Time:
		return x.In(loc).Format(time.DateTime)
	case *time.Time:
		if x == nil {
			return ""
		}
		return x.In(loc).Format(time.DateTime)
	case *float64:
		if x == nil {
			return ""
		}
		return strconv.FormatFloat(*x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
