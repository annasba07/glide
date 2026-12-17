//go:build windows || darwin

package native

import (
	"context"
	"crypto/sha256"
	"image"
	"time"

	"glide/internal/agent"
)

func (q *fieldQuery) finish(ctx context.Context, w *Window, area image.Rectangle) error {
	if err := q.read(ctx); err != nil || q.expected == nil {
		return err
	}
	rect := q.fields[q.indexToSet].Bounds
	if err := w.verifyEdit(ctx, area, rect.Min.Add(rect.Size().Div(2))); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return q.refs[q.indexToSet].set(q.replacement)
}

func (w *Window) Fields(parent context.Context, frame *agent.Frame, labels []string) ([]agent.Field, error) {
	if !w.valid() || frame == nil {
		return nil, errMissing
	}
	q, err := newFieldQuery(labels)
	if err != nil {
		return nil, err
	}
	return boundedLookup(parent, 4*time.Second, func(ctx context.Context) ([]agent.Field, error) {
		if _, err := w.inspect(ctx, frame.Screen, "", nil, q); err != nil {
			return nil, err
		}
		return q.fields, nil
	})
}

// Replacement is synchronous. No detached lookup worker can deliver a
// delayed edit. A provider already inside SetValue may finish after Stop.
func (w *Window) ReplaceField(parent context.Context, frame *agent.Frame, expected []agent.Field, index int, value string) error {
	if err := parent.Err(); err != nil {
		return err
	}
	if !w.valid() || frame == nil {
		return errMissing
	}
	if index < 0 || index >= len(expected) || len(expected) > 5 {
		return agent.ErrField
	}
	labels := make([]string, len(expected))
	for i, f := range expected {
		if f.Bounds.Empty() || !f.Bounds.In(frame.Screen) || f.Identity == "" || f.Digest == [sha256.Size]byte{} {
			return agent.ErrField
		}
		labels[i] = f.Label
	}
	a := agent.Action{Op: "fill", Field: labels[index], Text: value}
	if err := a.Validate(); err != nil {
		return err
	}
	q, err := newFieldQuery(labels)
	if err != nil {
		return err
	}
	q.expected, q.indexToSet, q.replacement = expected, index, value
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	select {
	case lookupSlot <- struct{}{}:
		defer func() { <-lookupSlot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := w.activateForEdit(ctx, frame); err != nil {
		return err
	}
	_, err = w.inspect(ctx, frame.Screen, "", nil, q)
	return err
}
