package uitest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"
)

// PendingModel exercises the real HTTP client against a test-only loopback
// destination. It cannot return a plan. Every request must be cancelled.
type PendingModel struct {
	*httptest.Server
	started, cancelled, invalid atomic.Int32
}

func NewPendingModel() *PendingModel {
	p := &PendingModel{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Model    string
			Messages []struct{ Images []string }
		}
		if req.Method != "POST" || req.URL.Path != "/api/chat" || req.Header.Get("Authorization") != "" ||
			json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(&body) != nil ||
			body.Model != "glide-cancellation-test" || len(body.Messages) != 2 || len(body.Messages[1].Images) != 1 {
			p.invalid.Add(1)
			http.Error(w, "unexpected test request", 400)
			return
		}
		p.started.Add(1)
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-req.Context().Done():
			p.cancelled.Add(1)
		case <-time.After(10 * time.Second):
			p.invalid.Add(1)
		}
	}))
	return p
}

func (p *PendingModel) Verify(n int) error {
	p.Close() // Wait for the final cancelled request to exit.
	if p.started.Load() != int32(n) || p.cancelled.Load() != int32(n) || p.invalid.Load() != 0 {
		return fmt.Errorf("model test expected %d requests, got %d starts, %d cancellations and %d errors", n, p.started.Load(), p.cancelled.Load(), p.invalid.Load())
	}
	return nil
}
