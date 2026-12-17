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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"glide/internal/desktop"
	"glide/internal/uitest"
)

var benchmarkWindow func(*testing.T) string
var readback func(string, int) error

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
` + fmt.Sprintf("const pendingURL = %q, formID = %q, observeNative = %t, writeForm = %t;\n", pending.URL, formID, probe != nil, testFieldWrite()) + string(test) + "\n})();"
	base := application.BundledAssetFileServer(assets)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if testFieldWrite() && r.URL.Path == "/test-readback" {
			n, err := strconv.Atoi(r.URL.Query().Get("n"))
			if err != nil || n < -1 || n >= 30 || readback(formID, n) != nil {
				http.Error(w, "unexpected edit", http.StatusConflict)
				return
			}
			// Bring the WebView back for the next decision. This takes
			// place outside the measured interval, after independent checks.
			window.Focus()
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
	s := desktop.New(func(u desktop.Update) { app.Event.Emit("glide:update", u) }, nil)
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
	if benchmarkWindow != nil {
		formID = benchmarkWindow(t)
	}
	proc.Env = append(proc.Env, "GLIDE_BENCH_WINDOW="+formID)
	output, runErr := proc.CombinedOutput()
	var err error
	var r uitest.Report
	var strip []uitest.Strip
	for line := range strings.Lines(string(output)) {
		if _, data, ok := strings.Cut(line, "GLIDE_STRIP "); ok {
			if err = json.NewDecoder(bytes.NewBufferString(data)).Decode(&strip); err != nil {
				t.Fatal(err)
			}
		}
		if strings.Contains(line, "Strip error:") || strings.Contains(line, "First practice strip") {
			t.Log(line)
		}
		if _, data, ok := strings.Cut(line, "GLIDE_TIMINGS "); ok {
			if err = json.NewDecoder(bytes.NewBufferString(data)).Decode(&r); err != nil {
				t.Fatal(err)
			}
		}
	}
	if r.Error == "" && len(r.Samples) == 0 {
		t.Fatalf("no measurements received: %v %s", runErr, output)
	}
	if runErr != nil {
		t.Errorf("test webview failed: %v", runErr)
	}
	if watchStrip != nil && os.Getenv("GLIDE_TEST_STRIP") == "1" {
		r.CheckDisplay(t, strip, 30)
	}
	r.Check(t, "WebView", 30, formID != "", testFieldWrite())
}
