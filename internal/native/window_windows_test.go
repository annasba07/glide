//go:build windows

package native

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"glide/internal/agent"
	"golang.org/x/sys/windows"
)

func TestWindowsInputLayout(t *testing.T) {
	if unsafe.Sizeof(input{}) != 40 || unsafe.Offsetof(input{}.d) != 20 || unsafe.Offsetof(input{}.b) != 12 {
		t.Fatal("unexpected INPUT layout")
	}
	for _, k := range strings.Fields(agent.Keys) {
		events, err := chord(k)
		if err != nil || len(events) < 2 || len(events)%2 != 0 {
			t.Fatal(k, err)
		}
		for i := 0; i < len(events)/2; i++ {
			down, up := events[i], events[len(events)-i-1]
			if down.a != up.a || down.b|2 != up.b {
				t.Fatal("unpaired key", k)
			}
		}
	}
	if _, err := chord("invalid"); err == nil {
		t.Fatal("unexpected key accepted")
	}
	events := textBatch("A🚀")
	if len(events) != 6 || events[0].a != 'A'<<16 || events[2].a != 0xd83d0000 || events[4].a != 0xde800000 {
		t.Fatalf("UTF-16: %+v", events)
	}
}

// The test window has a deterministic two-tone WM_PRINT handler. Built-in
// STATIC controls may omit their background when rendered off screen.
var fixtureProc = windows.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
	if msg == 0xf { // WM_PAINT
		var paint [128]byte
		dc, _, _ := user32.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&paint[0])))
		pat := gdi.NewProc("PatBlt")
		pat.Call(dc, 0, 0, 1600, 900, 0x00ff0062)
		pat.Call(dc, 800, 0, 800, 900, 0x42)
		user32.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&paint[0])))
		return 0
	}
	if msg == 0x317 || msg == 0x318 || msg == 0x14 { // WM_PRINT, WM_PRINTCLIENT, WM_ERASEBKGND
		pat := gdi.NewProc("PatBlt")
		pat.Call(wp, 0, 0, 1600, 900, 0x00ff0062)
		pat.Call(wp, 800, 0, 800, 900, 0x42)
		return 1
	}
	r, _, _ := user32.NewProc("DefWindowProcW").Call(h, msg, wp, lp)
	return r
})

// A non-activating rectangle owned by this test, outside the visible
// desktop. This exercises real PrintWindow/GDI without reading any user app,
// moving the pointer or calling SendInput.
func TestWindowsCapture(t *testing.T) {
	if os.Getenv("GLIDE_TEST_CAPTURE") != "1" {
		t.Skip("set GLIDE_TEST_CAPTURE=1 in an interactive Windows session")
	}
	create := user32.NewProc("CreateWindowExW")
	destroy := user32.NewProc("DestroyWindow")
	post := user32.NewProc("PostMessageW")
	getMessage := user32.NewProc("GetMessageW")
	dispatch := user32.NewProc("DispatchMessageW")
	const done = 0x8001
	ready := make(chan uintptr, 1)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		defer physicalPixels()()
		class, _ := windows.UTF16PtrFromString("GlideCaptureTest")
		instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		wc := struct {
			style                              uint32
			proc                               uintptr
			clsExtra, wndExtra                 int32
			instance, icon, cursor, background uintptr
			menuName, className                *uint16
		}{proc: fixtureProc, instance: instance, className: class}
		registered, _, _ := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
		if registered == 0 {
			ready <- 0
			return
		}
		defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), instance)
		title, _ := windows.UTF16PtrFromString("Glide test rectangle")
		h, _, _ := create.Call(0x08000080, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
			0x90000000, ^uintptr(19999), ^uintptr(19999), 1600, 900, 0, 0, instance, 0)
		if h != 0 {
			button, _ := windows.UTF16PtrFromString("BUTTON")
			for i, txt := range []string{"Camera", "Duplicate", "Duplicate", "Notifications", "Updates", "Disabled"} {
				caption, _ := windows.UTF16PtrFromString(txt)
				style := uintptr(0x50000000)
				if i == 5 {
					style |= 0x08000000
				} // WS_DISABLED
				if i == 3 || i == 4 {
					style |= 3
				} // BS_AUTOCHECKBOX
				child, _, _ := create.Call(0, uintptr(unsafe.Pointer(button)), uintptr(unsafe.Pointer(caption)), style, 100, uintptr(80+70*i), 220, 50, h, uintptr(i+1), instance, 0)
				if i == 3 && child != 0 {
					// Set the initial state of our own off-screen fixture.
					user32.NewProc("SendMessageW").Call(child, 0x00f1, 1, 0)
				}
				if child == 0 {
					destroy.Call(h)
					ready <- 0
					return
				}
			}
			user32.NewProc("UpdateWindow").Call(h)
			windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmFlush").Call()
		}
		if h == 0 {
			ready <- 0
			return
		}
		// Signal readiness only after the thread has pumped its own queue.
		post.Call(h, done+1, 0, 0)
		defer destroy.Call(h)
		for {
			var msg struct {
				window  uintptr
				kind    uint32
				w, l    uintptr
				time    uint32
				x, y    int32
				private uint32
			}
			ok, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ok) <= 0 || msg.kind == done {
				return
			}
			if msg.kind == done+1 {
				ready <- h
				continue
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	h := <-ready
	if h == 0 {
		t.Fatal("could not create test window")
	}
	defer func() {
		post.Call(h, done, 0, 0)
		select {
		case <-closed:
		case <-time.After(2 * time.Second):
			t.Error("window cleanup timed out")
		}
	}()
	w := makeWindow(h, uint32(os.Getpid()), "test")
	w.state = &windowState{}
	defer w.Close()
	var first *agent.Frame
	for _, edge := range []int{1600, 1280, 896} {
		t0 := time.Now()
		width, height := agent.Fit(1600, 900, edge)
		for i := 0; i < 16; i++ {
			f, err := w.Capture(t.Context(), edge)
			if err != nil {
				t.Fatal(err)
			}
			if f.Pixels().Rect != image.Rect(0, 0, width, height) || f.Screen.Dx() != 1600 || f.Screen.Dy() != 900 || f.Pixels().RGBAAt(20, 20).R != 255 {
				t.Fatalf("unexpected capture %v %v %v", f.Pixels().Rect, f.Screen, f.Pixels().RGBAAt(20, 20))
			}
			if f.Pixels().RGBAAt(width-20, 20).R != 0 {
				t.Fatal("test pattern scaling or origin is wrong")
			}
			if i == 0 {
				first = f
			} else if first != f || !first.Equal(f) {
				t.Fatal("static window changed")
			}
		}
		t.Logf("mean 1600x900 -> %dx%d capture time: %s", width, height, time.Since(t0)/16)
	}
	// Exercise the real accessibility service against this test-owned tree.
	// A lookup returns a rectangle and cannot invoke the control.
	rect, err := w.FindLabel(t.Context(), first, "camera")
	if err != nil || !rect.In(first.Screen) || !first.Screen.Min.Add(image.Pt(200, 100)).In(rect) {
		t.Errorf("test button bounds %v, %v", rect, err)
	}
	for name, want := range map[string]error{"Duplicate": agent.ErrLabelAmbiguous, "Cam": agent.ErrLabelMissing, "Disabled": agent.ErrLabelBlocked} {
		if _, err := w.FindLabel(t.Context(), first, name); !errors.Is(err, want) {
			t.Errorf("label %q: got %v want %v", name, err, want)
		}
	}
	controls, err := w.Switches(t.Context(), first)
	if err != nil || len(controls) != 2 {
		t.Fatalf("fixture checkbox query returned %v, %v", controls, err)
	}
	got := map[string]bool{}
	for _, v := range controls {
		if v.Bounds.Empty() || !v.Bounds.In(first.Screen) {
			t.Errorf("invalid bounds %v", v)
		}
		got[v.Label] = v.On
	}
	if v, ok := got["Updates"]; !ok || v || !got["Notifications"] {
		t.Errorf("bad checkbox states %v", got)
	}
	// Mutate only our off-screen fixture. A new query must read the new
	// ToggleState even though the WM_PRINT test pixels are still identical.
	child, _, _ := user32.NewProc("GetDlgItem").Call(h, 4)
	if child == 0 {
		t.Fatal("missing test check box")
	}
	user32.NewProc("SendMessageW").Call(child, 0x00f1, 0, 0)
	updated, err := w.Switches(t.Context(), first)
	if err != nil || len(updated) != 2 || updated[0].On || updated[1].On {
		t.Fatalf("outdated checkbox state %v, %v", updated, err)
	}
	// Both checks exit before any attempt to change focus or deliver input.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := w.Apply(ctx, first, agent.Action{Op: "key", Text: "tab"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	other := makeWindow(h, w.pid+1, "wrong owner")
	if _, err := other.Capture(t.Context(), 1280); !errors.Is(err, errMissing) {
		t.Fatalf("wrong owner: %v", err)
	}
	runtime.KeepAlive(w)
}
