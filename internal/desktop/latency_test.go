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
	"strconv"
	"strings"
	"testing"
	"time"

	"glide/internal/uitest"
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
	probe := os.Getenv("GLIDE_TEST_PIXELS") == "1"
	pending := uitest.NewPendingModel()
	defer pending.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(html)
	})
	observed := make(chan []uitest.Strip, 1)
	if probe {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		mux.Handle("/test-strip", uitest.Observe(ctx, sampleX11, func(frames []uitest.Strip, err error) {
			if err != nil {
				fmt.Println("Strip error:", err)
				frames = nil
			}
			observed <- frames
		}))
	}
	mux.HandleFunc("GET /latency.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		script, err := os.ReadFile("testdata/latency.js")
		if err != nil {
			http.Error(w, "missing benchmark", 500)
			return
		}
		fmt.Fprintf(w, "const pendingURL = %q, observePixels = %t;\n%s", pending.URL, probe, script)
	})
	received := make(chan uitest.Report, 1)
	mux.HandleFunc("POST /latency", func(w http.ResponseWriter, r *http.Request) {
		var data uitest.Report
		if r.Header.Get("X-Practice") != "1" || json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&data) != nil {
			http.Error(w, "bad measurement", 400)
			return
		}
		select {
		case received <- data:
		default:
		}
	})
	server, _ := practiceServer(t, mux, pending.URL)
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
	var data uitest.Report
	select {
	case err := <-closed:
		t.Fatal("Firefox exited", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case data = <-received:
	}
	if data.Error == "" {
		if err := pending.Verify(min(n, 20)); err != nil {
			t.Error(err)
		}
	}
	data.Check(t, "Firefox", n, false, false)
	if probe {
		select {
		case frames := <-observed:
			data.CheckDisplay(t, frames, n)
		case <-time.After(3 * time.Second):
			t.Fatal("X11 observer did not finish")
		}
	}
	if testing.Verbose() && strings.EqualFold(os.Getenv("GLIDE_RAW_TIMINGS"), "1") {
		_ = json.NewEncoder(os.Stdout).Encode(data.Samples)
	}
}

// The reader is a separate process on the test container's private display.
// Only four channel means and the start and end of each sample are retained.
func sampleX11(ctx context.Context, x, y, step, _ int, seen chan<- uitest.Strip) ([]uitest.Strip, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p := exec.CommandContext(ctx, "python3", "-u", "../../tools/verify/pixels.py",
		strconv.Itoa(x), strconv.Itoa(y), strconv.Itoa(step))
	p.Stderr = os.Stderr
	out, err := p.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := p.Start(); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(out)
	var frames []uitest.Strip
	for {
		var s uitest.Strip
		if err := dec.Decode(&s); err != nil {
			stopped := ctx.Err() != nil
			cancel()
			_ = p.Wait()
			if stopped {
				return frames, nil
			}
			return nil, err
		}
		frames = append(frames, s)
		select {
		case seen <- s:
		default:
		}
	}
}
