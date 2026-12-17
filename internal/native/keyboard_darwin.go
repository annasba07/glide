//go:build darwin

package native

import (
	"context"
	"math"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

// Use only selection metadata on a uniquely identified window. Do not
// request AXValue or AXSelectedText. An unsupported editor gets no refresh.
func (w *Window) KeyboardFocus(ctx context.Context, f *agent.Frame) (agent.TextFocus, error) {
	var empty agent.TextFocus
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if !w.valid() || f == nil {
		return empty, errMissing
	}
	if loadAX() != nil || !trusted() {
		return empty, nil
	}
	defer pool()()
	app := createApp(int32(w.pid))
	if app == 0 {
		return empty, errMissing
	}
	defer cfRelease(app)
	var node objc.ID
	if axTimeout(app, 0.02) != 0 || axCopy(app, axString("AXFocusedUIElement"), &node) != 0 || node == 0 {
		return empty, ctx.Err()
	}
	defer cfRelease(node)
	if cfType(node) != axNodeType() || axTimeout(node, 0.02) != 0 {
		return empty, nil
	}
	keys := axList("AXRole", "AXSubrole", "AXIdentifier", "AXWindow", "AXPosition", "AXSize", "AXEnabled", "AXSelectedTextRange")
	var info objc.ID
	if axCopyMany(node, keys, 0, &info) != 0 || info == 0 {
		return empty, ctx.Err()
	}
	defer cfRelease(info)
	role := nsString(valueAt(info, 0, cfTextType()))
	if role != "AXTextField" && role != "AXTextArea" {
		return empty, nil
	}
	subrole := nsString(valueAt(info, 1, cfTextType()))
	if subrole == "AXSecureTextField" {
		return empty, agent.ErrLabelBlocked
	}
	enabled := valueAt(info, 6, cfBoolType())
	id := nsString(valueAt(info, 2, cfTextType()))
	owner := valueAt(info, 3, axNodeType())
	box := axBounds(info, 4)
	if id == "" || owner == 0 || enabled == 0 || !objc.Send[bool](enabled, sel("boolValue")) ||
		box.Empty() || !box.In(f.Screen) || (subrole != "" && subrole != "AXSearchField") {
		return empty, nil
	}
	start, end, ok := selectionRange(valueAt(info, 7, axType()))
	if !ok {
		return empty, nil
	}
	root, err := axWindow(ctx, app, f.Screen)
	if err != nil {
		return empty, err
	}
	defer cfRelease(root)
	if !cfEqual(root, owner) {
		return empty, errFocus
	}
	return agent.TextFocus{Identity: role + "." + id, Bounds: box, Start: start, End: end}, ctx.Err()
}

// AXSelectedTextRange uses a signed CFRange in UTF-16 code units.
// Offsets are only compared within one control and are never byte indices.
func selectionRange(value objc.ID) (int64, int64, bool) {
	var r struct{ start, length int64 }
	const cfRange = 4
	if value == 0 || !axValue(value, cfRange, unsafe.Pointer(&r)) ||
		r.start < 0 || r.length < 0 || r.length > math.MaxInt64-r.start {
		return 0, 0, false
	}
	return r.start, r.start + r.length, true
}
