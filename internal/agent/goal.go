package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
)

// Switch is a local observation. Labels, identity and geometry from the
// accessibility API never become part of the provider request.
type Switch struct {
	Label    string
	Bounds   image.Rectangle
	On       bool
	Identity string
}

type SwitchReader interface {
	Switches(context.Context, *Frame) ([]Switch, error)
}

type Change struct {
	Label string `json:"label"`
	On    bool   `json:"on"`
}

var (
	ErrSwitch        = errors.New("could not verify a unique, enabled on/off control. Check its name or use Guide")
	ErrNoSwitches    = fmt.Errorf("%w. This window doesn’t expose the requested switch", ErrSwitch)
	ErrScopeConflict = errors.New("two readings disagree on which settings to change. No input was sent for this plan. Try naming one switch at a time")
	ErrEffect        = errors.New("could not verify the expected change. Check the window before continuing")
	ErrReadOnly      = errors.New("Ask only accepts answers. No input was sent")
)

const maxGoals = 16

func validLabel(s string) bool {
	return CleanText(s, 120) && strings.TrimSpace(s) == s && !strings.ContainsRune(s, '\uFFFD')
}

// The signed strings describe end states, never a queue of clicks.
func goals(text string) ([]Change, error) {
	var entries []string
	if len(text) > MaxLine || json.Unmarshal([]byte(text), &entries) != nil || len(entries) == 0 || len(entries) > maxGoals {
		return nil, ErrInvalid
	}
	out := make([]Change, 0, len(entries))
	for _, entry := range entries {
		if len(entry) < 2 || (entry[0] != '+' && entry[0] != '-') || !validLabel(entry[1:]) {
			return nil, ErrInvalid
		}
		for _, previous := range out {
			if strings.EqualFold(previous.Label, entry[1:]) {
				return nil, ErrInvalid
			}
		}
		out = append(out, Change{Label: entry[1:], On: entry[0] == '+'})
	}
	return out, nil
}

// States creates one bounded, terminal switch goal. Used by local planners.
func States(entries ...string) (Action, error) {
	b, err := json.Marshal(entries)
	if err != nil {
		return Action{}, err
	}
	a := Action{Op: "set", Text: string(b)}
	return a, a.Validate()
}

func snapshot(ctx context.Context, t Target, f *Frame) ([]Switch, error) {
	reader, ok := t.(SwitchReader)
	if !ok {
		return nil, ErrNoSwitches
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	v, err := reader.Switches(ctx, f)
	if err != nil {
		return nil, err
	}
	if len(v) == 0 {
		return nil, ErrNoSwitches
	}
	if len(v) > 128 {
		return nil, ErrSwitch
	}
	v = slices.Clone(v)
	// Normalize enumeration order without ignoring a renamed or moved control.
	slices.SortFunc(v, func(a, b Switch) int {
		if v := strings.Compare(a.Label, b.Label); v != 0 {
			return v
		}
		if a.Bounds.Min.Y != b.Bounds.Min.Y {
			if a.Bounds.Min.Y < b.Bounds.Min.Y {
				return -1
			}
			return 1
		}
		if a.Bounds.Min.X != b.Bounds.Min.X {
			if a.Bounds.Min.X < b.Bounds.Min.X {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Identity, b.Identity)
	})
	return v, ctx.Err()
}

type switchPlan struct {
	expect  []Switch
	indices []int
	changes []Change
	resume  bool
	cursor  int
}

func planSwitches(a Action, view []Switch, screen image.Rectangle) (*switchPlan, error) {
	targets, err := goals(a.Text)
	if err != nil {
		return nil, err
	}
	p := &switchPlan{expect: slices.Clone(view), resume: a.Op == "adjust"}
	for _, target := range targets {
		index := -1
		for i, v := range view {
			if strings.EqualFold(target.Label, v.Label) {
				if index >= 0 {
					return nil, ErrLabelAmbiguous
				}
				index = i
			}
		}
		if index < 0 {
			return nil, fmt.Errorf("%w: %q", ErrNoSwitches, target.Label)
		}
		v := view[index]
		if !validLabel(v.Label) {
			return nil, ErrSwitch
		}
		click, err := clickRect(screen, v.Bounds)
		if err != nil {
			return nil, ErrSwitch
		}
		point := Point(screen, click.X, click.Y)
		for i, other := range view {
			if i != index && point.In(other.Bounds) {
				return nil, ErrLabelAmbiguous
			}
		}
		if v.On == target.On {
			continue
		}
		p.indices = append(p.indices, index)
		p.changes = append(p.changes, Change{Label: v.Label, On: target.On})
	}
	return p, nil
}

func (r *run) startGoal(a Action) error {
	if r.completed != nil {
		return ErrCycle
	}
	r.notify("locating", nil)
	t := time.Now()
	state, err := snapshot(r.ctx, r.target, r.frame)
	if err == nil {
		r.plan, err = planSwitches(a, state, r.frame.Screen)
	}
	r.planningTime(t)
	if err != nil {
		return err
	}
	n := len(r.plan.changes)
	if n > r.opts.Steps-r.step+1 || n > maxLocalSteps {
		return ErrLimit
	}
	if !r.local() {
		for _, i := range r.plan.indices {
			if r.alreadyChanged(r.plan.expect[i]) {
				return ErrCycle
			}
		}
		if n > 1 && r.opts.Mode != Guide {
			if err := r.checkScope(); err != nil {
				return err
			}
		}
		// Review all proposed changes before even the first input.
		if r.opts.Mode != Guide && n > 0 && (n > 1 || r.plan.resume) {
			return r.confirm(nil, true)
		}
	}
	return nil
}

// Check scope against a second interpretation of the same user request
// and image. There is no proposal in that request, nor any control data.
// The two calls can share a model and can both be wrong. Agreement can
// only advance to review. It never authorizes an input.
func (r *run) checkScope() error {
	again, err := r.propose(scopeCheck)
	if err != nil {
		return err
	}
	if again.Op != "set" && again.Op != "adjust" {
		return ErrScopeConflict
	}
	p, err := planSwitches(again, r.plan.expect, r.frame.Screen)
	if err != nil || p.resume != r.plan.resume || len(p.changes) != len(r.plan.changes) {
		return ErrScopeConflict
	}
	// Compare actual changes, allowing different enumeration orders and
	// redundant statements of a state that already holds.
	for _, change := range p.changes {
		if !slices.Contains(r.plan.changes, change) {
			return ErrScopeConflict
		}
	}
	return nil
}

func (p *switchPlan) next(f *Frame) (Action, error) {
	if p.cursor >= len(p.indices) {
		return Action{}, ErrInvalid
	}
	return clickRect(f.Screen, p.expect[p.indices[p.cursor]].Bounds)
}
func (p *switchPlan) check(ctx context.Context, t Target, f *Frame, after bool) error {
	actual, err := snapshot(ctx, t, f)
	if err != nil {
		return err
	}
	if !after {
		if !slices.Equal(p.expect, actual) {
			return ErrStale
		}
		return nil
	}
	// Only the exact previous state can still be in flight. Any other
	// difference fails immediately, even if the target switch changed.
	if slices.Equal(p.expect, actual) {
		return errPending
	}
	i := p.indices[p.cursor]
	if len(actual) != len(p.expect) || actual[i].On != p.changes[p.cursor].On {
		return ErrEffect
	}
	actual[i].On = p.expect[i].On
	if !slices.Equal(p.expect, actual) {
		return ErrEffect
	}
	p.expect[i].On = p.changes[p.cursor].On
	p.cursor++
	return nil
}

// A later proposal cannot undo a verified change, even if it switches
// from a signed state to an ordinary click. Coordinates are an additional
// reason to stop, never sufficient authority to change a control.
func (r *run) alreadyChanged(s Switch) bool {
	for _, old := range r.verified {
		if old.Bounds == s.Bounds || (old.Identity != "" && old.Identity == s.Identity && strings.EqualFold(old.Label, s.Label)) {
			return true
		}
	}
	return false
}

func (r *run) preventReversal(a Action) error {
	if a.Op != "click" && a.Op != "double" {
		return nil
	}
	// A success message changes pixels. It does not justify clicking
	// the same button twice. Waiting does not reset this guard.
	for i := len(r.history) - 1; i >= 0; i-- {
		prev := r.history[i]
		if prev.Op == "wait" {
			continue
		}
		if (prev.Op == "click" || prev.Op == "double") && (prev.X == a.X && prev.Y == a.Y || r.lastLabel != "" && strings.EqualFold(r.lastLabel, r.label)) {
			return ErrCycle
		}
		break
	}
	p := Point(r.frame.Screen, a.X, a.Y)
	for _, old := range r.verified {
		if p.In(old.Bounds) {
			return ErrCycle
		}
	}
	// A visual model can miss the first checkmark and click the same
	// location on the changed screen. Inspect only a repeat candidate.
	reader, ok := r.target.(SwitchReader)
	if !ok {
		return nil
	}
	var state []Switch
	if r.plan != nil {
		state = r.plan.expect
	}
	for _, old := range r.history {
		if old.Op != "click" && old.Op != "double" {
			continue
		}
		before := Point(r.frame.Screen, old.X, old.Y)
		old.Op = a.Op
		if state == nil {
			if !sameInput(old, a) {
				continue
			}
			t := time.Now()
			view, err := reader.Switches(r.ctx, r.frame)
			r.planningTime(t)
			if err != nil {
				return err
			}
			state = view
		}
		for _, s := range state {
			if p.In(s.Bounds) && before.In(s.Bounds) {
				return ErrCycle
			}
		}
	}
	return nil
}
