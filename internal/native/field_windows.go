//go:build windows

package native

import (
	"fmt"
	"image"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

// GetRuntimeId returns a SAFEARRAY of signed 32-bit integers. A visible
// label or AutomationId alone can be shared by several instances of a form.
func runtimeID(el *wincom.Object) (string, error) {
	var ids uintptr
	if err := el.Call(4, "GetRuntimeId", uintptr(unsafe.Pointer(&ids))); err != nil || ids == 0 {
		return "", agent.ErrField
	}
	defer automationDLL.NewProc("SafeArrayDestroy").Call(ids)
	dims, _, _ := automationDLL.NewProc("SafeArrayGetDim").Call(ids)
	size, _, _ := automationDLL.NewProc("SafeArrayGetElemsize").Call(ids)
	if dims != 1 || size != 4 {
		return "", agent.ErrField
	}
	var lo, hi int32
	for name, ptr := range map[string]*int32{"SafeArrayGetLBound": &lo, "SafeArrayGetUBound": &hi} {
		hr, _, _ := automationDLL.NewProc(name).Call(ids, 1, uintptr(unsafe.Pointer(ptr)))
		if int32(hr) < 0 {
			return "", agent.ErrField
		}
	}
	n := int64(hi) - int64(lo) + 1
	if n < 1 || n > 128 {
		return "", agent.ErrField
	}
	var data *int32
	hr, _, _ := automationDLL.NewProc("SafeArrayAccessData").Call(ids, uintptr(unsafe.Pointer(&data)))
	if int32(hr) < 0 || data == nil {
		return "", agent.ErrField
	}
	defer automationDLL.NewProc("SafeArrayUnaccessData").Call(ids)
	return fmt.Sprint(unsafe.Slice(data, int(n))), nil
}

type uiaField struct {
	element, pattern *wincom.Object
}

func (w *Window) matchField(el *wincom.Object, rect, area image.Rectangle, q *fieldQuery) error {
	name, err := cachedString(el, 55)
	if err != nil {
		return agent.ErrField
	}
	index := q.index(name)
	if index < 0 {
		return nil
	}
	var role, pid int32
	if rect.Empty() || !rect.In(area) ||
		el.Call(53, "ControlType", uintptr(unsafe.Pointer(&role))) != nil || role != 50004 ||
		el.Call(52, "ProcessId", uintptr(unsafe.Pointer(&pid))) != nil || uint32(pid) != w.pid {
		return agent.ErrLabelBlocked
	}
	id, err := runtimeID(el)
	if err != nil {
		return err
	}
	if err := el.Call(1, "AddRef"); err != nil {
		return agent.ErrField
	}
	return q.add(index, rect, id, &uiaField{element: el})
}

func (v *uiaField) release() {
	v.pattern.Release()
	v.element.Release()
}

func (v *uiaField) read() (string, error) {
	const valuePattern = 10002
	iid, err := windows.GUIDFromString("{A94CD8B1-0844-4CD6-9D2D-640537AB39E9}")
	if err != nil {
		return "", agent.ErrField
	}
	if err := v.element.Call(14, "GetCurrentPatternAs", valuePattern, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&v.pattern))); err != nil || v.pattern == nil {
		return "", agent.ErrField
	}
	var readonly, password int32
	if v.pattern.Call(5, "CurrentIsReadOnly", uintptr(unsafe.Pointer(&readonly))) != nil || readonly != 0 ||
		v.element.Call(35, "CurrentIsPassword", uintptr(unsafe.Pointer(&password))) != nil || password != 0 {
		return "", agent.ErrLabelBlocked
	}
	return cachedString(v.pattern, 4) // IUIAutomationValuePattern::get_CurrentValue
}

func (v *uiaField) set(value string) error {
	text, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return agent.ErrField
	}
	return v.pattern.Call(3, "SetValue", uintptr(unsafe.Pointer(text)))
}
