package agent

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"strings"
	"sync"
	"testing"
	"time"
)

type fake struct {
	version           byte
	captures, applied int
	changed           bool
	staleAt           int
	err               error
}

func (t *fake) Capture(ctx context.Context, edge int) (*Frame, error) {
	t.captures++
	if t.captures == t.staleAt {
		t.version++
	}
	pix := image.NewRGBA(image.Rect(0, 0, 8, 8))
	pix.Pix[0] = t.version
	return NewFrame(pix, pix.Rect)
}
func (t *fake) Apply(ctx context.Context, _ *Frame, _ Action) error {
	t.applied++
	if t.changed {
		t.version++
	}
	return t.err
}

type next func(context.Context, Request) (Action, error)

func (n next) Next(c context.Context, r Request) (Action, error) { return n(c, r) }
func clickPlanner(ctx context.Context, r Request) (Action, error) {
	return Action{Op: "click", X: 23, Y: 24}, nil
}
func yes(context.Context, Event) bool { return true }

func TestGuideDefaultNeverApplies(t *testing.T) {
	target := &fake{}
	res, err := Run(t.Context(), target, next(clickPlanner), "find camera", Options{}, Hooks{Confirm: yes})
	if err != nil || res.State != "suggested" || target.applied != 0 || target.captures != 1 {
		t.Fatal(res, err, target)
	}
}
func TestReviewFailClosed(t *testing.T) {
	for _, tt := range []struct {
		name  string
		mode  Mode
		allow func(context.Context, Event) bool
		stale int
		want  error
	}{
		{"absent", Review, nil, 0, ErrRejected}, {"rejected", Review, func(context.Context, Event) bool { return false }, 0, ErrRejected},
		{"assist click", Assist, nil, 0, ErrRejected}, {"stale", Review, yes, 2, ErrStale},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := &fake{staleAt: tt.stale}
			_, err := Run(t.Context(), d, next(clickPlanner), "request", Options{Mode: tt.mode}, Hooks{Confirm: tt.allow})
			if !errors.Is(err, tt.want) || d.applied != 0 {
				t.Fatalf("%v %+v", err, d)
			}
		})
	}
}
func TestInstantSkipsPlanner(t *testing.T) {
	d := &fake{changed: true}
	res, err := Run(t.Context(), d, nil, "scroll down", Options{Mode: Assist}, Hooks{})
	if err != nil || res.Stats.Requests != 0 || d.applied != 1 || res.Stats.Reused != 1 || res.Stats.Captures != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, cmd := range []string{"type hello", "press enter", "/click 3 7", "press delete", "press mod+c"} {
		_, err = Run(t.Context(), d, nil, cmd, Options{Mode: Assist}, Hooks{})
		if !errors.Is(err, ErrRejected) || d.applied != 1 {
			t.Fatalf("applied %q", cmd)
		}
	}
}

func TestStoppedBeforeInput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &fake{}
	_, err := Run(ctx, d, next(clickPlanner), "test", Options{Mode: Review}, Hooks{Confirm: yes, Notify: func(e Event) {
		if e.Stage == "acting" {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) || d.applied != 0 {
		t.Fatal(err, d)
	}
}

func TestNoProgressAndBounds(t *testing.T) {
	for _, changed := range []bool{true, false} {
		d := &fake{changed: changed}
		res, err := Run(t.Context(), d, next(clickPlanner), "test", Options{Mode: Review, Steps: 2}, Hooks{Confirm: yes})
		if changed && (!errors.Is(err, ErrCycle) || d.applied != 1) {
			t.Fatal(err, d)
		}
		if !changed && (!errors.Is(err, ErrNoProgress) || d.applied != 1) {
			t.Fatal(err, d)
		}
		if res.Stats.Requests != 2 {
			t.Fatal("unbounded task")
		}
	}
	// Distinct steps still exercise the separate upper bound.
	d := &fake{changed: true}
	nextPoint := next(func(_ context.Context, r Request) (Action, error) {
		return Action{Op: "click", X: 100 + 500*len(r.History), Y: 300}, nil
	})
	res, err := Run(t.Context(), d, nextPoint, "test", Options{Mode: Review, Steps: 2}, Hooks{Confirm: yes})
	if !errors.Is(err, ErrLimit) || d.applied != 2 || res.Stats.Requests != 2 {
		t.Fatal(res, err, d)
	}
	d = &fake{}
	for _, o := range []Options{{Mode: "play"}, {Steps: -2}, {Steps: 31}, {Edge: 4096}} {
		if _, err := Run(t.Context(), d, next(clickPlanner), "test", o, Hooks{Confirm: yes}); err == nil || d.captures != 0 {
			t.Fatal("invalid options executed")
		}
	}
}

func TestWaitAndCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	_, err := Run(ctx, &fake{}, next(func(context.Context, Request) (Action, error) {
		return Action{Op: "wait", Amount: 1500}, nil
	}), "wait for it", Options{Mode: Review}, Hooks{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
func TestInvalidPlannerCannotDispatch(t *testing.T) {
	d := &fake{}
	_, err := Run(t.Context(), d, next(func(context.Context, Request) (Action, error) {
		return Action{Op: "key", Text: "alt+tab"}, nil
	}), "test", Options{Mode: Review}, Hooks{Confirm: yes})
	if !errors.Is(err, ErrInvalid) || d.applied != 0 {
		t.Fatal(err, d)
	}
}
func TestJPEGTextBoundaries(t *testing.T) {
	input := []byte(strings.Repeat("Go", 1025))
	for _, width := range []int{1, 2, 3, 400, 2048, 4096} {
		var writer jpegText
		for i := 0; i < len(input); i += width {
			part := input[i:min(len(input), i+width)]
			if n, err := writer.Write(part); n != len(part) || err != nil {
				t.Fatal(n, err)
			}
		}
		got, err := writer.finish()
		if err != nil || got != base64.StdEncoding.EncodeToString(input) {
			t.Fatal("bad Base64 at chunk width", width, err)
		}
	}
}

func TestFrameCache(t *testing.T) {
	d := &fake{}
	a, _ := d.Capture(t.Context(), 1280)
	b, _ := d.Capture(t.Context(), 1280)
	if !a.Equal(b) {
		t.Fatal("identical frames compare unequal")
	}
	b.Screen = b.Screen.Add(image.Pt(1, 0))
	if a.Equal(b) {
		t.Fatal("movement ignored")
	}
	b.Screen = a.Screen
	b.Pixels().Pix[7]++
	if a.Equal(b) {
		t.Fatal("single pixel change ignored")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			s, e := a.Base64JPEG()
			if e != nil {
				t.Error(e)
				return
			}
			img, e := jpeg.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(s)))
			if e != nil || img.Bounds() != a.Pixels().Rect {
				t.Errorf("invalid frame %v", e)
			}
		})
	}
	wg.Wait()
}
func BenchmarkIdenticalFrame(b *testing.B) {
	r := image.Rect(0, 0, 1280, 720)
	p, _ := NewFrame(image.NewRGBA(r), r)
	q, _ := NewFrame(image.NewRGBA(r), r)
	b.ReportAllocs()
	for b.Loop() {
		if !p.Equal(q) {
			b.Fatal("changed")
		}
	}
}
func BenchmarkEncode(b *testing.B) {
	r := image.Rect(0, 0, 1280, 720)
	p := image.NewRGBA(r)
	b.ReportAllocs()
	for b.Loop() {
		f, _ := NewFrame(p, r)
		_, _ = f.Base64JPEG()
	}
}

// A Writer reproduction moved the caret inside an existing sentence.
// The image did change. A second review of those pixels alone cannot
// establish that a model selected the intended paragraph.
func TestVisualPointerCannotEstablishTypingTarget(t *testing.T) {
	for _, first := range []Action{{Op: "click", X: 350, Y: 365}, {Op: "double", X: 400, Y: 510},
		{Op: "right", X: 180, Y: 640}, {Op: "drag", X: 20, Y: 20, X2: 543, Y2: 333}} {
		for _, edit := range []Action{{Op: "type", Text: "New paragraph."}, {Op: "key", Text: "enter"},
			{Op: "key", Text: "delete"}, {Op: "key", Text: "mod+a"}} {
			target := &fake{changed: true}
			proposals := []Action{first, edit}
			if edit.Op == "type" {
				proposals = []Action{first, {Op: "wait", Amount: 50}, edit}
			}
			p := next(func(_ context.Context, req Request) (Action, error) {
				return proposals[len(req.History)], nil
			})
			approved := 0
			res, err := Run(t.Context(), target, p, "Append to the document", Options{Mode: Review, Replan: true}, Hooks{
				Confirm: func(context.Context, Event) bool { approved++; return true },
			})
			if !errors.Is(err, ErrUnconfirmedFocus) || approved != 1 || res.Stats.Applied != 1 || target.applied != 1 {
				t.Fatalf("%s then %s: %v, approvals=%d inputs=%d", first.Op, edit.Op, err, approved, target.applied)
			}
		}
	}
}
