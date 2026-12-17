// Package uitest checks timings from disposable practice windows. Only
// test binaries import it. The same browser code runs on both transports.
package uitest

import (
	"math"
	"slices"
	"testing"
)

type Sample struct {
	Case                    string
	Feedback, Result, Paint float64
	Sent, SentPaint         float64
	From, Through           int64
}

type Report struct {
	Samples  []Sample
	Profiles []Sample
	Idle     []float64
	Error    string
}

// Check uses the nearest-rank percentile. Every sample, including each
// window's first interaction, contributes to both the tail and miss count.
func (r Report) Check(t *testing.T, label string, n int, form, edit bool) {
	t.Helper()
	if len(r.Profiles) != 0 {
		reportDrawCosts(t, r.Profiles)
	}
	names := []string{"one", "three", "review", "approve", "decline", "stop", "consent", "planning", "cancel", "mic-start", "mic-discard"}
	want := 8*n + 5*min(n, 20)
	if form {
		names = append(names, "field")
		want += n
	}
	refreshes := map[string]int{}
	if edit {
		names = append(names, "field-consent", "field-review", "field-apply",
			"pair-consent", "pair-review", "pair-next", "pair-finish")
		want += 7 * n
		for _, s := range r.Samples {
			if s.Case == "field-refresh" || s.Case == "pair-refresh" {
				refreshes[s.Case]++
			}
		}
		for _, name := range []string{"field-refresh", "pair-refresh"} {
			if count := refreshes[name]; count > 0 {
				names = append(names, name)
				want += count
			}
		}
	}
	if r.Error != "" || len(r.Samples) != want || n < 1 || refreshes["field-refresh"] > n || refreshes["pair-refresh"] > 2*n {
		t.Fatalf("%s measurement failed after %d samples: %s", label, len(r.Samples), r.Error)
	}
	if len(r.Idle) != 24 {
		t.Fatal("missing idle frame samples")
	}
	slices.Sort(r.Idle)
	t.Logf("%s idle two frames n=%d p50=%.1f p95=%.1f max=%.1f ms", label, len(r.Idle), r.Idle[11], r.Idle[22], r.Idle[23])
	for _, name := range names {
		var feedback, result, paint, sent, sentPaint []float64
		isEdit := name == "field-apply" || name == "pair-next" || name == "pair-finish"
		var slowest Sample
		index := 0
		for _, s := range r.Samples {
			if s.Case != name {
				continue
			}
			if s.Feedback < 0 || s.Result < 0 || s.Paint <= 0 || s.Paint < s.Result || math.IsNaN(s.Feedback+s.Result+s.Paint) {
				t.Fatalf("invalid timing: %+v", s)
			}
			if isEdit {
				if s.Sent <= 0 || s.Sent > s.Result || s.SentPaint < s.Sent || math.IsNaN(s.Sent+s.SentPaint) {
					t.Fatalf("missing or invalid edit handoff: %+v", s)
				}
				sent = append(sent, s.Sent)
				sentPaint = append(sentPaint, s.SentPaint)
			} else if s.Sent != 0 || s.SentPaint != 0 {
				t.Fatal("unexpected input", name)
			}
			feedback = append(feedback, s.Feedback)
			result = append(result, s.Result)
			paint = append(paint, s.Paint)
			if s.Paint > slowest.Paint {
				slowest, index = s, len(paint)
			}
		}
		if slowest.Paint >= 100 {
			t.Logf("%s %s slowest trial %d feedback=%.1f result=%.1f paint=%.1f ms", label, name, index,
				slowest.Feedback, slowest.Result, slowest.Paint)
		}
		trials := n
		switch name {
		case "field-refresh", "pair-refresh":
			trials = refreshes[name]
		case "review":
			trials *= 3
		case "consent", "planning", "cancel", "mic-start", "mic-discard":
			trials = min(n, 20)
		}
		if len(feedback) != trials {
			t.Fatal("incomplete sample set", name)
		}
		for _, m := range []struct {
			name   string
			values []float64
		}{{"feedback", feedback}, {"sent", sent}, {"sent-paint", sentPaint}, {"result", result}, {"paint", paint}} {
			v := m.values
			if len(v) == 0 {
				continue
			}
			slices.Sort(v)
			quantile := func(p int) float64 { return v[(len(v)*p-1)/100] }
			miss, _ := slices.BinarySearch(v, 100.0)
			t.Logf("%s %s %s n=%d p50=%.1f p95=%.1f p99=%.1f max=%.1f ms misses=%d", label, name, m.name, trials, quantile(50), quantile(95), quantile(99), v[trials-1], trials-miss)
			if quantile(95) >= 100 {
				t.Errorf("%s %s %s exceeded the 100 ms p95 budget", label, name, m.name)
			}
		}
	}
}

func reportDrawCosts(t *testing.T, profiles []Sample) {
	t.Helper()
	byStyle := map[string][]Sample{}
	for _, p := range profiles {
		byStyle[p.Case] = append(byStyle[p.Case], p)
	}
	for label, rows := range byStyle {
		var rpc, paint, feedback []float64
		for _, p := range rows {
			rpc = append(rpc, p.Result)
			paint = append(paint, p.Paint)
			feedback = append(feedback, p.Feedback)
		}
		slices.Sort(paint)
		slices.Sort(rpc)
		slices.Sort(feedback)
		n := len(rows)
		i := (n - 1) / 2
		t.Logf("Redraw diagnostic %s n=%d median feedback=%.1f result=%.1f paint=%.1f worst=%.1f ms", label, n, feedback[i], rpc[i], paint[i], paint[n-1])
	}
}
