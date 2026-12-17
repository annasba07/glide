//go:build windows

package native

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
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

// A separate process exercises enumeration, process scoping, cross-process
// UI Automation and readback. This runs only on a disposable Windows desktop.
// It never calls SendInput, opens user documents or takes a desktop screenshot.
func TestFormSubprocess(t *testing.T) {
	if os.Getenv("GLIDE_TEST_FORM") != "1" || os.Getenv("GLIDE_FORM_CHILD") != "1" {
		t.Skip("fixture helper")
	}
	defer physicalPixels()()
	class, _ := windows.UTF16PtrFromString("GlideEditFixture")
	instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	wc := struct {
		style                              uint32
		proc                               uintptr
		clsExtra, wndExtra                 int32
		instance, icon, cursor, background uintptr
		menuName, className                *uint16
	}{proc: user32.NewProc("DefWindowProcW").Addr(), instance: instance, background: 6, className: class}
	if ok, _, _ := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc))); ok == 0 {
		t.Fatal("class registration")
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), instance)
	create := user32.NewProc("CreateWindowExW")
	createChild := func(parent uintptr, kind, text string, style, x, y, width, height, id uintptr) uintptr {
		name, _ := windows.UTF16PtrFromString(kind)
		value, _ := windows.UTF16PtrFromString(text)
		h, _, err := create.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(value)), style, x, y, width, height, parent, id, instance, 0)
		if h == 0 {
			t.Fatal(kind, err)
		}
		return h
	}
	// Let the standard window procedure draw the seven controls. Verify
	// edits through separate WM_GETTEXT readback as well as accessibility.
	h := createChild(0, "GlideEditFixture", "Glide controlled form", 0x90c80000, 12, 12, 940, 400, 0)
	defer user32.NewProc("DestroyWindow").Call(h)
	var first uintptr
	for i, label := range []string{"City", "Trip", "Private", "Disabled", "Read only", "Repeated", "Repeated"} {
		y := uintptr(10 + i*45)
		createChild(h, "STATIC", label, 0x50000000, 20, y, 110, 28, uintptr(20+i))
		style := uintptr(0x50810000)
		switch i {
		case 2:
			style |= 0x20 // ES_PASSWORD
		case 3:
			style |= 0x08000000 // WS_DISABLED
		case 4:
			style |= 0x0800 // ES_READONLY
		}
		child := createChild(h, "EDIT", "initial", style, 136, y, 300, 28, uintptr(50+i))
		if i == 0 {
			first = child
		}
	}
	user32.NewProc("UpdateWindow").Call(h)
	setForeground.Call(h)
	user32.NewProc("SetFocus").Call(first)
	windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmFlush").Call()
	fmt.Printf("ready %x\n", h)
	get := user32.NewProc("GetMessageW")
	dispatch := user32.NewProc("DispatchMessageW")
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
		if int32(ok) <= 0 || msg.kind == 0x8001 {
			return
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func TestWindowsForm(t *testing.T) {
	if os.Getenv("GLIDE_TEST_FORM") != "1" {
		t.Skip("set GLIDE_TEST_FORM=1 only on a disposable desktop")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFormSubprocess$")
	child.Env = append(os.Environ(), "GLIDE_FORM_CHILD=1")
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	var handle uintptr
	defer func() {
		if handle != 0 {
			user32.NewProc("PostMessageW").Call(handle, 0x8001, 0, 0)
		} else {
			cancel()
		}
		_ = child.Wait()
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal("child", err)
	}
	if _, err := fmt.Sscanf(line, "ready %x", &handle); err != nil || handle == 0 {
		t.Fatal(line, err)
	}
	id := makeWindow(handle, uint32(child.Process.Pid), "").ID
	for i := 0; i < 16; i++ {
		windows, err := Windows(ctx)
		if err != nil || !slices.ContainsFunc(windows, func(w Window) bool { return w.ID == id }) {
			t.Fatalf("fixture not enumerated on pass %d: %v", i, err)
		}
	}
	w, err := Open(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	f, err := w.Capture(ctx, agent.DefaultEdge)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("CaptureCosts", func(t *testing.T) { profileWindow(t, w, f) })
	t.Run("CompatibleBitmap", func(t *testing.T) { compareBitmap(t, w, f) })
	t.Run("StableForm", func(t *testing.T) { comparePrints(t, w, f) })
	for _, label := range []string{"Private", "Missing", "Repeated", "Disabled", "Read only"} {
		if _, err := w.Fields(ctx, f, []string{label}); err == nil {
			t.Errorf("field %s must be blocked", label)
		}
	}
	initial, err := w.Fields(ctx, f, []string{"City", "Trip"})
	if err != nil || len(initial) != 2 || initial[0].Digest != sha256.Sum256([]byte("initial")) {
		t.Fatal("read editable fields", err)
	}
	// Exercise the general provider independently of the classic path.
	q, err := newFieldQuery([]string{"City", "Trip"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.withUIA(ctx, func(api *wincom.Object) error {
		_, err := w.inspectUIA(ctx, api, f.Screen, "", nil, q)
		return err
	}); err != nil || q.fields[0].Digest != initial[0].Digest || q.fields[0].Bounds != initial[0].Bounds {
		t.Fatal("UIA and native field readback disagree", err)
	}
	if windows.GetForegroundWindow() != windows.HWND(handle) {
		t.Log("fixture is not foreground on this runner, exercising read-only lookup and proposal timing")
	} else {
		t.Run("Selection", func(t *testing.T) {
			// Only select a range inside the synthetic child. No OS input.
			edit, _, _ := user32.NewProc("GetDlgItem").Call(handle, 50)
			set := func(start, end uintptr) {
				user32.NewProc("SendMessageW").Call(edit, 0x00b1, start, end) // EM_SETSEL
			}
			defer set(0, 0)
			set(1, 4)
			observed, err := w.KeyboardFocus(ctx, f)
			if err != nil || observed.Identity == "" || observed.Bounds != initial[0].Bounds || observed.Start != 1 || observed.End != 4 {
				t.Fatalf("unexpected selection state: %v", err)
			}
			if err := w.verifyKeyboard(ctx, f, &observed, true); err != nil {
				t.Fatal(err)
			}
			if err := w.verifyKeyboard(ctx, f, &agent.TextFocus{}, true); err != agent.ErrStale {
				t.Fatal("newly identified focus accepted", err)
			}
			set(3, 3)
			if err := w.verifyKeyboard(ctx, f, &observed, true); err != agent.ErrStale {
				t.Fatal("moved insertion point accepted", err)
			}
			if readTestEdit(handle, 50) != "initial" {
				t.Fatal("reading a selection changed the value")
			}
		})
	}
	trace := &formTrace{Window: w}
	run := func(mode agent.Mode, text string) (agent.Result, time.Duration, error) {
		trace.first, trace.last = nil, nil
		start := time.Now()
		res, err := agent.Run(ctx, trace, nil, `fill "City" with "`+text+`"`, agent.Options{Mode: mode, Replan: true}, agent.Hooks{
			Confirm: func(_ context.Context, e agent.Event) bool {
				return e.Source == "field" && e.Label == "City" && e.Action != nil && e.Action.Text == text
			},
		})
		return res, time.Since(start), err
	}
	for _, mode := range []agent.Mode{agent.Guide, agent.Review} {
		if mode == agent.Review && windows.GetForegroundWindow() != windows.HWND(handle) {
			continue
		}
		var times []time.Duration
		var captureMS, planMS, verifyMS, dispatchMS int64
		var refreshes int
		for i := range 24 {
			value := fmt.Sprintf("Kyōto %d", i)
			res, elapsed, err := run(mode, value)
			if err != nil {
				t.Fatalf("%s trial %d: %v (%+v) %s", mode, i, err, res.Stats, trace.difference())
			}
			if mode == agent.Review {
				if res.State != "done" || res.Stats.Verified != 1 {
					t.Fatal(res)
				}
				// Verify using the Win32 control directly, independent of UIA.
				if readTestEdit(handle, 50) != value || readTestEdit(handle, 51) != "initial" {
					t.Fatal("native assignment mismatch")
				}
			} else if res.State != "suggested" || readTestEdit(handle, 50) != "initial" {
				t.Fatal("Guide altered the form")
			}
			refreshes += res.Stats.Refreshes
			captureMS += res.Stats.CaptureMS
			planMS += res.Stats.PlanMS
			verifyMS += res.Stats.VerifyMS
			dispatchMS += res.Stats.DispatchMS
			times = append(times, elapsed)
		}
		slices.Sort(times)
		n := int64(len(times))
		t.Logf("%s mean stage costs capture=%d plan=%d dispatch=%d verify=%d ms", mode, captureMS/n, planMS/n, dispatchMS/n, verifyMS/n)
		t.Logf("%s replacement previews requested=%d", mode, refreshes)
		t.Logf("%s Windows form n=%d median=%s p95=%s max=%s", mode, len(times), times[11], times[22], times[23])
	}
	runtime.KeepAlive(w)
}

// Limit diagnostics to the synthetic fixture. Never log screenshots or values.
type formTrace struct {
	*Window
	first, last *agent.Frame
}

func (w *formTrace) Capture(ctx context.Context, edge int) (*agent.Frame, error) {
	f, err := w.Window.Capture(ctx, edge)
	if w.first == nil {
		w.first = f
	}
	w.last = f
	return f, err
}

func (w *formTrace) difference() string {
	a, b := w.first, w.last
	if a == nil || b == nil || a.Screen != b.Screen || a.Pixels().Rect != b.Pixels().Rect {
		return "missing frame or geometry change"
	}
	var box image.Rectangle
	n := 0
	for y := range a.Pixels().Rect.Dy() {
		for x := range a.Pixels().Rect.Dx() {
			if a.Pixels().RGBAAt(x, y) != b.Pixels().RGBAAt(x, y) {
				n++
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return fmt.Sprintf("changed pixels=%d bounds=%v", n, box)
}

func readTestEdit(parent, id uintptr) string {
	handle, _, _ := user32.NewProc("GetDlgItem").Call(parent, id)
	var b [128]uint16
	user32.NewProc("SendMessageW").Call(handle, 0x000d, uintptr(len(b)), uintptr(unsafe.Pointer(&b[0])))
	return windows.UTF16ToString(b[:])
}

// Compare individual GDI draws with the actual observation boundary on an
// unchanged synthetic form. No screenshot, control text or hash is logged.
func comparePrints(t *testing.T, w *Window, f *agent.Frame) {
	defer physicalPixels()()
	dx, dy := f.Screen.Dx(), f.Screen.Dy()
	const captures = 200
	raw, ready := map[[32]byte]int{}, map[[32]byte]int{}
	var times []time.Duration
	var stopped int
	var history printHistory
	for range captures {
		s, err := newSurface(dx, dy)
		if err != nil {
			t.Fatal(err)
		}
		bits := unsafe.Slice((*byte)(s.bits), 4*dx*dy)
		first := true
		start := time.Now()
		var firstKey [32]byte
		result := history.read(t.Context(), bits, func() error {
			if ok, _, _ := printWindow.Call(w.handle, s.dc, 0); ok == 0 {
				return errMissing
			}
			gdiFlush.Call()
			if first {
				first = false
				firstKey = sha256.Sum256(bits)
			}
			return nil
		})
		times = append(times, time.Since(start))
		raw[firstKey]++
		if result == nil {
			ready[sha256.Sum256(bits)]++
		}
		s.close()
		if errors.Is(result, agent.ErrStale) {
			stopped++
		} else if result != nil {
			t.Fatal(result)
		}
	}
	slices.Sort(times)
	largest := func(groups map[[32]byte]int) int {
		count := 0
		for _, n := range groups {
			count = max(count, n)
		}
		return count
	}
	t.Logf("Stable form n=%d first-outliers=%d settled-outliers=%d stopped=%d p95=%s", captures, captures-largest(raw), captures-stopped-largest(ready), stopped, times[(captures*95-1)/100])
}

// Separate the costs of native primitives on the same test-owned HWND.
func profileWindow(t *testing.T, w *Window, f *agent.Frame) {
	defer physicalPixels()()
	measure := func(name string, fn func()) {
		var times []time.Duration
		for range 12 {
			start := time.Now()
			fn()
			times = append(times, time.Since(start))
		}
		slices.Sort(times)
		t.Logf("native cost %s median=%s max=%s", name, times[5], times[11])
	}
	measure("bounds", func() {
		if _, err := w.bounds(); err != nil {
			t.Fatal(err)
		}
	})
	measure("affinity", func() { var affinity uint32; getAffinity.Call(w.handle, uintptr(unsafe.Pointer(&affinity))) })
	measure("surface", func() {
		s, err := newSurface(f.Screen.Dx(), f.Screen.Dy())
		if err != nil {
			t.Fatal(err)
		}
		s.close()
	})
	s, err := newSurface(f.Screen.Dx(), f.Screen.Dy())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	for _, flag := range []uintptr{2, 0, 1} {
		measure(fmt.Sprintf("PrintWindow(%d)", flag), func() {
			ok, _, _ := printWindow.Call(w.handle, s.dc, flag)
			if ok == 0 {
				t.Fatal("fixture draw failed")
			}
			gdiFlush.Call()
		})
	}
	measure("field", func() {
		if _, err := w.Fields(t.Context(), f, []string{"City"}); err != nil {
			t.Fatal(err)
		}
	})
}

// Compare drawing into a device-dependent bitmap on the same disposable
// form. The fixture's DC supplies the format only. The only source of
// pixels is PrintWindow for the test's child process.
func compareBitmap(t *testing.T, w *Window, f *agent.Frame) {
	defer physicalPixels()()
	width, height := f.Screen.Dx(), f.Screen.Dy()
	ref, _, _ := user32.NewProc("GetDC").Call(w.handle)
	if ref == 0 {
		t.Fatal("no fixture context")
	}
	defer user32.NewProc("ReleaseDC").Call(w.handle, ref)
	dc, _, _ := createDC.Call(ref)
	if dc == 0 {
		t.Fatal("no test context")
	}
	defer deleteDC.Call(dc)
	bm, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(ref, uintptr(width), uintptr(height))
	if bm == 0 {
		t.Fatal("no compatible bitmap")
	}
	defer deleteObject.Call(bm)
	data := make([]uint32, width*height)
	read, erase := gdi.NewProc("GetDIBits"), gdi.NewProc("PatBlt")
	var times, draws []time.Duration
	hashes := map[[32]byte]int{}
	matched, common := 0, 0
	const n = 100
	for range n {
		begin := time.Now()
		old, _, _ := selectObject.Call(dc, bm)
		if old == 0 || old == ^uintptr(0) {
			t.Fatal("select failed")
		}
		clearOK, _, _ := erase.Call(dc, 0, 0, uintptr(width), uintptr(height), 0x42) // BLACKNESS
		start := time.Now()
		ok, _, _ := printWindow.Call(w.handle, dc, 0)
		gdiFlush.Call()
		draws = append(draws, time.Since(start))
		restored, _, _ := selectObject.Call(dc, old)
		if clearOK == 0 || ok == 0 || restored != bm {
			t.Fatal("invalid test draw")
		}
		info := bitmapInfo{Size: 40, Width: int32(width), Height: -int32(height), Planes: 1, Bits: 32}
		got, _, _ := read.Call(dc, bm, 0, uintptr(height), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&info)), 0)
		if int(got) != height {
			t.Fatal("incomplete scanlines")
		}
		times = append(times, time.Since(begin))
		for i, c := range data {
			data[i] = rgba(c)
		}
		key := sha256.Sum256(unsafe.Slice((*byte)(unsafe.Pointer(&data[0])), len(data)*4))
		hashes[key]++
		common = max(common, hashes[key])
		if key == sha256.Sum256(f.Pixels().Pix) {
			matched++
		}
	}
	slices.Sort(draws)
	slices.Sort(times)
	t.Logf("Compatible draw n=%d matching-preview=%d outliers=%d print-p50=%s total-p50=%s total-p95=%s", n, matched, n-common, draws[49], times[49], times[94])
}
