package agent

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Mode string

const (
	Guide  Mode = "guide"
	Review Mode = "review"
	Assist Mode = "assist"
)

var (
	ErrStale      = errors.New("the window changed after capture. Check it and run again")
	ErrRejected   = errors.New("action declined")
	ErrNoProgress = errors.New("same action on an unchanged window. Stopped to avoid repeating it")
	ErrCycle      = errors.New("this action was already tried on the same view. Check the result before continuing")
	ErrLimit      = errors.New("step limit reached. Check the window before continuing")
	ErrNoPlanner  = errors.New("choose a vision model, or try a local command like “scroll down”")
)

type Target interface {
	Capture(context.Context, int) (*Frame, error)
	// Apply verifies the target's identity, geometry and focus again at dispatch.
	Apply(context.Context, *Frame, Action) error
}

type Request struct {
	Task      string
	Frame     *Frame
	History   []Action
	Unchanged bool
}

type Planner interface {
	Next(context.Context, Request) (Action, error)
}

type Options struct {
	Mode  Mode
	Steps int
	Edge  int
}

func (o *Options) defaults() error {
	if o.Mode == "" {
		o.Mode = Guide
	}
	if o.Steps == 0 {
		o.Steps = 10
	}
	if o.Edge == 0 {
		o.Edge = DefaultEdge
	}
	if (o.Mode != Guide && o.Mode != Review && o.Mode != Assist) || o.Steps < 1 || o.Steps > 30 || o.Edge < 640 || o.Edge > 2048 {
		return errors.New("invalid mode, step limit or image size")
	}
	return nil
}

type Event struct {
	Stage      string  `json:"stage"`
	Step       int     `json:"step"`
	LocalSteps int     `json:"localSteps,omitempty"`
	Label      string  `json:"label,omitempty"`
	Frame      *Frame  `json:"-"`
	Action     *Action `json:"action,omitempty"`
	Stats      Stats   `json:"stats"`
}

type Hooks struct {
	// Both hooks run serially on the worker. Confirm must honour cancellation.
	Notify  func(Event)
	Confirm func(context.Context, Event) bool
}

type Stats struct {
	Captures   int   `json:"captures"`
	Reused     int   `json:"reused"`
	Requests   int   `json:"requests"`
	Applied    int   `json:"applied"`
	CaptureMS  int64 `json:"captureMs"`
	PlanMS     int64 `json:"planMs"`
	DispatchMS int64 `json:"dispatchMs"`
	ElapsedMS  int64 `json:"elapsedMs"`
}

type Result struct {
	State   string `json:"state"`
	Message string `json:"message"`
	Stats   Stats  `json:"stats"`
}

// Assist is intentionally narrow. Never trust model assertions that a
// particular click or keystroke is safe to perform without confirmation.
func needsApproval(mode Mode, a Action, local bool) bool {
	if mode != Assist {
		return true
	}
	if a.Op == "scroll" {
		return false
	}
	if local && a.Op == "key" {
		switch a.Text {
		case "pageup", "pagedown", "ctrl+tab", "ctrl+shift+tab", "mod+plus", "mod+minus", "mod+0":
			return false
		}
	}
	return true
}

func pause(ctx context.Context, duration time.Duration) error {
	t := time.NewTimer(duration)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run plans at most one action per observation. A partial, stale or invalid
// response cannot enqueue a second action. No goroutine outlives a run here.
func Run(ctx context.Context, target Target, planner Planner, task string, opts Options, hooks Hooks) (res Result, err error) {
	start := time.Now()
	stats := &res.Stats
	defer func() { stats.ElapsedMS = time.Since(start).Milliseconds() }()
	if err := opts.defaults(); err != nil {
		return res, err
	}
	if !CleanText(task, MaxTask) {
		return res, errors.New("enter a single-line request of up to 2,000 characters")
	}
	commands, err := LocalCommands(task)
	local := len(commands) > 0
	if err != nil {
		return res, err
	}
	if len(commands) > opts.Steps {
		return res, errors.New("the local sequence exceeds the step limit")
	}
	if !local && planner == nil {
		return res, ErrNoPlanner
	}
	if target == nil {
		return res, errors.New("pick a window first")
	}

	var frame *Frame
	var history []Action
	var guard progressGuard
	if !local {
		history = make([]Action, 0, opts.Steps)
	}
	emit := func(stage string, step int, a *Action) Event {
		stats.ElapsedMS = time.Since(start).Milliseconds()
		event := Event{Stage: stage, Step: step, LocalSteps: len(commands), Frame: frame, Action: a, Stats: *stats}
		if local && commands[step-1].Op == "label" {
			event.Label = commands[step-1].Text
		}
		if hooks.Notify != nil {
			hooks.Notify(event)
		}
		return event
	}
	var captureTime, dispatchTime, planTime time.Duration
	capture := func(previous *Frame) (*Frame, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t := time.Now()
		f, e := target.Capture(ctx, opts.Edge)
		captureTime += time.Since(t)
		stats.CaptureMS = captureTime.Milliseconds()
		stats.Captures++
		if e != nil {
			return nil, e
		}
		if f == nil {
			return nil, errors.New("capture returned no image")
		}
		if f.Equal(previous) {
			stats.Reused++
			return previous, nil
		}
		return f, nil
	}
	locate := func(label string) (Action, error) {
		t := time.Now()
		a, err := clickLabel(ctx, target, frame, label)
		planTime += time.Since(t)
		stats.PlanMS = planTime.Milliseconds()
		return a, err
	}
	emit("capture", 1, nil)
	frame, err = capture(nil)
	if err != nil {
		return res, err
	}
	unchanged := false
	for step := 1; step <= opts.Steps; step++ {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		var a Action
		var label string
		if local {
			a = commands[step-1]
			if a.Op == "label" {
				label = a.Text
				emit("locating", step, nil)
				a, err = locate(label)
				if err != nil {
					return res, err
				}
			}
		} else {
			emit("planning", step, nil)
			t := time.Now()
			stats.Requests++
			a, err = planner.Next(ctx, Request{Task: task, Frame: frame, History: history, Unchanged: unchanged})
			planTime += time.Since(t)
			stats.PlanMS = planTime.Milliseconds()
			if err != nil {
				return res, err
			}
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := a.Validate(); err != nil {
			return res, err
		}
		if a.Op == "done" || a.Op == "ask" {
			emit(a.Op, step, &a)
			res.State, res.Message = a.Op, a.Text
			return res, nil
		}
		if opts.Mode == Guide {
			emit("suggested", step, &a)
			res.State, res.Message = "suggested", a.String()
			return res, nil
		}
		if a.Op == "wait" {
			emit("waiting", step, &a)
			if err = pause(ctx, time.Duration(a.Amount)*time.Millisecond); err != nil {
				return res, err
			}
		} else {
			if unchanged && len(history) > 0 && history[len(history)-1] == a {
				return res, ErrNoProgress
			}
			// A toggle can change after every click while returning to an
			// earlier view. Do not repeat that cycle, even across a wait.
			if !local && guard.repeated(frame, a) {
				return res, ErrCycle
			}
			// Compound requests always require review, even for navigation.
			if len(commands) > 1 || needsApproval(opts.Mode, a, local) {
				ev := emit("approval", step, &a)
				if hooks.Confirm == nil || !hooks.Confirm(ctx, ev) {
					if ctx.Err() != nil {
						return res, ctx.Err()
					}
					return res, ErrRejected
				}
			}
			if label != "" {
				// A provider can change an accessibility tree with no visual
				// update. Never substitute a new point for the approved click.
				again, e := locate(label)
				if e != nil {
					return res, e
				}
				if again != a {
					return res, ErrStale
				}
			}
			check, e := capture(frame)
			if e != nil {
				return res, e
			}
			if check != frame {
				return res, ErrStale
			}
			if err := ctx.Err(); err != nil {
				return res, err
			}
			emit("acting", step, &a)
			if err := ctx.Err(); err != nil {
				return res, err
			}
			t := time.Now()
			err = target.Apply(ctx, frame, a)
			dispatchTime += time.Since(t)
			stats.DispatchMS = dispatchTime.Milliseconds()
			if err != nil {
				return res, fmt.Errorf("input interrupted: %w", err)
			}
			stats.Applied++
			emit("applied", step, &a)
		}
		if !local {
			history = append(history, a)
		}
		finalLocal := step == len(commands)
		// Prefer the first stable post-action view. Poll locally with a
		// deadline. A busy animation cannot create an unbounded queue.
		before, prev := frame, frame
		for i, ms := range [...]int{60, 75, 115, 175} {
			if a.Op != "wait" {
				if err = pause(ctx, time.Duration(ms)*time.Millisecond); err != nil {
					return res, err
				}
			}
			f, e := capture(prev)
			if e != nil {
				return res, e
			}
			frame = f
			// Only the last local step can end with a single preview.
			if finalLocal || a.Op == "wait" || (i > 0 && f == prev && !f.Equal(before)) {
				break
			}
			prev = f
		}
		unchanged = frame.Equal(before)
		if finalLocal {
			emit("observed", step, nil)
			res.State, res.Message = "done", "Local command completed."
			if step > 1 {
				res.Message = fmt.Sprintf("%d local commands completed.", step)
			}
			return res, nil
		}
		if local && unchanged {
			emit("observed", step, nil)
			return res, errors.New("no visible change after the last command. Check the window before continuing")
		}
	}
	emit("observed", opts.Steps, nil)
	return res, ErrLimit
}
