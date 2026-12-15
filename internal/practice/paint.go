package practice

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

func ink(rgb uint32) color.RGBA {
	return color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}
}

type canvas struct{ *image.RGBA }

func (c canvas) box(x, y, w, h int, col uint32) {
	draw.Draw(c.RGBA, image.Rect(x, y, x+w, y+h), image.NewUniform(ink(col)), image.Point{}, draw.Src)
}
func (c canvas) path(x, y, w, h int, col uint32, shape func(*vector.Rasterizer)) {
	z := vector.NewRasterizer(w, h)
	shape(z)
	z.Draw(c.RGBA, image.Rect(x, y, x+w, y+h), image.NewUniform(ink(col)), image.Point{})
}
func (c canvas) round(x, y, w, h, r int, col uint32) {
	c.path(x, y, w, h, col, func(z *vector.Rasterizer) {
		W, H, R := float32(w), float32(h), float32(r)
		z.MoveTo(R, 0)
		z.LineTo(W-R, 0)
		z.QuadTo(W, 0, W, R)
		z.LineTo(W, H-R)
		z.QuadTo(W, H, W-R, H)
		z.LineTo(R, H)
		z.QuadTo(0, H, 0, H-R)
		z.LineTo(0, R)
		z.QuadTo(0, 0, R, 0)
		z.ClosePath()
	})
}
func fontData(data []byte) func() *opentype.Font {
	return sync.OnceValue(func() *opentype.Font {
		f, e := opentype.Parse(data)
		if e != nil {
			panic(e)
		}
		return f
	})
}

var regular = fontData(goregular.TTF)
var bold = fontData(gobold.TTF)

func (c canvas) text(x, y, size int, col uint32, isBold bool, s string) {
	f := regular()
	if isBold {
		f = bold()
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	defer face.Close()
	if x < 0 {
		x = width + x - font.MeasureString(face, s).Round()
	}
	d := font.Drawer{Dst: c.RGBA, Src: image.NewUniform(ink(col)), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

// The static artwork is drawn once. Subsequent practice frames only paint
// the changing controls and progress indicator.
var backdrop = sync.OnceValue(func() *image.RGBA {
	c := canvas{image.NewRGBA(image.Rect(0, 0, width, height))}
	c.box(0, 0, width, height, 0xfffefa)
	c.box(0, 0, width, 210, 0xf8efdc)
	c.round(876, 24, 144, 144, 72, 0xf97452)
	c.round(645, 64, 166, 11, 6, 0xfffcf4)
	c.round(701, 51, 76, 15, 7, 0xfffcf4)
	c.round(996, 81, 170, 12, 6, 0xfffcf4)
	c.round(1045, 70, 71, 16, 8, 0xfffcf4)
	sky := func(col uint32, f func(*vector.Rasterizer)) { c.path(0, 0, width, 210, col, f) }
	sky(0x94bab3, func(z *vector.Rasterizer) {
		z.MoveTo(386, 210)
		z.QuadTo(586, 137, 666, 140)
		z.QuadTo(708, 130, 775, 85)
		z.LineTo(820, 84)
		z.QuadTo(927, 147, 1020, 129)
		z.LineTo(1200, 111)
		z.LineTo(1200, 210)
		z.ClosePath()
	})
	sky(0xfffcf4, func(z *vector.Rasterizer) {
		z.MoveTo(702, 129)
		z.QuadTo(731, 112, 775, 82)
		z.LineTo(821, 81)
		z.QuadTo(858, 106, 904, 119)
		z.LineTo(838, 109)
		z.LineTo(852, 124)
		z.LineTo(802, 103)
		z.LineTo(787, 114)
		z.LineTo(775, 107)
		z.ClosePath()
	})
	sky(0x48877e, func(z *vector.Rasterizer) {
		z.MoveTo(443, 210)
		z.CubeTo(532, 185, 667, 151, 744, 164)
		z.CubeTo(908, 194, 996, 104, 1200, 108)
		z.LineTo(1200, 210)
		z.ClosePath()
	})
	sky(0x1d5452, func(z *vector.Rasterizer) {
		z.MoveTo(577, 210)
		z.CubeTo(744, 164, 840, 216, 975, 168)
		z.QuadTo(1100, 127, 1200, 149)
		z.LineTo(1200, 210)
		z.ClosePath()
	})
	for _, p := range [][2]int{{930, 90}, {875, 114}, {1193, 92}, {1148, 70}, {626, 101}, {593, 105}} {
		sky(0x1d5452, func(z *vector.Rasterizer) {
			x, y := float32(p[0]), float32(p[1])
			for i := 0; i < 5; i++ {
				a := float32(i)
				d := a*5 + 9
				z.MoveTo(x, y+a*16)
				z.LineTo(x+d, y+a*16+32)
				z.LineTo(x-d, y+a*16+32)
				z.ClosePath()
			}
		})
	}
	c.box(1025, 96, 14, 114, 0x9b3d2e)
	c.box(1111, 96, 14, 114, 0x9b3d2e)
	c.box(992, 89, 165, 15, 0xbb462b)
	c.box(1005, 122, 138, 10, 0xbb462b)
	c.box(1068, 94, 13, 36, 0xbb462b)
	sky(0x273f3d, func(z *vector.Rasterizer) {
		z.MoveTo(973, 72)
		z.QuadTo(1064, 87, 1174, 72)
		z.LineTo(1160, 90)
		z.LineTo(987, 90)
		z.ClosePath()
	})
	c.text(54, 59, 22, 0x49645d, true, "PACKING  LIST")
	c.text(50, 130, 66, 0x203b37, true, "Kyoto")
	for i, n := range names {
		y := top + i*rowHeight
		if i != 0 {
			c.box(55, y, width-110, 2, 0xeeeae4)
		}
		c.text(128, y+58, 32, 0x273b3a, false, n)
		c.text(-56, y+55, 24, 0x697673, false, categories[i])
	}
	return c.RGBA
})

func render(packed [len(names)]bool) *image.RGBA {
	c := canvas{image.NewRGBA(image.Rect(0, 0, width, height))}
	copy(c.Pix, backdrop().Pix)
	n := 0
	for i, checked := range packed {
		y := top + i*rowHeight + rowHeight/2 - 19
		if checked {
			n++
			c.round(57, y, 40, 40, 12, 0x237263)
			c.path(57, y, 40, 40, 0xffffff, func(z *vector.Rasterizer) {
				z.MoveTo(7, 20)
				z.LineTo(11, 16)
				z.LineTo(18, 23)
				z.LineTo(30, 11)
				z.LineTo(34, 15)
				z.LineTo(18, 31)
				z.ClosePath()
			})
		} else {
			c.round(57, y, 40, 40, 12, 0xa3aeaa)
			c.round(60, y+3, 34, 34, 9, 0xfffefa)
		}
	}
	c.text(54, 177, 24, 0x425952, false, fmt.Sprintf("%d of 5 packed", n))
	c.round(230, 161, 180, 10, 5, 0xdad9c7)
	if n > 0 {
		c.round(230, 161, n*36, 10, 5, 0x237263)
	}
	return c.RGBA
}
