package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Mode string

const (
	Ask    Mode = "ask"
	Guide  Mode = "guide"
	Review Mode = "review"
	Assist Mode = "assist"
)

var (
	ErrUnconfirmedFocus = errors.New("cannot confirm keyboard focus after a visual pointer action. Place the cursor yourself and start a new task, or use a named field")
	ErrSymbolLabel      = errors.New("a symbol-only label needs an exact accessibility match")
	ErrStale            = errors.New("the window changed after capture. Check it and run again")
	ErrRejected         = errors.New("action declined")
	ErrNoProgress       = errors.New("same action on an unchanged window. Stopped to avoid repeating it")
	ErrCycle            = errors.New("this could repeat an action or reverse a switch change. Check the result before continuing")
	ErrLimit            = errors.New("step limit reached. Check the window before continuing")
	ErrNoPlanner        = errors.New("choose a vision model, or try a local command like “scroll down”")
)

type Target interface {
	Capture(context.Context, int) (*Frame, error)
	// Apply verifies the target's identity, geometry and focus again at dispatch.
	Apply(context.Context, *Frame, Action) error
}

// SynchronousTarget commits changes during Apply. All targets still get a
// fresh capture after each action, even when no settling time is needed.
type SynchronousTarget interface {
	Target
	Synchronous() bool
}

type Request struct {
	Task             string
	Frame            *Frame
	History          []Action
	Unchanged        bool
	ReadOnly         bool
	VisualOnly       bool
	RecheckGoal      bool
	Replanned        bool
	SwitchesVerified bool
	// LastLabel echoes only a proposal from this provider. Never populate
	// it with a name obtained from accessibility or local OCR.
	LastLabel     string
	AfterFollowUp bool
}

type Planner interface {
	Next(context.Context, Request) (Action, error)
}

type Options struct {
	Mode   Mode
	Steps  int
	Edge   int
	Replan bool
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
	if (o.Mode != Ask && o.Mode != Guide && o.Mode != Review && o.Mode != Assist) || o.Steps < 1 || o.Steps > 30 || o.Edge < 640 || o.Edge > 2048 {
		return errors.New("invalid mode, step limit or image size")
	}
	return nil
}

type Event struct {
	Stage      string   `json:"stage"`
	Step       int      `json:"step"`
	LocalSteps int      `json:"localSteps,omitempty"`
	Label      string   `json:"label,omitempty"`
	Source     string   `json:"source,omitempty"`
	Changes    []Change `json:"changes,omitempty"`
	Index      int      `json:"index,omitempty"`
	Scope      bool     `json:"scope,omitempty"`
	Continue   bool     `json:"continue,omitempty"`
	Frame      *Frame   `json:"-"`
	Action     *Action  `json:"action,omitempty"`
	Stats      Stats    `json:"stats"`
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
	Verified   int   `json:"verified"`
	Replans    int   `json:"replans"`
	Refreshes  int   `json:"refreshes"`
	CaptureMS  int64 `json:"captureMs"`
	PlanMS     int64 `json:"planMs"`
	DispatchMS int64 `json:"dispatchMs"`
	ReadyMS    int64 `json:"readyMs"`
	ApprovalMS int64 `json:"approvalMs"`
	VerifyMS   int64 `json:"verifyMs"`
	ElapsedMS  int64 `json:"elapsedMs"`
}

type Result struct {
	State string `json:"state"`
	// PlannerReply distinguishes a claim from a locally verified outcome.
	PlannerReply bool   `json:"plannerReply,omitempty"`
	Message      string `json:"message"`
	Stats        Stats  `json:"stats"`
}

// Assist is intentionally narrow. Never trust model assertions that a
// particular click or keystroke is safe to perform without confirmation.
func needsApproval(mode Mode, a Action, local bool) bool {
	if mode != Assist {
		return true
	}
	if local && a.Op == "scroll" {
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

// Commands is shared by preflight and dispatch. Ask treats the entire
// request as a question, including text that looks like a local command.
func Commands(task string, mode Mode) ([]Action, error) {
	if mode == Ask {
		return nil, nil
	}
	return LocalCommands(task)
}

type run struct {
	ctx                                 context.Context
	start                               time.Time
	target                              Target
	planner                             Planner
	task                                string
	opts                                Options
	hooks                               Hooks
	stats                               *Stats
	commands                            []Action
	frame                               *Frame
	history                             []Action
	lastLabel                           string
	visualFocus                         bool
	keyboard                            keyboardCheck
	afterFollowUp                       bool
	plannerReply                        bool
	verified                            []Switch
	guard                               progressGuard
	text                                textCache
	plan                                *switchPlan
	fields                              *fieldPlan
	step                                int
	label, source                       string
	unchanged, replanned                bool
	completed                           *switchPlan
	ready                               bool
	approvalTime, verifyTime            time.Duration
	captureTime, dispatchTime, planTime time.Duration
}

func (r *run) local() bool { return len(r.commands) > 0 }
func (r *run) emit(stage string, a *Action, scope bool) Event {
	r.stats.ElapsedMS = time.Since(r.start).Milliseconds()
	if !r.ready && (scope || a != nil) {
		r.ready = true
		r.stats.ReadyMS = r.stats.ElapsedMS
	}
	ev := Event{Stage: stage, Step: r.step, LocalSteps: len(r.commands), Frame: r.frame, Stats: *r.stats,
		Label: r.label, Source: r.source, Scope: scope}
	if a != nil {
		copy := *a
		ev.Action = &copy
	}
	if r.plan != nil {
		ev.Changes = slices.Clone(r.plan.changes)
		ev.Index = r.plan.cursor + 1
		ev.Continue = r.plan.resume
	}
	if r.hooks.Notify != nil {
		r.hooks.Notify(ev)
	}
	return ev
}
func (r *run) notify(stage string, a *Action) { r.emit(stage, a, false) }
func (r *run) confirm(a *Action, scope bool) error {
	ev := r.emit("approval", a, scope)
	if err := r.ctx.Err(); err != nil {
		return err
	}
	start := time.Now()
	defer func() {
		r.approvalTime += time.Since(start)
		r.stats.ApprovalMS = r.approvalTime.Milliseconds()
	}()
	if r.hooks.Confirm == nil || !r.hooks.Confirm(r.ctx, ev) {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		return ErrRejected
	}
	return r.ctx.Err()
}

func (r *run) capture(previous *Frame) (*Frame, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	t := time.Now()
	f, err := r.target.Capture(r.ctx, r.opts.Edge)
	r.captureTime += time.Since(t)
	r.stats.CaptureMS = r.captureTime.Milliseconds()
	r.stats.Captures++
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, errors.New("capture returned no image")
	}
	if f.Equal(previous) {
		r.stats.Reused++
		return previous, nil
	}
	r.text = textCache{}
	return f, nil
}

func (r *run) planningTime(t time.Time) {
	r.planTime += time.Since(t)
	r.stats.PlanMS = r.planTime.Milliseconds()
}

type planningPass uint8

const (
	primary planningPass = iota
	visualHint
	scopeCheck
)

func (r *run) propose(pass planningPass) (Action, error) {
	if pass == primary {
		r.keyboard = r.observeKeyboard()
	}
	if r.local() {
		return r.commands[r.step-1], nil
	}
	if err := r.ctx.Err(); err != nil {
		return Action{}, err
	}
	if r.stats.Requests >= r.opts.Steps {
		return Action{}, ErrLimit
	}
	if pass == scopeCheck {
		r.notify("checking", nil)
	} else {
		r.notify("planning", nil)
	}
	r.stats.Requests++
	t := time.Now()
	a, err := r.planner.Next(r.ctx, Request{
		Task: r.task, Frame: r.frame, History: slices.Clone(r.history),
		Unchanged: r.unchanged, ReadOnly: r.opts.Mode == Ask, VisualOnly: pass == visualHint, RecheckGoal: pass == scopeCheck,
		Replanned: r.replanned, SwitchesVerified: r.completed != nil,
		LastLabel: r.lastLabel, AfterFollowUp: r.afterFollowUp,
	})
	r.planningTime(t)
	r.replanned = false
	if err != nil {
		return Action{}, err
	}
	if err := r.ctx.Err(); err != nil {
		return Action{}, err
	}
	if err := a.Validate(); err != nil {
		return Action{}, err
	}
	r.plannerReply = a.Op == "done" || a.Op == "ask"
	if !r.plannerReply {
		if r.opts.Mode == Ask {
			return Action{}, ErrReadOnly
		}
		if pass == visualHint && !a.Pointer() {
			return Action{}, ErrInvalid
		}
	}
	return a, nil
}

// Only Guide can ask the same provider for a visual hint if control
// metadata is missing. Never send a direct command to a model, downgrade
// a live input, or guess between ambiguous or protected controls.
func (r *run) hint(err error) (Action, error) {
	if r.opts.Mode != Guide || r.local() || r.step >= r.opts.Steps || !(errors.Is(err, ErrLabelMissing) || errors.Is(err, ErrTextUnavailable) || errors.Is(err, ErrNoSwitches) || errors.Is(err, ErrAccessibilityUnavailable)) {
		return Action{}, err
	}
	r.label, r.source = "", "vision"
	r.step++
	return r.propose(visualHint)
}

// next resolves exactly one candidate on the current observation. A model
// may describe several end states. Only a local reader can choose a switch.
func (r *run) next() (Action, error) {
	r.label, r.source = "", ""
	for r.plan == nil {
		a, err := r.propose(primary)
		if err != nil {
			return Action{}, err
		}
		switch a.Op {
		case "label", "locate":
			r.label = a.Text
			r.notify("locating", nil)
			t := time.Now()
			a, r.source, err = r.text.locate(r.ctx, r.target, r.frame, a.Text, a.Op == "locate")
			r.planningTime(t)
			if err != nil {
				return r.hint(err)
			}
			return a, nil
		case "set", "adjust":
			if err := r.startGoal(a); err != nil {
				return r.hint(err)
			}
			if len(r.plan.changes) > 0 {
				break
			}
			if !r.plan.resume {
				r.plan = nil
				return Action{Op: "done", Text: "The requested switches already match."}, nil
			}
			// No click was needed. Use the same observation only if it
			// is still current and spend one step on the follow-up.
			if r.step >= r.opts.Steps {
				return Action{}, ErrLimit
			}
			check, err := r.capture(r.frame)
			if err != nil {
				return Action{}, err
			}
			if check != r.frame {
				return Action{}, ErrStale
			}
			r.completed, r.plan = r.plan, nil
			r.step++
		default:
			return a, nil
		}
	}
	r.source = "switch"
	r.label = r.plan.changes[r.plan.cursor].Label
	return r.plan.next(r.frame)
}

func (r *run) checkLabel(a Action) error {
	t := time.Now()
	defer r.planningTime(t)
	if p := r.effect(); p != nil {
		return p.check(r.ctx, r.target, r.frame, false)
	}
	if r.completed != nil {
		if err := r.completed.check(r.ctx, r.target, r.frame, false); err != nil {
			return err
		}
	}
	if r.label != "" {
		again, source, err := r.text.locate(r.ctx, r.target, r.frame, r.label, r.source == "ocr")
		if err != nil {
			return err
		}
		if again != a || source != r.source {
			return ErrStale
		}
	}
	return nil
}

// review returns true only when the planner needs to start over on a new
// frame. All approvals are single-use, including the refreshed preview.
func (r *run) review(a Action) (bool, error) {
	needs := len(r.commands) > 1 || needsApproval(r.opts.Mode, a, r.local())
	for refresh := false; ; refresh = true {
		if needs {
			if err := r.confirm(&a, false); err != nil {
				return false, err
			}
		}
		// Finish potentially slow accessibility work before the final pixel check.
		if keyboardAction(a) {
			if err := r.keyboard.verify(r.ctx, r.frame); err != nil {
				return false, err
			}
		}
		// A field edit checks the whole group on activation, after the
		// pixel check and immediately before setting its value. A changed
		// preview still requires another group check before reapproval.
		if r.fields == nil {
			if err := r.checkLabel(a); err != nil {
				return false, err
			}
		}
		check, err := r.capture(r.frame)
		if err != nil {
			return false, err
		}
		if check == r.frame {
			return false, nil
		}
		if !r.opts.Replan || refresh || r.completed != nil || r.stats.Replans > 0 || check.Screen != r.frame.Screen {
			return false, ErrStale
		}
		// A field assignment has a stable target independent of the mouse
		// and keyboard. On a redraw, require a settled frame, the same
		// field identities, bounds and values, and a NEW approval. The
		// original approval is never applied even if the redraw disappears.
		narrow := check.narrowChange(r.frame)
		namedField := r.fields != nil && needs
		if namedField {
			if check.Pixels().Rect != r.frame.Pixels().Rect {
				return false, ErrStale
			}
			settled, err := r.capture(check)
			if err != nil {
				return false, err
			}
			if settled != check && !settled.Equal(r.frame) {
				return false, ErrStale
			}
			check = settled
		} else if narrow {
			// A narrow difference can also mean focus moved. A pointer
			// estimate, OCR hit or key cannot identify where an edit goes.
			resolvedClick := r.source == "accessibility" && r.label != "" && a.Op == "click"
			if !needs || r.plan != nil || !(resolvedClick || r.keyboard.canRefresh(a, r.local())) {
				return false, ErrStale
			}
		}
		if namedField || narrow {
			r.frame = check
			if !r.local() && r.guard.repeated(check, a) {
				return false, ErrCycle
			}
			if err := r.checkLabel(a); err != nil {
				return false, err
			}
			r.stats.Refreshes++
			r.notify("refresh", nil)
			continue
		}
		if !r.local() && r.plan == nil && r.step < r.opts.Steps {
			r.frame = check
			r.unchanged = false
			r.replanned = true
			r.stats.Replans++
			r.notify("replan", nil)
			return true, nil
		}
		return false, ErrStale
	}
}

func (r *run) dispatch(a Action) (bool, error) {
	if a.Op == "wait" {
		r.notify("waiting", &a)
		return false, pause(r.ctx, time.Duration(a.Amount)*time.Millisecond)
	}
	// Changed pixels can indicate a moved cursor, a selection or just a
	// hover. A visual estimate cannot establish a destination for keyboard
	// input. Waiting, replanning or another screenshot cannot prove it.
	if keyboardAction(a) {
		if r.visualFocus {
			return false, ErrUnconfirmedFocus
		}
		if r.keyboard.err != nil {
			return false, r.keyboard.err
		}
	}
	if r.unchanged && len(r.history) > 0 {
		prior := r.history[len(r.history)-1]
		if prior == a || prior.Pointer() && (a.Op == "type" || a.Op == "key" && (a.Text == "enter" || a.Text == "delete" || a.Text == "backspace")) {
			return false, ErrNoProgress
		}
	}
	if !r.local() {
		if r.guard.repeated(r.frame, a) {
			return false, ErrCycle
		}
		if err := r.preventReversal(a); err != nil {
			return false, err
		}
	}
	retry, err := r.review(a)
	if retry || err != nil {
		return retry, err
	}
	if err := r.ctx.Err(); err != nil {
		return false, err
	}
	r.notify("acting", &a)
	if err := r.ctx.Err(); err != nil {
		return false, err
	}
	t := time.Now()
	if r.fields != nil {
		err = r.target.(FieldTarget).ReplaceField(r.ctx, r.frame, slices.Clone(r.fields.expect), r.fields.index, a.Text)
	} else if keyboardAction(a) && r.keyboard.reader != nil {
		err = r.keyboard.reader.ApplyKeyboard(r.ctx, r.frame, a, r.keyboard.before)
	} else {
		err = r.target.Apply(r.ctx, r.frame, a)
	}
	r.dispatchTime += time.Since(t)
	r.stats.DispatchMS = r.dispatchTime.Milliseconds()
	if err != nil {
		return false, fmt.Errorf("input interrupted: %w", err)
	}
	if !r.local() {
		r.afterFollowUp = r.completed != nil
		r.lastLabel = ""
		if r.plan == nil {
			r.lastLabel = r.label
			if a.Pointer() && a.Op != "scroll" && r.source != "accessibility" {
				r.visualFocus = true
			}
		}
	}
	r.completed = nil
	r.stats.Applied++
	r.notify("applied", &a)
	return false, nil
}

func Run(ctx context.Context, target Target, planner Planner, task string, opts Options, hooks Hooks) (res Result, err error) {
	start := time.Now()
	defer func() { res.Stats.ElapsedMS = time.Since(start).Milliseconds() }()
	if err := opts.defaults(); err != nil {
		return res, err
	}
	if !CleanText(task, MaxTask) {
		return res, errors.New("enter a single-line request of up to 2,000 characters")
	}
	commands, err := Commands(task, opts.Mode)
	if err != nil {
		return res, err
	}
	if len(commands) > opts.Steps {
		return res, errors.New("the local sequence exceeds the step limit")
	}
	if len(commands) == 0 && planner == nil {
		return res, ErrNoPlanner
	}
	if target == nil {
		return res, errors.New("pick a window first")
	}
	r := run{ctx: ctx, start: start, target: target, planner: planner, task: task, opts: opts, hooks: hooks, stats: &res.Stats, commands: commands, step: 1}
	r.notify("capture", nil)
	fill := r.local() && commands[0].Op == "fill"
	if view, ok := target.(fieldViewer); fill && ok {
		if r.target, err = view.FieldView(ctx); err != nil {
			return res, err
		}
		if r.target == nil {
			return res, ErrField
		}
	}
	r.frame, err = r.capture(nil)
	if err != nil {
		return res, err
	}
	if fill {
		err = r.runFields(&res)
		return res, err
	}
	for ; r.step <= opts.Steps; r.step++ {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		a, e := r.next()
		if e != nil {
			return res, e
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := a.Validate(); err != nil {
			return res, err
		}
		if a.Op == "done" || a.Op == "ask" {
			res.State, res.Message, res.PlannerReply = a.Op, a.Text, r.plannerReply
			// An answer is useful, but a planner cannot attest to its own
			// effects, even after a verified subtask or zero inputs.
			if a.Op == "done" {
				switch {
				case r.plannerReply && (opts.Mode == Guide || opts.Mode == Ask):
					res.State = "answer"
				case r.plannerReply || res.Stats.Applied != res.Stats.Verified:
					res.State = "unverified"
				}
			}
			r.notify(res.State, &a)
			return res, nil
		}
		if opts.Mode == Ask {
			return res, ErrReadOnly
		}
		if !a.Pointer() && a.Op != "type" && a.Op != "key" && a.Op != "wait" {
			return res, ErrInvalid
		}
		if opts.Mode == Guide {
			r.notify("suggested", &a)
			res.State, res.Message = "suggested", a.String()
			return res, nil
		}
		retry, e := r.dispatch(a)
		if e != nil {
			return res, e
		}
		if retry {
			continue
		}
		if !r.local() {
			r.history = append(r.history, a)
		}
		final := r.local() && r.plan == nil && r.step == len(commands)
		if err := r.observe(a, final); err != nil {
			return res, err
		}
		if r.plan != nil {
			res.Stats.Verified++
			idx := r.plan.indices[r.plan.cursor-1]
			r.verified = append(r.verified, r.plan.expect[idx])
			if r.plan.cursor < len(r.plan.changes) {
				continue
			}
			if r.plan.resume {
				r.completed = r.plan
			}
			r.plan = nil
			r.notify("observed", nil)
			if r.completed != nil {
				continue
			}
			res.State, res.Message = "done", "Verified the requested switch states."
			if res.Stats.Applied != res.Stats.Verified {
				// Verifying a later subtask cannot prove an earlier raw edit.
				res.State = "unverified"
				res.Message = "Switch states match. Check the result of the earlier input."
			}
			return res, nil
		}
		if final {
			r.notify("observed", nil)
			res.State, res.Message = "sent", "Input sent. Check the result in the selected window."
			if r.step > 1 {
				res.Message = fmt.Sprintf("%d inputs sent. Check the result in the selected window.", r.step)
			}
			return res, nil
		}
		if r.local() && r.unchanged {
			r.notify("observed", nil)
			return res, errors.New("no visible change after the last command. Check the window before continuing")
		}
	}
	r.notify("observed", nil)
	return res, ErrLimit
}
