package agent

import (
	"image"
	"sync"
	"sync/atomic"
	"testing"
)

type countedArt struct {
	count *atomic.Int32
	red   byte
}

func (a countedArt) Draw() *image.RGBA {
	a.count.Add(1)
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	img.Pix[0] = a.red
	return img
}

func TestGeneratedObservation(t *testing.T) {
	var drawn atomic.Int32
	screen := image.Rect(100, 200, 420, 360)
	a := NewDrawing(screen, countedArt{&drawn, 12})
	same := NewDrawing(screen, countedArt{&drawn, 12})
	changed := NewDrawing(screen, countedArt{&drawn, 13})
	moved := NewDrawing(screen.Add(image.Pt(1, 0)), countedArt{&drawn, 12})
	if !a.Equal(same) || a.Equal(changed) || a.Equal(moved) {
		t.Fatal("missed changed art or geometry")
	}
	var guard progressGuard
	act := Action{Op: "click", X: 20, Y: 20}
	if guard.repeated(a, act) || guard.repeated(changed, act) || !guard.repeated(same, act) {
		t.Fatal("wrong progress comparison")
	}
	if drawn.Load() != 0 {
		t.Fatal("rendered discarded observations")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if a.Pixels().Pix[0] != 12 {
				t.Error("incorrect pixels")
			}
			if text, err := a.Base64JPEG(); err != nil || text == "" {
				t.Error("encode", err)
			}
		})
	}
	wg.Wait()
	if drawn.Load() != 1 {
		t.Fatal("expected one render", drawn.Load())
	}
	// A comparison with a native frame must always compare pixels.
	img := image.NewRGBA(a.Pixels().Bounds())
	live, err := NewFrame(img, screen)
	if err != nil || a.Equal(live) || live.Equal(a) {
		t.Fatal("missed a one-byte difference", err)
	}
	img.Pix[0] = 12
	if !a.Equal(live) || !live.Equal(a) {
		t.Fatal("identical pixels did not match")
	}
}
