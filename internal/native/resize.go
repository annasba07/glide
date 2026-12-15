package native

import (
	"runtime"
	"sync"
)

// Windows supplies top-down BGRX pixels. Resample and swap channels in one
// pass so there is no second native bitmap or intermediate full-size RGBA.
func rgba(c uint32) uint32 {
	return 0xff000000 | (c&0xff)<<16 | c&0xff00 | (c&0xff0000)>>16
}

// lerp blends two BGR triples with 8-bit fractional weights. The alternating
// byte mask leaves a full byte of headroom for each red and blue product.
func lerp(a, b, t uint32) uint32 {
	const rb = 0xff00ff
	br := ((a&rb)*(256-t) + (b&rb)*t + 0x800080) >> 8
	g := (a>>8&255)*(256-t) + (b>>8&255)*t + 128
	return br&rb | g&0xff00
}

type sample struct {
	first, last int
	weight      uint32
}

func axis(i, in, out int) sample {
	// Sample pixel centres. Only downscaling is allowed.
	pos := (2*i+1)*in*128/out - 128
	start := pos >> 8
	return sample{start, min(in-1, start+1), uint32(pos & 255)}
}

// resizeBGR returns false when every output pixel is black. Input and output
// are non-overlapping row-major buffers. Callers guarantee non-empty shapes.
func resizeBGR(src []uint32, sw, sh int, dst []uint32, dw, dh int) bool {
	if sw == dw && sh == dh {
		var bits uint32
		for i, c := range src {
			bits |= c
			dst[i] = rgba(c)
		}
		return bits&0xffffff != 0
	}
	// For reductions beyond 2:1, first average adjacent pixels. This keeps
	// fine strokes legible on 4K/5K displays instead of skipping source rows.
	for sw > 2*dw && sh > 2*dh {
		nw, nh := (sw+1)/2, (sh+1)/2
		// The DIB is private to this capture. The result is always written
		// before the next unread source pixel, so compaction is safe in place.
		for y := 0; y < nh; y++ {
			row := y * 2 * sw
			next := min(2*y+1, sh-1) * sw
			for x := 0; x < nw; x++ {
				i, j := 2*x, min(2*x+1, sw-1)
				a, b, c, d := src[row+i], src[row+j], src[next+i], src[next+j]
				br := (a & 0xff00ff) + (b & 0xff00ff) + (c & 0xff00ff) + (d & 0xff00ff) + 0x20002
				g := (a & 0xff00) + (b & 0xff00) + (c & 0xff00) + (d & 0xff00) + 0x200
				src[y*nw+x] = (br>>2)&0xff00ff | (g>>2)&0xff00
			}
		}
		sw, sh = nw, nh
		src = src[:nw*nh]
	}
	cols := make([]sample, dw)
	for i := range cols {
		cols[i] = axis(i, sw, dw)
	}
	workers := min(4, runtime.GOMAXPROCS(0), 1+dw*dh/200000)
	var results [4]uint32
	var group sync.WaitGroup
	for part := 0; part < workers; part++ {
		render := func() {
			var bits uint32
			for y := part * dh / workers; y < (part+1)*dh/workers; y++ {
				row := axis(y, sh, dh)
				a := src[row.first*sw : (row.first+1)*sw]
				b := src[row.last*sw : (row.last+1)*sw]
				out := dst[y*dw : (y+1)*dw]
				for x, p := range cols {
					top := lerp(a[p.first], a[p.last], p.weight)
					bottom := lerp(b[p.first], b[p.last], p.weight)
					value := lerp(top, bottom, row.weight)
					bits |= value
					out[x] = rgba(value)
				}
			}
			results[part] = bits
		}
		if part == workers-1 {
			render()
		} else {
			group.Go(render)
		}
	}
	group.Wait()
	return results[0]|results[1]|results[2]|results[3] != 0
}
