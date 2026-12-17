//go:build darwin

package native

import (
	"context"
	"fmt"
	"image"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

var (
	axTimeout                                                             func(objc.ID, float32) int32
	cfEqual                                                               func(objc.ID, objc.ID) bool
	trusted                                                               func() bool
	createApp                                                             func(int32) objc.ID
	axCopy                                                                func(objc.ID, objc.ID, *objc.ID) int32
	axCopyMany                                                            func(objc.ID, objc.ID, uint32, *objc.ID) int32
	axSet                                                                 func(objc.ID, objc.ID, objc.ID) int32
	axSettable                                                            func(objc.ID, objc.ID, *uint8) int32
	axValue                                                               func(objc.ID, uint32, unsafe.Pointer) bool
	axType, axNodeType, cfTextType, cfArrayType, cfBoolType, cfNumberType func() uintptr
	cfType                                                                func(objc.ID) uintptr
)

var loadAX = sync.OnceValue(func() error {
	if err := loadApple(); err != nil {
		return err
	}
	lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	return link(lib, map[string]any{
		"AXUIElementSetMessagingTimeout": &axTimeout, "CFEqual": &cfEqual,
		"AXIsProcessTrusted": &trusted, "AXUIElementCreateApplication": &createApp,
		"AXUIElementCopyAttributeValue": &axCopy, "AXUIElementCopyMultipleAttributeValues": &axCopyMany,
		"AXUIElementSetAttributeValue": &axSet, "AXUIElementIsAttributeSettable": &axSettable,
		"AXValueGetValue": &axValue, "AXValueGetTypeID": &axType, "AXUIElementGetTypeID": &axNodeType,
		"CFGetTypeID": &cfType, "CFStringGetTypeID": &cfTextType, "CFArrayGetTypeID": &cfArrayType, "CFBooleanGetTypeID": &cfBoolType, "CFNumberGetTypeID": &cfNumberType,
	})
})

func axString(s string) objc.ID { return class("NSString").Send(sel("stringWithUTF8String:"), s) }
func axList(keys ...string) objc.ID {
	values := class("NSMutableArray").Send(sel("array"))
	for _, k := range keys {
		values.Send(sel("addObject:"), axString(k))
	}
	return values
}
func valueAt(values objc.ID, i int, want uintptr) objc.ID {
	if values == 0 || int(values.Send(sel("count"))) <= i {
		return 0
	}
	v := values.Send(sel("objectAtIndex:"), i)
	if v == 0 || cfType(v) != want {
		return 0
	}
	return v
}

func axBounds(values objc.ID, at int) image.Rectangle {
	pos, size := valueAt(values, at, axType()), valueAt(values, at+1, axType())
	var pt, wh cgPoint
	if pos == 0 || size == 0 || !axValue(pos, 1, unsafe.Pointer(&pt)) || !axValue(size, 2, unsafe.Pointer(&wh)) || wh.X <= 0 || wh.Y <= 0 {
		return image.Rectangle{}
	}
	return (cgRect{pt.X, pt.Y, wh.X, wh.Y}).rect()
}

var errAccessibility = agent.ErrAccessibilityUnavailable

func (w *Window) switches(ctx context.Context, area image.Rectangle) ([]agent.Switch, error) {
	var out []agent.Switch
	_, err := w.inspect(ctx, area, "", &out, nil)
	return out, err
}

func axSwitchValue(value objc.ID) (bool, error) {
	if value == 0 || (cfType(value) != cfBoolType() && cfType(value) != cfNumberType()) {
		return false, agent.ErrSwitch
	}
	state := objc.Send[float64](value, sel("doubleValue"))
	if state != 0 && state != 1 {
		return false, agent.ErrSwitch
	}
	return state == 1, nil
}

// AXValue can contain user text. Request it only on a control whose
// non-sensitive role was established in a separate metadata query.
func axSwitch(node, info objc.ID, area image.Rectangle, out *[]agent.Switch) error {
	role := nsString(valueAt(info, 8, cfTextType()))
	if role != "AXCheckBox" && role != "AXSwitch" && !(role == "AXButton" && nsString(valueAt(info, 5, cfTextType())) == "AXSwitch") {
		return nil
	}
	bounds := axBounds(info, 2)
	enabled := valueAt(info, 4, cfBoolType())
	if bounds.Empty() || !bounds.In(area) || enabled == 0 || !objc.Send[bool](enabled, sel("boolValue")) {
		return nil
	}
	if len(*out) >= 128 {
		return agent.ErrSwitch
	}
	var value objc.ID
	if axCopy(node, axString("AXValue"), &value) != 0 || value == 0 {
		return agent.ErrSwitch
	}
	defer cfRelease(value)
	on, err := axSwitchValue(value)
	if err != nil {
		return err
	}
	title := strings.TrimSpace(nsString(valueAt(info, 0, cfTextType())))
	if title == "" {
		title = strings.TrimSpace(nsString(valueAt(info, 1, cfTextType())))
	}
	id := nsString(valueAt(info, 9, cfTextType()))
	*out = append(*out, agent.Switch{Label: title, Bounds: bounds, Identity: id, On: on})
	return nil
}

// Return exactly one retained window for this app and rectangle.
func axWindow(ctx context.Context, app objc.ID, area image.Rectangle) (objc.ID, error) {
	var list objc.ID
	if axCopy(app, axString("AXWindows"), &list) != 0 || list == 0 {
		return 0, errMissing
	}
	defer cfRelease(list)
	if cfType(list) != cfArrayType() {
		return 0, errMissing
	}
	// Public Accessibility API identifies windows by their app and frame.
	// Avoid a private window-ID API and decline overlapping candidates.
	var root objc.ID
	geometry := axList("AXPosition", "AXSize")
	count := int(list.Send(sel("count")))
	if count > 80 {
		return 0, errAccessibility
	}
	for i := range count {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		window := valueAt(list, i, axNodeType())
		var attrs objc.ID
		if window == 0 || axCopyMany(window, geometry, 0, &attrs) != 0 || attrs == 0 {
			return 0, errAccessibility
		}
		r := axBounds(attrs, 0)
		cfRelease(attrs)
		if r == area {
			if root != 0 {
				return 0, agent.ErrLabelAmbiguous
			}
			root = window
		}
	}
	if root == 0 {
		return 0, errAccessibility
	}
	return cfRetain(root), nil
}

func (w *Window) findLabel(ctx context.Context, area image.Rectangle, label string) (image.Rectangle, error) {
	return w.inspect(ctx, area, label, nil, nil)
}
func (w *Window) inspect(ctx context.Context, area image.Rectangle, label string, out *[]agent.Switch, fields *fieldQuery) (image.Rectangle, error) {
	if err := loadAX(); err != nil {
		return image.Rectangle{}, err
	}
	defer pool()()
	if !trusted() {
		return image.Rectangle{}, fmt.Errorf("looking up a control by name requires Accessibility: %w", agent.ErrAccessibilityUnavailable)
	}
	if b, err := w.bounds(); err != nil || b != area {
		return image.Rectangle{}, agent.ErrStale
	}
	app := createApp(int32(w.pid))
	if app == 0 {
		return image.Rectangle{}, errMissing
	}
	defer cfRelease(app)
	root, err := axWindow(ctx, app, area)
	if err != nil {
		return image.Rectangle{}, err
	}
	defer cfRelease(root)
	// Request metadata in one call per node. Reading values comes later,
	// after establishing a safe role for the requested control.
	keys := axList("AXTitle", "AXDescription", "AXPosition", "AXSize", "AXEnabled", "AXSubrole", "AXVisibleChildren", "AXChildren")
	if fields != nil {
		defer fields.close()
	}
	if out != nil || fields != nil {
		keys.Send(sel("addObject:"), axString("AXRole"))
		keys.Send(sel("addObject:"), axString("AXIdentifier"))
	}
	budget := 512
	var found image.Rectangle
	blocked := false
	var scan func(objc.ID, int) error
	scan = func(node objc.ID, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 24 || budget == 0 {
			return errAccessibility
		}
		budget--
		var info objc.ID
		if axCopyMany(node, keys, 0, &info) != 0 || info == 0 {
			return errAccessibility
		}
		defer cfRelease(info)
		if depth > 0 && fields != nil {
			if err := matchAXField(node, info, area, fields); err != nil {
				return err
			}
		}
		if nsString(valueAt(info, 5, cfTextType())) == "AXSecureTextField" {
			if fields == nil && out == nil && (strings.EqualFold(label, nsString(valueAt(info, 0, cfTextType()))) || strings.EqualFold(label, nsString(valueAt(info, 1, cfTextType())))) {
				blocked = true
			}
			return nil
		}
		if depth > 0 && out != nil {
			if err := axSwitch(node, info, area, out); err != nil {
				return err
			}
		} else if fields == nil && depth > 0 && (strings.EqualFold(label, nsString(valueAt(info, 0, cfTextType()))) || strings.EqualFold(label, nsString(valueAt(info, 1, cfTextType())))) {
			r := axBounds(info, 2)
			enabled := valueAt(info, 4, cfBoolType())
			if !r.Empty() && r.In(area) && (enabled == 0 || objc.Send[bool](enabled, sel("boolValue"))) {
				if !found.Empty() && found != r {
					return agent.ErrLabelAmbiguous
				}
				found = r
			} else {
				blocked = true
			}
		}
		children := valueAt(info, 6, cfArrayType())
		if children == 0 {
			children = valueAt(info, 7, cfArrayType())
		}
		if children == 0 {
			return nil
		}
		n := int(children.Send(sel("count")))
		if n > budget {
			return errAccessibility
		}
		for i := range n {
			child := valueAt(children, i, axNodeType())
			if child == 0 {
				return errAccessibility
			}
			if err := scan(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := scan(root, 0); err != nil {
		return image.Rectangle{}, err
	}
	if b, err := w.bounds(); err != nil || b != area {
		return image.Rectangle{}, agent.ErrStale
	}
	if fields != nil {
		return image.Rectangle{}, fields.finish(ctx, w, area)
	}
	if out == nil && found.Empty() {
		if blocked {
			return image.Rectangle{}, agent.ErrLabelBlocked
		}
		return image.Rectangle{}, agent.ErrLabelMissing
	}
	return found, nil
}
