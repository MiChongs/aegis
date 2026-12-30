package receipt

// 版式尺寸，单位为 PDF 点（1/72 英寸），纸张 A4。
//
// 所有文字都按**基线**定位（见 canvas），因此这里的纵向数值说的都是基线之间的距离，
// 不同字号、不同字体的文字放在同一行时天然对齐。
const (
	pageW, pageH = 595.28, 841.89
	marginX      = 50.0
	contentLeft  = marginX
	contentRight = pageW - marginX
	contentWidth = pageW - 2*marginX

	bodyBottom = pageH - 74 // 正文下界，越过即翻页
	footerRule = pageH - 58

	// 续页正文的起点
	continuationTop = 96.0

	leadBody  = 15.0 // 正文行距。汉字没有升降部留白，行距比拉丁正文放宽一档
	leadSmall = 13.0
)

// textStyle 一段文字的字号、粗细与颜色。
type textStyle struct {
	size  float64
	bold  bool
	color rgb
}

var (
	styleBrand   = textStyle{12, true, colorInk}
	styleTitle   = textStyle{27, true, colorInk}
	styleHero    = textStyle{28, true, colorAccent}
	styleHeading = textStyle{10.5, true, colorInk}
	styleName    = textStyle{11, true, colorInk}
	styleBody    = textStyle{9.5, false, colorInk}
	styleTotal   = textStyle{12.5, true, colorInk}
	styleNote    = textStyle{9, false, colorMuted}
	styleValue   = textStyle{9, false, colorInk}
	styleLabel   = textStyle{8, false, colorMuted}
	styleFooter  = textStyle{7.5, false, colorMuted}
)
