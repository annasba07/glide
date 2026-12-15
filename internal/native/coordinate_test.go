package native

import (
	"image"
	"testing"
)

func TestDragPath(t *testing.T) {
	for _, pair := range [][2]image.Point{{{X: -300, Y: 100}, {X: 600, Y: -100}}, {{X: 50, Y: 50}, {X: -350, Y: 0}}} {
		p, q := pair[0], pair[1]
		bounds := image.Rectangle{Min: p, Max: q}.Canon()
		bounds.Max = bounds.Max.Add(image.Pt(1, 1))
		for i := range 17 {
			if got := interpolate(p, q, i); !got.In(bounds) {
				t.Fatal(got)
			}
		}
	}
}
