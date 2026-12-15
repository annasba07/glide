package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"

	"golang.org/x/image/vector"
)

// Render the same folded wing as ui/wing.svg at each requested density.
// System icons need a background that works over light and dark wallpapers.
func icon(size int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	gradient := image.NewRGBA(dst.Bounds())
	for y := range size {
		for x := range size {
			t := (float64(y) + 0.35*float64(x)) / (1.35 * float64(size))
			gradient.SetRGBA(x, y, color.RGBA{uint8(103 - 56*t), uint8(151 - 88*t), uint8(255 - 27*t), 255})
		}
	}
	r := vector.NewRasterizer(size, size)
	s := float32(size)
	q := float32(math.Sqrt2-1) * 4 / 3
	lo, hi, rad := 0.056*s, 0.944*s, 0.205*s
	a, b := lo+rad, hi-rad
	r.MoveTo(a, lo)
	r.LineTo(b, lo)
	r.CubeTo(b+rad*q, lo, hi, a-rad*q, hi, a)
	r.LineTo(hi, b)
	r.CubeTo(hi, b+rad*q, b+rad*q, hi, b, hi)
	r.LineTo(a, hi)
	r.CubeTo(a-rad*q, hi, lo, b+rad*q, lo, b)
	r.LineTo(lo, a)
	r.CubeTo(lo, a-rad*q, a-rad*q, lo, a, lo)
	r.ClosePath()
	r.Draw(dst, dst.Bounds(), gradient, image.Point{})
	tx := func(v float32) float32 { return s * (0.192 + v*0.0155) }
	ty := func(v float32) float32 { return s * (0.197 + v*0.0155) }
	r.Reset(size, size)
	r.MoveTo(tx(2), ty(14.8))
	r.LineTo(tx(36.1), ty(3.4))
	r.CubeTo(tx(37.3), ty(3), tx(38.2), ty(4.2), tx(37.7), ty(5.2))
	r.LineTo(tx(21.8), ty(36.4))
	r.CubeTo(tx(21.2), ty(37.5), tx(19.6), ty(37.4), tx(19.2), ty(36.2))
	r.LineTo(tx(15), ty(24.1))
	r.LineTo(tx(11.7), ty(21.8))
	r.LineTo(tx(1.8), ty(17.4))
	r.CubeTo(tx(.6), ty(16.9), tx(.7), ty(15.2), tx(2), ty(14.8))
	r.ClosePath()
	r.Draw(dst, dst.Bounds(), image.White, image.Point{})
	r.Reset(size, size)
	r.MoveTo(tx(15), ty(24.1))
	r.LineTo(tx(29.4), ty(10.1))
	r.LineTo(tx(11.7), ty(21.8))
	r.ClosePath()
	r.Draw(dst, dst.Bounds(), image.NewUniform(color.RGBA{153, 186, 255, 255}), image.Point{})
	return dst
}

func macIcon() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("icns")
	buf.Write(make([]byte, 4))
	for _, item := range []struct {
		code string
		size int
	}{
		{"icp4", 16}, {"icp5", 32}, {"icp6", 64}, {"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024},
	} {
		var p bytes.Buffer
		if err := png.Encode(&p, icon(item.size)); err != nil {
			return nil, err
		}
		buf.WriteString(item.code)
		buf.Write(binary.BigEndian.AppendUint32(nil, uint32(8+p.Len())))
		buf.Write(p.Bytes())
	}
	binary.BigEndian.PutUint32(buf.Bytes()[4:8], uint32(buf.Len()))
	return buf.Bytes(), nil
}
