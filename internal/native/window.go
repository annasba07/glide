// Package native implements the two window-scoped desktop backends. No
// backend falls back to a whole-display capture or an unscoped click.
package native

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"time"

	"glide/internal/agent"
)

var (
	errMissing  = errors.New("the chosen window is unavailable. Restore it and pick it again")
	errFocus    = errors.New("could not verify the active window. Bring the selected window to the front")
	errObscured = errors.New("the target point is covered or outside this window")
	errBusy     = errors.New("release pressed keys and mouse buttons before starting")
)

type Window struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	handle uintptr
	pid    uint32
	state  *windowState
	form   *formBounds
}

// Present only on a scoped copy used for local, value-only edits.
type formBounds struct {
	outer, client image.Rectangle
	title         string
}

type windowState struct {
	mu     sync.Mutex
	frames frameStore
	platformState
	release func()
}

// Close releases per-run native resources after the last capture.
func (w *Window) Close() {
	if w.state == nil {
		return
	}
	w.state.mu.Lock()
	defer w.state.mu.Unlock()
	w.state.frames = frameStore{}
	if w.state.release != nil {
		w.state.release()
		w.state.release = nil
	}
	w.state.platformState.close()
}

func makeWindow(handle uintptr, pid uint32, title string) Window {
	return Window{ID: fmt.Sprintf("%x-%x", pid, handle), Title: title, handle: handle, pid: pid}
}

func (w Window) valid() bool {
	return w.handle != 0 && w.pid != 0 && w.ID == fmt.Sprintf("%x-%x", w.pid, w.handle)
}

// Open resolves a freshly enumerated ID. Callers cannot inject a raw platform
// handle, a display rectangle or a process ID into the desktop backend.
func Open(ctx context.Context, id string) (*Window, error) {
	list, err := Windows(ctx)
	if err != nil {
		return nil, err
	}
	for _, w := range list {
		if w.ID == id {
			w.state = &windowState{}
			return &w, nil
		}
	}
	return nil, errMissing
}

// WatchStop polls a single emergency key while a run is active. No keystrokes
// are recorded. Stopping the watcher waits until the callback has returned.
func WatchStop(ctx context.Context, stop func()) (func(), error) {
	if err := inputReady(); err != nil {
		return nil, err
	}
	child, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(12 * time.Millisecond)
		defer t.Stop()
		for {
			if escapeDown() {
				stop()
				return
			}
			select {
			case <-child.Done():
				return
			case <-t.C:
			}
		}
	})
	return func() { cancel(); wg.Wait() }, nil
}

func delay(ctx context.Context, ms int) error {
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func dispatchable(ctx context.Context, w *Window, f *agent.Frame, a agent.Action) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !w.valid() || f == nil || f.Screen.Empty() {
		return errMissing
	}
	if !a.Pointer() && a.Op != "key" && a.Op != "type" {
		return agent.ErrInvalid
	}
	return a.Validate()
}

func interpolate(a, b image.Point, step int) image.Point {
	return a.Add(b.Sub(a).Mul(step).Div(16))
}
