// Package desktop is the small IPC surface exposed to Glide's bundled UI.
// It has no HTTP listener and never stores credentials or frames on disk.
package desktop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"runtime"
	"sync"
	"time"

	"glide/internal/agent"
	"glide/internal/buildinfo"
	"glide/internal/model"
	"glide/internal/native"
	"glide/internal/practice"
)

const Practice = "practice"

type Start struct {
	ID           string       `json:"id"`
	Window       string       `json:"window"`
	Mode         agent.Mode   `json:"mode"`
	Task         string       `json:"task"`
	Provider     model.Config `json:"provider"`
	UseModel     bool         `json:"useModel"`
	Edge         int          `json:"edge"`
	Steps        int          `json:"steps"`
	AllowControl bool         `json:"allowControl"`
	Destination  string       `json:"destination"`
	PreviewID    string       `json:"previewID,omitempty"`
}

type Route struct {
	Destination string `json:"destination"`
	Control     bool   `json:"control"`
	Instant     bool   `json:"instant"`
	LocalSteps  int    `json:"localSteps"`
}

type Image struct {
	JPEG   string `json:"jpeg,omitempty"`
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Update struct {
	agent.Event
	ID            string `json:"id"`
	Sequence      int    `json:"sequence"`
	FrameSequence int    `json:"frameSequence,omitempty"`
	Image         *Image `json:"image,omitempty"`
	Challenge     string `json:"challenge,omitempty"`
	FocusToken    string `json:"focusToken,omitempty"`
	Practice      bool   `json:"practice"`
}

type Info struct {
	Version  string          `json:"version"`
	OS       string          `json:"os"`
	Keys     map[string]bool `json:"keys"`
	Shortcut bool            `json:"shortcut"`
}

type approval struct {
	id, challenge string
	answer        chan bool
	expires       time.Time
}

type Service struct {
	notify    func(Update)
	shortcut  func() bool
	mu        sync.Mutex
	list      *practice.List
	cancel    context.CancelFunc
	pending   *approval
	activeID  string
	stoppedID string
}

func New(notify func(Update), shortcut func() bool) *Service {
	return &Service{list: practice.New(), notify: notify, shortcut: shortcut}
}

func (s *Service) Info() Info {
	keys := map[string]bool{}
	for _, kind := range []string{"openai", "anthropic", "openrouter", "gemini"} {
		keys[kind] = model.HasKey(kind)
	}
	return Info{Version: buildinfo.Version, OS: runtime.GOOS, Keys: keys, Shortcut: s.shortcut != nil && s.shortcut()}
}

func (s *Service) begin(parent context.Context, id string) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" && id == s.stoppedID {
		return nil, nil, context.Canceled
	}
	if s.cancel != nil {
		return nil, nil, errors.New("another operation is in progress")
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	s.cancel = cancel
	s.activeID = id
	return ctx, func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.activeID = ""
		s.pending = nil
		s.mu.Unlock()
	}, nil
}

// StopRun is scoped to the request shown in the UI. A cancellation can
// overtake the Run RPC. Remember that ID so it cannot start afterward.
// The UI issues a fresh random ID for every run and allows one at a time.
func (s *Service) StopRun(id string) {
	if !agent.CleanText(id, 100) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stoppedID = id
	if s.activeID == id && s.cancel != nil {
		s.cancel()
		s.pending = nil
	}
}

func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.pending = nil
}

func (s *Service) Decide(id, challenge string, allow bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending
	if p == nil || p.id != id || p.challenge != challenge {
		return false
	}
	s.pending = nil
	if !time.Now().Before(p.expires) {
		p.answer <- false
		return false
	}
	p.answer <- allow
	return true
}

func (s *Service) confirm(ctx context.Context, update Update) bool {
	p := &approval{id: update.ID, challenge: rand.Text(), answer: make(chan bool, 1), expires: time.Now().Add(time.Minute)}
	s.mu.Lock()
	if ctx.Err() != nil {
		s.mu.Unlock()
		return false
	}
	s.pending = p
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.pending == p {
			s.pending = nil
		}
		s.mu.Unlock()
	}()
	update.Challenge = p.challenge
	s.notify(update)
	timer := time.NewTimer(time.Until(p.expires))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return false
	case answer := <-p.answer:
		return answer && ctx.Err() == nil && time.Now().Before(p.expires)
	}
}

func (s *Service) Windows(ctx context.Context) ([]native.Window, error) { return native.Windows(ctx) }
func (s *Service) Models(ctx context.Context, base string) ([]string, error) {
	return model.Installed(ctx, base)
}
func screen(f *agent.Frame) (*Image, error) {
	encoded, err := f.Base64JPEG()
	if err != nil {
		return nil, err
	}
	// A preview reference avoids sending the same encoded image through
	// WebView IPC twice. It never replaces a capture, raw pixel comparison,
	// permission check, or approval. No native frame cache survives a run.
	sum := sha256.Sum256([]byte(encoded))
	return &Image{JPEG: encoded, ID: base64.RawURLEncoding.EncodeToString(sum[:]), Width: f.Pixels().Rect.Dx(), Height: f.Pixels().Rect.Dy()}, nil
}

func (s *Service) Preview(parent context.Context, id string, reset bool) (*Image, error) {
	ctx, end, err := s.begin(parent, "")
	if err != nil {
		return nil, err
	}
	defer end()
	var target agent.Target
	if id == Practice {
		if reset {
			s.list.Reset()
		}
		target = s.list
	} else {
		w, err := native.Open(ctx, id)
		if err != nil {
			return nil, err
		}
		defer w.Close()
		target = w
	}
	f, err := target.Capture(ctx, agent.DefaultEdge)
	if err != nil {
		return nil, err
	}
	return screen(f)
}

func route(d Start) (Route, agent.Planner, error) {
	out := Route{Control: d.Window != Practice && d.Mode != agent.Guide && d.Mode != agent.Ask}
	if d.Window == "" || (d.Mode != agent.Ask && d.Mode != agent.Guide && d.Mode != agent.Review && d.Mode != agent.Assist && !(d.Window == Practice && d.Mode == "play")) {
		return out, nil, errors.New("pick a valid window and mode")
	}
	if !agent.CleanText(d.Task, agent.MaxTask) {
		return out, nil, errors.New("enter a single-line request of up to 2,000 characters")
	}
	commands, err := agent.Commands(d.Task, d.Mode)
	out.LocalSteps = len(commands)
	out.Instant = out.LocalSteps != 0
	if err != nil || out.Instant || (d.Window == Practice && !d.UseModel) {
		return out, nil, err
	}
	if d.Provider.Model == "" {
		return out, nil, agent.ErrNoPlanner
	}
	p, err := model.New(d.Provider)
	if err != nil {
		return out, nil, err
	}
	out.Destination = p.Destination()
	return out, p, nil
}

// Check resolves the exact recipient before any capture, model call or input.
func (s *Service) Check(d Start) (Route, error) {
	r, _, err := route(d)
	return r, err
}

// Report associates RPC completion with the last ordered UI event. Native
// webviews can deliver the RPC before the final image or pointer event.
type Report struct {
	agent.Result
	Sequence int      `json:"sequence"`
	Updates  []Update `json:"updates,omitempty"`
}

func (s *Service) Run(parent context.Context, d Start) (Report, error) {
	var result Report
	ctx, end, err := s.begin(parent, d.ID)
	if errors.Is(err, context.Canceled) {
		return Report{Result: agent.Result{State: "stopped", Message: "Stopped."}}, nil
	}
	if err != nil {
		return result, err
	}
	defer end()
	r, planner, err := route(d)
	if err != nil {
		return result, err
	}
	if !agent.CleanText(d.ID, 100) || r.Destination != d.Destination || (r.Control && !d.AllowControl) {
		return result, errors.New("review the destination and control mode before running")
	}
	sim := d.Window == Practice
	play := sim && d.Mode == "play"
	var target agent.Target
	if sim {
		target = s.list
		if !d.UseModel {
			planner = s.list
		}
		if play {
			d.Mode = agent.Review
		}
	} else {
		w, err := native.Open(ctx, d.Window)
		if err != nil {
			return result, err
		}
		defer w.Close()
		target = w
		if r.Control {
			unwatch, err := native.WatchStop(ctx, s.Stop)
			if err != nil {
				return result, err
			}
			defer unwatch()
		}
	}
	// Only the offline practice list has no waits or live approvals.
	// Keep the first acting notification for cancellation. Deliver applied
	// steps and the last preview together in the RPC reply. Sending each
	// transient state separately can congest the webview event queue.
	coalesce := play && !d.UseModel
	var prev *agent.Frame
	seq, frameSeq := 0, 0
	update := func(e agent.Event) Update {
		seq++
		u := Update{Event: e, ID: d.ID, Sequence: seq, Practice: sim}
		if e.Frame != nil && e.Frame != prev {
			u.Image, err = screen(e.Frame)
			if err != nil {
				s.Stop()
			} else if prev == nil && d.PreviewID == u.Image.ID {
				// Only the first frame can refer to the image already
				// displayed when Run was pressed. Later frames stand alone.
				u.Image.JPEG = ""
			}
			prev = e.Frame
			frameSeq = seq
		}
		// The UI enables approval only after decoding this exact preview.
		u.FrameSequence = frameSeq
		return u
	}
	hooks := agent.Hooks{
		Notify: func(e agent.Event) {
			// Run already displays the initial capture status synchronously.
			if e.Stage == "capture" || e.Stage == "approval" || s.notify == nil {
				return
			}
			if !coalesce {
				// A field request and each decision already have immediate
				// progress in the WebView. Attach the preview to its review
				// and publish the write and readback status in one event.
				if e.Source == "field" {
					switch e.Stage {
					case "locating", "acting", "verifying", "refresh":
						return
					}
				}
				// Synchronous practice resolves these steps in memory. The
				// preview should travel with the approval itself, not in a
				// separate earlier event that may arrive after the challenge.
				if sim && !d.UseModel {
					switch e.Stage {
					case "capture", "locating", "planning", "checking", "verifying":
						return
					}
				}
				s.notify(update(e))
				return
			}
			e.Frame = nil
			switch {
			case e.Stage == "acting" && seq == 0:
				s.notify(update(e))
			case e.Stage == "applied":
				result.Updates = append(result.Updates, update(e))
			}
		},
		Confirm: func(ctx context.Context, e agent.Event) bool {
			if play {
				if e.Scope {
					return true
				}
				// Practice has no OS input or approval delay. The acting event
				// already carries the marker and the action.
				return ctx.Err() == nil
			}
			if s.notify == nil {
				return false
			}
			return s.confirm(ctx, update(e))
		},
	}
	state, runErr := agent.Run(ctx, target, planner, d.Task, agent.Options{Mode: d.Mode, Edge: d.Edge, Steps: d.Steps, Replan: true}, hooks)
	if coalesce && state.Stats.Applied > 0 && s.notify != nil {
		// A cancelled run may still have applied an earlier practice step.
		// Publish that state too. Capture is in-memory and never touches an OS window.
		f, captureErr := s.list.Capture(context.WithoutCancel(ctx), agent.DefaultEdge)
		if captureErr != nil {
			return result, captureErr
		}
		result.Updates = append(result.Updates, update(agent.Event{Stage: "observed", Frame: f, Stats: state.Stats}))
	}
	if sim && !d.UseModel && state.State == "unverified" && state.Stats.Applied == 0 {
		state.State = "answer"
	}
	result.Result, result.Sequence = state, seq
	if err != nil {
		return result, err
	}
	if errors.Is(runErr, context.Canceled) || errors.Is(runErr, agent.ErrRejected) {
		result.State = "stopped"
		result.Message = "Stopped."
		return result, nil
	}
	if runErr != nil {
		result.State = "error"
		result.Message = runErr.Error()
	}
	return result, nil
}

func (s *Service) Transcribe(parent context.Context, c model.Voice, encoded string) (string, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(model.MaxAudio) {
		return "", errors.New("record a shorter clip")
	}
	ctx, end, err := s.begin(parent, "")
	if err != nil {
		return "", err
	}
	defer end()
	audio, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("invalid audio")
	}
	return model.Transcribe(ctx, c, audio)
}
