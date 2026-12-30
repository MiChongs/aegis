package receipt

import (
	"strings"
	"unicode"

	"github.com/signintech/gopdf"
	"golang.org/x/text/unicode/norm"
)

// canvas 在 gopdf 之上的排版层：逐字符选字型、按基线落笔、折行、翻页。
//
// 一行里可以混排多种字型（「한국어 · 中文 · ₽」），因此文字先切成同字型的小段再逐段落笔。
// 按基线而不是行盒顶部定位，不同字型、不同字号才会落在同一条线上。
type canvas struct {
	pdf   *gopdf.GoPdf
	fonts *fontLibrary
	y     float64
	page  int

	// onNewPage 续页页眉，从第二页起每次翻页调用
	onNewPage func()

	registered map[string]bool
	missing    map[rune]struct{}
	// err 第一个字体或引擎错误。逐笔返回会淹没排版代码，统一在渲染结束时检查。
	err error
}

func newCanvas(pdf *gopdf.GoPdf, fonts *fontLibrary) *canvas {
	return &canvas{pdf: pdf, fonts: fonts, registered: map[string]bool{}, missing: map[rune]struct{}{}}
}

func (c *canvas) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

// ── 文字净化与分段 ──

// glyph 一个可以落笔的字符与画它的字型。
type glyph struct {
	r    rune
	face *fontFace
}

// missingMark 画不出来的文字的占位。空白无从察觉，方框一眼看得出这里缺字。
const missingMark = '□'

// shape 把一段文字变成可落笔的字符序列。
//
// 用户数据会原样走到这里，因此净化也在这里做，不依赖调用方记得：
//   - 控制字符与双向覆盖符（U+202E 之类能让「100」看起来像「001」）直接去掉；
//   - 表情等图形符号字体里没有，去掉而不是印一个占位符 —— 昵称「小明🎉」印成「小明」；
//   - 其它画不出来的文字印成 □ 并记录，由调用方告警。
func (c *canvas) shape(s string, bold bool) []glyph {
	out := make([]glyph, 0, len(s))
	for _, r := range norm.NFC.String(s) {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			r = ' '
		case unicode.In(r, unicode.C, unicode.Variation_Selector):
			continue
		}
		face, err := c.fonts.faceFor(r, bold)
		if err != nil {
			c.fail(err)
			return nil
		}
		if face == nil {
			if unicode.In(r, unicode.S, unicode.M) || unicode.IsSpace(r) {
				continue
			}
			c.missing[r] = struct{}{}
			r = missingMark
			if face, err = c.fonts.faceFor(r, bold); err != nil || face == nil {
				continue
			}
		}
		out = append(out, glyph{r, face})
	}
	return out
}

// printable 净化后还剩下什么。用来判断一个全是表情的昵称是不是等于没有。
func (c *canvas) printable(s string) string {
	var b strings.Builder
	for _, g := range c.shape(s, false) {
		b.WriteRune(g.r)
	}
	return strings.TrimSpace(b.String())
}

func glyphsWidth(glyphs []glyph, size float64) float64 {
	w := 0.0
	for _, g := range glyphs {
		w += g.face.Advance(g.r)
	}
	return w * size
}

func (c *canvas) width(s string, st textStyle) float64 {
	return glyphsWidth(c.shape(s, st.bold), st.size)
}

// ── 落笔 ──

// text 从 x 起在基线 y 上画一行。
func (c *canvas) text(x, y float64, s string, st textStyle) {
	c.draw(x, y, c.shape(s, st.bold), st)
}

// textRight 右边缘对齐到 right。
func (c *canvas) textRight(right, y float64, s string, st textStyle) {
	glyphs := c.shape(s, st.bold)
	c.draw(right-glyphsWidth(glyphs, st.size), y, glyphs, st)
}

// textCenter 以 center 为中线。
func (c *canvas) textCenter(center, y float64, s string, st textStyle) {
	glyphs := c.shape(s, st.bold)
	c.draw(center-glyphsWidth(glyphs, st.size)/2, y, glyphs, st)
}

func (c *canvas) draw(x, y float64, glyphs []glyph, st textStyle) {
	c.pdf.SetTextColor(st.color.r, st.color.g, st.color.b)
	for start := 0; start < len(glyphs); {
		end := start + 1
		for end < len(glyphs) && glyphs[end].face == glyphs[start].face {
			end++
		}
		run := glyphs[start:end]
		if !c.useFace(run[0].face, st.size) {
			return
		}
		var b strings.Builder
		for _, g := range run {
			b.WriteRune(g.r)
		}
		c.pdf.SetXY(x, y)
		if err := c.pdf.Text(b.String()); err != nil {
			c.fail(err)
			return
		}
		x += glyphsWidth(run, st.size)
		start = end
	}
}

// useFace 切换当前字型，第一次用到时才注册进 PDF —— 没用到的字型不进文件。
func (c *canvas) useFace(face *fontFace, size float64) bool {
	if !c.registered[face.family] {
		if err := c.pdf.AddTTFFontFromFontContainer(face.family, face.parsed); err != nil {
			c.fail(err)
			return false
		}
		c.registered[face.family] = true
	}
	if err := c.pdf.SetFont(face.family, "", size); err != nil {
		c.fail(err)
		return false
	}
	return true
}

// capCenter 让文字在一条水平中线上视觉居中时，基线相对中线的下移量。
// 0.36em 介于拉丁大写字母（0.73em 高）与汉字字面（基线下还有一截）之间，两者看起来都居中。
func capCenter(st textStyle) float64 { return st.size * 0.36 }

// ── 折行 ──

// 避头尾：这些标点不能出现在行首 / 行尾。
const (
	noLineStart = "，。、；：？！…—·）》」』】〕〉”’％℃,.;:?!)]}%々ー゛゜"
	noLineEnd   = "（《「『【〔〈“‘([{¥￥$"
)

// wrap 按宽度折行。汉字与假名逐字可断并遵守避头尾，拉丁文字按词断；
// 一个词长过整行（长单号、长链接）时硬断，总比画到页边外好。
func (c *canvas) wrap(s string, width float64, st textStyle) []string {
	var lines []string
	for paragraph := range strings.SplitSeq(s, "\n") {
		glyphs := c.shape(strings.TrimSpace(paragraph), st.bold)
		for len(glyphs) > 0 {
			n := breakLine(glyphs, width/st.size)
			lines = append(lines, strings.TrimSpace(glyphString(glyphs[:n])))
			glyphs = glyphs[n:]
			for len(glyphs) > 0 && glyphs[0].r == ' ' {
				glyphs = glyphs[1:]
			}
		}
	}
	return lines
}

// breakLine 返回第一行应取多少个字符，至少为 1。width 单位为 em。
func breakLine(glyphs []glyph, width float64) int {
	used, lastBreak := 0.0, 0
	for i, g := range glyphs {
		if i > 0 && canBreak(glyphs[i-1].r, g.r) {
			lastBreak = i
		}
		used += g.face.Advance(g.r)
		// 1e-6 吸收累加误差：恰好等宽的一行不该被折开
		if used <= width+1e-6 || g.r == ' ' {
			continue
		}
		if lastBreak > 0 {
			return lastBreak
		}
		return max(i, 1)
	}
	return len(glyphs)
}

func canBreak(prev, next rune) bool {
	if strings.ContainsRune(noLineStart, next) || strings.ContainsRune(noLineEnd, prev) {
		return false
	}
	return prev == ' ' || prev == '-' || prev == '/' || isIdeographic(prev) || isIdeographic(next)
}

// isIdeographic 逐字可断的文字。谚文按词断（韩文有空格），不在此列。
func isIdeographic(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		(r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

func glyphString(glyphs []glyph) string {
	var b strings.Builder
	for _, g := range glyphs {
		b.WriteRune(g.r)
	}
	return b.String()
}

// clip 折行后最多保留 maxLines 行，超出的部分以省略号收尾。
func (c *canvas) clip(s string, width float64, maxLines int, st textStyle) []string {
	lines := c.wrap(s, width, st)
	if len(lines) <= maxLines {
		return lines
	}
	last := []rune(lines[maxLines-1])
	for len(last) > 0 && c.width(string(last)+"…", st) > width {
		last = last[:len(last)-1]
	}
	return append(lines[:maxLines-1:maxLines-1], string(last)+"…")
}

// lines 逐行向下画，返回下一行的基线。
func (c *canvas) lines(x, y float64, lines []string, lead float64, st textStyle) float64 {
	for _, line := range lines {
		c.text(x, y, line, st)
		y += lead
	}
	return y
}

// ── 分页 ──

// need 确保剩余高度够画 h，不够就翻页。返回是否翻了页，表格据此重画表头。
func (c *canvas) need(h float64) bool {
	if c.y+h <= bodyBottom {
		return false
	}
	c.newPage()
	return true
}

func (c *canvas) newPage() {
	c.pdf.AddPage()
	c.page++
	c.y = continuationTop
	if c.page > 1 && c.onNewPage != nil {
		c.onNewPage()
	}
}
