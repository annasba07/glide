//go:build windows

package native

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"

	"glide/internal/agent"
	"glide/internal/uitest"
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
	fixture, err := uitest.StartItinerary(ctx, "testdata/itinerary.ps1")
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close()
	h, owned := fixture.Handle, fixture.Owns
	region, city, hotel := fixture.Fields[0], fixture.Fields[1], fixture.Fields[2]
	w, err := Open(ctx, fixture.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if n := len(w.classicEdits()); n != 6 {
		t.Fatalf("expected six nested standard controls, got %d", n)
	}
	read := func(handle uintptr) string {
		t.Helper()
		text, err := fixture.Read(handle)
		if err != nil {
			t.Fatal(err)
		}
		return text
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
	t.Run("Costs", func(t *testing.T) {
		profileNested(t, w, fixture.Fields[:3])
		profileDiscovery(t, w)
	})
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
	if durations[18] >= 100*time.Millisecond {
		t.Error("Nested form missed the 100 ms p95 budget")
	}
	t.Logf("Nested Windows Forms pairs n=%d slowest decision per pair p50=%s p95=%s max=%s (engine only)", len(durations), durations[9], durations[18], durations[19])
}

// Measure the COM work in a single scan without reading any protected,
// disabled or unrequested value. All handles belong to this fixture.
func profileNested(t *testing.T, w *Window, requested []uintptr) {
	var objects, names, values, release time.Duration
	err := w.withUIA(t.Context(), func(_ *wincom.Object) error {
		iid, err := windows.GUIDFromString("{618736E0-3C3D-11CF-810C-00AA00389B71}")
		if err != nil {
			return err
		}
		for range 20 {
			for _, handle := range w.classicEdits() {
				start := time.Now()
				var obj *wincom.Object
				hr, _, _ := objectForWindow.Call(handle, 0xfffffffc, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&obj)))
				if int32(hr) < 0 || obj == nil {
					return agent.ErrField
				}
				objects += time.Since(start)
				ref := classicField{obj, handle}
				start = time.Now()
				_, err = ref.text(10)
				names += time.Since(start)
				if err == nil && slices.Contains(requested, handle) {
					start = time.Now()
					_, err = ref.read()
					values += time.Since(start)
				}
				start = time.Now()
				ref.release()
				release += time.Since(start)
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Nested mean per scan objects=%s names=%s values=%s release=%s", objects/20, names/20, values/20, release/20)
}

// Measure whether issuing name lookups concurrently helps the nested
// process. These workers are read-only, with all COM pointers local.
func profileDiscovery(t *testing.T, w *Window) {
	edits := w.classicEdits()
	iid, err := windows.GUIDFromString("{618736E0-3C3D-11CF-810C-00AA00389B71}")
	if err != nil {
		t.Fatal(err)
	}
	worker := func(stride, offset int) error {
		defer physicalPixels()()
		end, err := wincom.Begin()
		if err != nil {
			return err
		}
		defer end()
		for i := offset; i < len(edits); i += stride {
			h := edits[i]
			var obj *wincom.Object
			hr, _, _ := objectForWindow.Call(h, 0xfffffffc, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&obj)))
			if int32(hr) < 0 || obj == nil {
				return agent.ErrField
			}
			ref := classicField{obj, h}
			name, err := ref.text(10)
			ref.release()
			if err != nil || name == "" {
				return agent.ErrField
			}
		}
		return nil
	}
	for _, n := range []int{1, 2, 3, 6} {
		var times []time.Duration
		for range 24 {
			begin := time.Now()
			var wg sync.WaitGroup
			errs := make([]error, n)
			for i := range n {
				wg.Go(func() { errs[i] = worker(n, i) })
			}
			wg.Wait()
			for _, err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			times = append(times, time.Since(begin))
		}
		slices.Sort(times)
		t.Logf("Nested metadata workers=%d n=24 p50=%s p95=%s max=%s", n, times[11], times[22], times[23])
	}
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
