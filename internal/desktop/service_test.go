package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"glide/internal/agent"
	"glide/internal/model"
)

func request() Start {
	return Start{ID: "first", Window: Practice, Task: "Pack camera", Mode: agent.Review}
}

func TestConsentAndRouting(t *testing.T) {
	s := New(nil, nil)
	for _, mode := range []agent.Mode{"play", "", agent.Review, agent.Assist} {
		d := Start{ID: "id", Window: "not-a-window", Mode: mode, Task: "next tab"}
		_, err := s.Run(t.Context(), d)
		if err == nil || (!strings.Contains(err.Error(), "review the destination") && !strings.Contains(err.Error(), "valid window")) {
			t.Errorf("unexpected attempt to open window in %s: %v", mode, err)
		}
	}
	d := request()
	d.Window = "other"
	d.Mode = agent.Guide
	if _, err := s.Check(d); err == nil {
		t.Fatal("missing planner")
	}
	d.Provider = model.Config{Kind: "compatible", Model: "test", Base: "https://example.com/v1"}
	r, err := s.Check(d)
	if err != nil || r.Destination != "https://example.com/v1" || r.Control {
		t.Fatal(r, err)
	}
	d.Destination = "https://another.example"
	if _, err := s.Run(t.Context(), d); err == nil || !strings.Contains(err.Error(), "review the destination") {
		t.Fatal("destination mismatch accepted")
	}
	d.Task = "next tab"
	r, err = s.Check(d)
	if err != nil || r.Destination != "" || !r.Instant {
		t.Fatal("instant command sent to model", err)
	}
	t.Setenv("OPENAI_API_KEY", "secret-value")
	body, _ := json.Marshal(s.Info())
	if strings.Contains(string(body), "secret-value") {
		t.Fatal("key leaked")
	}
}

func TestPracticeAndApproval(t *testing.T) {
	var s *Service
	var frames, challenges, sequence int
	s = New(func(u Update) {
		if !u.Practice || u.ID != "first" || u.Sequence <= sequence {
			t.Errorf("bad update %+v", u.Event)
		}
		sequence = u.Sequence
		if u.Image != nil {
			frames++
		}
		if u.Stage == "approval" {
			challenges++
			if u.Image == nil || u.FrameSequence != u.Sequence {
				t.Error("first offline approval must carry the exact preview")
			}
			if u.Challenge == "" || s.Decide("other", u.Challenge, true) || s.Decide(u.ID, "invalid", true) {
				t.Error("stale approval accepted")
			}
			if !s.Decide(u.ID, u.Challenge, true) || s.Decide(u.ID, u.Challenge, true) {
				t.Error("challenge did not apply exactly once")
			}
		}
	}, nil)
	before, err := s.Preview(t.Context(), Practice, true)
	if err != nil || before.JPEG == "" {
		t.Fatal(err)
	}
	d := request()
	res, err := s.Run(t.Context(), d)
	if err != nil || res.State != "done" || res.Sequence != sequence || frames != 2 || challenges != 1 || res.Stats.Applied != 1 {
		t.Fatal(res, err, frames, challenges)
	}
	after, err := s.Preview(t.Context(), Practice, false)
	if err != nil || before.JPEG == after.JPEG {
		t.Fatal("action did not update pixels")
	}
	reset, err := s.Preview(t.Context(), Practice, true)
	if err != nil || before.JPEG != reset.JPEG {
		t.Fatal("reset failed")
	}
}

func TestPreviewReferenceOnlyForIdenticalInitialImage(t *testing.T) {
	for _, match := range []bool{true, false} {
		var s *Service
		var frames []*Image
		s = New(func(u Update) {
			if u.Image != nil {
				frames = append(frames, u.Image)
			}
			if u.Stage == "approval" {
				if u.Image == nil || u.FrameSequence != u.Sequence || !s.Decide(u.ID, u.Challenge, true) {
					t.Fatal("approval lost its preview or single-use challenge")
				}
			}
		}, nil)
		before, err := s.Preview(t.Context(), Practice, true)
		if err != nil || before.ID == "" || before.JPEG == "" {
			t.Fatal("empty initial preview", err)
		}
		d := request()
		d.PreviewID = before.ID
		if !match {
			d.PreviewID += "-bad"
		}
		r, err := s.Run(t.Context(), d)
		if err != nil || r.State != "done" || r.Stats.Verified != 1 || r.Stats.Captures < 3 || len(frames) != 2 {
			t.Fatal("missing capture or verification", r.Stats, err)
		}
		if frames[0].ID != before.ID || (frames[0].JPEG == "") != match ||
			(!match && frames[0].JPEG != before.JPEG) || frames[1].ID == before.ID || frames[1].JPEG == "" {
			t.Fatal("wrong image reference", match)
		}
	}
}

func TestLocalSequenceAvoidsConfiguredProvider(t *testing.T) {
	d := request()
	d.Task = "Click Camera then click Headphones"
	d.UseModel = true
	// If this is routed incorrectly, the missing vision model fails locally.
	d.Provider = model.Config{Kind: "openai"}
	var s *Service
	var prompts, frameSeq, lastApproved int
	var oldToken string
	s = New(func(u Update) {
		if u.Image != nil {
			frameSeq = u.Sequence
		}
		if u.Stage != "approval" {
			return
		}
		prompts++
		if u.Step != prompts || u.LocalSteps != 2 || prompts > 2 || u.Label != []string{"Camera", "Headphones"}[prompts-1] || u.FrameSequence != frameSeq || frameSeq <= lastApproved {
			t.Fatal("review missing step, label or current frame")
		}
		if s.Decide(u.ID, oldToken, true) || !s.Decide(u.ID, u.Challenge, true) {
			t.Fatal("wrong challenge accepted")
		}
		lastApproved = frameSeq
		oldToken = u.Challenge
	}, nil)
	route, err := s.Check(d)
	if err != nil || route.LocalSteps != 2 || route.Destination != "" || !route.Instant {
		t.Fatal(route, err)
	}
	r, err := s.Run(t.Context(), d)
	if err != nil || prompts != 2 || r.State != "sent" || r.Stats.Requests != 0 || r.Stats.Applied != 2 {
		t.Fatal(r, err, prompts)
	}
}

func TestExpiredApprovalDoesNotDispatch(t *testing.T) {
	var s *Service
	seen := false
	s = New(func(u Update) {
		if u.Stage != "approval" {
			return
		}
		seen = true
		// Simulate delayed delivery to the UI without waiting a minute.
		s.mu.Lock()
		s.pending.expires = time.Now().Add(-time.Second)
		s.mu.Unlock()
		if s.Decide(u.ID, u.Challenge, true) {
			t.Fatal("accepted expired approval")
		}
	}, nil)
	result, err := s.Run(t.Context(), request())
	if err != nil || !seen || result.State != "stopped" || result.Stats.Applied != 0 {
		t.Fatal(result, err)
	}
}

func TestStopAndSingleFlight(t *testing.T) {
	waiting := make(chan Update, 1)
	s := New(func(u Update) {
		if u.Stage == "approval" {
			waiting <- u
		}
	}, nil)
	result := make(chan Report, 1)
	go func() { r, _ := s.Run(t.Context(), request()); result <- r }()
	var prompt Update
	select {
	case prompt = <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("no approval")
	}
	if _, err := s.Run(t.Context(), request()); err == nil {
		t.Fatal("overlap allowed")
	}
	if _, err := s.Preview(t.Context(), Practice, true); err == nil {
		t.Fatal("reset while running")
	}
	s.Stop()
	if s.Decide(prompt.ID, prompt.Challenge, true) {
		t.Fatal("late answer accepted")
	}
	select {
	case r := <-result:
		if r.State != "stopped" || r.Stats.Applied != 0 {
			t.Fatal(r)
		}
	case <-time.After(time.Second):
		t.Fatal("Stop blocked")
	}
	d := request()
	d.Mode = agent.Guide
	r, err := s.Run(t.Context(), d)
	if err != nil || r.State != "suggested" || r.Stats.Applied != 0 {
		t.Fatal(r, err)
	}
}

func TestPracticeAutoCannotEscape(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := New(func(e Update) {
		if e.Stage == "acting" {
			cancel()
		}
	}, nil)
	d := request()
	d.Mode = "play"
	r, err := s.Run(ctx, d)
	if err != nil || r.State != "stopped" || r.Stats.Applied != 0 {
		t.Fatal(r, err)
	}
	d.Window = "os"
	d.AllowControl = true
	if _, err = s.Run(t.Context(), d); err == nil {
		t.Fatal("play mode on OS target")
	}
}

func TestReadOnlyRouting(t *testing.T) {
	s := New(nil, nil)
	d := request()
	d.Mode = agent.Ask
	d.Task = "Click Camera"
	r, err := s.Check(d)
	if err != nil || r.Control || r.Instant || r.LocalSteps != 0 || r.Destination != "" {
		t.Fatal(r, err)
	}
	before, _ := s.Preview(t.Context(), Practice, false)
	report, err := s.Run(t.Context(), d)
	after, _ := s.Preview(t.Context(), Practice, false)
	if err != nil || before.JPEG != after.JPEG || report.Stats.Applied != 0 {
		t.Fatal(report, err)
	}
	d.Window = "some live window"
	d.Provider = model.Config{Kind: "compatible", Model: "vision", Base: "https://example.com/v1"}
	r, err = s.Check(d)
	if err != nil || r.Control || r.Instant || r.Destination != "https://example.com/v1" {
		t.Fatal(r, err)
	}
}

func TestPlanApprovalNeverApprovesAClick(t *testing.T) {
	var s *Service
	var challenge string
	var count, frame int
	s = New(func(u Update) {
		if u.Image != nil {
			frame = u.Sequence
		}
		if u.Stage != "approval" {
			return
		}
		count++
		if len(u.Changes) != 3 || u.FrameSequence != frame || frame == 0 || u.Challenge == "" {
			t.Error("bad approval", u.Event)
		}
		switch count {
		case 1:
			if u.Action != nil || !u.Scope || !s.Decide(u.ID, u.Challenge, true) {
				t.Fatal("missing plan approval")
			}
			challenge = u.Challenge
		case 2:
			if u.Scope || u.Action == nil || u.Label != "Headphones" || u.Index != 1 || s.Decide(u.ID, challenge, true) || !s.Decide(u.ID, u.Challenge, false) {
				t.Fatal("expected fresh click approval")
			}
		default:
			t.Fatal("continued after rejection")
		}
	}, nil)
	d := request()
	d.Task = "Pack everything"
	res, err := s.Run(t.Context(), d)
	if err != nil || count != 2 || res.Stats.Applied != 0 || res.State != "stopped" {
		t.Fatal(res, err, count)
	}
}

// Drive the real Ollama adapter and desktop event path with a test server.
// The first response expands the request. The second interpretation must
// receive the same observation without being shown that extra change.
func TestScopeDisagreementThroughProvider(t *testing.T) {
	type message struct {
		Content string
		Images  []string
	}
	var calls atomic.Int32
	d := request()
	d.Task = "Check Camera. Leave everything else alone."
	d.UseModel = true
	approvals := 0
	s := New(func(u Update) {
		if u.Stage == "approval" {
			approvals++
			t.Fatal("conflicting goal reached review")
		}
	}, nil)
	before, err := s.Preview(t.Context(), Practice, true)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var payload struct{ Messages []message }
		if req.URL.Path != "/api/chat" || json.NewDecoder(req.Body).Decode(&payload) != nil || len(payload.Messages) != 2 {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		instruction, input := payload.Messages[0].Content, payload.Messages[1]
		if len(input.Images) != 1 || input.Images[0] != before.JPEG || !strings.Contains(input.Content, d.Task) || strings.Contains(input.Content, "Passport") {
			t.Error("mismatched task or leaked goal")
		}
		answer := `{"op":"set","on":["Camera"],"off":["Passport"],"then":"stop"}`
		if n := calls.Add(1); n == 2 {
			if !strings.Contains(instruction, "independently") || strings.Contains(instruction, "Passport") {
				t.Error("expected a second reading of the original task")
			}
			answer = `{"op":"set","on":["Camera"],"off":[],"then":"stop"}`
		} else if n != 1 {
			t.Error("unexpected retry")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": message{Content: answer}, "done": true})
	}))
	defer srv.Close()
	d.Provider = model.Config{Kind: "ollama", Base: srv.URL, Model: "test"}
	r, err := s.Check(d)
	if err != nil || r.Destination != srv.URL || r.Control {
		t.Fatal(r, err)
	}
	d.Destination = r.Destination
	result, err := s.Run(t.Context(), d)
	if err != nil || result.State != "error" || result.Message != agent.ErrScopeConflict.Error() || result.Stats.Applied != 0 || calls.Load() != 2 || approvals != 0 {
		t.Fatal(result, err, calls.Load(), approvals)
	}
	after, err := s.Preview(t.Context(), Practice, false)
	if err != nil || before.JPEG != after.JPEG {
		t.Fatal("the practice list changed", err)
	}
}

func TestStopBeforeStartAndLateStop(t *testing.T) {
	var s *Service
	d := request()
	events := 0
	s = New(func(e Update) {
		events++
		if e.Stage == "approval" {
			s.StopRun("first")
			if !s.Decide(e.ID, e.Challenge, true) {
				t.Fatal("late stop affected another request")
			}
		}
	}, nil)
	s.StopRun(d.ID)
	res, err := s.Run(t.Context(), d)
	if err != nil || res.State != "stopped" || events != 0 || res.Stats.Applied != 0 {
		t.Fatal(res, err, events)
	}
	d.ID = "second"
	res, err = s.Run(t.Context(), d)
	if err != nil || res.State != "done" || res.Stats.Verified != 1 {
		t.Fatal(res, err)
	}
}

func TestOfflinePracticeReportsBatch(t *testing.T) {
	var sent []Update
	s := New(func(e Update) { sent = append(sent, e) }, nil)
	d := request()
	d.Mode, d.Task = "play", "Pack everything"
	r, err := s.Run(t.Context(), d)
	if err != nil || r.State != "done" || r.Stats.Verified != 3 || len(sent) != 1 ||
		sent[0].Stage != "acting" || sent[0].Image != nil || len(r.Updates) != 4 || r.Sequence != 5 {
		t.Fatalf("unexpected practice result %v, sent=%d, returned=%d, err=%v", r.Stats, len(sent), len(r.Updates), err)
	}
	for i, u := range r.Updates {
		final := i == 3
		if u.Sequence != i+2 || u.ID != d.ID || !u.Practice || (u.Image != nil) != final ||
			(final && u.Stage != "observed") || (!final && u.Stage != "applied") {
			t.Fatal("bad batched event", i, u.Stage)
		}
	}
}

// Include the verified changes, final JPEG and IPC response encoding.
// The initial preview has already been displayed when the user clicks Run.
func BenchmarkOfflinePractice(b *testing.B) {
	for _, task := range []string{"Pack the camera", "Pack everything"} {
		b.Run(task, func(b *testing.B) {
			s := New(func(Update) {}, nil)
			d := request()
			d.Mode, d.Task = "play", task
			ctx := b.Context()
			initial, err := s.Preview(ctx, Practice, true)
			if err != nil {
				b.Fatal(err)
			}
			d.PreviewID = initial.ID
			b.ReportAllocs()
			for b.Loop() {
				s.list.Reset()
				r, err := s.Run(ctx, d)
				if err != nil || r.State != "done" || r.Stats.Verified == 0 {
					b.Fatal(r.Stats, err)
				}
				if _, err := json.Marshal(r); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
