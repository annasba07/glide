package uitest

import (
	"slices"
	"testing"
)

// Strip retains only the capture interval (Unix microseconds) and the
// mean red channel at four checkboxes in the synthetic sample image.
type Strip struct {
	Start, End int64
	Red        [4]uint8
}

func (f Strip) Shows(target string) bool {
	// Travel adapter is always checked. An all-white, all-black or
	// otherwise missing window cannot serve as a baseline or result.
	if f.Red[2] < 15 || f.Red[2] >= 150 || min(f.Red[0], f.Red[1], f.Red[3]) < 15 {
		return false
	}
	a, b, c := f.Red[0], f.Red[1], f.Red[3]
	switch target {
	case "before":
		return min(a, b, c) > 195
	case "one":
		return b < 150 && min(a, c) > 195
	case "three":
		return max(a, b, c) < 150
	}
	return false
}

func (r Report) CheckDisplay(t *testing.T, frames []Strip, trials int) {
	t.Helper()
	var longestRead, gap, previous int64
	for _, f := range frames {
		if f.Start <= 0 || f.End < f.Start || f.Start < previous {
			t.Fatal("invalid display sample interval")
		}
		longestRead = max(longestRead, f.End-f.Start)
		if previous != 0 {
			gap = max(gap, f.Start-previous)
		}
		previous = f.End
	}
	t.Logf("Sampled %d strips of the test window, longest read=%.1f ms longest gap=%.1f ms",
		len(frames), float64(longestRead)/1000, float64(gap)/1000)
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
				if s.From <= 0 || f.Start < s.From {
					continue
				}
				// The browser received this exact baseline before clicking.
				// Its Date.now() clock truncates to whole milliseconds.
				if f.Start == s.From && f.End < at+1000 && f.Shows("before") {
					baseline = true
				}
				if f.Start < at {
					continue
				}
				if f.End > s.Through {
					break
				}
				if f.Shows(name) {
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
