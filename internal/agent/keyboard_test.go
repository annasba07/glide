package agent

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"testing"
)

type focusTarget struct {
	blinkingTarget
	focus                 TextFocus
	blocked, onActivation bool
	reads                 int
}

func (t *focusTarget) KeyboardFocus(ctx context.Context, _ *Frame) (TextFocus, error) {
	t.reads++
	if t.blocked {
		return TextFocus{}, ErrLabelBlocked
	}
	return t.focus, ctx.Err()
}

func (t *focusTarget) ApplyKeyboard(ctx context.Context, f *Frame, a Action, want TextFocus) error {
	if t.onActivation || want != t.focus {
		return ErrStale
	}
	return t.Apply(ctx, f, a)
}

func TestSelectionGuard(t *testing.T) {
	for _, scenario := range []string{"hidden move", "control change", "lost", "invalid", "blocked", "activation", "blink", "unknown", "selection", "denied", "twice", "model write", "model navigation", "model delay", "guide"} {
		t.Run(scenario, func(t *testing.T) {
			d := &focusTarget{focus: TextFocus{Identity: "private", Bounds: image.Rect(2, 2, 280, 235), Start: 11, End: 11}}
			d.band = image.Rect(40, 21, 42, 41)
			if b, _ := json.Marshal(d.focus); string(b) != "{}" {
				t.Fatal("selection metadata escaped")
			}
			opts := Options{Mode: Review, Replan: true}
			task := "type Hello"
			var p Planner
			approvals, wantPrompts, wantWrites := 0, 1, 0
			want := ErrStale
			switch scenario {
			case "unknown":
				d.focus = TextFocus{}
			case "selection":
				d.focus.Start = 1
			case "blocked":
				d.blocked, want, wantPrompts = true, ErrLabelBlocked, 0
			case "invalid":
				d.focus.Start, wantPrompts = -1, 0
			case "activation":
				d.onActivation = true
			case "guide":
				opts.Mode, want, wantPrompts = Guide, nil, 0
			case "blink":
				want, wantPrompts, wantWrites = nil, 2, 1
			case "twice":
				wantPrompts = 2
			case "denied":
				want, wantPrompts = ErrRejected, 2
			case "model write", "model navigation", "model delay":
				task = "work on my document"
				if scenario == "model navigation" {
					want, wantPrompts, wantWrites = nil, 2, 1
				}
				p = next(func(ctx context.Context, r Request) (Action, error) {
					if len(r.History) > 0 {
						return Action{Op: "done", Text: "Sent"}, nil
					}
					if scenario == "model delay" {
						d.focus.Start++
						d.focus.End++
					}
					if scenario == "model navigation" {
						return Action{Op: "key", Text: "mod+end"}, nil
					}
					return Action{Op: "type", Text: "Hello"}, nil
				})
			}
			r, err := Run(t.Context(), d, p, task, opts, Hooks{Confirm: func(context.Context, Event) bool {
				approvals++
				switch scenario {
				case "hidden move":
					d.focus.End++
				case "control change":
					d.focus.Identity = "other"
				case "lost":
					d.focus = TextFocus{}
				case "activation", "model delay":
				default:
					if approvals == 1 || scenario == "twice" {
						d.version++
					}
				}
				return approvals == 1 || scenario != "denied"
			}})
			if !errors.Is(err, want) || approvals != wantPrompts || d.applied != wantWrites || r.Stats.Applied != wantWrites ||
				(scenario == "guide" && d.reads != 0) {
				t.Fatal(r, err, approvals, d.applied, d.reads)
			}
		})
	}
}
