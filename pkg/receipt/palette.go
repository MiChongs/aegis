package receipt

// 凭证配色：白纸、墨色文字、一个黛蓝强调色，外加各自独立的状态色。
//
// 颜色分两类，不能混用：文字色必须在它会落到的每一种底色上过 WCAG 小字门槛（4.5:1），
// 由 TestPaletteMeetsContrastRequirements 穷举核对；线条与底色不承担阅读，不受此限。
// 凭证多半会被黑白打印，因此所有底色都足够浅，不会吃掉压在上面的字。
var (
	colorWhite = rgb{255, 255, 255}

	// 文字
	colorInk    = rgb{0x18, 0x20, 0x2C} // 正文与金额
	colorMuted  = rgb{0x58, 0x63, 0x73} // 标签、说明、页脚
	colorAccent = rgb{0x1F, 0x3F, 0x66} // 黛蓝：主金额、品牌标记

	// 线与面
	colorTicket   = rgb{0xEE, 0xF3, 0xF8} // 票头底色
	colorPerf     = rgb{0xA9, 0xB9, 0xCB} // 票头的撕线
	colorHairline = rgb{0xDD, 0xE2, 0xE9} // 表格行线
	colorRule     = rgb{0x18, 0x20, 0x2C} // 表头与合计上方的重线
)

// rgb 一个 8 位色。
type rgb struct{ r, g, b uint8 }

// tone 一种状态的配色：徽标底与压在上面的字。text 同时用于白底上的状态文字。
type tone struct{ text, fill rgb }

var (
	tonePaid    = tone{rgb{0x17, 0x66, 0x40}, rgb{0xDF, 0xF1, 0xE7}}
	toneRefund  = tone{rgb{0x8A, 0x4F, 0x04}, rgb{0xFB, 0xEE, 0xD8}}
	toneFailed  = tone{rgb{0xA3, 0x2C, 0x22}, rgb{0xFA, 0xE4, 0xE1}}
	toneNeutral = tone{rgb{0x4A, 0x55, 0x65}, rgb{0xE6, 0xEA, 0xEF}}
)

// statusTone 状态 → 配色。凭证经常只被扫一眼，颜色要能独立于文字传达结论。
func statusTone(status Status) tone {
	switch status {
	case StatusPaid:
		return tonePaid
	case StatusRefunded, StatusPartiallyRefunded:
		return toneRefund
	case StatusFailed, StatusExpired, StatusCancelled:
		return toneFailed
	default:
		return toneNeutral
	}
}
