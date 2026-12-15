package agent

import (
	"context"
	"errors"
	"image"
	"testing"
)

// The screen alternates between two states. Every click produces a visible
// change, so the immediately-unchanged check alone cannot catch this loop.
type toggle struct{ fake }

func (d *toggle) Apply(ctx context.Context, f *Frame, a Action) error {
	d.applied++
	d.version ^= 1
	return nil
}

func TestRevisitedViewStopsBeforeApproval(t *testing.T) {
	d := &toggle{}
	proposals, approvals := 0, 0
	p := next(func(ctx context.Context, r Request) (Action, error) {
		proposals++
		if proposals == 3 {
			return Action{Op: "wait", Amount: 50}, nil
		}
		return Action{Op: "click", X: 500 + proposals, Y: 240}, nil
	})
	r, err := Run(t.Context(), d, p, "toggle", Options{Mode: Review, Steps: 6}, Hooks{Confirm: func(context.Context, Event) bool { approvals++; return true }})
	if !errors.Is(err, ErrCycle) || proposals != 4 || approvals != 2 || d.applied != 2 || r.Stats.Applied != 2 {
		t.Fatal(r, err, proposals, approvals, d)
	}
}

func TestProgressGuard(t *testing.T) {
	f := &fake{}
	a, _ := f.Capture(t.Context(), 1280)
	copyOfA, _ := f.Capture(t.Context(), 1280)
	copyOfA.Screen = copyOfA.Screen.Add(image.Pt(20, 10))
	f.version++
	b, _ := f.Capture(t.Context(), 1280)
	var g progressGuard
	expect := func(frame *Frame, line string, want bool) {
		t.Helper()
		input, err := Parse(line)
		if err != nil || g.repeated(frame, input) != want {
			t.Error(line, want, err)
		}
	}
	expect(a, "click 400 250", false)
	expect(b, "click 400 250", false)
	expect(copyOfA, "click 402 246", true)
	expect(a, "click 500 200", false)
	expect(a, "key enter", false)
	expect(a, "key tab", false)
	expect(a, "key enter", true)
	expect(a, "drag 5 5 500 500", false)
	expect(a, "drag 5 5 800 800", false)
	expect(a, "drag 6 5 502 500", true)
	expect(a, "scroll 0 0 3", false)
	expect(a, "scroll 0 0 -3", false)
	expect(a, "scroll 3 4 2", true)
}

func BenchmarkCycleCheck(b *testing.B) {
	bounds := image.Rect(0, 0, 1280, 720)
	frame, err := NewFrame(image.NewRGBA(bounds), bounds)
	if err != nil {
		b.Fatal(err)
	}
	var guard progressGuard
	click := Action{Op: "click", X: 500, Y: 500}
	guard.repeated(frame, click)
	b.ReportAllocs()
	for b.Loop() {
		if !guard.repeated(frame, click) {
			b.Fatal("cycle missed")
		}
	}
}
