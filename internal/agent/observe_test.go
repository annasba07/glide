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
