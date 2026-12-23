// Package financebook 把财务报表写成 Excel 工作簿与 CSV。
//
// 工作簿里的小计、合计、占比、环比都是公式，改动任何一个数字其余跟着变；同时写入计算好的值，
// 手机预览这类不会重算公式的阅读器也能看到数字。图表是 Excel 原生图表，引用工作表里的单元格。
package financebook

import (
	"fmt"

	"github.com/xuri/excelize/v2"
)

const fontName = "Microsoft YaHei"

// 配色：墨色文字、一个强调色，进项偏青、出项偏橙
const (
	cInk    = "18181B"
	cMuted  = "71717A"
	cLine   = "E4E4E7"
	cSoft   = "F4F4F5"
	cWhite  = "FFFFFF"
	cAccent = "0F766E"
	cTint   = "ECFDF5"
	cUp     = "047857"
	cDown   = "B91C1C"
	cOut    = "EA580C"
	cGray   = "A1A1AA"
)

var seriesColors = []string{"0F766E", "2563EB", "D97706", "7C3AED", "DB2777", "0891B2", "65A30D", "71717A"}

const (
	fmtMoney  = `#,##0.00;[Red]-#,##0.00;"–"`
	fmtInt    = `#,##0;-#,##0;"–"`
	fmtPct    = `0.0%;-0.0%;0.0%`
	fmtChange = `"▲ "0.0%;"▼ "0.0%;0.0%`
	fmtTime   = `yyyy-mm-dd hh:mm:ss`
)

type spec struct {
	size    float64
	bold    bool
	color   string
	fill    string
	numFmt  string
	align   string
	top     string // 上边线颜色
	bottom  string
	indent  int
	wrap    bool
	heavier bool
}

// styler 按样式描述取样式 ID，同样的描述只建一次（工作簿的样式数有上限）
type styler struct {
	f    *excelize.File
	ids  map[spec]int
	fail error
}

func (s *styler) id(sp spec) int {
	if id, ok := s.ids[sp]; ok {
		return id
	}
	if sp.size == 0 {
		sp.size = 10
	}
	color := sp.color
	if color == "" {
		color = cInk
	}
	st := &excelize.Style{
		Font:      &excelize.Font{Family: fontName, Size: sp.size, Bold: sp.bold, Color: color},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: sp.align, Indent: sp.indent, WrapText: sp.wrap},
	}
	if sp.fill != "" {
		st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{sp.fill}}
	}
	if sp.numFmt != "" {
		st.CustomNumFmt = &sp.numFmt
	}
	weight := 1
	if sp.heavier {
		weight = 2
	}
	if sp.top != "" {
		st.Border = append(st.Border, excelize.Border{Type: "top", Color: sp.top, Style: weight})
	}
	if sp.bottom != "" {
		st.Border = append(st.Border, excelize.Border{Type: "bottom", Color: sp.bottom, Style: 1})
	}
	id, err := s.f.NewStyle(st)
	if err != nil && s.fail == nil {
		s.fail = err
	}
	s.ids[sp] = id
	return id
}

func cell(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col, row)
	return name
}

func abs(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col, row, true)
	return name
}

func colName(col int) string {
	name, _ := excelize.ColumnNumberToName(col)
	return name
}

// headRef 图例名引用表头单元格；写成字面文字时 WPS 会显示「系列 1」
func headRef(sheet string, col, first int) string {
	return fmt.Sprintf("'%s'!%s", sheet, abs(col, first-1))
}

// ref 某一列若干行在图表与公式里的引用
func ref(sheet string, col, from, to int) string {
	return fmt.Sprintf("'%s'!%s:%s", sheet, abs(col, from), abs(col, to))
}
