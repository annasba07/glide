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

// classicEdits recognizes flat Win32 forms containing only standard windowed
// controls. Nested, layered, mixed-process or custom hierarchies stay on the
// general UI Automation and compositor capture paths. No label or position
// is inferred from the order of child windows.
func (w *Window) classicEdits() []uintptr {
	const child, next = 5, 2
	ex, _, _ := windowStyle.Call(w.handle, ^uintptr(19)) // GWL_EXSTYLE
	if ex&(0x80000|0x200000) != 0 {
		return nil
	}
	h, _, _ := childWindow.Call(w.handle, child)
	var edits []uintptr
	for n := 0; h != 0; n++ {
		if n >= 128 {
			return nil
		}
		var buf [64]uint16
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid); err != nil || pid != w.pid {
			return nil
		}
		if _, err := windows.GetClassName(windows.HWND(h), &buf[0], int32(len(buf))); err != nil {
			return nil
		}
		if nested, _, _ := childWindow.Call(h, child); nested != 0 {
			return nil
		}
		switch strings.ToLower(windows.UTF16ToString(buf[:])) {
		case "edit":
			edits = append(edits, h)
		case "static", "button":
		default:
			return nil
		}
		h, _, _ = childWindow.Call(h, next)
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
