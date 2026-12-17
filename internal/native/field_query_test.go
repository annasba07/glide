package native

import (
	"context"
	"crypto/sha256"
	"errors"
	"image"
	"slices"
	"testing"

	"glide/internal/agent"
)

type sampleField struct {
	name, value string
	reads       *[]string
	released    int
}

func (s *sampleField) read() (string, error) {
	*s.reads = append(*s.reads, s.name)
	return s.value, nil
}
func (*sampleField) set(string) error { panic("unexpected write") }
func (s *sampleField) release()       { s.released++ }

func TestConditionalFieldReads(t *testing.T) {
	for _, test := range []struct {
		name  string
		reads []string
		err   error
	}{
		{"complete", []string{"B", "C", "A"}, nil},
		{"readonly snapshot", []string{"A", "B", "C"}, nil},
		{"replaced", nil, agent.ErrStale},
		{"moved", nil, agent.ErrStale},
		{"value", []string{"B"}, agent.ErrStale},
		{"target", []string{"B", "C", "A"}, agent.ErrStale},
		{"missing", nil, agent.ErrField},
		{"bad index", nil, agent.ErrField},
		{"stop", nil, context.Canceled},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q, err := newFieldQuery([]string{"A", "B", "C"})
			if err != nil {
				t.Fatal(err)
			}
			var reads []string
			for i, f := range q.fields {
				if err := q.add(i, image.Rect(i, 0, i+1, 1), f.Label, &sampleField{f.Label, "old", &reads, 0}); err != nil {
					t.Fatal(err)
				}
			}
			q.expected = slices.Clone(q.fields)
			for i := range q.expected {
				q.expected[i].Digest = sha256.Sum256([]byte("old"))
			}
			switch test.name {
			case "readonly snapshot":
				q.expected = nil
			case "replaced":
				q.fields[1].Identity = "different"
			case "moved":
				q.fields[0].Bounds = q.fields[0].Bounds.Add(image.Pt(0, 2))
			case "value":
				q.refs[1].(*sampleField).value = "changed"
			case "target":
				q.refs[0].(*sampleField).value = "changed"
			case "missing":
				q.refs[2].release()
				q.refs[2] = nil
			case "bad index":
				q.indexToSet = len(q.fields)
			case "stop":
				cancel()
			}
			err = q.read(ctx)
			q.close()
			if !errors.Is(err, test.err) || !slices.Equal(reads, test.reads) {
				t.Fatal(err, reads)
			}
			for _, r := range q.refs {
				if r != nil && r.(*sampleField).released != 1 {
					t.Fatal("reference not released exactly once")
				}
			}
		})
	}
}
