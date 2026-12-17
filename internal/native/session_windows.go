//go:build windows

package native

import (
	"context"
	"image"

	"glide/internal/wincom"
)

// Keep one MTA and one client for the lifetime of an open window. All COM
// references to actual controls and cached properties are released at the
// end of each query, before any request can return to the caller.
type platformState struct {
	client    *automationSession
	print     printHistory
	printArea image.Rectangle
}

type automationSession struct {
	work chan func(*wincom.Object, error)
	stop chan struct{}
}

func (s *platformState) close() {
	s.print = nil
	s.printArea = image.Rectangle{}
	if s.client != nil {
		close(s.client.stop)
		s.client = nil
	}
}

func (c *automationSession) serve() {
	defer physicalPixels()()
	end, err := wincom.Begin()
	var api *wincom.Object
	if err == nil {
		defer end()
		api, err = wincom.Instance("{FF48DBA4-60EF-4201-AA87-54103EEF594E}", "{30CBE57D-D9D0-452A-AB13-7AC5AC4825EE}")
		defer api.Release()
	}
	for {
		select {
		case <-c.stop:
			return
		case f := <-c.work:
			f(api, err)
		}
	}
}

func (w *Window) withUIA(ctx context.Context, work func(*wincom.Object) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.state == nil {
		return errMissing
	}
	w.state.mu.Lock()
	if err := ctx.Err(); err != nil {
		w.state.mu.Unlock()
		return err
	}
	client := w.state.client
	if client == nil {
		client = &automationSession{work: make(chan func(*wincom.Object, error)), stop: make(chan struct{})}
		w.state.client = client
		go client.serve()
	}
	w.state.mu.Unlock()
	done := make(chan error, 1)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-client.stop:
		return errMissing
	case client.work <- func(api *wincom.Object, err error) {
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = work(api)
		}
		done <- err
	}:
		// Once started, do not detach an assignment. The outer bounded
		// read-only worker may return on cancellation. Closing a window
		// never waits on a third-party provider.
		return <-done
	}
}
