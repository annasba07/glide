package native

import (
	"context"
	"errors"
	"image"
	"testing"

	"glide/internal/agent"
)

func TestWindowIdentity(t *testing.T) {
	w := makeWindow(0x25, 0x18, "Example")
	if !w.valid() || w.ID != "18-25" {
		t.Fatal(w)
	}
	w.handle++
	if w.valid() {
		t.Fatal("changed handle accepted")
	}
	w.handle--
	w.state = &windowState{}
	var closed int
	w.state.release = func() { closed++ }
	w.Close()
	w.Close()
	if closed != 1 {
		t.Fatal("non-idempotent release")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(dispatchable(ctx, &w, nil, agent.Action{}), context.Canceled) {
		t.Fatal("cancellation ignored")
	}
	f := &agent.Frame{Screen: image.Rect(-5, -5, 20, 20)}
	for _, a := range []agent.Action{{Op: "done", Text: "ok"}, {Op: "wait", Amount: 50}, {Op: "key", Text: "alt+tab"}, {Op: "click", X: 1001}} {
		if dispatchable(t.Context(), &w, f, a) == nil {
			t.Fatal("unexpected dispatch", a)
		}
	}
	if err := dispatchable(t.Context(), &w, f, agent.Action{Op: "key", Text: "tab"}); err != nil {
		t.Fatal(err)
	}
	if interpolate(f.Screen.Min, f.Screen.Max, 16) != f.Screen.Max {
		t.Fatal("incorrect drag endpoint")
	}
}
