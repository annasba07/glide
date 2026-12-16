//go:build darwin

package native

import (
	"image"
	"strings"
	"testing"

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
