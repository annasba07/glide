//go:build darwin

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func focusReview(window *application.WebviewWindow) {
	if !window.IsFocused() {
		window.Focus()
	}
}
