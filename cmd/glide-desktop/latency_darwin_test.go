//go:build darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
	"glide/internal/uitest"
)

func init() { watchStrip = stripHandler }

func testWindowID(window *application.WebviewWindow) uintptr {
	win := objc.ID(uintptr(window.NativeWindow()))
	return uintptr(win.Send(objc.RegisterName("windowNumber")))
}

type stripRect struct{ X, Y, W, H float64 }

func sampleStrip(ctx context.Context, number uintptr, x, y, step, height int, seen chan<- uitest.Strip) ([]uitest.Strip, error) {
	id := uint32(number)
	if id == 0 || x < 4 || y < 4 || step < 8 || height < 100 || height > 4096 || step > 512 {
		return nil, errors.New("invalid test window")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	var info func(uint32, uint32) objc.ID
	var rect func(objc.ID, *stripRect) bool
	var get func(stripRect, uint32, uint32, uint32) objc.ID
	var release func(objc.ID)
	var colorSpace func() objc.ID
	var bitmap func(unsafe.Pointer, int, int, int, int, objc.ID, uint32) objc.ID
	var draw func(objc.ID, stripRect, objc.ID)
	// This legacy function may be absent. Never request new permissions
	// or substitute a desktop capture. Production uses ScreenCaptureKit.
	for name, target := range map[string]any{
		"CGWindowListCopyWindowInfo": &info, "CGRectMakeWithDictionaryRepresentation": &rect,
		"CGWindowListCreateImage": &get, "CFRelease": &release, "CGColorSpaceCreateDeviceRGB": &colorSpace,
		"CGBitmapContextCreate": &bitmap, "CGContextDrawImage": &draw,
	} {
		p, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
		if err != nil {
			return nil, err
		}
		purego.RegisterFunc(target, p)
	}
	const onlyThisWindow = 1 << 3
	list := info(onlyThisWindow, id)
	if list == 0 {
		return nil, errors.New("no test window metadata")
	}
	defer release(list)
	if list.Send(sel("count")) != 1 {
		return nil, errors.New("expected just the test window")
	}
	meta := list.Send(sel("objectAtIndex:"), 0)
	field := func(name string) objc.ID {
		key := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), name)
		return meta.Send(sel("objectForKey:"), key)
	}
	var r stripRect
	if int(field("kCGWindowOwnerPID").Send(sel("intValue"))) != os.Getpid() ||
		!rect(field("kCGWindowBounds"), &r) || int(r.W) <= x+4 || int(r.H)+1 < height || y+3*step+4 >= height {
		return nil, fmt.Errorf("invalid test region %d %d %d %d within %.0fx%.0f", x, y, step, height, r.W, r.H)
	}
	// Core Graphics may report fractional points when the test window is
	// centered. WebKit rounds innerHeight to an integer.
	height = min(height, int(r.H))
	h := 3*step + 7
	region := stripRect{r.X + float64(x-3), r.Y + r.H - float64(height) + float64(y-3), 7, float64(h)}
	dest := stripRect{W: 7, H: float64(h)}
	pix := make([]byte, h*7*4)
	space := colorSpace()
	if space == 0 {
		return nil, errors.New("no RGB color space")
	}
	defer release(space)
	dc := bitmap(unsafe.Pointer(&pix[0]), 7, h, 8, 7*4, space, 0x4001)
	if dc == 0 {
		return nil, errors.New("cannot create sample bitmap")
	}
	defer release(dc)
	var samples []uitest.Strip
	start := time.Now()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			runtime.KeepAlive(pix)
			return samples, nil
		case <-ticker.C:
		}
		s := uitest.Strip{Start: time.Since(start).Microseconds()}
		img := get(region, onlyThisWindow, id, 1<<4) // nominal resolution
		if img == 0 {
			return nil, errors.New("window image unavailable")
		}
		clear(pix)
		draw(dc, dest, img)
		release(img)
		s.End = time.Since(start).Microseconds()
		for row := range s.Red {
			at, sum := row*step*7*4, 0
			for k := range 49 {
				sum += int(pix[at+k*4])
			}
			s.Red[row] = uint8(sum / 49)
		}
		if len(samples) == 0 {
			fmt.Println("First practice strip", s.Red, "relative position", x, y, step, height)
		}
		samples = append(samples, s)
		select {
		case seen <- s:
		default:
		}
	}
}
