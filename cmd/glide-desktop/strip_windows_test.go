//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"glide/internal/uitest"
	"golang.org/x/sys/windows"
)

func init() {
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		watchStrip = stripHandler
	}
}

func testWindowID(w *application.WebviewWindow) uintptr {
	return uintptr(w.NativeWindow())
}

// Request the test process's own client through PrintWindow. A very narrow
// destination bitmap clips output to one strip of the generated image.
// This is an active redraw request. It can add latency and is not scanout.
func sampleStrip(ctx context.Context, id uintptr, x, y, step, height int, seen chan<- uitest.Strip) ([]uitest.Strip, error) {
	if id == 0 || x < 4 || y < 4 || step < 8 || height < 100 || height > 4096 ||
		step > 512 || y+3*step+4 >= height {
		return nil, errors.New("invalid test region")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(id), &pid); err != nil || int(pid) != os.Getpid() {
		return nil, errors.New("wrong test process")
	}
	ui := windows.NewLazySystemDLL("user32.dll")
	gdi := windows.NewLazySystemDLL("gdi32.dll")
	// Wails pads the bottom of a decorated, frameless client by one
	// pixel. Its WebView still starts at the client origin.
	var rect [4]int32
	if ok, _, _ := ui.NewProc("GetClientRect").Call(id, uintptr(unsafe.Pointer(&rect[0]))); ok == 0 ||
		int(rect[2]) < x+4 || int(rect[3]) < height || int(rect[3]) > height+1 {
		return nil, fmt.Errorf("unexpected client geometry %v, expected height %d", rect, height)
	}
	dst, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dst == 0 {
		return nil, errors.New("test bitmap DC unavailable")
	}
	defer gdi.NewProc("DeleteDC").Call(dst)
	h := 3*step + 7
	// Top-down 32-bit BGR with no row padding.
	info := [11]uint32{40, 7, uint32(-h), 32<<16 | 1}
	var bits unsafe.Pointer
	bitmap, _, _ := gdi.NewProc("CreateDIBSection").Call(dst, uintptr(unsafe.Pointer(&info[0])), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return nil, errors.New("test strip unavailable")
	}
	defer gdi.NewProc("DeleteObject").Call(bitmap)
	selectObject := gdi.NewProc("SelectObject")
	old, _, _ := selectObject.Call(dst, bitmap)
	if old == 0 || old == ^uintptr(0) {
		return nil, errors.New("cannot select test bitmap")
	}
	defer selectObject.Call(dst, old)
	pix := unsafe.Slice((*byte)(bits), h*7*4)
	if ok, _, _ := gdi.NewProc("SetViewportOrgEx").Call(dst, uintptr(3-x), uintptr(3-y), 0); ok == 0 {
		return nil, errors.New("cannot place test strip")
	}
	read, flush := ui.NewProc("PrintWindow"), gdi.NewProc("GdiFlush")
	var samples []uitest.Strip
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return samples, nil
		case <-ticker.C:
		}
		f := uitest.Strip{Start: time.Now().UnixMicro()}
		clear(pix)
		const clientAndFullContent = 3
		ok, _, err := read.Call(id, dst, clientAndFullContent)
		if ok == 0 {
			return samples, fmt.Errorf("cannot read test strip: %w", err)
		}
		flush.Call()
		f.End = time.Now().UnixMicro()
		for j := range f.Red {
			at, sum := j*step*7*4, 0
			for i := range 49 {
				sum += int(pix[at+i*4+2])
			}
			f.Red[j] = uint8(sum / 49)
		}
		if len(samples) == 0 {
			fmt.Println("First practice strip", f.Red)
		}
		samples = append(samples, f)
		select {
		case seen <- f:
		default:
		}
	}
}
