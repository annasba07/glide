//go:build windows || darwin

package native

import (
	"context"
	"errors"
	"image"
	"time"

	"glide/internal/agent"
)

// A third-party accessibility provider can block. Never pile up workers or
// let the lookup thread deliver input, including after cancellation.
var lookupSlot = make(chan struct{}, 1)

func (w *Window) FindLabel(parent context.Context, frame *agent.Frame, label string) (image.Rectangle, error) {
	if !w.valid() || frame == nil || !agent.CleanText(label, 120) {
		return image.Rectangle{}, errMissing
	}
	if err := parent.Err(); err != nil {
		return image.Rectangle{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	select {
	case lookupSlot <- struct{}{}:
	case <-ctx.Done():
		return image.Rectangle{}, ctx.Err()
	}
	type result struct {
		rect image.Rectangle
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		rect, err := w.findLabel(ctx, frame.Screen, label)
		<-lookupSlot
		ch <- result{rect, err}
	}()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return image.Rectangle{}, errors.New("the app took too long to look up this label")
		}
		return image.Rectangle{}, ctx.Err()
	case r := <-ch:
		return r.rect, r.err
	}
}
