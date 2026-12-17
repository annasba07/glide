//go:build windows

package native

import (
	"context"
	"fmt"
	"image"
	"strings"
	"unsafe"

	"glide/internal/agent"
	"golang.org/x/sys/windows"
)

var selectionMessage = user32.NewProc("SendMessageTimeoutW")

// Read only standard EDIT selection offsets. Never ask the control for
// its text. Unsupported editors get no caret-based preview refresh.
func (w *Window) KeyboardFocus(ctx context.Context, f *agent.Frame) (agent.TextFocus, error) {
	var empty agent.TextFocus
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if !w.valid() || f == nil {
		return empty, errMissing
	}
	defer physicalPixels()()
	var pid uint32
	tid, err := windows.GetWindowThreadProcessId(windows.HWND(w.handle), &pid)
	if err != nil || pid != w.pid || tid == 0 {
		return empty, errMissing
	}
	var info threadInfo
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := getThreadInfo.Call(uintptr(tid), uintptr(unsafe.Pointer(&info))); ok == 0 ||
		info.active != w.handle || info.focus == 0 || info.menuOwner != 0 {
		return empty, nil
	}
	h := info.focus
	root, _, _ := getAncestor.Call(h, 2)
	focusThread, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	if err != nil || pid != w.pid || focusThread != tid || root != w.handle {
		return empty, errFocus
	}
	var name [64]uint16
	if _, err := windows.GetClassName(windows.HWND(h), &name[0], int32(len(name))); err != nil ||
		!strings.EqualFold(windows.UTF16ToString(name[:]), "edit") {
		return empty, nil
	}
	style, _, _ := windowStyle.Call(h, ^uintptr(15))
	if style&0x10000000 == 0 || style&(0x08000000|0x20) != 0 || !visible(windows.HWND(h)) {
		return empty, agent.ErrLabelBlocked
	}
	if style&0x800 != 0 { // ES_READONLY
		return empty, nil
	}
	var r winRect
	ok, _, _ := getRect.Call(h, uintptr(unsafe.Pointer(&r)))
	box := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	if ok == 0 || box.Empty() || !box.In(f.Screen) {
		return empty, nil
	}
	// EM_GETSEL without pointer arguments returns packed 16-bit offsets
	// or -1 for a selection that does not fit. Never truncate an offset.
	var result uintptr
	ok, _, _ = selectionMessage.Call(h, 0x00b0, 0, 0, 0x23, 15, uintptr(unsafe.Pointer(&result)))
	if ok == 0 || uint32(result) == 0xffffffff {
		return empty, ctx.Err()
	}
	return agent.TextFocus{Identity: fmt.Sprintf("edit:%x", h), Bounds: box,
		Start: int64(uint16(result)), End: int64(uint16(result >> 16))}, ctx.Err()
}
