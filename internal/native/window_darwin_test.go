//go:build darwin

package native

import (
	"errors"
	"image"
	"math"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

// This smoke test never requests TCC permissions, captures a window or
// posts input. It catches missing framework symbols on actual macOS runners.
func TestAppleBindings(t *testing.T) {
	if err := loadApple(); err != nil {
		t.Fatal(err)
	}
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	defer pool()()
	for _, k := range strings.Fields(agent.Keys) {
		if _, ok := macKeys[k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
	for name, method := range map[string]string{
		"SCStreamConfiguration": "setIgnoreShadowsSingleWindow:",
		"SCContentFilter":       "pointPixelScale",
		"NSRunningApplication":  "activateWithOptions:",
	} {
		if !objc.Send[bool](class(name), sel("instancesRespondToSelector:"), sel(method)) {
			t.Errorf("missing %s %s", name, method)
		}
	}
	for name, method := range map[string]string{
		"SCScreenshotManager": "captureImageWithFilter:configuration:completionHandler:",
		"SCShareableContent":  "getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:",
	} {
		if !objc.Send[bool](class(name), sel("respondsToSelector:"), sel(method)) {
			t.Errorf("missing %s %s", name, method)
		}
	}
	if got := nsString(class("NSString").Send(sel("stringWithUTF8String:"), "Kyōto")); got != "Kyōto" {
		t.Error(got)
	}
	for _, i := range []int32{-1, 0, 1, 2} {
		v := class("NSNumber").Send(sel("numberWithInt:"), i)
		on, err := axSwitchValue(v)
		if (err == nil) != (i == 0 || i == 1) || on != (i == 1) {
			t.Errorf("switch value %d: %t %v", i, on, err)
		}
	}
	if _, err := axSwitchValue(axString("1")); err == nil {
		t.Fatal("unexpected string switch state")
	}
	if got := visionBox(cgRect{0.125, 0.25, 0.5, 0.25}, image.Pt(800, 400)); got != image.Rect(100, 200, 500, 300) {
		t.Fatal(got)
	}
	if got := (cgRect{-1200, 0, 1200, 720}).rect(); got != image.Rect(-1200, 0, 0, 720) {
		t.Error(got)
	}
}

func TestAXSelectionRanges(t *testing.T) {
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	defer pool()()
	var create func(uint32, unsafe.Pointer) objc.ID
	if err := link(purego.RTLD_DEFAULT, map[string]any{"AXValueCreate": &create}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := selectionRange(0); ok {
		t.Fatal("missing selection accepted")
	}
	for _, tc := range []struct {
		kind          uint32
		start, length int64
		valid         bool
	}{
		{4, 0, 0, true}, {4, 23, 0, true}, {4, 7, 4, true},
		{4, 1 << 33, 2, true}, {4, -1, 0, false}, {4, 2, -1, false},
		{4, math.MaxInt64 - 1, 2, false}, {1, 0, 0, false}, // CGPoint
	} {
		src := [2]int64{tc.start, tc.length}
		value := create(tc.kind, unsafe.Pointer(&src))
		if value == 0 {
			t.Fatalf("could not create AXValue for %+v", tc)
		}
		start, end, ok := selectionRange(value)
		cfRelease(value)
		if ok != tc.valid || ok && (start != tc.start || end != tc.start+tc.length) {
			t.Errorf("selection %+v became %d..%d, valid %t", tc, start, end, ok)
		}
	}
}

// Use only negative test responses. No macOS permission dialog, foreign
// process or event is needed to check these early exits. These bindings
// are restored before any other test uses the native adapter.
func TestApplePermissionRefusals(t *testing.T) {
	if err := loadApple(); err != nil {
		t.Fatal(err)
	}
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	screen, request, post, listen, ax := preflightScreen, requestScreen, preflightPost, preflightListen, trusted
	defer func() {
		preflightScreen, requestScreen, preflightPost, preflightListen, trusted = screen, request, post, listen, ax
	}()
	denied := func() bool { return false }
	preflightScreen, preflightPost, preflightListen, trusted = denied, denied, denied, denied
	prompts := 0
	requestScreen = func() bool { prompts++; return false }
	if list, err := Windows(t.Context()); err == nil || len(list) != 0 || prompts != 1 || !strings.Contains(err.Error(), "Recording") {
		t.Fatal("expected screen access refusal", err)
	}
	if err := inputReady(); err == nil || !strings.Contains(err.Error(), "Accessibility") {
		t.Fatal("expected Accessibility refusal", err)
	}
	preflightPost = func() bool { return true }
	if err := inputReady(); err == nil || !strings.Contains(err.Error(), "Input Monitoring") {
		t.Fatal("expected emergency stop refusal", err)
	}
	var w Window
	if _, err := w.inspect(t.Context(), image.Rectangle{}, "Search", nil, nil); !errors.Is(err, agent.ErrAccessibilityUnavailable) {
		t.Fatal("expected early Accessibility refusal", err)
	}
}
