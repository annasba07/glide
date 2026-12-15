package native

import (
	"math/rand/v2"
	"testing"
)

func TestBGRAChannels(t *testing.T) {
	dst := make([]uint32, 2)
	if resizeBGR([]uint32{0xff000000, 0x01000000}, 2, 1, dst, 2, 1) {
		t.Fatal("alpha interpreted as visible data")
	}
	if !resizeBGR([]uint32{0x0080ff01, 0x11992233}, 2, 1, dst, 2, 1) || dst[0] != 0xff01ff80 || dst[1] != 0xff332299 {
		t.Fatalf("channel conversion: %x", dst)
	}
}

func TestPackedBlend(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 10000 {
		a, b := r.Uint32(), r.Uint32()
		weight := uint32(i % 257)
		var want uint32
		for shift := 0; shift <= 16; shift += 8 {
			ax, bx := (a>>shift)&255, (b>>shift)&255
			want |= ((ax*(256-weight) + bx*weight + 128) >> 8) << shift
		}
		if got := lerp(a, b, weight); got != want {
			t.Fatalf("lerp(%x,%x,%d)=%x, want %x", a, b, weight, got, want)
		}
	}
}

func TestDownscale(t *testing.T) {
	for _, shape := range [][4]int{{2, 2, 1, 1}, {5, 7, 2, 2}, {99, 65, 10, 6}, {1, 2048, 1, 640}, {1600, 900, 1280, 720}} {
		sw, sh, dw, dh := shape[0], shape[1], shape[2], shape[3]
		src, dst := make([]uint32, sw*sh), make([]uint32, dw*dh)
		for _, c := range []uint32{0x00784321, 0xffffffff, 0xa5000000} {
			for i := range src {
				src[i] = c
			}
			visible := resizeBGR(src, sw, sh, dst, dw, dh)
			if visible != (c&0xffffff != 0) {
				t.Fatal("incorrect blank classification", shape, c)
			}
			for i, v := range dst {
				if v != rgba(c) {
					t.Fatalf("shape %v, pixel %d, got %x want %x", shape, i, v, rgba(c))
				}
			}
		}
	}
	// Odd source dimensions repeat the last edge during prefiltering.
	src := []uint32{0xff0000, 0xff0000, 0x00ff00, 0xff0000, 0xff0000, 0x00ff00, 0x0000ff, 0x0000ff, 0xffffff}
	dst := make([]uint32, 1)
	resizeBGR(src, 3, 3, dst, 1, 1)
	if dst[0] != 0xff808080 {
		t.Fatalf("odd reduction: %x", dst[0])
	}
}

func BenchmarkResizeBGR(b *testing.B) {
	src, dst := make([]uint32, 1600*900), make([]uint32, 1280*720)
	for i := range src {
		src[i] = uint32(i * 9839)
	}
	b.ReportAllocs()
	for b.Loop() {
		if !resizeBGR(src, 1600, 900, dst, 1280, 720) {
			b.Fatal("blank")
		}
	}
}
