//go:build windows

package native

import (
	"context"
	"errors"
	"image"
	"strings"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

var (
	automationDLL = windows.NewLazySystemDLL("oleaut32.dll")
	allocBSTR     = automationDLL.NewProc("SysAllocString")
	freeBSTR      = automationDLL.NewProc("SysFreeString")
	lenBSTR       = automationDLL.NewProc("SysStringLen")
	clearVariant  = automationDLL.NewProc("VariantClear")
)

// UIAutomationClient.h, IUIAutomation::CreatePropertyConditionEx. A VARIANT
// is a 24-byte aggregate passed indirectly on Windows x64 and arm64.
type variant struct {
	vt         uint16
	reserved   [3]uint16
	value, pad uintptr
}

// An empty name is private to the switch enumerator. Direct name lookups
// cannot request an unfiltered tree.
func controlCondition(api *wincom.Object, label string, fields bool) (*wincom.Object, error) {
	const name, hasToggle, ignoreCase = 30005, 30041, 1
	prop, flags := uintptr(hasToggle), uintptr(0)
	value := variant{vt: 11, value: 0xffff} // VT_BOOL, VARIANT_TRUE
	if fields {
		prop = 30003                         // UIA_ControlTypePropertyId
		value = variant{vt: 3, value: 50004} // VT_I4, UIA_EditControlTypeId
	} else if label != "" {
		buf, err := windows.UTF16PtrFromString(label)
		if err != nil {
			return nil, err
		}
		bstr, _, _ := allocBSTR.Call(uintptr(unsafe.Pointer(buf)))
		if bstr == 0 {
			return nil, errors.New("could not allocate label")
		}
		defer freeBSTR.Call(bstr)
		prop, flags = name, ignoreCase
		value = variant{vt: 8, value: bstr} // VT_BSTR
	}
	var cond *wincom.Object
	if err := api.Call(24, "CreatePropertyConditionEx", prop, uintptr(unsafe.Pointer(&value)), flags, uintptr(unsafe.Pointer(&cond))); err != nil {
		return nil, err
	}
	return cond, nil
}

// Labels and switches use cached metadata only. A field query needs a
// live reference for a second, targeted operation after all safety checks.
func controlCache(api *wincom.Object, switches, fields bool) (*wincom.Object, error) {
	var cache *wincom.Object
	if err := api.Call(20, "CreateCacheRequest", uintptr(unsafe.Pointer(&cache))); err != nil {
		return nil, err
	}
	var mode uintptr
	if fields {
		mode = 1
	} // AutomationElementMode_Full
	if err := cache.Call(11, "AutomationElementMode", mode); err != nil {
		cache.Release()
		return nil, err
	}
	props := []uintptr{30001, 30010, 30019, 30022} // bounds, enabled, password, offscreen
	if switches {
		props = append(props, 30003, 30005, 30011, 30086) // type, name, ID, ToggleState
	}
	if fields {
		props = append(props, 30002, 30003, 30005, 30011)
	} // pid, type, name, ID
	for _, property := range props {
		if err := cache.Call(3, "AddProperty", property); err != nil {
			cache.Release()
			return nil, err
		}
	}
	return cache, nil
}

func controlRect(el *wincom.Object) (image.Rectangle, error) {
	var offscreen, enabled, password int32
	for _, attr := range []struct {
		slot  int
		name  string
		value *int32
	}{
		{70, "IsOffscreen", &offscreen}, {60, "IsEnabled", &enabled}, {67, "IsPassword", &password},
	} {
		if err := el.Call(attr.slot, attr.name, uintptr(unsafe.Pointer(attr.value))); err != nil {
			return image.Rectangle{}, err
		}
	}
	if offscreen != 0 || enabled == 0 || password != 0 {
		return image.Rectangle{}, nil
	}
	var rect winRect
	if err := el.Call(75, "BoundingRectangle", uintptr(unsafe.Pointer(&rect))); err != nil {
		return image.Rectangle{}, err
	}
	if rect.Left >= rect.Right || rect.Top >= rect.Bottom {
		return image.Rectangle{}, nil
	}
	return image.Rect(int(rect.Left), int(rect.Top), int(rect.Right), int(rect.Bottom)), nil
}

func cachedString(el *wincom.Object, slot int) (string, error) {
	var bstr *uint16
	if err := el.Call(slot, "CachedString", uintptr(unsafe.Pointer(&bstr))); err != nil {
		return "", err
	}
	return consumeBSTR(bstr)
}

func consumeBSTR(bstr *uint16) (string, error) {
	if bstr == nil {
		return "", nil
	}
	defer freeBSTR.Call(uintptr(unsafe.Pointer(bstr)))
	n, _, _ := lenBSTR.Call(uintptr(unsafe.Pointer(bstr)))
	if n > 1024 {
		return "", agent.ErrSwitch
	}
	u := unsafe.Slice(bstr, int(n))
	for _, ch := range u {
		if ch == 0 {
			return "", agent.ErrSwitch
		}
	}
	return windows.UTF16ToString(u), nil
}

func cachedSwitch(el *wincom.Object, rect image.Rectangle, out *[]agent.Switch) error {
	var role int32
	if err := el.Call(53, "ControlType", uintptr(unsafe.Pointer(&role))); err != nil {
		return err
	}
	if role != 50002 && role != 50000 {
		return nil
	} // checkbox or toggle button
	var state variant
	if err := el.Call(13, "GetCachedPropertyValueEx", 30086, 1, uintptr(unsafe.Pointer(&state))); err != nil {
		return err
	}
	defer clearVariant.Call(uintptr(unsafe.Pointer(&state)))
	// ToggleState is VT_I4. An unsupported or indeterminate state must
	// never be interpreted as an unchecked box.
	if state.vt != 3 || uint32(state.value) > 1 {
		return agent.ErrSwitch
	}
	label, err := cachedString(el, 55)
	if err != nil {
		return err
	}
	id, err := cachedString(el, 61)
	if err != nil {
		return err
	}
	*out = append(*out, agent.Switch{Label: strings.TrimSpace(label), Identity: id, Bounds: rect, On: uint32(state.value) == 1})
	return nil
}

func (w *Window) switches(ctx context.Context, area image.Rectangle) ([]agent.Switch, error) {
	var result []agent.Switch
	_, err := w.inspect(ctx, area, "", &result, nil)
	return result, err
}
func (w *Window) findLabel(ctx context.Context, area image.Rectangle, label string) (image.Rectangle, error) {
	return w.inspect(ctx, area, label, nil, nil)
}
func (w *Window) inspect(ctx context.Context, area image.Rectangle, label string, out *[]agent.Switch, fields *fieldQuery) (image.Rectangle, error) {
	var found image.Rectangle
	err := w.withUIA(ctx, func(api *wincom.Object) error {
		if fields != nil {
			if b, err := w.bounds(); err != nil || b != area {
				return agent.ErrStale
			}
			if edits := w.classicEdits(); len(edits) > 0 {
				return w.classicFields(ctx, area, fields, edits)
			}
			if w.form != nil {
				return agent.ErrStale
			}
		}
		var err error
		found, err = w.inspectUIA(ctx, api, area, label, out, fields)
		return err
	})
	return found, err
}

func (w *Window) inspectUIA(ctx context.Context, api *wincom.Object, area image.Rectangle, label string, out *[]agent.Switch, fields *fieldQuery) (image.Rectangle, error) {
	if b, err := w.bounds(); err != nil || b != area {
		return image.Rectangle{}, agent.ErrStale
	}
	var root *wincom.Object
	if err := api.Call(6, "ElementFromHandle", w.handle, uintptr(unsafe.Pointer(&root))); err != nil {
		return image.Rectangle{}, err
	}
	defer root.Release()
	condition, err := controlCondition(api, label, fields != nil)
	if err != nil {
		return image.Rectangle{}, err
	}
	defer condition.Release()
	cache, err := controlCache(api, out != nil, fields != nil)
	if err != nil {
		return image.Rectangle{}, err
	}
	defer cache.Release()
	if err := ctx.Err(); err != nil {
		return image.Rectangle{}, err
	}
	var matches *wincom.Object
	const descendants = 4
	// Query only descendants of the selected HWND. No editable values.
	if err := root.Call(8, "FindAllBuildCache", descendants, uintptr(unsafe.Pointer(condition)), uintptr(unsafe.Pointer(cache)), uintptr(unsafe.Pointer(&matches))); err != nil {
		return image.Rectangle{}, err
	}
	defer matches.Release()
	var count int32
	if err := matches.Call(3, "Length", uintptr(unsafe.Pointer(&count))); err != nil {
		return image.Rectangle{}, err
	}
	if count < 0 || count > 128 || (out == nil && fields == nil && count > 32) {
		return image.Rectangle{}, agent.ErrLabelAmbiguous
	}
	if fields != nil {
		defer fields.close()
	}
	var found image.Rectangle
	for i := range count {
		if err := ctx.Err(); err != nil {
			return image.Rectangle{}, err
		}
		var el *wincom.Object
		if err := matches.Call(4, "GetElement", uintptr(i), uintptr(unsafe.Pointer(&el))); err != nil {
			return image.Rectangle{}, err
		}
		rect, err := controlRect(el)
		if err == nil && fields != nil {
			err = w.matchField(el, rect, area, fields)
		}
		if err == nil && out != nil && !rect.Empty() && rect.In(area) {
			err = cachedSwitch(el, rect, out)
		}
		el.Release()
		if err != nil {
			return image.Rectangle{}, err
		}
		if fields != nil || out != nil || rect.Empty() || !rect.In(area) {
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
	if fields != nil {
		return image.Rectangle{}, fields.finish(ctx, w, area)
	}
	if out == nil && found.Empty() {
		if count > 0 {
			return image.Rectangle{}, agent.ErrLabelBlocked
		}
		return image.Rectangle{}, agent.ErrLabelMissing
	}
	return found, nil
}
