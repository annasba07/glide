//go:build windows

package native

import (
	"context"
	"errors"
	"image"
	"unicode/utf16"
	"unsafe"

	"glide/internal/agent"
	"golang.org/x/sys/windows"
)

var (
	keyState      = user32.NewProc("GetAsyncKeyState")
	setForeground = user32.NewProc("SetForegroundWindow")
	windowAt      = user32.NewProc("WindowFromPoint")
	getAncestor   = user32.NewProc("GetAncestor")
	setCursor     = user32.NewProc("SetCursorPos")
	getCursor     = user32.NewProc("GetCursorPos")
	sendInput     = user32.NewProc("SendInput")
	getThreadInfo = user32.NewProc("GetGUIThreadInfo")
)

func pressed(key uintptr) bool { v, _, _ := keyState.Call(key); return v&0x8000 != 0 }
func escapeDown() bool         { return pressed(0x1b) }
func inputReady() error {
	if unsafe.Sizeof(input{}) != 40 || unsafe.Sizeof(uintptr(0)) != 8 {
		return errors.New("use a 64-bit Windows build")
	}
	if err := keyState.Find(); err != nil {
		return err
	}
	return sendInput.Find()
}

// INPUT uses an eight-byte header and a 32-byte union on Windows x64/arm64.
// KEYBDINPUT places wVk and wScan in the first word, flags in the second.
// MOUSEINPUT places mouseData in the third word and flags in the fourth.
type input struct {
	kind, pad  uint32
	a, b, c, d uint32
	rest       [16]byte
}

func emitInputs(events ...input) error {
	n, _, _ := sendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(input{}))
	if int(n) == len(events) {
		return nil
	}
	// Release any unmatched downs in the prefix actually accepted by Windows.
	for i := int(n) - 1; i >= 0; i-- {
		e := events[i]
		if e.kind == 1 && e.b&2 == 0 {
			e.b |= 2
		} else if e.kind == 0 && (e.d == 2 || e.d == 8) {
			e.d <<= 1
		} else {
			continue
		}
		sendInput.Call(1, uintptr(unsafe.Pointer(&e)), unsafe.Sizeof(e))
	}
	return errors.New("Windows could not deliver all input. Elevated and protected apps are unsupported")
}

func keyboard(code uint16, unicode bool) input {
	if unicode {
		return input{kind: 1, a: uint32(code) << 16, b: 4}
	}
	e := input{kind: 1, a: uint32(code)}
	if code >= 0x21 && code <= 0x28 || code == 0x2e {
		e.b = 1
	}
	return e
}

var winKeys = map[string][]uint16{
	"tab": {9}, "shift+tab": {16, 9}, "enter": {13}, "space": {32}, "backspace": {8}, "delete": {46},
	"left": {37}, "right": {39}, "up": {38}, "down": {40}, "home": {36}, "end": {35}, "pageup": {33}, "pagedown": {34},
	"mod+a": {17, 'A'}, "mod+c": {17, 'C'}, "mod+f": {17, 'F'}, "mod+z": {17, 'Z'},
	"mod+home": {17, 36}, "mod+end": {17, 35},
	"mod+plus": {17, 0xbb}, "mod+minus": {17, 0xbd}, "mod+0": {17, '0'},
	"ctrl+tab": {17, 9}, "ctrl+shift+tab": {17, 16, 9},
}

func chord(name string) ([]input, error) {
	keys := winKeys[name]
	if len(keys) == 0 {
		return nil, agent.ErrInvalid
	}
	batch := make([]input, len(keys)*2)
	for i, k := range keys {
		e := keyboard(k, false)
		batch[i] = e
		e.b |= 2
		batch[len(batch)-1-i] = e
	}
	return batch, nil
}
func textBatch(text string) []input {
	u := utf16.Encode([]rune(text))
	batch := make([]input, 0, 2*len(u))
	for _, v := range u {
		e := keyboard(v, true)
		batch = append(batch, e)
		e.b |= 2
		batch = append(batch, e)
	}
	return batch
}

type threadInfo struct {
	size, flags                                        uint32
	active, focus, capture, menuOwner, moveSize, caret uintptr
	rect                                               winRect
}

func (w *Window) verify(ctx context.Context, area image.Rectangle) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if escapeDown() {
		return context.Canceled
	}
	if uintptr(windows.GetForegroundWindow()) != w.handle {
		return errFocus
	}
	if b, err := w.bounds(); err != nil || b != area {
		return agent.ErrStale
	}
	for _, key := range [...]uintptr{0x10, 0x11, 0x12, 0x5b, 0x5c} {
		if pressed(key) {
			return errBusy
		}
	}
	return nil
}

func (w *Window) checkFocus() error {
	var info threadInfo
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getThreadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.focus == 0 || info.active != w.handle || info.menuOwner != 0 {
		return errFocus
	}
	root, _, _ := getAncestor.Call(info.focus, 2)
	if root != w.handle {
		return errFocus
	}
	return nil
}

func (w *Window) covers(pt image.Point) bool {
	packed := uint64(uint32(pt.X)) | uint64(uint32(pt.Y))<<32
	h, _, _ := windowAt.Call(uintptr(packed))
	root, _, _ := getAncestor.Call(h, 2) // GA_ROOT
	return h != 0 && root == w.handle
}
func cursorAt(p image.Point) bool {
	var pt struct{ X, Y int32 }
	ok, _, _ := getCursor.Call(uintptr(unsafe.Pointer(&pt)))
	return ok != 0 && int(pt.X) == p.X && int(pt.Y) == p.Y
}
func (w *Window) move(pt image.Point) error {
	if !w.covers(pt) {
		return errObscured
	}
	ok, _, _ := setCursor.Call(uintptr(pt.X), uintptr(pt.Y))
	if ok == 0 || !cursorAt(pt) || !w.covers(pt) {
		return errObscured
	}
	return nil
}

// activate verifies the selected window before either native value
// replacement or ordinary input. The caller owns the platform thread scope.
func (w *Window) activate(ctx context.Context, f *agent.Frame) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := inputReady(); err != nil {
		return err
	}
	if b, err := w.bounds(); err != nil || b != f.Screen {
		return agent.ErrStale
	}
	if escapeDown() {
		return context.Canceled
	}
	if pressed(1) || pressed(2) || pressed(4) {
		return errBusy
	}
	if uintptr(windows.GetForegroundWindow()) != w.handle {
		ok, _, _ := setForeground.Call(w.handle)
		// On a scoped form, overlap queued activation with the discovery
		// of names only. classicFields waits before reading any values.
		if w.form != nil && ok != 0 {
			return nil
		}
		return w.awaitForeground(ctx)
	}
	return nil
}

func (w *Window) awaitForeground(ctx context.Context) error {
	// A reply to WM_NULL alone never authorizes an edit.
	if uintptr(windows.GetForegroundWindow()) != w.handle {
		sendWithTimeout.Call(w.handle, 0, 0, 0, 0x23, 15, 0)
	}
	for i := 0; i < 22 && uintptr(windows.GetForegroundWindow()) != w.handle; i++ {
		if err := delay(ctx, min(10, 1<<min(i, 4))); err != nil {
			return err
		}
	}
	if uintptr(windows.GetForegroundWindow()) != w.handle {
		return errFocus
	}
	return ctx.Err()
}

func (w *Window) activateForEdit(ctx context.Context, f *agent.Frame) error {
	defer physicalPixels()()
	return w.activate(ctx, f)
}

func (w *Window) verifyEdit(ctx context.Context, area image.Rectangle, pt image.Point) error {
	if err := w.verify(ctx, area); err != nil {
		return err
	}
	if !w.covers(pt) {
		return errObscured
	}
	if pressed(1) || pressed(2) || pressed(4) {
		return errBusy
	}
	return w.checkFocus()
}

func (w *Window) apply(ctx context.Context, f *agent.Frame, a agent.Action, want *agent.TextFocus) error {
	if w.form != nil {
		return agent.ErrInvalid
	}
	if err := dispatchable(ctx, w, f, a); err != nil {
		return err
	}
	defer physicalPixels()()
	if err := w.activate(ctx, f); err != nil {
		return err
	}
	check := func() error { return w.verify(ctx, f.Screen) }
	if err := check(); err != nil {
		return err
	}
	if !a.Pointer() {
		if err := w.verifyKeyboard(ctx, f, want, true); err != nil {
			return err
		}
		if err := check(); err != nil {
			return err
		}
		if err := w.checkFocus(); err != nil {
			return err
		}
		if a.Op == "key" {
			events, err := chord(a.Text)
			if err != nil {
				return err
			}
			return emitInputs(events...)
		}
		// Small batches allow emergency stop and focus checks during typing.
		runes := []rune(a.Text)
		first := true
		for len(runes) > 0 {
			if !first {
				if err := w.verifyKeyboard(ctx, f, want, false); err != nil {
					return err
				}
			}
			first = false
			if err := check(); err != nil {
				return err
			}
			if err := w.checkFocus(); err != nil {
				return err
			}
			n := min(16, len(runes))
			if err := emitInputs(textBatch(string(runes[:n]))...); err != nil {
				return err
			}
			runes = runes[n:]
			if len(runes) > 0 {
				if err := delay(ctx, 5); err != nil {
					return err
				}
			}
		}
		return nil
	}
	p := agent.Point(f.Screen, a.X, a.Y)
	if err := w.move(p); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if a.Op == "scroll" {
		return emitInputs(input{c: uint32(-a.Amount * 120), d: 0x0800})
	}
	if a.Op == "drag" {
		end := agent.Point(f.Screen, a.X2, a.Y2)
		if !w.covers(end) {
			return errObscured
		}
		if err := emitInputs(input{d: 2}); err != nil {
			return err
		}
		dragErr := func() error {
			last := p
			for i := 1; i <= 16; i++ {
				if err := delay(ctx, 10); err != nil {
					return err
				}
				if err := check(); err != nil {
					return err
				}
				if !cursorAt(last) {
					return errObscured
				}
				last = interpolate(p, end, i)
				if err := w.move(last); err != nil {
					return err
				}
			}
			return nil
		}()
		return errors.Join(dragErr, emitInputs(input{d: 4}))
	}
	down := uint32(2)
	if a.Op == "right" {
		down = 8
	}
	click := func() error {
		if err := check(); err != nil {
			return err
		}
		if !cursorAt(p) || !w.covers(p) {
			return errObscured
		}
		return emitInputs(input{d: down}, input{d: down << 1})
	}
	if err := click(); err != nil {
		return err
	}
	if a.Op == "double" {
		if err := delay(ctx, 50); err != nil {
			return err
		}
		return click()
	}
	return nil
}
