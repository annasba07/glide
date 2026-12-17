//go:build darwin

package native

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

type cgPoint struct{ X, Y float64 }
type cgRect struct{ X, Y, W, H float64 }

func (r cgRect) rect() image.Rectangle {
	return image.Rect(int(math.Round(r.X)), int(math.Round(r.Y)), int(math.Round(r.X+r.W)), int(math.Round(r.Y+r.H)))
}

var (
	sel                         = objc.RegisterName
	cgList                      func(uint32, uint32) objc.ID
	cgBounds                    func(objc.ID, *cgRect) bool
	preflightScreen             func() bool
	requestScreen               func() bool
	cgImageWidth, cgImageHeight func(objc.ID) int
	cgRGB                       func() objc.ID
	cgBitmap                    func(unsafe.Pointer, int, int, int, int, objc.ID, uint32) objc.ID
	cgDraw                      func(objc.ID, cgRect, objc.ID)
	cfRetain                    func(objc.ID) objc.ID
	cfRelease                   func(objc.ID)
)

func link(lib uintptr, entries map[string]any) error {
	for sym, dst := range entries {
		addr, err := purego.Dlsym(lib, sym)
		if err != nil {
			return fmt.Errorf("missing %s: %w", sym, err)
		}
		purego.RegisterFunc(dst, addr)
	}
	return nil
}

var loadApple = sync.OnceValue(func() error {
	for _, lib := range []string{"AppKit", "CoreFoundation", "CoreGraphics", "ScreenCaptureKit"} {
		path := "/System/Library/Frameworks/" + lib + ".framework/" + lib
		handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return fmt.Errorf("load %s: %w", lib, err)
		}
		switch lib {
		case "CoreFoundation":
			err = link(handle, map[string]any{"CFRetain": &cfRetain, "CFRelease": &cfRelease})
		case "CoreGraphics":
			err = link(handle, map[string]any{
				"CGWindowListCopyWindowInfo": &cgList, "CGRectMakeWithDictionaryRepresentation": &cgBounds,
				"CGPreflightScreenCaptureAccess": &preflightScreen, "CGRequestScreenCaptureAccess": &requestScreen,
				"CGImageGetWidth": &cgImageWidth, "CGImageGetHeight": &cgImageHeight,
				"CGColorSpaceCreateDeviceRGB": &cgRGB, "CGBitmapContextCreate": &cgBitmap, "CGContextDrawImage": &cgDraw,
			})
			if err == nil {
				err = linkInput(handle)
			}
		}
		if err != nil {
			return err
		}
	}
	if objc.GetClass("SCScreenshotManager") == 0 {
		return errors.New("Glide requires macOS 14 or later")
	}
	return nil
})

func class(s string) objc.ID { return objc.ID(objc.GetClass(s)) }

type platformState struct {
	filter uintptr // retained ScreenCaptureKit content filter, when present
}

func (s *platformState) close() {
	*s = platformState{}
}

func pool() func() {
	runtime.LockOSThread()
	p := class("NSAutoreleasePool").Send(sel("new"))
	return func() { p.Send(sel("drain")); runtime.UnlockOSThread() }
}
func nsString(v objc.ID) string {
	if v == 0 {
		return ""
	}
	return objc.Send[string](v, sel("UTF8String"))
}
func item(d objc.ID, k string) objc.ID {
	key := class("NSString").Send(sel("stringWithUTF8String:"), k)
	return d.Send(sel("objectForKey:"), key)
}
func number(d objc.ID, k string) uint32 { return uint32(item(d, k).Send(sel("unsignedIntValue"))) }

type layer struct {
	id     uintptr
	pid    uint32
	level  int32
	bounds image.Rectangle
	record objc.ID
}

// Core Graphics reports front-to-back windows in global logical points. Only
// metadata is read here. ScreenCaptureKit below gets pixels for one window.
func layers(visit func(layer) bool) error {
	a := cgList(1|16, 0) // on screen only, exclude desktop elements
	if a == 0 {
		return errMissing
	}
	defer cfRelease(a)
	count := a.Send(sel("count"))
	for i := objc.ID(0); i < count; i++ {
		d := a.Send(sel("objectAtIndex:"), i)
		var r cgRect
		if !cgBounds(item(d, "kCGWindowBounds"), &r) || r.W < 1 || r.H < 1 {
			continue
		}
		l := layer{uintptr(number(d, "kCGWindowNumber")), number(d, "kCGWindowOwnerPID"), int32(number(d, "kCGWindowLayer")), r.rect(), d}
		if !visit(l) {
			break
		}
	}
	return nil
}

func Windows(ctx context.Context) ([]Window, error) {
	if err := loadApple(); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	defer pool()()
	if !preflightScreen() && !requestScreen() {
		return nil, errors.New("allow Screen & System Audio Recording for Glide in System Settings, then reopen Glide")
	}
	out := []Window{}
	err := layers(func(l layer) bool {
		if l.level != 0 || l.pid == 0 || l.pid == uint32(os.Getpid()) || l.id == 0 || l.bounds.Dx() < 80 || l.bounds.Dy() < 60 {
			return true
		}
		app := nsString(item(l.record, "kCGWindowOwnerName"))
		name := strings.TrimSpace(nsString(item(l.record, "kCGWindowName")))
		if name == "" {
			name = app
		} else if app != "" && app != name {
			name = app + " · " + name
		}
		if name != "" {
			out = append(out, makeWindow(l.id, l.pid, name))
		}
		return true
	})
	return out, err
}

func (w *Window) bounds() (image.Rectangle, error) {
	var area image.Rectangle
	err := layers(func(l layer) bool {
		if l.id == w.handle && l.pid == w.pid && l.level == 0 {
			area = l.bounds
			return false
		}
		return true
	})
	if err != nil {
		return area, err
	}
	if area.Empty() {
		return area, errMissing
	}
	return area, nil
}

// ScreenCaptureKit owns the objects in its asynchronous completion. Retain
// only the winning result. A callback racing cancellation takes no ownership.
func waitCapture(ctx context.Context, isImage bool, invoke func(objc.Block)) (objc.ID, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ch := make(chan objc.ID, 1)
	var once sync.Once
	stop := context.AfterFunc(ctx, func() { once.Do(func() { ch <- 0 }) })
	defer stop()
	block := objc.NewBlock(func(_ objc.Block, obj, errID objc.ID) {
		once.Do(func() {
			if obj == 0 || errID != 0 {
				ch <- 0
				return
			}
			if isImage {
				cfRetain(obj)
			} else {
				obj.Send(sel("retain"))
			}
			ch <- obj
		})
	})
	defer block.Release()
	invoke(block)
	v := <-ch
	if v == 0 {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("ScreenCaptureKit could not capture the window. Check Screen Recording permission")
	}
	return v, nil
}

func (w *Window) contentFilter(ctx context.Context) (objc.ID, error) {
	if w.state.filter != 0 {
		return objc.ID(w.state.filter), nil
	}
	content, err := waitCapture(ctx, false, func(block objc.Block) {
		class("SCShareableContent").Send(sel("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), true, true, block)
	})
	if err != nil {
		return 0, err
	}
	defer content.Send(sel("release"))
	list := content.Send(sel("windows"))
	count := list.Send(sel("count"))
	for i := objc.ID(0); i < count; i++ {
		scWindow := list.Send(sel("objectAtIndex:"), i)
		if uint32(scWindow.Send(sel("windowID"))) != uint32(w.handle) {
			continue
		}
		owner := scWindow.Send(sel("owningApplication"))
		if uint32(owner.Send(sel("processID"))) != w.pid {
			return 0, errMissing
		}
		filter := class("SCContentFilter").Send(sel("alloc")).Send(sel("initWithDesktopIndependentWindow:"), scWindow)
		if filter == 0 {
			return 0, errMissing
		}
		w.state.filter = uintptr(filter)
		w.state.release = func() { defer pool()(); filter.Send(sel("release")) }
		return filter, nil
	}
	return 0, errMissing
}

func (w *Window) Capture(ctx context.Context, edge int) (*agent.Frame, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !w.valid() || w.state == nil || edge < 1 || edge > 2048 {
		return nil, errMissing
	}
	if err := loadApple(); err != nil {
		return nil, err
	}
	w.state.mu.Lock()
	defer w.state.mu.Unlock()
	defer pool()()
	area, err := w.bounds()
	if err != nil {
		return nil, err
	}
	filter, err := w.contentFilter(ctx)
	if err != nil {
		return nil, err
	}
	// Scale Retina backing pixels at the source; map input to logical points.
	scale := float64(objc.Send[float32](filter, sel("pointPixelScale")))
	if scale < 1 || scale > 4 {
		scale = 1
	}
	width, height := agent.Fit(int(float64(area.Dx())*scale), int(float64(area.Dy())*scale), edge)
	cfg := class("SCStreamConfiguration").Send(sel("new"))
	defer cfg.Send(sel("release"))
	cfg.Send(sel("setWidth:"), width)
	cfg.Send(sel("setHeight:"), height)
	cfg.Send(sel("setShowsCursor:"), false)
	cfg.Send(sel("setScalesToFit:"), true)
	cfg.Send(sel("setIgnoreShadowsSingleWindow:"), true)
	img, err := waitCapture(ctx, true, func(block objc.Block) {
		class("SCScreenshotManager").Send(sel("captureImageWithFilter:configuration:completionHandler:"), filter, cfg, block)
	})
	if err != nil {
		return nil, err
	}
	defer cfRelease(img)
	if after, err := w.bounds(); err != nil || after != area {
		return nil, agent.ErrStale
	}
	if cgImageWidth(img) != width || cgImageHeight(img) != height {
		return nil, errors.New("unexpected ScreenCaptureKit dimensions")
	}
	pix := w.state.frames.acquire(width, height)
	// Core Graphics blends transparent edges with the destination.
	clear(pix.Pix)
	space := cgRGB()
	if space == 0 {
		return nil, errMissing
	}
	defer cfRelease(space)
	// RGBA, 8 bits/channel, premultiplied last, big-endian byte order.
	bitmap := cgBitmap(unsafe.Pointer(&pix.Pix[0]), width, height, 8, pix.Stride, space, 0x4001)
	if bitmap == 0 {
		return nil, errors.New("cannot create a bitmap for capture")
	}
	cgDraw(bitmap, cgRect{0, 0, float64(width), float64(height)}, img)
	cfRelease(bitmap)
	runtime.KeepAlive(pix)
	return w.state.frames.publish(pix, area)
}
