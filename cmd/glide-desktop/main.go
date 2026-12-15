//go:build windows || darwin

package main

import (
	"embed"
	"log"
	"log/slog"
	"runtime"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"glide/internal/desktop"
)

//go:embed ui
var assets embed.FS

func main() {
	var app *application.App
	var window *application.WebviewWindow
	var hotkey atomic.Bool
	service := desktop.New(func(u desktop.Update) {
		if !u.Practice && (u.Stage == "applied" || u.Stage == "approval") {
			// Restore the review panel before the next observation.
			window.Focus()
		}
		app.Event.Emit("glide:update", u)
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
