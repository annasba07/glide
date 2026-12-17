package uitest

import (
	"slices"
	"testing"
)

// Strip retains only the capture interval (Unix microseconds) and the
// mean red channel at three checkboxes in the synthetic sample image.
type Strip struct {
	Start, End int64
	Red        [3]uint8
}

func (r Report) CheckDisplay(t *testing.T, frames []Strip, trials int) {
	t.Helper()
	t.Logf("Sampled %d strips of the test window", len(frames))
	for _, name := range []string{"one", "three"} {
		var times []float64
		var missing, unchecked int
		for _, s := range r.Samples {
			if s.Case != name {
				continue
			}
			at := s.Epoch * 1000
			baseline, found := false, false
			for _, f := range frames {
				if f.End < at-60_000 {
					continue
				}
				a, b, c := f.Red[0], f.Red[1], f.Red[2]
				if f.End <= at && min(a, b, c) > 195 {
					baseline = true
				}
				if f.Start < at {
					continue
				}
				if f.End > at+int64(s.Paint+80)*1000 {
					break
				}
				if b < 150 && (name == "one" && min(a, c) > 195 || name == "three" && max(a, c) < 150) {
					times = append(times, float64(f.End-at)/1000)
					found = true
					break
				}
			}
			if !baseline {
				unchecked++
			}
			if !found {
				missing++
			}
		}
		n := len(times)
		if n != trials || n == 0 || unchecked+missing > 0 {
			t.Errorf("Window pixels %s n=%d missing baselines=%d missing changes=%d", name, n, unchecked, missing)
			continue
		}
		slices.Sort(times)
		p95 := times[(n*95-1)/100]
		i, _ := slices.BinarySearch(times, 100)
		t.Logf("Window pixels %s n=%d p50=%.1f p95=%.1f max=%.1f ms misses=%d", name, n, times[(n-1)/2], p95, times[n-1], n-i)
		if p95 >= 100 {
			t.Errorf("Window pixels %s exceeded the 100 ms p95 budget", name)
		}
	}
}
