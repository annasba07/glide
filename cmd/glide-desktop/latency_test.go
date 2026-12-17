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
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"glide/internal/desktop"
)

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
	source, err := assets.ReadFile("ui/app.js")
	if err != nil {
		return err
	}
	script := string(source) + `
import {Events as TestEvents} from "/wails/runtime.js";
(() => {
  const nativeReport = data => TestEvents.Emit("glide:measure", data);
` + string(test) + "\n})();"
	base := application.BundledAssetFileServer(assets)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	})
	app.Event.On("glide:measure", func(e *application.CustomEvent) {
		b, _ := json.Marshal(e.Data)
		fmt.Printf("GLIDE_TIMINGS %s\n", b)
		go app.Quit()
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "practice", Title: "Glide practice test", Width: 1032, Height: 672, URL: "/?trials=30",
		Frameless: runtime.GOOS == "windows",
		Mac:       application.MacWindow{TitleBar: application.MacTitleBarHiddenInset, InvisibleTitleBarHeight: 43},
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionCamera: application.PermissionDeny, application.PermissionMicrophone: application.PermissionDeny,
			application.PermissionGeolocation: application.PermissionDeny, application.PermissionNotifications: application.PermissionDeny,
		},
	})
	return app.Run()
}

func TestPracticeWebView(t *testing.T) {
	if os.Getenv("GLIDE_TEST_WEBVIEW") != "1" {
		t.Skip("requires a disposable graphical desktop")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	proc.Env = append(os.Environ(), "GLIDE_WEBVIEW_CHILD=1", "WEBVIEW2_USER_DATA_FOLDER="+t.TempDir())
	output, err := proc.CombinedOutput()
	if err != nil {
		t.Fatalf("test webview failed: %v %s", err, output)
	}
	var r struct {
		Error   string
		Samples []struct {
			Case                    string
			Feedback, Result, Paint float64
		}
	}
	for line := range strings.Lines(string(output)) {
		if _, data, ok := strings.Cut(line, "GLIDE_TIMINGS "); ok {
			if err = json.NewDecoder(bytes.NewBufferString(data)).Decode(&r); err != nil {
				t.Fatal(err)
			}
		}
	}
	if r.Error != "" || len(r.Samples) != 60 {
		t.Fatalf("webview response: %s; %s", r.Error, output)
	}
	for _, name := range []string{"one", "three"} {
		var feedback, result, paint []float64
		for _, s := range r.Samples {
			if s.Case == name {
				feedback = append(feedback, s.Feedback)
				result = append(result, s.Result)
				paint = append(paint, s.Paint)
			}
		}
		for _, m := range []struct {
			name string
			v    []float64
		}{{"feedback", feedback}, {"result", result}, {"paint", paint}} {
			v := m.v
			if len(v) != 30 {
				t.Fatal("missing trials")
			}
			slices.Sort(v)
			at, _ := slices.BinarySearch(v, 100.0)
			t.Logf("WebView %s %s n=%d median=%.1f p95=%.1f max=%.1f ms misses=%d", name, m.name, len(v), v[14], v[28], v[29], len(v)-at)
		}
	}
}
