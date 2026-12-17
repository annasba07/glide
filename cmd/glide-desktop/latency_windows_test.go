//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"glide/internal/uitest"
	"golang.org/x/sys/windows"
)

func init() {
	benchmarkWindow = newGuideWindow
	readback = verifyFixture
	startNested = nestedForm
}

func nestedForm(ctx context.Context) (string, formCheck, func(), error) {
	form, err := uitest.StartItinerary(ctx, "../../internal/native/testdata/itinerary.ps1")
	if err != nil {
		return "", nil, nil, err
	}
	check := func(id string, trial int) error {
		if id != form.ID() || !form.Owns(form.Handle) {
			return fmt.Errorf("invalid test child")
		}
		for i, h := range form.Fields {
			got, err := form.Read(h)
			if err != nil {
				return err
			}
			if got != fixtureValue(uintptr(50+i), trial) {
				return fmt.Errorf("unexpected nested control %d after trial %d", i, trial)
			}
		}
		return nil
	}
	return form.ID(), check, form.Close, nil
}

// Read the controls directly, without relying on Glide's accessibility
// adapter. Only the exact HWND and class in our test parent are accepted.
func verifyFixture(id string, trial int) error {
	var pid uint32
	var h uintptr
	if n, err := fmt.Sscanf(id, "%x-%x", &pid, &h); err != nil || n != 2 || int(pid) != os.Getppid() || h == 0 {
		return fmt.Errorf("invalid test parent")
	}
	var actual uint32
	var kind [64]uint16
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &actual); err != nil || actual != pid {
		return fmt.Errorf("unexpected fixture PID")
	}
	if _, err := windows.GetClassName(windows.HWND(h), &kind[0], int32(len(kind))); err != nil ||
		windows.UTF16ToString(kind[:]) != "GlideGuideFixture" {
		return fmt.Errorf("unexpected fixture class")
	}
	ui := windows.NewLazySystemDLL("user32.dll")
	for child := uintptr(50); child <= 52; child++ {
		edit, _, _ := ui.NewProc("GetDlgItem").Call(h, child)
		var value [64]uint16
		ui.NewProc("SendMessageW").Call(edit, 0x000d, uintptr(len(value)), uintptr(unsafe.Pointer(&value[0])))
		if windows.UTF16ToString(value[:]) != fixtureValue(child, trial) {
			return fmt.Errorf("unexpected value in test control %d after trial %d", child, trial)
		}
	}
	return nil
}

func fixtureValue(child uintptr, trial int) string {
	if child == 51 && trial >= 0 {
		return fmt.Sprintf("Valencia %d", min(trial, webTrials-1))
	}
	// A pair updates Region first, then Hotel, with an already-correct
	// Destination in between. Check the partial state before the next edit.
	if pair := trial - webTrials; pair >= 0 {
		if child == 50 {
			return fmt.Sprintf("North %d", pair/2)
		}
		if child == 52 && pair > 0 {
			return fmt.Sprintf("Café %d", (pair-1)/2)
		}
	}
	return "Initial"
}

// The parent test owns this window. The real WebView in the child process
// must enumerate it by PID and HWND, capture it, resolve an accessible name
// and show Guide suggestions. Only the hosted write test can then approve
// edits to the Destination in this exact window. The default system
// window procedure draws the controls, including for WM_PRINT.
func newGuideWindow(t *testing.T) string {
	t.Helper()
	ui := windows.NewLazySystemDLL("user32.dll")
	type result struct {
		handle uintptr
		err    error
	}
	ready := make(chan result, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		class, _ := windows.UTF16PtrFromString("GlideGuideFixture")
		wc := struct {
			style                              uint32
			proc                               uintptr
			clsExtra, wndExtra                 int32
			instance, icon, cursor, background uintptr
			menuName, className                *uint16
		}{proc: ui.NewProc("DefWindowProcW").Addr(), instance: instance, background: 6, className: class}
		if ok, _, err := ui.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc))); ok == 0 {
			ready <- result{err: err}
			return
		}
		defer ui.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), instance)
		create := func(owner uintptr, kind, value string, style, x, y, w, h, id uintptr) uintptr {
			k, _ := windows.UTF16PtrFromString(kind)
			v, _ := windows.UTF16PtrFromString(value)
			handle, _, err := ui.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(v)),
				style, x, y, w, h, owner, id, instance, 0)
			if handle == 0 {
				ready <- result{err: err}
			}
			return handle
		}
		window := create(0, "GlideGuideFixture", "Trip details", 0x90c80000, 30, 30, 650, 240, 0)
		if window == 0 {
			return
		}
		defer ui.NewProc("DestroyWindow").Call(window)
		for i, name := range []string{"Region", "Destination", "Hotel"} {
			y := uintptr(24 + 48*i)
			if create(window, "STATIC", name, 0x50000000, 20, y, 130, 28, uintptr(20+i)) == 0 ||
				create(window, "EDIT", "Initial", 0x50810000, 156, y, 350, 28, uintptr(50+i)) == 0 {
				return
			}
		}
		ui.NewProc("UpdateWindow").Call(window)
		get := ui.NewProc("GetMessageW")
		dispatch := ui.NewProc("DispatchMessageW")
		ui.NewProc("PostMessageW").Call(window, 0x8001, 0, 0)
		for {
			var msg struct {
				window  uintptr
				kind    uint32
				w, l    uintptr
				time    uint32
				x, y    int32
				private uint32
			}
			ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ok) <= 0 || msg.kind == 0x8002 {
				return
			}
			if msg.kind == 0x8001 {
				ready <- result{handle: window}
				continue
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	select {
	case <-time.After(5 * time.Second):
		t.Fatal("temporary form did not start")
	case r := <-ready:
		if r.err != nil {
			t.Fatal(r.err)
		}
		t.Cleanup(func() {
			trial := -1
			if testFieldWrite() {
				trial = 3*webTrials - 1
			}
			for id := uintptr(50); id <= 52; id++ {
				edit, _, _ := ui.NewProc("GetDlgItem").Call(r.handle, id)
				var buf [64]uint16
				ui.NewProc("SendMessageW").Call(edit, 0x000d, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
				if windows.UTF16ToString(buf[:]) != fixtureValue(id, trial) {
					t.Errorf("unexpected final state of test control %d", id)
				}
			}
			ui.NewProc("PostMessageW").Call(r.handle, 0x8002, 0, 0)
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("temporary form did not stop")
			}
		})
		return fmt.Sprintf("%x-%x", os.Getpid(), r.handle)
	}
	return ""
}
