package agent

import (
	"hash/maphash"
	"image"
)

// A run stores one small entry per model-proposed input, up to the step
// limit. No old screenshots or encoded images are retained here. A hash
// match can only stop a run. Dispatch still requires exact pixel equality.
type progressGuard struct {
	seed maphash.Seed
	seen []attempt
}

type attempt struct {
	pixels uint64
	size   image.Point
	action Action
}

func (g *progressGuard) repeated(f *Frame, a Action) bool {
	if len(g.seen) == 0 {
		g.seed = maphash.MakeSeed()
	}
	var key uint64
	size := f.Screen.Size()
	if f.drawing != nil {
		key = maphash.Comparable(g.seed, f.drawing.input)
	} else {
		key = maphash.Bytes(g.seed, f.pixels.Pix)
		size = f.pixels.Rect.Size()
	}
	for _, prev := range g.seen {
		if prev.pixels == key && prev.size == size && sameInput(prev.action, a) {
			return true
		}
	}
	g.seen = append(g.seen, attempt{key, size, a})
	return false
}

func sameInput(a, b Action) bool {
	if a.Op != b.Op {
		return false
	}
	if !a.Pointer() {
		return a == b
	}
	// Allow minor variation in a model's estimate of the same point.
	close := func(x, y int) bool { return x-y >= -8 && x-y <= 8 }
	if !close(a.X, b.X) || !close(a.Y, b.Y) {
		return false
	}
	switch a.Op {
	case "drag":
		return close(a.X2, b.X2) && close(a.Y2, b.Y2)
	case "scroll":
		return (a.Amount > 0) == (b.Amount > 0)
	default:
		return true
	}
}
