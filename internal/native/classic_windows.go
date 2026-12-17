//go:build windows

package native

import (
	"context"
	"fmt"
	"image"
	"strings"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

var (
	childWindow     = user32.NewProc("GetWindow")
	windowStyle     = user32.NewProc("GetWindowLongPtrW")
	objectForWindow = windows.NewLazySystemDLL("oleacc.dll").NewProc("AccessibleObjectFromWindow")
)

// Only known GDI window classes can use the form renderer. Windows Forms
// registers names like WindowsForms10.EDIT.app.<runtime instance>. Match
// the entire class prefix. The suffix, control order and captions are
// never used to resolve names or grant permission to write.
func formClass(name string) string {
	name = strings.ToLower(name)
	if family, ok := strings.CutPrefix(name, "windowsforms10."); ok {
		kind, suffix, found := strings.Cut(family, ".app.")
		if !found || suffix == "" {
			return ""
		}
		if kind == "window.8" {
			return "container"
		}
		name = kind
	}
	switch name {
	case "edit", "button", "static":
		return name
	default:
		return ""
	}
}

// Bound the complete walk, including nested group boxes. One unknown,
// cross-process or composited child routes the whole window through UIA.
// Names, control roles, styles, accessibility state, geometry, ownership
// and the current value are still checked for every actual edit.
func (w *Window) classicEdits() []uintptr {
	const child, next = 5, 2
	simple := func(h uintptr) bool {
		ex, _, _ := windowStyle.Call(h, ^uintptr(19)) // GWL_EXSTYLE
		return ex&(0x80000|0x200000) == 0
	}
	if !simple(w.handle) {
		return nil
	}
	var edits []uintptr
	remaining := 128
	var walk func(uintptr, int) bool
	walk = func(h uintptr, depth int) bool {
		for ; h != 0; h, _, _ = childWindow.Call(h, next) {
			if depth > 8 || remaining == 0 || !simple(h) {
				return false
			}
			remaining--
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid); err != nil || pid != w.pid {
				return false
			}
			var buf [256]uint16
			n, err := windows.GetClassName(windows.HWND(h), &buf[0], int32(len(buf)))
			if err != nil || int(n) >= len(buf)-1 {
				return false
			}
			kind := formClass(windows.UTF16ToString(buf[:]))
			nested, _, _ := childWindow.Call(h, child)
			switch kind {
			case "edit":
				if nested != 0 {
					return false
				}
				edits = append(edits, h)
			case "button", "container":
				if nested != 0 && !walk(nested, depth+1) {
					return false
				}
			case "static":
				if nested != 0 {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	first, _, _ := childWindow.Call(w.handle, child)
	if !walk(first, 1) {
		return nil
	}
	return edits
}

// Classic controls expose names, role, protection and value through the
// standard IAccessible interface. Use the accessibility name, never caption
// text from an edit window, to decide which fields to read.
type classicField struct {
	el *wincom.Object
	h  uintptr
}

func (v classicField) release() { v.el.Release() }

func (v classicField) property(slot int) (uint32, error) {
	self := variant{vt: 3} // VT_I4, CHILDID_SELF
	var result variant
	if err := v.el.Call(slot, "Accessible property", uintptr(unsafe.Pointer(&self)), uintptr(unsafe.Pointer(&result))); err != nil {
		return 0, agent.ErrField
	}
	defer clearVariant.Call(uintptr(unsafe.Pointer(&result)))
	if result.vt != 3 {
		return 0, agent.ErrField
	}
	return uint32(result.value), nil
}

func (v classicField) text(slot int) (string, error) {
	self := variant{vt: 3}
	var str *uint16
	if err := v.el.Call(slot, "Accessible text", uintptr(unsafe.Pointer(&self)), uintptr(unsafe.Pointer(&str))); err != nil {
		return "", agent.ErrField
	}
	return consumeBSTR(str)
}

func (v classicField) read() (string, error) {
	role, err := v.property(13)
	if err != nil || role != 0x2a {
		return "", agent.ErrField
	} // ROLE_SYSTEM_TEXT
	state, err := v.property(14)
	// Unavailable, read-only, invisible, off-screen, protected.
	if err != nil || state&(0x1|0x40|0x8000|0x10000|0x20000000) != 0 {
		return "", agent.ErrLabelBlocked
	}
	style, _, _ := windowStyle.Call(v.h, ^uintptr(15))
	// Only standard, visible, enabled, single-line, non-password edits.
	if style&0x10000000 == 0 || style&(0x08000000|0x4|0x20|0x800) != 0 {
		return "", agent.ErrLabelBlocked
	}
	return v.text(11)
}

func (v classicField) set(value string) error {
	utf16, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return agent.ErrField
	}
	data, _, _ := allocBSTR.Call(uintptr(unsafe.Pointer(utf16)))
	if data == 0 {
		return agent.ErrField
	}
	defer freeBSTR.Call(data)
	self := variant{vt: 3}
	return v.el.Call(27, "put_accValue", uintptr(unsafe.Pointer(&self)), data)
}

func (w *Window) classicFields(ctx context.Context, area image.Rectangle, q *fieldQuery, edits []uintptr) error {
	defer q.close()
	iid, err := windows.GUIDFromString("{618736E0-3C3D-11CF-810C-00AA00389B71}")
	if err != nil {
		return err
	}
	for _, handle := range edits {
		if err := ctx.Err(); err != nil {
			return err
		}
		var obj *wincom.Object
		hr, _, _ := objectForWindow.Call(handle, 0xfffffffc, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&obj))) // OBJID_CLIENT
		if int32(hr) < 0 || obj == nil {
			return agent.ErrField
		}
		ref := classicField{el: obj, h: handle}
		name, err := ref.text(10)
		if err != nil {
			ref.release()
			return err
		}
		i := q.index(name)
		if i < 0 {
			ref.release()
			continue
		}
		var r winRect
		ok, _, _ := getRect.Call(handle, uintptr(unsafe.Pointer(&r)))
		root, _, _ := getAncestor.Call(handle, 2)
		rect := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
		if ok == 0 || root != w.handle || !rect.In(area) || !visible(windows.HWND(handle)) {
			ref.release()
			return agent.ErrLabelBlocked
		}
		if err := q.add(i, rect, fmt.Sprintf("edit:%x", handle), ref); err != nil {
			return err
		}
	}
	if b, err := w.bounds(); err != nil || b != area {
		return agent.ErrStale
	}
	return q.finish(ctx, w, area)
}
