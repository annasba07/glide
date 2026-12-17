package agent

import (
	"context"
	"errors"
	"image"
	"slices"
	"testing"
)

type switches struct {
	fake
	view      []Switch
	badEffect string
	reads     int
}

func panel() *switches {
	return &switches{view: []Switch{
		{Label: "Camera", Identity: "a", Bounds: image.Rect(1, 1, 4, 3)},
		{Label: "Passport", Identity: "b", Bounds: image.Rect(1, 4, 4, 6), On: true},
		{Label: "Music", Identity: "c", Bounds: image.Rect(5, 1, 7, 3)},
	}}
}
func (s *switches) Switches(ctx context.Context, f *Frame) ([]Switch, error) {
	s.reads++
	return s.view, ctx.Err()
}
func (s *switches) Apply(ctx context.Context, f *Frame, a Action) error {
	pt := Point(f.Screen, a.X, a.Y)
	for i, v := range s.view {
		if !pt.In(v.Bounds) {
			continue
		}
		s.applied++
		s.version++
		if s.badEffect != "none" {
			s.view[i].On = !v.On
		}
		switch s.badEffect {
		case "extra":
			s.view[2].On = true
		case "moved":
			s.view[2].Bounds = s.view[2].Bounds.Add(image.Pt(1, 1))
		case "replaced":
			s.view[1].Identity = "new"
		case "reorder":
			slices.Reverse(s.view)
		}
		return nil
	}
	return ErrInvalid
}
func propose(a Action) next { return func(context.Context, Request) (Action, error) { return a, nil } }

// Reproduce the same intentionally over-broad response for each paraphrase.
// No wording heuristic can grant permission, even for the first click.
func TestReviewWholeScopeBeforeFirstInput(t *testing.T) {
	bad, _ := States("+Camera", "-Passport")
	for _, suffix := range []string{"Leave everything else alone.", "Change no other items.", "Keep all other items unchanged.", "Don't change anything else.", "Make no other changes.", "Everything else must stay the same.", "Do not modify the other items.", "Make that one change only.", "Ne change rien d’autre."} {
		d := panel()
		n := 0
		r, err := Run(t.Context(), d, propose(bad), "Check Camera. "+suffix, Options{Mode: Assist}, Hooks{Confirm: func(_ context.Context, e Event) bool {
			n++
			if !e.Scope || e.Action != nil || !slices.Equal(e.Changes, []Change{{"Camera", true}, {"Passport", false}}) {
				t.Fatalf("%s incomplete preview %+v", suffix, e)
			}
			return false
		}})
		if !errors.Is(err, ErrRejected) || n != 1 || d.applied != 0 || r.Stats.Requests != 2 {
			t.Fatal(suffix, r, err)
		}
	}
}

func TestDisagreementBlocksBeforeReview(t *testing.T) {
	first, _ := States("+Camera", "-Passport")
	one, _ := States("+Camera")
	other, _ := States("+Camera", "+Music")
	unknown, _ := States("+Camera", "-Missing")
	reordered, _ := States("-passport", "+Camera", "-Music")
	resume := first
	resume.Op = "adjust"
	for _, tc := range []struct {
		name   string
		check  Action
		review bool
	}{
		{"narrower", one, false},
		{"different switch", other, false},
		{"unknown control", unknown, false},
		{"unexpected follow-up", resume, false},
		{"clarify", Action{Op: "ask", Text: "Which switches?"}, false},
		{"raw click", Action{Op: "click", X: 500, Y: 500}, false},
		{"same changes", reordered, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := panel()
			calls, reviews := 0, 0
			var previous *Frame
			const task = "Update my list"
			planner := next(func(_ context.Context, r Request) (Action, error) {
				calls++
				if r.RecheckGoal != (calls == 2) || len(r.History) != 0 || r.LastLabel != "" || r.Task != task || r.Frame == nil {
					t.Fatal("unexpected scope request", r)
				}
				if calls == 1 {
					previous = r.Frame
					return first, nil
				}
				if r.Frame != previous || calls != 2 {
					t.Fatal("scope needs the original observation")
				}
				return tc.check, nil
			})
			result, err := Run(t.Context(), d, planner, task, Options{Mode: Assist, Replan: true}, Hooks{Confirm: func(_ context.Context, e Event) bool {
				reviews++
				if !e.Scope || !slices.Equal(e.Changes, []Change{{"Camera", true}, {"Passport", false}}) {
					t.Fatal("the check replaced the proposal", e)
				}
				return false
			}})
			want, wantReviews := ErrScopeConflict, 0
			if tc.review {
				want, wantReviews = ErrRejected, 1
			}
			if !errors.Is(err, want) || calls != 2 || reviews != wantReviews || d.applied != 0 || result.Stats.Replans != 0 {
				t.Fatal(err, result, calls, reviews, d.applied)
			}
		})
	}
}

func TestVerifiedPlanAndEffectBoundary(t *testing.T) {
	a, _ := States("+camera", "-Passport", "-Music")
	for _, defect := range []string{"none", "extra", "moved", "replaced", "reorder", ""} {
		t.Run(defect, func(t *testing.T) {
			d := panel()
			d.badEffect = defect
			count := 0
			r, err := Run(t.Context(), d, propose(a), "update the list", Options{Mode: Review}, Hooks{Confirm: func(_ context.Context, e Event) bool {
				count++
				if len(e.Changes) != 2 || e.Scope != (count == 1) || e.Continue {
					t.Fatal(e)
				}
				if !e.Scope && (e.Action == nil || e.Index != count-1 || e.Source != "switch" || e.Label != e.Changes[e.Index-1].Label) {
					t.Fatal(e)
				}
				// Hook data is a copy and cannot authorize another location.
				e.Changes[0].Label = "Other"
				if e.Action != nil {
					e.Action.X = 900
				}
				return true
			}})
			if defect == "" || defect == "reorder" {
				if err != nil || r.State != "done" || d.applied != 2 || r.Stats.Verified != 2 || r.Stats.Requests != 2 || count != 3 || d.reads != 5 {
					t.Fatal(r, err, count, d)
				}
			} else if !errors.Is(err, ErrEffect) || d.applied != 1 || count != 2 || r.Stats.Verified != 0 {
				t.Fatal(r, err, count, d)
			}
		})
	}
}

func TestSwitchPreflight(t *testing.T) {
	for _, change := range []string{"unknown", "duplicate", "overlap", "outside", "empty", "steps", "stale", "state", "cancel first", "cancel second"} {
		t.Run(change, func(t *testing.T) {
			d := panel()
			a, _ := States("+Camera", "-Passport")
			o := Options{Mode: Review, Replan: true}
			want, applied := ErrSwitch, 0
			switch change {
			case "unknown":
				a, _ = States("+Camera", "-Unknown")
			case "duplicate":
				d.view[2].Label = "cAMera"
				want = ErrLabelAmbiguous
			case "overlap":
				d.view[2].Bounds = d.view[0].Bounds
				want = ErrLabelAmbiguous
			case "outside":
				d.view[0].Bounds = image.Rect(-2, 0, 1, 2)
			case "empty":
				d.view = nil
			case "steps":
				o.Steps = 1
				want = ErrLimit
			case "stale":
				d.staleAt = 2
				want = ErrStale
			case "state":
				want = ErrStale
			case "cancel first":
				want = ErrRejected
			case "cancel second":
				want, applied = ErrRejected, 1
			}
			r, err := Run(t.Context(), d, propose(a), "adjust items", o, Hooks{Confirm: func(_ context.Context, e Event) bool {
				if e.Scope {
					return true
				}
				if change == "state" {
					d.view[2].On = true
				}
				return change != "cancel first" && !(change == "cancel second" && e.Index == 2)
			}})
			if !errors.Is(err, want) || d.applied != applied || r.Stats.Replans != 0 {
				t.Fatal(r, d, err, want)
			}
		})
	}
}

func TestExactCommandsAndNoOp(t *testing.T) {
	for _, task := range []string{`check "Camera" then uncheck "Camera"`, `check "Camera" then click Next`, `check "Camera" then uncheck "missing"`, `uncheck ""`} {
		d := panel()
		if _, err := Run(t.Context(), d, next(clickPlanner), task, Options{Mode: Review}, Hooks{Confirm: yes}); err == nil || d.applied != 0 {
			t.Error(task, err)
		}
	}
	d := panel()
	r, err := Run(t.Context(), d, nil, `check "Passport"`, Options{Mode: Review}, Hooks{})
	if err != nil || r.State != "done" || r.Stats.Applied != 0 || r.Stats.Requests != 0 {
		t.Fatal(r, err)
	}
	r, err = Run(t.Context(), d, next(clickPlanner), `Check "Camera" then uncheck "Passport"`, Options{Mode: Assist}, Hooks{Confirm: func(_ context.Context, e Event) bool { return !e.Scope && len(e.Changes) == 2 }})
	if err != nil || r.Stats.Verified != 2 || r.Stats.Requests != 0 || !d.view[0].On || d.view[1].On {
		t.Fatal(r, err)
	}
}

func TestModelCannotReverseSwitch(t *testing.T) {
	goal, _ := States("+Camera")
	goal.Op = "adjust"
	undo, _ := States("-Camera")
	click, _ := clickRect(image.Rect(0, 0, 8, 8), panel().view[0].Bounds)
	for _, seq := range [][]Action{{click, click}, {goal, click}, {goal, undo}} {
		d := panel()
		calls := 0
		p := next(func(_ context.Context, r Request) (Action, error) {
			if calls > 1 {
				t.Fatal("extra proposal")
			}
			a := seq[calls]
			calls++
			return a, nil
		})
		r, err := Run(t.Context(), d, p, "modify this", Options{Mode: Review}, Hooks{Confirm: yes})
		if !errors.Is(err, ErrCycle) || d.applied != 1 || !d.view[0].On {
			t.Fatal(seq, r, d, err)
		}
	}
}

func TestContinueAfterVerifiedSwitches(t *testing.T) {
	for _, scenario := range []string{"already matched", "changed", "stale before save", "repeated goal"} {
		t.Run(scenario, func(t *testing.T) {
			d := panel()
			d.view[0].On = scenario == "already matched"
			goal, _ := States("+Camera")
			goal.Op = "adjust"
			n := 0
			p := next(func(_ context.Context, r Request) (Action, error) {
				n++
				switch n {
				case 1:
					return goal, nil
				case 2:
					if !r.SwitchesVerified {
						t.Fatal("planner was not informed of verification")
					}
					if scenario == "repeated goal" {
						return goal, nil
					}
					return Action{Op: "key", Text: "enter"}, nil
				default:
					t.Fatal("unexpected request")
				}
				return Action{}, ErrInvalid
			})
			saveAttempts := 0
			r, err := Run(t.Context(), d, p, "make changes and save", Options{Mode: Review, Replan: true}, Hooks{Confirm: func(_ context.Context, e Event) bool {
				if e.Action != nil && e.Action.Op == "key" {
					saveAttempts++
					if scenario == "stale before save" {
						d.view[1].On = false
						return true
					}
					return false
				}
				return true
			}})
			want := ErrRejected
			if scenario == "repeated goal" {
				want = ErrCycle
			}
			if scenario == "stale before save" {
				want = ErrStale
			}
			if !errors.Is(err, want) || n != 2 || r.Stats.Replans != 0 || d.applied > 1 || saveAttempts > 1 || !d.view[0].On {
				t.Fatal(r, err, n, saveAttempts)
			}
		})
	}
}

func TestPlannerCompletionIsDistinctFromVerification(t *testing.T) {
	for _, scenario := range []string{"no change", "verified", "unconfirmed save"} {
		t.Run(scenario, func(t *testing.T) {
			d := panel()
			d.view[0].On = scenario == "no change"
			goal, _ := States("+Camera")
			if scenario == "unconfirmed save" {
				goal.Op = "adjust"
			}
			p := next(func(_ context.Context, req Request) (Action, error) {
				if req.SwitchesVerified {
					// A model can claim that the save happened after a
					// verified switch click without ever requesting Save.
					return Action{Op: "done", Text: "Saved"}, nil
				}
				return goal, nil
			})
			res, err := Run(t.Context(), d, p, "Update camera", Options{Mode: Review}, Hooks{Confirm: yes})
			want := "done"
			if scenario == "unconfirmed save" {
				want = "unverified"
			}
			if err != nil || res.State != want || res.PlannerReply != (scenario == "unconfirmed save") || res.Stats.Verified != d.applied {
				t.Fatal(res, err)
			}
		})
	}
}

func TestNamedClickFollowUpCannotRepeat(t *testing.T) {
	d := &named{match: image.Rect(1, 2, 3, 6)}
	d.changed = true
	n, approvals := 0, 0
	p := next(func(_ context.Context, r Request) (Action, error) {
		n++
		switch n {
		case 1:
			return Action{Op: "locate", Text: "Camera"}, nil
		case 2:
			if r.LastLabel != "Camera" || r.Unchanged {
				t.Fatal("unnamed input")
			}
			d.match = d.match.Add(image.Pt(2, 0))
			return Action{Op: "wait", Amount: 50}, nil
		default:
			if r.LastLabel != "Camera" {
				t.Fatal("wait erased input history")
			}
			return Action{Op: "locate", Text: "Camera"}, nil
		}
	})
	res, err := Run(t.Context(), d, p, "do this once", Options{Mode: Review}, Hooks{Confirm: func(_ context.Context, e Event) bool { approvals++; return true }})
	if !errors.Is(err, ErrCycle) || approvals != 1 || res.Stats.Applied != 1 || n != 3 {
		t.Fatal(res, err, approvals, n)
	}
}

func TestReadOnlyResponsesAreNotVerification(t *testing.T) {
	for _, mode := range []Mode{Ask, Guide} {
		d := panel()
		p := propose(Action{Op: "done", Text: "Finished"})
		r, err := Run(t.Context(), d, p, "Is it finished?", Options{Mode: mode}, Hooks{})
		if err != nil || r.State != "answer" || !r.PlannerReply || d.applied != 0 {
			t.Fatal(r, err)
		}
	}
}

func TestSwitchVerificationCannotCoverEarlierRawInput(t *testing.T) {
	for _, change := range []string{"+Passport", "+Music"} {
		d := panel()
		goal, err := States(change)
		if err != nil {
			t.Fatal(err)
		}
		p := next(func(_ context.Context, r Request) (Action, error) {
			if len(r.History) == 0 {
				return Action{Op: "click", X: 280, Y: 235}, nil
			}
			return goal, nil
		})
		res, err := Run(t.Context(), d, p, "Click once and update another setting", Options{Mode: Review}, Hooks{Confirm: yes})
		if err != nil || res.State != "unverified" || res.Stats.Applied != res.Stats.Verified+1 {
			t.Fatal(change, res, err)
		}
	}
}
