//go:build windows

package main

import (
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

var foreground = windows.NewLazySystemDLL("user32.dll").NewProc("SetForegroundWindow")

// The Wails host already restores WebView2 keyboard focus on WM_ACTIVATE.
// Return the panel to the foreground without another blocking MoveFocus
// call on the UI thread. Use the framework fallback for minimized windows
// or if Windows declines the activation.
func focusReview(window *application.WebviewWindow) {
	h := windows.HWND(uintptr(window.NativeWindow()))
	var pid uint32
	if h == 0 {
		return
	}
	if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || int(pid) != os.Getpid() {
		return
	}
	if windows.GetForegroundWindow() == h {
		return
	}
	if windows.IsWindowVisible(h) && !window.IsMinimised() {
		if ok, _, _ := foreground.Call(uintptr(h)); ok != 0 {
			return
		}
	}
	window.Focus()
}
