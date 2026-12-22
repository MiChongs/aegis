package receipt

import (
	"math"

	"github.com/boombuler/barcode/qr"
	"github.com/signintech/gopdf"
)

// 版式用到的矢量图元。全部走矢量而不是位图：凭证会被打印，矢量在任何分辨率下都锐利。

func (c *canvas) fillRect(x, y, w, h float64, color rgb) {
	c.pdf.SetFillColor(color.r, color.g, color.b)
	c.pdf.RectFromUpperLeftWithStyle(x, y, w, h, "F")
}

// rule 一条水平线。用填充矩形而不是描边：细描边在部分阅读器里会随缩放忽粗忽细。
func (c *canvas) rule(x1, x2, y, thickness float64, color rgb) {
	c.fillRect(x1, y-thickness/2, x2-x1, thickness, color)
}

// arc 圆弧上的折线点，角度为弧度、顺时针（y 轴向下）。
// 12pt 半径下每四分之一圆 10 段，最大偏差约 0.04pt，低于 300dpi 的一个像素。
func arc(cx, cy, radius, from, to float64) []gopdf.Point {
	const perQuarter = 10
	steps := max(1, int(math.Ceil(math.Abs(to-from)/(math.Pi/2)*perQuarter)))
	points := make([]gopdf.Point, 0, steps+1)
	for i := range steps + 1 {
		angle := from + (to-from)*float64(i)/float64(steps)
		points = append(points, gopdf.Point{X: cx + radius*math.Cos(angle), Y: cy + radius*math.Sin(angle)})
	}
	return points
}

// ticketPath 票头轮廓：圆角矩形，在 perfY 处左右各咬掉一个半圆。
// notch 为 0 时就是普通的圆角矩形。
func ticketPath(x, y, w, h, radius, perfY, notch float64) []gopdf.Point {
	radius = min(radius, w/2, h/2)
	const q = math.Pi / 2
	var points []gopdf.Point
	points = append(points, arc(x+radius, y+radius, radius, 2*q, 3*q)...)
	points = append(points, arc(x+w-radius, y+radius, radius, 3*q, 4*q)...)
	if notch > 0 {
		points = append(points, arc(x+w, perfY, notch, 3*q, q)...)
	}
	points = append(points, arc(x+w-radius, y+h-radius, radius, 0, q)...)
	points = append(points, arc(x+radius, y+h-radius, radius, q, 2*q)...)
	if notch > 0 {
		points = append(points, arc(x, perfY, notch, q, -q)...)
	}
	return points
}

func (c *canvas) fillPath(points []gopdf.Point, color rgb) {
	c.pdf.SetFillColor(color.r, color.g, color.b)
	c.pdf.Polygon(points, "F")
}

func (c *canvas) fillRounded(x, y, w, h, radius float64, color rgb) {
	c.fillPath(ticketPath(x, y, w, h, radius, 0, 0), color)
}

// perforation 撕线：一排小圆点。
func (c *canvas) perforation(x1, x2, y float64, color rgb) {
	const gap, dot = 5.0, 0.75
	count := int((x2 - x1) / gap)
	for i := range count + 1 {
		c.fillPath(arc(x1+(x2-x1)*float64(i)/float64(count), y, dot, 0, 2*math.Pi), color)
	}
}

// pill 状态徽标，右边缘对齐到 right，center 为垂直中线。
func (c *canvas) pill(right, center float64, text string, t tone) {
	const padX, height = 10.0, 20.0
	style := textStyle{9, true, t.text}
	w := c.width(text, style) + padX*2
	c.fillRounded(right-w, center-height/2, w, height, height/2, t.fill)
	c.text(right-w+padX, center+capCenter(style), text, style)
}

// drawQRCode 画一个矢量二维码，返回是否成功。
func (c *canvas) drawQRCode(x, y, size float64, content string, dark rgb) bool {
	// 纠错等级取 M：凭证会被打印、折叠、复印，L 档在纸上失败率明显更高；
	// Q/H 会让模块变密，小尺寸下反而更难扫。
	code, err := qr.Encode(content, qr.M, qr.Auto)
	if err != nil {
		return false
	}
	bounds := code.Bounds()
	cell := size / float64(bounds.Dx())
	for my := range bounds.Dy() {
		for mx := range bounds.Dx() {
			if r, g, b, _ := code.At(bounds.Min.X+mx, bounds.Min.Y+my).RGBA(); r|g|b != 0 {
				continue
			}
			// 轻微重叠，消除相邻模块间的白缝
			c.fillRect(x+float64(mx)*cell, y+float64(my)*cell, cell+0.02, cell+0.02, dark)
		}
	}
	return true
}
