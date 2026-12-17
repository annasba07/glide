//go:build windows || darwin

package native

import (
	"context"
	"crypto/sha256"
	"image"
	"slices"
	"strings"
	"time"

	"glide/internal/agent"
)

// Native handles stay on the inspecting OS thread. Query the values only
// after the scan establishes unique, visible, editable, non-secure matches.
type fieldRef interface {
	read() (string, error)
	set(string) error
	release()
}

type fieldQuery struct {
	fields      []agent.Field
	refs        []fieldRef
	expected    []agent.Field
	indexToSet  int
	replacement string
}

func newFieldQuery(labels []string) (*fieldQuery, error) {
	if len(labels) == 0 || len(labels) > 5 {
		return nil, agent.ErrField
	}
	q := &fieldQuery{fields: make([]agent.Field, len(labels)), refs: make([]fieldRef, len(labels))}
	for i, name := range labels {
		if !agent.CleanText(name, 120) || strings.TrimSpace(name) != name || q.index(name) >= 0 {
			return nil, agent.ErrField
		}
		q.fields[i].Label = name
	}
	return q, nil
}

func (q *fieldQuery) index(label string) int {
	if label == "" {
		return -1
	}
	return slices.IndexFunc(q.fields, func(f agent.Field) bool { return strings.EqualFold(label, f.Label) })
}

func (q *fieldQuery) close() {
	for _, ref := range q.refs {
		if ref != nil {
			ref.release()
		}
	}
}

func (q *fieldQuery) add(i int, bounds image.Rectangle, id string, ref fieldRef) error {
	if q.refs[i] != nil {
		ref.release()
		return agent.ErrLabelAmbiguous
	}
	if id == "" || bounds.Empty() {
		ref.release()
		return agent.ErrLabelBlocked
	}
	for j, other := range q.fields {
		if i != j && (other.Identity == id || other.Bounds.Overlaps(bounds)) {
			ref.release()
			return agent.ErrLabelAmbiguous
		}
	}
	q.refs[i] = ref
	q.fields[i].Bounds = bounds
	q.fields[i].Identity = id
	return nil
}

func (q *fieldQuery) finish(ctx context.Context, w *Window, area image.Rectangle) error {
	if slices.Contains(q.refs, nil) {
		return agent.ErrField
	}
	// During a write, read the selected control last so no other
	// external value lookup intervenes between that read and dispatch.
	for j := range q.refs {
		i := j
		if q.expected != nil {
			i = (q.indexToSet + 1 + j) % len(q.refs)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		value, err := q.refs[i].read()
		if err != nil || strings.ContainsRune(value, '\uFFFD') || value != "" && !agent.CleanText(value, agent.MaxText) {
			return agent.ErrField
		}
		q.fields[i].Digest = sha256.Sum256([]byte(value))
	}
	if q.expected == nil {
		return ctx.Err()
	}
	if !slices.Equal(q.fields, q.expected) {
		return agent.ErrStale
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
