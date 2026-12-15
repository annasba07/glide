//go:build windows

package native

import (
	"context"
	"errors"
	"image"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

var (
	automationDLL = windows.NewLazySystemDLL("oleaut32.dll")
	allocBSTR     = automationDLL.NewProc("SysAllocString")
	freeBSTR      = automationDLL.NewProc("SysFreeString")
)

// UIAutomationClient.h, IUIAutomation::CreatePropertyConditionEx. A VARIANT
// is a 24-byte aggregate passed indirectly on Windows x64 and arm64.
func nameCondition(api *wincom.Object, label string) (*wincom.Object, error) {
	buf, err := windows.UTF16PtrFromString(label)
	if err != nil {
		return nil, err
	}
	bstr, _, _ := allocBSTR.Call(uintptr(unsafe.Pointer(buf)))
	if bstr == 0 {
		return nil, errors.New("could not allocate label")
	}
	defer freeBSTR.Call(bstr)
	value := struct {
		vt       uint16
		reserved [3]uint16
		text     uintptr
		pad      uintptr
	}{vt: 8, text: bstr}
	var cond *wincom.Object
	const nameProperty, ignoreCase = 30005, 1
	if err := api.Call(24, "CreatePropertyConditionEx", nameProperty, uintptr(unsafe.Pointer(&value)), ignoreCase, uintptr(unsafe.Pointer(&cond))); err != nil {
		return nil, err
	}
	return cond, nil
}

func labelRect(matches *wincom.Object, i int32) (image.Rectangle, error) {
	var el *wincom.Object
	if err := matches.Call(4, "GetElement", uintptr(i), uintptr(unsafe.Pointer(&el))); err != nil {
		return image.Rectangle{}, err
	}
	defer el.Release()
	var offscreen, enabled, password int32
	for _, attr := range []struct {
		slot  int
		name  string
		value *int32
	}{
		{38, "IsOffscreen", &offscreen}, {28, "IsEnabled", &enabled}, {35, "IsPassword", &password},
	} {
		if err := el.Call(attr.slot, attr.name, uintptr(unsafe.Pointer(attr.value))); err != nil {
			return image.Rectangle{}, err
		}
	}
	if offscreen != 0 || enabled == 0 || password != 0 {
		return image.Rectangle{}, nil
	}
	var rect winRect
	if err := el.Call(43, "BoundingRectangle", uintptr(unsafe.Pointer(&rect))); err != nil {
		return image.Rectangle{}, err
	}
	if rect.Left >= rect.Right || rect.Top >= rect.Bottom {
		return image.Rectangle{}, nil
	}
	return image.Rect(int(rect.Left), int(rect.Top), int(rect.Right), int(rect.Bottom)), nil
}

func (w *Window) findLabel(ctx context.Context, area image.Rectangle, label string) (image.Rectangle, error) {
	defer physicalPixels()()
	if b, err := w.bounds(); err != nil || b != area {
		return image.Rectangle{}, agent.ErrStale
	}
	end, err := wincom.Begin()
	if err != nil {
		return image.Rectangle{}, err
	}
	defer end()
	api, err := wincom.Instance("{FF48DBA4-60EF-4201-AA87-54103EEF594E}", "{30CBE57D-D9D0-452A-AB13-7AC5AC4825EE}")
	if err != nil {
		return image.Rectangle{}, err
	}
	defer api.Release()
	var root *wincom.Object
	if err := api.Call(6, "ElementFromHandle", w.handle, uintptr(unsafe.Pointer(&root))); err != nil {
		return image.Rectangle{}, err
	}
	defer root.Release()
	condition, err := nameCondition(api, label)
	if err != nil {
		return image.Rectangle{}, err
	}
	defer condition.Release()
	if err := ctx.Err(); err != nil {
		return image.Rectangle{}, err
	}
	var matches *wincom.Object
	const descendants = 4
	// Query only names below the selected HWND. No desktop traversal,
	// Value property, InvokePattern, or keyboard/mouse events.
	if err := root.Call(6, "FindAll", descendants, uintptr(unsafe.Pointer(condition)), uintptr(unsafe.Pointer(&matches))); err != nil {
		return image.Rectangle{}, err
	}
	defer matches.Release()
	var count int32
	if err := matches.Call(3, "Length", uintptr(unsafe.Pointer(&count))); err != nil {
		return image.Rectangle{}, err
	}
	if count > 32 {
		return image.Rectangle{}, agent.ErrLabelAmbiguous
	}
	var found image.Rectangle
	for i := range count {
		if err := ctx.Err(); err != nil {
			return image.Rectangle{}, err
		}
		rect, err := labelRect(matches, i)
		if err != nil {
			return image.Rectangle{}, err
		}
		if rect.Empty() || !rect.In(area) {
			continue
		}
		if !found.Empty() && found != rect {
			return image.Rectangle{}, agent.ErrLabelAmbiguous
		}
		found = rect
	}
	if b, err := w.bounds(); err != nil || b != area {
		return image.Rectangle{}, agent.ErrStale
	}
	if found.Empty() {
		return image.Rectangle{}, agent.ErrLabelMissing
	}
	return found, nil
}
