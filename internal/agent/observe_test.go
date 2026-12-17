package agent

import (
	"context"
	"errors"
	"image"
	"slices"
	"testing"
)

func TestSymbolLabelsNeedAccessibleNames(t *testing.T) {
	for _, label := range []string{"-", "−", "•••", "✕", "例", "7", "−7"} {
		p := &printed{findErr: ErrLabelMissing, lines: []TextLine{{Text: label, Box: image.Rect(1, 1, 4, 4)}}}
		_, err := Run(t.Context(), p, nil, `find "`+label+`"`, Options{Mode: Guide}, Hooks{})
		if label == "例" || label == "7" || label == "−7" {
			if err != nil || p.reads != 1 {
				t.Fatal(label, err, p.reads)
			}
		} else if !errors.Is(err, ErrSymbolLabel) || p.reads != 0 {
			t.Fatal(label, err, p.reads)
		}
		p.findErr = nil
		res, err := Run(t.Context(), p, nil, `find "`+label+`"`, Options{Mode: Guide}, Hooks{})
		if err != nil || res.State != "suggested" || p.applied != 0 {
			t.Fatal(label, res, err)
		}
	}
	p := &printed{findErr: ErrLabelMissing}
	calls := 0
	_, err := Run(t.Context(), p, next(func(context.Context, Request) (Action, error) {
		calls++
		return Action{Op: "locate", Text: "-"}, nil
	}), "subtract", Options{Mode: Guide}, Hooks{})
	if calls != 1 || !errors.Is(err, ErrSymbolLabel) {
		t.Fatal(calls, err)
	}
}

type laggingSwitches struct {
	*switches
	delayed     int
	synchronous bool
	cancel      context.CancelFunc
}

func (s *laggingSwitches) Synchronous() bool { return s.synchronous }
func (s *laggingSwitches) Switches(ctx context.Context, f *Frame) ([]Switch, error) {
	view, err := s.switches.Switches(ctx, f)
	if s.applied > 0 && s.delayed > 0 {
		s.delayed--
		view = slices.Clone(view)
		view[0].On = false
		if s.cancel != nil {
			s.cancel()
		}
	}
	return view, err
}

func TestObservePendingEffectIsReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name         string
		sync, cancel bool
		lag, reads   int
		want         error
	}{
		{"synchronous", true, false, 0, 3, nil},
		{"sync unchanged", true, false, 2, 3, ErrEffect},
		{"early", false, false, 0, 3, nil},
		{"late", false, false, 2, 5, nil},
		{"cancel", false, true, 3, 3, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			d := &laggingSwitches{switches: panel(), delayed: tc.lag, synchronous: tc.sync}
			if tc.cancel {
				d.cancel = cancel
			}
			confirmations := 0
			res, err := Run(ctx, d, nil, `check "Camera"`, Options{Mode: Review}, Hooks{Confirm: func(context.Context, Event) bool { confirmations++; return true }})
			if !errors.Is(err, tc.want) || d.applied != 1 || d.reads != tc.reads || confirmations != 1 ||
				(res.State == "done") != (tc.want == nil) || (res.Stats.Verified == 1) != (tc.want == nil) {
				t.Fatal(res, err, d.applied, d.reads, confirmations)
			}
		})
	}
}

func TestModelClaimIsNotEvidence(t *testing.T) {
	for _, apply := range []bool{false, true} {
		d := &fake{changed: true}
		p := next(func(_ context.Context, req Request) (Action, error) {
			if apply && len(req.History) == 0 {
				return Action{Op: "key", Text: "enter"}, nil
			}
			return Action{Op: "done", Text: "Saved."}, nil
		})
		res, err := Run(t.Context(), d, p, "save this", Options{Mode: Review}, Hooks{Confirm: yes, Notify: func(e Event) {
			if e.Stage == "done" {
				t.Fatal("emitted false completion")
			}
		}})
		if err != nil || res.State != "unverified" || !res.PlannerReply || res.Stats.Verified != 0 || (d.applied == 1) != apply {
			t.Fatal(res, err)
		}
	}
}

type blinkingTarget struct {
	fake
	band image.Rectangle
}

func (d *blinkingTarget) FindLabel(ctx context.Context, f *Frame, label string) (image.Rectangle, error) {
	return image.Rect(10, 10, 90, 40), ctx.Err()
}
func (d *blinkingTarget) Synchronous() bool { return true }
func (d *blinkingTarget) Capture(ctx context.Context, edge int) (*Frame, error) {
	d.captures++
	img := image.NewRGBA(image.Rect(0, 0, 640, 320))
	for y := d.band.Min.Y; y < d.band.Max.Y; y++ {
		for x := d.band.Min.X; x < d.band.Max.X; x++ {
			img.Pix[img.PixOffset(x, y)] = d.version
		}
	}
	return NewFrame(img, img.Rect)
}

func TestNarrowChangeRequiresFreshReview(t *testing.T) {
	for _, test := range []string{"accept", "decline", "stale again", "partial pixel", "wide", "tall", "disabled", "automatic", "typing", "model"} {
		t.Run(test, func(t *testing.T) {
			d := &blinkingTarget{band: image.Rect(20, 10, 22, 34)}
			opts := Options{Mode: Review, Replan: true}
			task := "click Target"
			var p Planner
			calls := 0
			want, approvals, inputs := error(nil), 2, 1
			switch test {
			case "decline":
				want, inputs = ErrRejected, 0
			case "stale again":
				want, inputs = ErrStale, 0
			case "partial pixel", "wide", "tall", "disabled":
				want, approvals, inputs = ErrStale, 1, 0
				switch test {
				case "partial pixel":
					d.band = image.Rect(20, 10, 21, 11)
				case "wide":
					d.band.Max.X = 24
				case "tall":
					d.band.Max.Y = 75
				case "disabled":
					opts.Replan = false
				}
			case "typing":
				task = "type Hello"
				want, approvals, inputs = ErrStale, 1, 0
			case "automatic":
				task = "scroll down"
				opts.Mode = Assist
				approvals = 0
			case "model":
				task = "continue here"
				p = next(func(_ context.Context, req Request) (Action, error) {
					calls++
					if len(req.History) == 0 {
						return Action{Op: "locate", Text: "Target"}, nil
					}
					return Action{Op: "done", Text: "Sent"}, nil
				})
			}
			var previews []*Frame
			res, err := Run(t.Context(), d, p, task, opts, Hooks{Confirm: func(_ context.Context, e Event) bool {
				previews = append(previews, e.Frame)
				if len(previews) == 1 || test == "stale again" {
					d.version++
				}
				return len(previews) == 1 || test != "decline"
			}})
			if !errors.Is(err, want) || len(previews) != approvals || d.applied != inputs || res.Stats.Replans != 0 ||
				(approvals == 2 && (res.Stats.Refreshes != 1 || previews[0].Equal(previews[1]))) || (test == "model" && calls != 2) {
				t.Fatal(res, err, d.applied, len(previews), calls)
			}
		})
	}
}
