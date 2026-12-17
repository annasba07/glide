//go:build darwin

package native

import (
	"context"
	"errors"
	"image"
	"unicode/utf16"

	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

var (
	preflightPost, preflightListen func() bool
	keyDown                        func(int32, uint16) bool
	buttonDown                     func(int32, uint32) bool
	eventFlags                     func(int32) uint64
	mouseEvent                     func(uintptr, uint32, cgPoint, uint32) objc.ID
	keyEvent                       func(uintptr, uint16, bool) objc.ID
	scrollEvent                    func(uintptr, uint32, uint32, int32, int32, int32) objc.ID
	setUnicode                     func(objc.ID, int, *uint16)
	setFlags                       func(objc.ID, uint64)
	setField                       func(objc.ID, uint32, int64)
	setLocation                    func(objc.ID, cgPoint)
	postEvent                      func(uint32, objc.ID)
)

func linkInput(lib uintptr) error {
	return link(lib, map[string]any{
		"CGPreflightPostEventAccess": &preflightPost, "CGPreflightListenEventAccess": &preflightListen,
		"CGEventSourceKeyState": &keyDown, "CGEventSourceButtonState": &buttonDown, "CGEventSourceFlagsState": &eventFlags,
		"CGEventCreateMouseEvent": &mouseEvent, "CGEventCreateKeyboardEvent": &keyEvent,
		"CGEventCreateScrollWheelEvent2": &scrollEvent, "CGEventKeyboardSetUnicodeString": &setUnicode,
		"CGEventSetFlags": &setFlags, "CGEventSetIntegerValueField": &setField,
		"CGEventSetLocation": &setLocation, "CGEventPost": &postEvent,
	})
}

func escapeDown() bool { return keyDown(0, 53) }
func inputReady() error {
	if err := loadApple(); err != nil {
		return err
	}
	if !preflightPost() {
		return errors.New("enable Accessibility for Glide in System Settings to allow input")
	}
	if !preflightListen() {
		return errors.New("enable Input Monitoring for Glide so Escape can stop a run")
	}
	return nil
}

const (
	shift   = 1 << 17
	control = 1 << 18
	option  = 1 << 19
	command = 1 << 20
)

type keySpec struct {
	code  uint16
	flags uint64
}

var macKeys = map[string]keySpec{
	"tab": {48, 0}, "shift+tab": {48, shift}, "enter": {36, 0}, "space": {49, 0}, "backspace": {51, 0}, "delete": {117, 0},
	"left": {123, 0}, "right": {124, 0}, "up": {126, 0}, "down": {125, 0}, "home": {115, 0}, "end": {119, 0},
	"pageup": {116, 0}, "pagedown": {121, 0}, "mod+a": {0, command}, "mod+c": {8, command},
	"mod+f": {3, command}, "mod+z": {6, command}, "mod+plus": {24, command}, "mod+minus": {27, command},
	// Document boundaries use Command+Up/Down on macOS.
	"mod+home": {126, command}, "mod+end": {125, command},
	"mod+0": {29, command}, "ctrl+tab": {48, control}, "ctrl+shift+tab": {48, control | shift},
}

func (w *Window) front() bool {
	workspace := class("NSWorkspace").Send(sel("sharedWorkspace"))
	app := workspace.Send(sel("frontmostApplication"))
	return uint32(app.Send(sel("processIdentifier"))) == w.pid
}

// Reject another front window in the same app and any covering layer at
// the pointer. Never activate a different window just because its PID matches.
func (w *Window) verify(ctx context.Context, area image.Rectangle, point *image.Point) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if escapeDown() {
		return context.Canceled
	}
	if eventFlags(0)&(shift|command|control|option) != 0 {
		return errBusy
	}
	if !w.front() {
		return errFocus
	}
	result := errMissing
	err := layers(func(l layer) bool {
		if l.id == w.handle && l.pid == w.pid && l.level == 0 {
			result = nil
			if l.bounds != area {
				result = agent.ErrStale
			}
			return false
		}
		if l.pid == w.pid && l.level == 0 {
			result = errFocus
			return false
		}
		if point != nil && point.In(l.bounds) {
			result = errObscured
			return false
		}
		return true
	})
	if err != nil {
		return err
	}
	return result
}

func post(e objc.ID) error {
	if e == 0 {
		return errors.New("cannot construct input event")
	}
	postEvent(0, e)
	cfRelease(e)
	return nil
}
func press(spec keySpec, text []uint16) error {
	down, up := keyEvent(0, spec.code, true), keyEvent(0, spec.code, false)
	if down == 0 || up == 0 {
		if down != 0 {
			cfRelease(down)
		}
		if up != 0 {
			cfRelease(up)
		}
		return errors.New("cannot construct keyboard event")
	}
	for _, e := range []objc.ID{down, up} {
		setFlags(e, spec.flags)
		if len(text) > 0 {
			setUnicode(e, len(text), &text[0])
		}
	}
	return errors.Join(post(down), post(up))
}

func location(p image.Point) cgPoint { return cgPoint{float64(p.X), float64(p.Y)} }
func mouse(p image.Point, kind, button uint32, count int64) objc.ID {
	event := mouseEvent(0, kind, location(p), button)
	if event != 0 && count > 0 {
		setField(event, 1, count)
	}
	return event
}

// activate verifies the selected window before either native value
// replacement or ordinary input. The caller owns the platform thread scope.
func (w *Window) activate(ctx context.Context, f *agent.Frame) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if area, err := w.bounds(); err != nil || area != f.Screen {
		return agent.ErrStale
	}
	if escapeDown() {
		return context.Canceled
	}
	if buttonDown(0, 0) || buttonDown(0, 1) || buttonDown(0, 2) {
		return errBusy
	}
	if !w.front() {
		app := class("NSRunningApplication").Send(sel("runningApplicationWithProcessIdentifier:"), int32(w.pid))
		if app == 0 {
			return errMissing
		}
		app.Send(sel("activateWithOptions:"), uintptr(2))
		for i := 0; i < 20 && !w.front(); i++ {
			if err := delay(ctx, 15); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *Window) activateForEdit(ctx context.Context, f *agent.Frame) error {
	if err := inputReady(); err != nil {
		return err
	}
	defer pool()()
	return w.activate(ctx, f)
}

func (w *Window) verifyEdit(ctx context.Context, area image.Rectangle, pt image.Point) error {
	if buttonDown(0, 0) || buttonDown(0, 1) || buttonDown(0, 2) {
		return errBusy
	}
	return w.verify(ctx, area, &pt)
}

func (w *Window) apply(ctx context.Context, f *agent.Frame, a agent.Action, want *agent.TextFocus) error {
	if err := dispatchable(ctx, w, f, a); err != nil {
		return err
	}
	if err := inputReady(); err != nil {
		return err
	}
	defer pool()()
	if err := w.activate(ctx, f); err != nil {
		return err
	}
	check := func(pt *image.Point) error { return w.verify(ctx, f.Screen, pt) }
	if !a.Pointer() {
		if err := w.verifyKeyboard(ctx, f, want, true); err != nil {
			return err
		}
		if err := check(nil); err != nil {
			return err
		}
		if a.Op == "key" {
			spec, ok := macKeys[a.Text]
			if !ok {
				return agent.ErrInvalid
			}
			return press(spec, nil)
		}
		// Stay below the Quartz Unicode event limit, including surrogate pairs.
		text := []rune(a.Text)
		first := true
		for len(text) > 0 {
			if !first {
				if err := w.verifyKeyboard(ctx, f, want, false); err != nil {
					return err
				}
			}
			first = false
			if err := check(nil); err != nil {
				return err
			}
			n := min(len(text), 10)
			if err := press(keySpec{}, utf16.Encode(text[:n])); err != nil {
				return err
			}
			text = text[n:]
			if len(text) > 0 {
				if err := delay(ctx, 5); err != nil {
					return err
				}
			}
		}
		return nil
	}
	p := agent.Point(f.Screen, a.X, a.Y)
	if err := check(&p); err != nil {
		return err
	}
	if a.Op == "scroll" {
		e := scrollEvent(0, 1, 1, int32(-a.Amount), 0, 0)
		if e != 0 {
			setLocation(e, location(p))
		}
		return post(e)
	}
	if a.Op == "drag" {
		end := agent.Point(f.Screen, a.X2, a.Y2)
		if err := check(&end); err != nil {
			return err
		}
		if err := post(mouse(p, 1, 0, 1)); err != nil {
			return err
		}
		last := p
		dragErr := func() error {
			for i := 1; i <= 16; i++ {
				if err := delay(ctx, 10); err != nil {
					return err
				}
				pt := interpolate(p, end, i)
				if err := check(&pt); err != nil {
					return err
				}
				if err := post(mouse(pt, 6, 0, 1)); err != nil {
					return err
				}
				last = pt
			}
			return nil
		}()
		return errors.Join(dragErr, post(mouse(last, 2, 0, 1)))
	}
	kind, button := uint32(1), uint32(0)
	if a.Op == "right" {
		kind, button = 3, 1
	}
	click := func(n int64) error {
		if err := check(&p); err != nil {
			return err
		}
		down, up := mouse(p, kind, button, n), mouse(p, kind+1, button, n)
		if up == 0 || down == 0 {
			if down != 0 {
				cfRelease(down)
			}
			if up != 0 {
				cfRelease(up)
			}
			return errors.New("cannot construct click events")
		}
		return errors.Join(post(down), post(up))
	}
	if err := click(1); err != nil {
		return err
	}
	if a.Op == "double" {
		if err := delay(ctx, 50); err != nil {
			return err
		}
		return click(2)
	}
	return nil
}
