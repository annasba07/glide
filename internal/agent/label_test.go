package agent

import (
	"context"
	"errors"
	"image"
	"testing"
)

type named struct {
	fake
	match  image.Rectangle
	offset int
	count  int
}

func (n *named) FindLabel(_ context.Context, _ *Frame, label string) (image.Rectangle, error) {
	if label != "Camera" {
		return image.Rectangle{}, ErrLabelMissing
	}
	n.count++
	return n.match.Add(image.Pt(n.offset*(n.count-1), 0)), nil
}

func TestDirectLabel(t *testing.T) {
	for _, req := range []string{`click "Camera"`, "Click Camera.", "Click on Camera"} {
		n := &named{match: image.Rect(1, 2, 3, 6)}
		res, err := Run(t.Context(), n, next(clickPlanner), req, Options{Mode: Assist}, Hooks{Confirm: func(_ context.Context, e Event) bool {
			if e.Action.Op != "click" || Point(e.Frame.Screen, e.Action.X, e.Action.Y) != image.Pt(2, 4) {
				t.Fatal("bad location", e.Action)
			}
			return true
		}})
		if err != nil || res.Stats.Requests != 0 || n.count != 2 || n.applied != 1 {
			t.Fatal(res, n, err)
		}
	}
	a, ok, err := Instant(`click "Save and close"`)
	if err != nil || !ok || a.Text != "Save and close" || a.Validate() == nil {
		t.Fatal("label intent should be local and non-dispatchable")
	}
	if _, local, _ := Instant("click Camera and then scroll"); local {
		t.Fatal("complex task misclassified")
	}
	if _, err := Parse(`label "Camera"`); err == nil {
		t.Fatal("model acquired a label lookup")
	}
}

func TestDirectLabelSafety(t *testing.T) {
	n := &named{match: image.Rect(1, 2, 3, 6)}
	if _, err := Run(t.Context(), n, nil, "Click Missing", Options{}, Hooks{}); !errors.Is(err, ErrLabelMissing) {
		t.Fatal(err)
	}
	res, err := Run(t.Context(), n, nil, "Click Camera", Options{}, Hooks{})
	if err != nil || res.State != "suggested" || n.applied != 0 {
		t.Fatal(res, err)
	}
	n.count = 0
	if _, err = Run(t.Context(), n, nil, "Click Camera", Options{Mode: Assist}, Hooks{}); !errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}
	n.count, n.offset = 0, 1
	if _, err = Run(t.Context(), n, nil, "Click Camera", Options{Mode: Review}, Hooks{Confirm: yes}); !errors.Is(err, ErrStale) || n.applied != 0 {
		t.Fatalf("changed target %v %v", n, err)
	}
	n.match = image.Rect(-50, 1, 3, 3)
	if _, err = Run(t.Context(), n, nil, "Click Camera", Options{Mode: Review}, Hooks{Confirm: yes}); !errors.Is(err, ErrLabelMissing) || n.applied != 0 {
		t.Fatal(err)
	}
	if _, err = Run(t.Context(), &fake{}, nil, "Click Camera", Options{}, Hooks{}); !errors.Is(err, ErrLabelMissing) {
		t.Fatal(err)
	}
}
