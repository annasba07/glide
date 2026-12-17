package practice

import (
	"bytes"
	"crypto/sha256"
	"image"
	"testing"

	"glide/internal/agent"
)

// Across all reachable states each checkbox must depend only on its own
// bit. The counter depends only on population. No app images are involved.
func TestRenderStates(t *testing.T) {
	type sum = [sha256.Size]byte
	checkboxes, counters := map[bool]sum{}, map[int]sum{}
	seen := map[sum]bool{}
	for mask := range 1 << len(names) {
		var state [len(names)]bool
		count := 0
		for i := range state {
			state[i] = mask&(1<<i) != 0
			if state[i] {
				count++
			}
		}
		l := &List{packed: state}
		frame, err := l.Capture(t.Context(), agent.DefaultEdge)
		if err != nil {
			t.Fatal(err)
		}
		// Change the list before looking at the image. A deferred draw
		// must be a snapshot of the old state.
		l.Reset()
		img := frame.Pixels()
		if !bytes.Equal(img.Pix, render(state).Pix) || frame.Pixels() != img {
			t.Fatal("capture changed after reset", mask)
		}
		if img.Bounds() != image.Rect(0, 0, width, height) || bytes.Equal(img.Pix, backdrop().Pix) {
			t.Fatal("invalid image", mask)
		}
		hash := sha256.Sum256(img.Pix)
		if seen[hash] {
			t.Fatal("duplicate state", mask)
		}
		seen[hash] = true
		region := func(x, y, w, h int) sum {
			rows := make([]byte, 0, 4*w*h)
			for j := range h {
				start := img.PixOffset(x, y+j)
				rows = append(rows, img.Pix[start:start+4*w]...)
			}
			return sha256.Sum256(rows)
		}
		for i, checked := range state {
			h := region(57, top+i*rowHeight+rowHeight/2-19, 40, 40)
			if prev, ok := checkboxes[checked]; ok && prev != h {
				t.Fatal("wrong checkbox", mask, i)
			}
			checkboxes[checked] = h
		}
		h := region(50, 145, 365, 46)
		if prev, ok := counters[count]; ok && prev != h {
			t.Fatal("wrong count", mask)
		}
		counters[count] = h
	}
	if checkboxes[false] == checkboxes[true] || len(counters) != len(names)+1 {
		t.Fatal("missing artwork")
	}
	for i := 1; i <= len(names); i++ {
		if counters[i] == counters[i-1] {
			t.Fatal("counter failed to update", i)
		}
	}
}

func BenchmarkPracticeRender(b *testing.B) {
	var state [len(names)]bool
	_ = render(state)
	b.ReportAllocs()
	for b.Loop() {
		for i := range state {
			state[i] = !state[i]
			if state[i] {
				break
			}
		}
		_ = render(state)
	}
}
