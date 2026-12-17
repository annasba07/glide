package native

import (
	"image"
	"testing"
)

func TestFrameStore(t *testing.T) {
	var store frameStore
	area := image.Rect(-1000, 0, 0, 900)
	original := store.acquire(100, 90)
	original.Pix[0] = 5
	first, err := store.publish(original, area)
	if err != nil {
		t.Fatal(err)
	}
	next := store.acquire(100, 90)
	if next == original {
		t.Fatal("aliased original")
	}
	next.Pix[0] = 5
	same, err := store.publish(next, area)
	if err != nil || same != first {
		t.Fatal("identical frame not shared", err)
	}
	changed := store.acquire(100, 90)
	if changed != next {
		t.Fatal("spare bitmap not reused")
	}
	changed.Pix[0] = 6
	second, err := store.publish(changed, area)
	if err != nil || second == first || first.Pixels().Pix[0] != 5 {
		t.Fatal("published pixels mutated", err)
	}
	moved := store.acquire(100, 90)
	moved.Pix[0] = 6
	third, err := store.publish(moved, area.Add(image.Pt(1, 0)))
	if err != nil || second == third {
		t.Fatal("geometry change missed", err)
	}
	again := store.acquire(100, 90)
	again.Pix[0] = 6
	if _, err := store.publish(again, third.Screen); err != nil {
		t.Fatal(err)
	}
	if store.acquire(1, 1) == again {
		t.Fatal("reused wrong dimensions")
	}
}

func BenchmarkStaticBitmap(b *testing.B) {
	var s frameStore
	area := image.Rect(0, 0, 1280, 720)
	for range 2 {
		if _, err := s.publish(s.acquire(1280, 720), area); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		pixels := s.acquire(1280, 720)
		if _, err := s.publish(pixels, area); err != nil {
			b.Fatal(err)
		}
	}
}
