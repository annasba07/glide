package agent

import (
	"context"
	"image"
)

// TextFocus is a local comparison of a focused text control and its
// selection. No text, handles or offsets go into events or model requests.
// The zero value means the adapter could not prove the selection.
type TextFocus struct {
	Identity string          `json:"-"`
	Bounds   image.Rectangle `json:"-"`
	Start    int64           `json:"-"`
	End      int64           `json:"-"`
}

// KeyboardTarget checks the focus and selection again after activating
// the chosen window. A protected target must return ErrLabelBlocked.
type KeyboardTarget interface {
	Target
	KeyboardFocus(context.Context, *Frame) (TextFocus, error)
	ApplyKeyboard(context.Context, *Frame, Action, TextFocus) error
}

type keyboardCheck struct {
	reader KeyboardTarget
	before TextFocus
	err    error
}

func (r *run) observeKeyboard() keyboardCheck {
	t, ok := r.target.(KeyboardTarget)
	if !ok || r.visualFocus || r.opts.Mode == Guide || r.opts.Mode == Ask {
		return keyboardCheck{}
	}
	if r.local() && !keyboardAction(r.commands[r.step-1]) {
		return keyboardCheck{}
	}
	f, err := t.KeyboardFocus(r.ctx, r.frame)
	if err == nil && f != (TextFocus{}) && !f.valid(r.frame) {
		err = ErrStale
	}
	return keyboardCheck{t, f, err}
}

func (f TextFocus) valid(frame *Frame) bool {
	return f.Identity != "" && !f.Bounds.Empty() && f.Bounds.In(frame.Screen) && f.Start >= 0 && f.End >= f.Start
}

func keyboardAction(a Action) bool { return a.Op == "key" || a.Op == "type" }

func (k keyboardCheck) verify(ctx context.Context, frame *Frame) error {
	if k.err != nil || k.reader == nil {
		return k.err
	}
	now, err := k.reader.KeyboardFocus(ctx, frame)
	if err != nil {
		return err
	}
	if k.before != now {
		return ErrStale
	}
	return ctx.Err()
}

// A new approval for a blinking caret is useful for a direct user command
// or a document navigation key. Model-authored edits, unknown focus and
// non-empty selections still stop on the first changed pixel.
func (k keyboardCheck) canRefresh(a Action, local bool) bool {
	return k.reader != nil && k.err == nil && k.before.Identity != "" &&
		k.before.Start == k.before.End && keyboardAction(a) &&
		(local || a.Op == "key" && (a.Text == "mod+home" || a.Text == "mod+end"))
}
