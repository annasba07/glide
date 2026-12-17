package native

import (
	"context"
	"crypto/sha256"
	"image"
	"slices"
	"strings"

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

func (q *fieldQuery) read(ctx context.Context) error {
	if slices.Contains(q.refs, nil) {
		return agent.ErrField
	}
	// Decline a changed identity or rectangle before asking for a value.
	// Entries can be replaced while an approval is on screen.
	if q.expected != nil {
		if len(q.expected) != len(q.fields) || q.indexToSet < 0 || q.indexToSet >= len(q.fields) {
			return agent.ErrField
		}
		for i, expected := range q.expected {
			expected.Digest = [sha256.Size]byte{}
			if q.fields[i] != expected {
				return agent.ErrStale
			}
		}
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
		if q.expected != nil && q.fields[i] != q.expected[i] {
			return agent.ErrStale
		}
	}
	return ctx.Err()
}
