//go:build windows || darwin

package main

import (
	"crypto/rand"
	"embed"
	"log"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"glide/internal/desktop"
)

//go:embed ui
var assets embed.FS

// An activation can block the WebView's message loop for a full refresh.
// On Windows, let the field result reach the renderer before switching
// back. The one-shot token can restore our own window only. A hidden
// renderer may stop receiving events, so keep a bounded fallback.
type reviewFocus struct {
	mu      sync.Mutex
	pending string
	closed  bool
}

func (f *reviewFocus) replace(token string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.pending = token
	return true
}

func (f *reviewFocus) close() {
	f.mu.Lock()
	f.closed, f.pending = true, ""
	f.mu.Unlock()
}

func (f *reviewFocus) consume(token string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if token == "" || f.pending != token {
		return false
	}
	f.pending = ""
	return true
}

// The packaged app and the end-to-end test use exactly the same handoff.
func publisher(app *application.App, window *application.WebviewWindow) func(desktop.Update) {
	var focus reviewFocus
	restore := func(token string) {
		if focus.consume(token) {
			focusReview(window)
		}
	}
	if runtime.GOOS == "windows" {
		app.Event.On("glide:received", func(e *application.CustomEvent) {
			if token, ok := e.Data.(string); ok {
				restore(token)
			}
		})
		window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) { focus.close() })
	}
	return func(u desktop.Update) {
		if !focus.replace("") {
			return
		}
		if !u.Practice {
			field := runtime.GOOS == "windows" && u.Source == "field"
			switch {
			case field && u.Stats.Applied > 0 && (u.Stage == "observed" || u.Stage == "approval" || u.Stage == "interrupted"):
				token := rand.Text()
				u.FocusToken = token
				if !focus.replace(token) {
					return
				}
				time.AfterFunc(40*time.Millisecond, func() { restore(token) })
			case u.Stage == "approval" || !field && u.Stage == "applied":
				focusReview(window)
			}
		}
		app.Event.Emit("glide:update", u)
	}
}

func main() {
	var app *application.App
	var window *application.WebviewWindow
	var send func(desktop.Update)
	var hotkey atomic.Bool
	service := desktop.New(func(u desktop.Update) {
		send(u)
	}, hotkey.Load)
	app = application.New(application.Options{
		Name: "Glide", Description: "A window-scoped voice and screen agent",
		LogLevel:   slog.LevelError,
		Services:   []application.Service{application.NewService(service)},
		Assets:     application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown: service.Stop,
	})
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Glide", Name: "glide", URL: "/",
		Width: 1032, Height: 672, MinWidth: 450, MinHeight: 565,
		Frameless:                  runtime.GOOS == "windows",
		BackgroundColour:           application.NewRGB(248, 249, 252),
		DefaultContextMenuDisabled: true,
		Mac:                        application.MacWindow{TitleBar: application.MacTitleBarHiddenInset, InvisibleTitleBarHeight: 43},
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionCamera:        application.PermissionDeny,
			application.PermissionGeolocation:   application.PermissionDeny,
			application.PermissionNotifications: application.PermissionDeny,
			application.PermissionMicrophone:    application.PermissionDefault,
		},
	})
	send = publisher(app, window)
	window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) { service.Stop() })
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		err := app.GlobalShortcut.Register("CmdOrCtrl+Shift+Space", func() {
			window.Show()
			window.Focus()
			app.Event.Emit("glide:summon")
		})
		hotkey.Store(err == nil)
		app.Event.Emit("glide:shortcut", err == nil)
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
