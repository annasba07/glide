//go:build windows

package native

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/wincom"
	"golang.org/x/sys/windows"
)

// A separate Windows Forms process exercises nested controls, UIA's value
// pattern and identity checks. Only a hosted runner may start this test.
// No key, pointer, or clipboard input is synthesized.
func TestNestedWindowsForms(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GLIDE_TEST_FORM") != "1" || runtime.GOARCH != "amd64" {
		t.Skip("requires the hosted Windows x64 form test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	child := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-File", "testdata/itinerary.ps1")
	child.Stderr = os.Stderr
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = child.Wait() }()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal("form startup", err)
	}
	var h, region, city, hotel uintptr
	if _, err := fmt.Sscanf(line, "ready %d %d %d %d", &h, &region, &city, &hotel); err != nil {
		t.Fatal("fixture handshake", err)
	}
	pid := uint32(child.Process.Pid)
	owned := func(hwnd uintptr) bool {
		var owner uint32
		_, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &owner)
		root, _, _ := getAncestor.Call(hwnd, 2)
		return err == nil && hwnd != 0 && owner == pid && root == h
	}
	for _, handle := range []uintptr{h, region, city, hotel} {
		if !owned(handle) {
			t.Fatal("unrecognized fixture control")
		}
	}
	w, err := Open(ctx, makeWindow(h, pid, "").ID)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	t.Logf("Nested standard edits n=%d", len(w.classicEdits()))
	read := func(handle uintptr) string {
		if !owned(handle) {
			t.Fatal("control changed owners")
		}
		var text [128]uint16
		ok, _, _ := sendWithTimeout.Call(handle, 0xd, uintptr(len(text)), uintptr(unsafe.Pointer(&text[0])), 0x23, 500, 0)
		if ok == 0 {
			t.Fatal("cannot read back test text")
		}
		return windows.UTF16ToString(text[:])
	}
	f, err := w.Capture(ctx, agent.DefaultEdge)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Private", "Locked", "Disabled", "Missing"} {
		if _, err := w.Fields(ctx, f, []string{label}); err == nil {
			t.Fatalf("unavailable field %s accepted", label)
		}
	}
	labels := []string{"Region", "Destination", "Hotel"}
	compare := func() {
		t.Helper()
		fields, err := w.Fields(ctx, f, labels)
		if err != nil {
			t.Fatal("nested field lookup", err)
		}
		q, err := newFieldQuery(labels)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.withUIA(ctx, func(api *wincom.Object) error {
			_, err := w.inspectUIA(ctx, api, f.Screen, "", nil, q)
			return err
		}); err != nil {
			t.Fatal("nested UIA check", err)
		}
		for i, v := range fields {
			if v.Bounds != q.fields[i].Bounds || v.Digest != q.fields[i].Digest {
				t.Fatal("native and UIA field readback differ", i)
			}
		}
	}
	compare()
	run := func(mode agent.Mode, i int) (agent.Result, time.Duration) {
		task := fmt.Sprintf(`fill "Region" with "North %d" then fill "Destination" with "Initial" then fill "Hotel" with "Café %d"`, i, i)
		var interval time.Duration
		var start time.Time
		count := 0
		res, err := agent.Run(ctx, w, nil, task, agent.Options{Mode: mode, Replan: true}, agent.Hooks{
			Confirm: func(_ context.Context, e agent.Event) bool {
				if mode != agent.Review || e.Source != "field" || e.Action == nil || e.Action.Op != "fill" || e.Label == "Destination" || !owned(h) {
					return false
				}
				if count > 0 {
					interval = max(interval, time.Since(start))
				}
				if e.Label == "Hotel" && (read(region) != fmt.Sprintf("North %d", i) || read(city) != "Initial") {
					return false
				}
				count++
				start = time.Now()
				return true
			},
		})
		if err != nil {
			t.Fatal("nested form run", mode, i, err)
		}
		if mode == agent.Review {
			interval = max(interval, time.Since(start))
			if count < 2 || res.State != "done" || res.Stats.Verified != 2 || res.Stats.Applied != 2 || read(region) != fmt.Sprintf("North %d", i) || read(city) != "Initial" || read(hotel) != fmt.Sprintf("Café %d", i) {
				t.Fatal("incorrect group readback", i, res.State)
			}
		}
		return res, interval
	}
	guide, _ := run(agent.Guide, 0)
	if guide.State != "suggested" || read(region) != "Initial" || read(city) != "Initial" || read(hotel) != "Initial" {
		t.Fatal("Guide changed the form")
	}
	if windows.GetForegroundWindow() != windows.HWND(h) {
		t.Log("nested form not foreground, no edits attempted")
		return
	}
	for _, handle := range []uintptr{h, region} {
		var kind, base [128]uint16
		_, _ = windows.GetClassName(windows.HWND(handle), &kind[0], 128)
		user32.NewProc("RealGetWindowClassW").Call(handle, uintptr(unsafe.Pointer(&base[0])), 128)
		t.Logf("Nested fixture classes %s / %s", windows.UTF16ToString(kind[:]), windows.UTF16ToString(base[:]))
	}
	var durations []time.Duration
	var totals agent.Stats
	for i := range 20 {
		result, d := run(agent.Review, i)
		totals.CaptureMS += result.Stats.CaptureMS
		totals.DispatchMS += result.Stats.DispatchMS
		totals.VerifyMS += result.Stats.VerifyMS
		totals.PlanMS += result.Stats.PlanMS
		totals.ElapsedMS += result.Stats.ElapsedMS - result.Stats.ApprovalMS
		totals.Refreshes += result.Stats.Refreshes
		totals.Captures += result.Stats.Captures
		durations = append(durations, d)
	}
	t.Logf("Nested mean pair total=%d capture=%d dispatch=%d verify=%d plan=%d ms, all captures=%d refreshes=%d", totals.ElapsedMS/20, totals.CaptureMS/20, totals.DispatchMS/20, totals.VerifyMS/20, totals.PlanMS/20, totals.Captures, totals.Refreshes)
	compare()
	slices.Sort(durations)
	t.Logf("Nested Windows Forms pairs n=%d slowest decision per pair p50=%s p95=%s max=%s (engine only)", len(durations), durations[9], durations[18], durations[19])
}

func TestFormClass(t *testing.T) {
	for name, want := range map[string]string{
		"Edit": "edit", "button": "button", "STATIC": "static",
		"WindowsForms10.EDIT.app.0.abc":     "edit",
		"WindowsForms10.Window.8.app.0.xyz": "container",
		"WindowsForms10.BUTTON.app.0.foo":   "button",
		"WindowsForms10.RichEdit.app.0.foo": "",
		"WindowsForms10.EDIT.app.":          "", "Other.EDIT.app.foo": "", "customEdit": "",
		"Edit.app.0.abc": "", "WindowsForms10.window.8": "", "container": "",
	} {
		if got := formClass(name); got != want {
			t.Errorf("%q matched %q, want %q", name, got, want)
		}
	}
}
