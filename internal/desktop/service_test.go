package desktop

import (
	"context"
	"encoding/json"
	"strings"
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
	if err != nil || prompts != 2 || r.State != "done" || r.Stats.Requests != 0 || r.Stats.Applied != 2 {
		t.Fatal(r, err, prompts)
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
		if e.Stage == "preview" {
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
