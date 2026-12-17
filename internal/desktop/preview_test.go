package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"glide/internal/buildinfo"
)

// TestPreview is a development-only practice harness for browser UI tests.
// It is not compiled into either binary. It has no path to an actual window,
// microphone transcription, provider, credentials, file system or OS input.
func TestPreview(t *testing.T) {
	if os.Getenv("GLIDE_UI_PREVIEW") != "1" {
		t.Skip("set GLIDE_UI_PREVIEW=1 for browser UI testing")
	}
	server, stop := practiceServer(t, http.NewServeMux(), "")
	fmt.Println("Practice preview", server.URL)
	select {
	case <-stop:
	case <-time.After(20 * time.Minute):
	case <-t.Context().Done():
	}
}

func practiceServer(t *testing.T, mux *http.ServeMux, pendingURL string) (*httptest.Server, <-chan struct{}) {
	t.Helper()
	mux.Handle("/", http.FileServer(http.Dir("../../cmd/glide-desktop/ui")))
	mux.HandleFunc("/wails/runtime.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "testdata/runtime.js")
	})
	stop := make(chan struct{}, 1)
	runs := make(chan struct{}, 1)
	s := New(nil, func() bool { return true })
	mux.HandleFunc("POST /test/{method}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Practice") != "1" {
			http.Error(w, "test only", 403)
			return
		}
		var args []json.RawMessage
		if json.NewDecoder(io.LimitReader(r.Body, 16000)).Decode(&args) != nil {
			http.Error(w, "bad arguments", 400)
			return
		}
		write := func(v any, err error) {
			if err != nil {
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": v})
		}
		reject := func() { write(nil, errors.New("practice only")) }
		switch r.PathValue("method") {
		case "Info":
			write(Info{Version: buildinfo.Version, OS: runtime.GOOS, Shortcut: true, Keys: map[string]bool{}}, nil)
		case "Windows", "Models":
			write([]string{}, nil)
		case "Preview":
			if len(args) != 2 || string(args[0]) != `"practice"` {
				reject()
				return
			}
			write(s.Preview(r.Context(), Practice, string(args[1]) == "true"))
		case "Check", "Run":
			var d Start
			if len(args) != 1 || json.Unmarshal(args[0], &d) != nil || d.Window != Practice || d.Provider.Key != "" {
				reject()
				return
			}
			// Only the dedicated benchmark may address its own loopback
			// stub. The interactive preview still forbids all providers.
			if d.UseModel && (pendingURL == "" || d.Provider.Base != pendingURL || d.Provider.Kind != "ollama" ||
				d.Provider.Model != "glide-cancellation-test" || d.Mode != "ask") {
				reject()
				return
			}
			if r.PathValue("method") == "Check" {
				write(s.Check(d))
				return
			}
			select {
			case runs <- struct{}{}:
			default:
				reject()
				return
			}
			defer func() { s.notify = nil; <-runs }()
			s.notify = func(u Update) {
				_ = json.NewEncoder(w).Encode(map[string]any{"event": u})
				w.(http.Flusher).Flush()
			}
			write(s.Run(r.Context(), d))
		case "Decide":
			var id, token string
			if len(args) != 3 || json.Unmarshal(args[0], &id) != nil || json.Unmarshal(args[1], &token) != nil {
				reject()
				return
			}
			write(s.Decide(id, token, string(args[2]) == "true"), nil)
		case "StopRun":
			var id string
			if len(args) != 1 || json.Unmarshal(args[0], &id) != nil {
				reject()
				return
			}
			s.StopRun(id)
			write(nil, nil)
		case "Stop":
			s.Stop()
			write(nil, nil)
		case "Close":
			s.Stop()
			write(nil, nil)
			select {
			case stop <- struct{}{}:
			default:
			}
		default:
			reject()
		}
	})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Context().Value(http.LocalAddrContextKey).(net.Addr).String()
		if r.Host != host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+host) ||
			strings.Contains(r.URL.Path, "..") {
			http.Error(w, "practice only", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	}))
	server.Start()
	t.Cleanup(server.Close)
	t.Cleanup(s.Stop)
	return server, stop
}
