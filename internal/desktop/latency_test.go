package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestFeedbackLatency exercises the bundled UI with the real Go practice
// engine. Opt in only inside a disposable desktop. No actual window, user
// profile, microphone, model or access token is needed. This test measures
// a paint opportunity, not the physical display or native WebView transport.
func TestFeedbackLatency(t *testing.T) {
	if os.Getenv("GLIDE_TEST_FIREFOX") != "1" {
		t.Skip("requires an isolated Firefox desktop and GLIDE_TEST_FIREFOX=1")
	}
	n := 40
	if v := os.Getenv("GLIDE_TRIALS"); v != "" {
		num, err := strconv.Atoi(v)
		if err != nil || num < 1 || num > 500 {
			t.Fatal("GLIDE_TRIALS must be 1 to 500")
		}
		n = num
	}
	html, err := os.ReadFile("../../cmd/glide-desktop/ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html = bytes.Replace(html, []byte("</head>"), []byte(`<script type="module" src="/latency.js"></script></head>`), 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(html)
	})
	mux.HandleFunc("GET /latency.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "testdata/latency.js")
	})
	type sample struct {
		Case                    string
		Feedback, Result, Paint float64
	}
	type report struct {
		Samples []sample
		Error   string
	}
	received := make(chan report, 1)
	mux.HandleFunc("POST /latency", func(w http.ResponseWriter, r *http.Request) {
		var data report
		if r.Header.Get("X-Practice") != "1" || json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&data) != nil {
			http.Error(w, "bad measurement", 400)
			return
		}
		select {
		case received <- data:
		default:
		}
	})
	server, _ := practiceServer(t, mux)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	url := fmt.Sprintf("%s/?trials=%d", server.URL, n)
	cmd := exec.CommandContext(ctx, "firefox-esr", "--no-remote", "--profile", t.TempDir(), url)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- cmd.Wait() }()
	defer func() {
		cancel()
		select {
		case <-closed:
		case <-time.After(3 * time.Second):
		}
	}()
	var data report
	select {
	case err := <-closed:
		t.Fatal("Firefox exited", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case data = <-received:
	}
	if data.Error != "" || len(data.Samples) != 2*n {
		t.Fatal("browser measurement failed", data.Error, len(data.Samples))
	}
	for _, name := range []string{"one", "three"} {
		var feedback, result, paint []float64
		for _, s := range data.Samples {
			if s.Case == name {
				feedback = append(feedback, s.Feedback)
				result = append(result, s.Result)
				paint = append(paint, s.Paint)
			}
		}
		for _, m := range []struct {
			name   string
			values []float64
		}{{"feedback", feedback}, {"result", result}, {"paint", paint}} {
			v := m.values
			if len(v) != n {
				t.Fatal("incomplete sample set", name)
			}
			slices.Sort(v)
			quantile := func(p int) float64 { return v[(len(v)*p-1)/100] }
			miss, _ := slices.BinarySearch(v, 100.0)
			t.Logf("%s %s n=%d p50=%.1f p95=%.1f p99=%.1f max=%.1f ms misses=%d", name, m.name, n, quantile(50), quantile(95), quantile(99), v[n-1], n-miss)
			if v[0] < 0 || quantile(95) >= 100 {
				t.Errorf("%s %s exceeded the 100 ms p95 budget", name, m.name)
			}
		}
	}
	if testing.Verbose() && strings.EqualFold(os.Getenv("GLIDE_RAW_TIMINGS"), "1") {
		_ = json.NewEncoder(os.Stdout).Encode(data.Samples)
	}
}
