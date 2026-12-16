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
	return boundedLookup(parent, 4*time.Second, func(ctx context.Context) (image.Rectangle, error) {
		return w.findLabel(ctx, frame.Screen, label)
	})
}

func (w *Window) Switches(parent context.Context, frame *agent.Frame) ([]agent.Switch, error) {
	if !w.valid() || frame == nil {
		return nil, errMissing
	}
	return boundedLookup(parent, 4*time.Second, func(ctx context.Context) ([]agent.Switch, error) {
		return w.switches(ctx, frame.Screen)
	})
}

func (w *Window) ReadText(parent context.Context, frame *agent.Frame) ([]agent.TextLine, error) {
	if !w.valid() || frame == nil {
		return nil, errMissing
	}
	return boundedLookup(parent, 12*time.Second, func(ctx context.Context) ([]agent.TextLine, error) {
		return recognize(ctx, frame)
	})
}

func boundedLookup[T any](parent context.Context, timeout time.Duration, work func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := parent.Err(); err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	select {
	case lookupSlot <- struct{}{}:
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	type result struct {
		value T
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		defer func() { <-lookupSlot }()
		if err := ctx.Err(); err != nil {
			ch <- result{zero, err}
			return
		}
		v, err := work(ctx)
		ch <- result{v, err}
	}()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return zero, errors.New("the app took too long to read the selected window")
		}
		return zero, ctx.Err()
	case r := <-ch:
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		return r.value, r.err
	}
}
