//go:build windows

package native

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"glide/internal/agent"
	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	gdi             = windows.NewLazySystemDLL("gdi32.dll")
	getTitle        = user32.NewProc("GetWindowTextW")
	getRect         = user32.NewProc("GetWindowRect")
	getClientRect   = user32.NewProc("GetClientRect")
	clientToScreen  = user32.NewProc("ClientToScreen")
	isMinimized     = user32.NewProc("IsIconic")
	isHung          = user32.NewProc("IsHungAppWindow")
	threadDPI       = user32.NewProc("SetThreadDpiAwarenessContext")
	printWindow     = user32.NewProc("PrintWindow")
	sendWithTimeout = user32.NewProc("SendMessageTimeoutW")
	createDC        = gdi.NewProc("CreateCompatibleDC")
	deleteDC        = gdi.NewProc("DeleteDC")
	createDIB       = gdi.NewProc("CreateDIBSection")
	selectObject    = gdi.NewProc("SelectObject")
	deleteObject    = gdi.NewProc("DeleteObject")
	getAffinity     = user32.NewProc("GetWindowDisplayAffinity")
	errBlank        = errors.New("window returned a blank or protected image")
	gdiFlush        = gdi.NewProc("GdiFlush")
	getDC           = user32.NewProc("GetDC")
	releaseDC       = user32.NewProc("ReleaseDC")
	createBitmap    = gdi.NewProc("CreateCompatibleBitmap")
	readBitmap      = gdi.NewProc("GetDIBits")
	eraseBitmap     = gdi.NewProc("PatBlt")
	saveDC          = gdi.NewProc("SaveDC")
	restoreDC       = gdi.NewProc("RestoreDC")
)

func physicalPixels() func() {
	runtime.LockOSThread()
	old, _, _ := threadDPI.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	return func() {
		if old != 0 {
			threadDPI.Call(old)
		}
		runtime.UnlockOSThread()
	}
}

func visible(h windows.HWND) bool {
	if !windows.IsWindowVisible(h) {
		return false
	}
	if mini, _, _ := isMinimized.Call(uintptr(h)); mini != 0 {
		return false
	}
	var cloaked uint32
	_ = windows.DwmGetWindowAttribute(h, 14, unsafe.Pointer(&cloaked), 4)
	return cloaked == 0
}

var enumCallback = windows.NewCallback(func(h windows.HWND, out *[]Window) uintptr {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid == 0 || pid == uint32(os.Getpid()) || !visible(h) {
		return 1
	}
	var title [512]uint16
	n, _, _ := getTitle.Call(uintptr(h), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if n == 0 {
		return 1
	}
	str := strings.TrimSpace(windows.UTF16ToString(title[:]))
	var class [128]uint16
	_, _ = windows.GetClassName(h, &class[0], int32(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "Progman", "WorkerW", "Shell_TrayWnd":
		return 1
	}
	if str != "" {
		*out = append(*out, makeWindow(uintptr(h), pid, str))
	}
	return 1
})

func Windows(ctx context.Context) ([]Window, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	list := []Window{}
	var pin runtime.Pinner
	pin.Pin(&list)
	defer pin.Unpin()
	if err := windows.EnumWindows(enumCallback, unsafe.Pointer(&list)); err != nil {
		return nil, err
	}
	return list, ctx.Err()
}

type winRect struct{ Left, Top, Right, Bottom int32 }

func (w *Window) bounds() (image.Rectangle, error) {
	h := windows.HWND(w.handle)
	var pid uint32
	_, err := windows.GetWindowThreadProcessId(h, &pid)
	if !w.valid() || err != nil || pid != w.pid || !visible(h) {
		return image.Rectangle{}, errMissing
	}
	var r winRect
	ok, _, _ := getRect.Call(w.handle, uintptr(unsafe.Pointer(&r)))
	area := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	if ok == 0 || area.Empty() || area.Dx()*area.Dy() > 33_554_432 {
		return image.Rectangle{}, errMissing
	}
	if w.form != nil {
		current, ok := w.formBounds(area)
		if !ok || current != *w.form {
			return image.Rectangle{}, agent.ErrStale
		}
		return current.client, nil
	}
	return area, nil
}

// A top-down DIB keeps row zero at the top for both JPEG and input mapping.
type bitmapInfo struct {
	Size                                                  uint32
	Width, Height                                         int32
	Planes, Bits                                          uint16
	Compression, ImageSize, XPels, YPels, Used, Important uint32
	Colors                                                uint32
}
type surface struct {
	dc, bitmap, old uintptr
	bits            unsafe.Pointer
}

func newSurface(w, h int) (*surface, error) {
	s := &surface{}
	s.dc, _, _ = createDC.Call(0)
	if s.dc == 0 {
		return nil, errors.New("cannot allocate capture context")
	}
	info := bitmapInfo{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	s.bitmap, _, _ = createDIB.Call(s.dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&s.bits)), 0, 0)
	if s.bitmap != 0 {
		s.old, _, _ = selectObject.Call(s.dc, s.bitmap)
	}
	if s.bitmap == 0 || s.bits == nil || s.old == 0 || s.old == ^uintptr(0) {
		s.close()
		return nil, errors.New("cannot allocate capture bitmap")
	}
	return s, nil
}

// A classic form can render faster into a device-dependent bitmap.
// The window DC supplies the bitmap format only. It is never copied or
// used to read pixels. Release it before calling the window procedure.
func (w *Window) formSurface(width, height int) (*surface, error) {
	ref, _, _ := getDC.Call(w.handle)
	if ref != 0 {
		s := &surface{}
		s.dc, _, _ = createDC.Call(ref)
		s.bitmap, _, _ = createBitmap.Call(ref, uintptr(width), uintptr(height))
		releaseDC.Call(w.handle, ref)
		if s.dc != 0 && s.bitmap != 0 {
			return s, nil
		}
		s.close()
	}
	// A device-independent bitmap can still run the same draw checks.
	return newSurface(width, height)
}

func (s *surface) pixels(count int) []uint32 {
	if s.bits == nil {
		return make([]uint32, count)
	}
	return unsafe.Slice((*uint32)(s.bits), count)
}

// Restore the original DC state, including clipping and the selected
// bitmap, before each explicit readback. Never accept partial scanlines.
func (s *surface) readForm(width, height int, pixels []uint32, draw func() error) error {
	if s.bits != nil {
		return draw()
	}
	saved, _, _ := saveDC.Call(s.dc)
	if saved == 0 {
		return errors.New("cannot save the form capture context")
	}
	old, _, _ := selectObject.Call(s.dc, s.bitmap)
	var err error
	if old == 0 || old == ^uintptr(0) {
		err = errors.New("cannot select the form bitmap")
	} else if ok, _, _ := eraseBitmap.Call(s.dc, 0, 0, uintptr(width), uintptr(height), 0x42); ok == 0 { // BLACKNESS
		err = errors.New("cannot clear the form bitmap")
	} else {
		err = draw()
	}
	if ok, _, _ := restoreDC.Call(s.dc, saved); ok == 0 {
		return errors.New("cannot restore the form capture context")
	}
	if err != nil {
		return err
	}
	info := bitmapInfo{Size: 40, Width: int32(width), Height: -int32(height), Planes: 1, Bits: 32}
	got, _, _ := readBitmap.Call(s.dc, s.bitmap, 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info)), 0)
	if int(got) != height {
		return errors.New("incomplete form bitmap")
	}
	return nil
}

func (s *surface) close() {
	if s.old != 0 && s.old != ^uintptr(0) {
		selectObject.Call(s.dc, s.old)
	}
	if s.dc != 0 {
		deleteDC.Call(s.dc)
	}
	if s.bitmap != 0 {
		deleteObject.Call(s.bitmap)
	}
}

// PrintWindow can block in another app's window procedure. Keep at most one
// worker outstanding even if that app stops responding. Cancellation still
// returns immediately to the agent and never posts input from the worker.
var printing = make(chan struct{}, 1)

func (w *Window) Capture(ctx context.Context, edge int) (*agent.Frame, error) {
	if !w.valid() || edge < 1 || edge > 2048 {
		return nil, errMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	select {
	case printing <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	type result struct {
		f   *agent.Frame
		err error
	}
	ch := make(chan result, 1)
	go func() {
		f, err := w.render(ctx, edge, false)
		// A newly shown window can return a blank first DWM frame.
		// Retry once using the same capture path, never another source.
		if errors.Is(err, errBlank) && w.form == nil && delay(ctx, 16) == nil {
			f, err = w.render(ctx, edge, true)
		}
		<-printing
		ch <- result{f, err}
	}()
	select {
	case r := <-ch:
		return r.f, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (w *Window) render(ctx context.Context, edge int, retry bool) (*agent.Frame, error) {
	defer physicalPixels()()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Capture workers run serially. Take ownership before calling the
	// target so Close never waits for it. Only return confirmed bytes
	// to the session after a successful capture with the same bounds.
	var history printHistory
	var lastArea image.Rectangle
	if w.state != nil {
		w.state.mu.Lock()
		history, lastArea = w.state.print, w.state.printArea
		w.state.print = nil
		w.state.mu.Unlock()
	}
	area, err := w.bounds()
	if err != nil {
		return nil, err
	}
	if hung, _, _ := isHung.Call(w.handle); hung != 0 {
		return nil, errors.New("the target window is unresponsive")
	}
	var affinity uint32
	if ok, _, _ := getAffinity.Call(w.handle, uintptr(unsafe.Pointer(&affinity))); ok != 0 && affinity != 0 {
		return nil, errors.New("the target window is protected from capture")
	}
	// Limit the comparison bitmap to 16 MiB. Larger or custom windows
	// use the full-content compositor path.
	dx, dy := area.Dx(), area.Dy()
	classic := !retry && dx*dy <= 4<<20 && len(w.classicEdits()) != 0
	if w.form != nil && !classic {
		return nil, agent.ErrStale
	}
	create := newSurface
	if classic {
		create = w.formSurface
	}
	src, err := create(dx, dy)
	if err != nil {
		return nil, err
	}
	defer src.close()
	// Both paths render only this HWND. Standard Win32 forms can draw
	// directly into the supplied DC. Use full-content capture for other
	// renderers and on a blank retry. Never copy the desktop.
	flags := uintptr(2)
	draw := func() error {
		if ok, _, _ := printWindow.Call(w.handle, src.dc, flags); ok == 0 {
			return errors.New("this window does not support capture")
		}
		gdiFlush.Call()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		after, err := w.bounds()
		if err != nil || after != area {
			return agent.ErrStale
		}
		return nil
	}
	srcPixels := src.pixels(dx * dy)
	if classic {
		flags = 0
		if w.form != nil {
			flags = 1 // PW_CLIENTONLY, coordinates checked against ClientToScreen.
		}
		if area != lastArea {
			history = nil
		}
		bits := unsafe.Slice((*byte)(unsafe.Pointer(&srcPixels[0])), 4*dx*dy)
		err = history.read(ctx, bits, func() error {
			return src.readForm(dx, dy, srcPixels, draw)
		})
	} else {
		history = nil
		err = draw()
	}
	if err != nil {
		return nil, err
	}
	width, height := agent.Fit(area.Dx(), area.Dy(), edge)
	var uncached frameStore
	store := &uncached
	if w.state != nil {
		// Only hold this lock for local work. A blocked PrintWindow must
		// never hold up cancellation or Close.
		w.state.mu.Lock()
		defer w.state.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		store = &w.state.frames
	}
	pixels := store.acquire(width, height)
	dst := unsafe.Slice((*uint32)(unsafe.Pointer(&pixels.Pix[0])), width*height)
	if !resizeBGR(srcPixels, area.Dx(), area.Dy(), dst, width, height) {
		return nil, errBlank
	}
	f, err := store.publish(pixels, area)
	if err == nil && w.state != nil {
		w.state.print, w.state.printArea = history, area
	}
	return f, err
}
