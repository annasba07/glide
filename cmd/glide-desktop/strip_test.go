//go:build windows || darwin

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"glide/internal/uitest"
)

func stripHandler(parent context.Context, window func() *application.WebviewWindow) http.Handler {
	return uitest.Observe(parent, func(ctx context.Context, x, y, step, height int, seen chan<- uitest.Strip) ([]uitest.Strip, error) {
		id := application.InvokeSyncWithResult(func() uintptr {
			return testWindowID(window())
		})
		return sampleStrip(ctx, id, x, y, step, height, seen)
	}, func(data []uitest.Strip, err error) {
		if err != nil {
			fmt.Println("Strip error:", err)
		}
		b, _ := json.Marshal(data)
		fmt.Printf("GLIDE_STRIP %s\n", b)
	})
}
