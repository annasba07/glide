//go:build darwin || windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"glide/internal/desktop"
	"glide/internal/uitest"
)

const webTrials = 30

var benchmarkWindow func(*testing.T) string

type formCheck func(string, int) error

var readback formCheck
var startNested func(context.Context) (string, formCheck, func(), error)

func nestedRun() bool {
	return testFieldWrite() && startNested != nil && os.Getenv("GLIDE_TEST_NESTED") == "1"
}

func testFieldWrite() bool {
	return readback != nil && os.Getenv("GLIDE_TEST_WRITE") == "1" && os.Getenv("GITHUB_ACTIONS") == "true"
}

var watchStrip func(context.Context, func() *application.WebviewWindow) http.Handler

// TestMain keeps the test app on the main OS thread, as required by Cocoa.
// No test assets or instrumentation are linked into a release binary.
func TestMain(m *testing.M) {
	if os.Getenv("GLIDE_TEST_WEBVIEW") == "1" && os.Getenv("GLIDE_WEBVIEW_CHILD") == "1" {
		if err := runTestWindow(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runTestWindow() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	test, err := os.ReadFile("../../internal/desktop/testdata/latency.js")
	if err != nil {
		return err
	}
	if os.Getenv("GLIDE_PROFILE_RENDER") == "1" {
		profile, err := os.ReadFile("../../internal/desktop/testdata/render.js")
		if err != nil {
			return err
		}
		test = append(append(profile, '\n'), test...)
	}
	source, err := assets.ReadFile("ui/app.js")
	if err != nil {
		return err
	}
	pending := uitest.NewPendingModel()
	defer pending.Close()
	var window *application.WebviewWindow
	var probe http.Handler
	if watchStrip != nil && os.Getenv("GLIDE_TEST_STRIP") == "1" {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		probe = watchStrip(ctx, func() *application.WebviewWindow { return window })
	}
	formID := os.Getenv("GLIDE_BENCH_WINDOW")
	if nestedRun() {
		ctx, cancel := context.WithTimeout(context.Background(), 230*time.Second)
		defer cancel()
		var closeForm func()
		formID, readback, closeForm, err = startNested(ctx)
		if err != nil {
			return err
		}
		defer closeForm()
	}
	if testFieldWrite() {
		if err := readback(formID, -1); err != nil {
			return err
		}
	}
	script := string(source) + `
import {Events as TestEvents} from "/wails/runtime.js";
(() => {
  const nativeReport = data => TestEvents.Emit("glide:measure", data);
  const openForm = async () => {
    const form = (await call("Windows")).find(w => w.id === formID);
    if (!form) throw Error("Missing temporary window");
    selectWindow(form);
  };
  const status = () => [document.visibilityState, document.getElementById("heading")?.textContent,
    document.getElementById("loading")?.textContent, document.getElementById("message")?.textContent];
  TestEvents.Emit("glide:progress", status());
  setInterval(() => TestEvents.Emit("glide:progress", status()), 10000);
` + fmt.Sprintf("const pendingURL = %q, formID = %q, observeNative = %t, writeForm = %t, nativeTrials = %d;\n", pending.URL, formID, probe != nil, testFieldWrite(), webTrials) + string(test) + "\n})();"
	base := application.BundledAssetFileServer(assets)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if testFieldWrite() && r.URL.Path == "/test-readback" {
			n, err := strconv.Atoi(r.URL.Query().Get("n"))
			if err != nil || n < -1 || n >= 3*webTrials || readback(formID, n) != nil {
				http.Error(w, "unexpected edit", http.StatusConflict)
				return
			}
			if !window.IsFocused() {
				fmt.Println("Form check: review window not foreground", n)
				http.Error(w, "review window not foreground", http.StatusConflict)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("ok"))
			return
		}
		if probe != nil && r.URL.Path == "/test-strip" {
			probe.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".js") {
			fmt.Println("Loading", r.URL.Path)
		}
		if r.URL.Path != "/app.js" {
			base.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte(script))
	})
	var app *application.App
	var send func(desktop.Update)
	// The fixture has synchronous, local text boxes. Check every value
	// before sending "applied" to the renderer, then check a second time
	// after the displayed result. This adds overhead to both timings.
	var edits int
	s := desktop.New(func(u desktop.Update) {
		if testFieldWrite() && !u.Practice && u.Source == "field" && u.Stage == "applied" {
			if err := readback(formID, edits); err != nil {
				fmt.Println("Form check: immediate readback failed", edits, err)
			}
			edits++
		}
		start := time.Now()
		send(u)
		if testFieldWrite() && !u.Practice && (u.Stage == "applied" || u.Stage == "approval" || u.Stage == "observed") {
			fmt.Printf("GLIDE_FIELD %s %d %d %d %d %d\n", u.Stage, u.LocalSteps,
				time.Since(start).Microseconds(), u.Stats.DispatchMS, u.Stats.CaptureMS, u.Stats.ElapsedMS-u.Stats.ApprovalMS)
		}
	}, nil)
	app = application.New(application.Options{
		Name: "GlidePracticeTest", LogLevel: slog.LevelError,
		Services: []application.Service{application.NewService(s)},
		Assets:   application.AssetOptions{Handler: handler}, OnShutdown: s.Stop,
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		// A hosted Windows service desktop has no physical monitor.
		// WebView2 otherwise reports it occluded and never schedules a
		// frame. This configuration applies to this process only.
		Windows: application.WindowsOptions{
			DisabledFeatures:      []string{"CalculateNativeWinOcclusion"},
			AdditionalBrowserArgs: []string{"--disable-backgrounding-occluded-windows"},
		},
	})
	app.Event.On("glide:progress", func(e *application.CustomEvent) {
		fmt.Println("WebView status", e.Data)
	})
	app.Event.On("glide:measure", func(e *application.CustomEvent) {
		b, _ := json.Marshal(e.Data)
		fmt.Printf("GLIDE_TIMINGS %s\n", b)
		go app.Quit()
	})
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "practice", Title: "Glide practice test", Width: 1032, Height: 672, URL: "/",
		Frameless: runtime.GOOS == "windows",
		Mac:       application.MacWindow{TitleBar: application.MacTitleBarHiddenInset, InvisibleTitleBarHeight: 43},
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionCamera: application.PermissionDeny, application.PermissionMicrophone: application.PermissionDeny,
			application.PermissionGeolocation: application.PermissionDeny, application.PermissionNotifications: application.PermissionDeny,
		},
	})
	send = publisher(app, window)
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		window.Show()
		window.Focus()
	})
	if err := app.Run(); err != nil {
		return err
	}
	return pending.Verify(20)
}

func TestPracticeWebView(t *testing.T) {
	if os.Getenv("GLIDE_TEST_WEBVIEW") != "1" {
		t.Skip("requires a disposable graphical desktop")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 240*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	proc.Env = append(os.Environ(), "GLIDE_WEBVIEW_CHILD=1", "WEBVIEW2_USER_DATA_FOLDER="+t.TempDir())
	var formID string
	if benchmarkWindow != nil && !nestedRun() {
		formID = benchmarkWindow(t)
	}
	proc.Env = append(proc.Env, "GLIDE_BENCH_WINDOW="+formID)
	output, runErr := proc.CombinedOutput()
	var err error
	phases := make(map[string][]int64)
	var r uitest.Report
	var strip []uitest.Strip
	var lastApproval, approvalWork int64
	lastApplied := int64(-1)
	for line := range strings.Lines(string(output)) {
		if _, data, ok := strings.Cut(line, "GLIDE_STRIP "); ok {
			if err = json.NewDecoder(bytes.NewBufferString(data)).Decode(&strip); err != nil {
				t.Fatal(err)
			}
		}
		if _, data, ok := strings.Cut(line, "GLIDE_FIELD "); ok {
			var stage string
			var n int
			var publish, dispatch, capture, work int64
			if _, err := fmt.Sscan(data, &stage, &n, &publish, &dispatch, &capture, &work); err != nil {
				t.Fatal(err)
			}
			if stage == "applied" {
				phases["pre-edit capture"] = append(phases["pre-edit capture"], (capture-lastApproval)*1000)
				lastApplied = capture
			}
			if stage == "observed" || stage == "approval" && lastApplied >= 0 {
				phases["decision work"] = append(phases["decision work"], (work-approvalWork)*1000)
				phases["post-edit capture"] = append(phases["post-edit capture"], (capture-lastApplied)*1000)
				lastApplied = -1
			}
			if stage == "approval" {
				lastApproval = capture
				approvalWork = work
			}
			if stage == "observed" {
				for label, v := range map[string]int64{"dispatch": dispatch, "capture": capture, "work": work} {
					k := fmt.Sprintf("%d/%s", n, label)
					phases[k] = append(phases[k], v*1000)
				}
			} else {
				phases[stage] = append(phases[stage], publish)
			}
		}
		if strings.Contains(line, "Form check:") {
			t.Error(line)
		} else if strings.Contains(line, "Strip error:") || strings.Contains(line, "First practice strip") {
			t.Log(line)
		}
		if _, data, ok := strings.Cut(line, "GLIDE_TIMINGS "); ok {
			if err = json.NewDecoder(bytes.NewBufferString(data)).Decode(&r); err != nil {
				t.Fatal(err)
			}
		}
	}
	if testFieldWrite() && len(phases["applied"]) != 3*webTrials {
		t.Errorf("expected %d verified dispatches, got %d", 3*webTrials, len(phases["applied"]))
	}
	for label, values := range phases {
		slices.Sort(values)
		n := len(values)
		t.Logf("Form phase %s n=%d p50=%.1f p95=%.1f max=%.1f ms", label, n, float64(values[(n-1)/2])/1000, float64(values[(n*95-1)/100])/1000, float64(values[n-1])/1000)
	}
	if r.Error == "" && len(r.Samples) == 0 {
		t.Fatalf("no measurements received: %v %s", runErr, output)
	}
	if runErr != nil {
		t.Errorf("test webview failed: %v", runErr)
	}
	if watchStrip != nil && os.Getenv("GLIDE_TEST_STRIP") == "1" {
		r.CheckDisplay(t, strip, webTrials)
	}
	r.Check(t, "WebView", webTrials, formID != "" || nestedRun(), testFieldWrite())
}
