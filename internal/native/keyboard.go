//go:build windows || darwin

package native

import (
	"context"

	"glide/internal/agent"
)

var _ agent.KeyboardTarget = (*Window)(nil)

func (w *Window) Apply(ctx context.Context, f *agent.Frame, a agent.Action) error {
	return w.apply(ctx, f, a, nil)
}

func (w *Window) ApplyKeyboard(ctx context.Context, f *agent.Frame, a agent.Action, want agent.TextFocus) error {
	if a.Op != "key" && a.Op != "type" {
		return agent.ErrInvalid
	}
	return w.apply(ctx, f, a, &want)
}

// Activation can switch the focused child while keeping the top-level
// window unchanged. After the first chunk the insertion point may advance,
// but a known control must retain its identity and geometry.
func (w *Window) verifyKeyboard(ctx context.Context, f *agent.Frame, want *agent.TextFocus, first bool) error {
	if want == nil {
		return ctx.Err()
	}
	actual, err := w.KeyboardFocus(ctx, f)
	if err != nil {
		return err
	}
	// A previously unknown focus that becomes an identifiable text box
	// during activation also differs from the one presented for review.
	if want.Identity != actual.Identity || want.Bounds != actual.Bounds || first && actual != *want {
		return agent.ErrStale
	}
	return ctx.Err()
}
