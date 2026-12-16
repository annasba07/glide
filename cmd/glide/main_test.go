package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "test-only-key")
	for _, tt := range []struct {
		args []string
		ok   bool
		want string
	}{
		{nil, true, "Glide"}, {[]string{"unknown"}, false, "unknown command"},
		{[]string{"demo", "--task", "Pack camera"}, true, "3 of 5"},
		{[]string{"demo", "--task", "Click Camera then click Headphones", "--provider", "openai", "--model", "dummy"}, true, "2 actions · 0 planner calls"},
		{[]string{"demo", "--task", "What is left?"}, true, "Camera"},
		{[]string{"demo", "--mode", "ask", "--task", "Click Camera"}, true, "0 actions"},
		{[]string{"demo", "--mode", "ask", "--task", "What is left?"}, true, "Headphones, Camera, Sunglasses"},
		{[]string{"demo", "--mode", "guide", "--task", "Pack everything"}, true, "0 actions"},
		{[]string{"demo", "--task", `check "Camera" then uncheck "Passport"`}, true, "2 verified switches"},
		{[]string{"run", "--mode", "ask", "--window", "id", "--task", "scroll down"}, false, "vision model"},
		{[]string{"doctor"}, true, "key present: true"},
		{[]string{"run", "--task", "Scroll down"}, false, "--window"},
		{[]string{"run", "--task", "describe", "--model", "local", "--window", "id"}, false, "--share"},
		{[]string{"run", "--task", "Scroll down", "--window", "id", "--mode", "review"}, false, "--control"},
		{[]string{"run", "--task", "Scroll down", "--window", "id", "--control"}, false, "--mode guide"},
		{[]string{"demo", "--window", "id"}, false, "practice list"},
		{[]string{"demo", "--control"}, false, "practice list"},
		{[]string{"demo", "--model", "x", "--provider", "openai"}, false, "--share"},
	} {
		var out bytes.Buffer
		err := execute(t.Context(), tt.args, strings.NewReader(""), &out)
		got := out.String()
		if err != nil {
			got += err.Error()
		}
		if (err == nil) != tt.ok || !strings.Contains(got, tt.want) || strings.Contains(got, "test-only-key") {
			t.Errorf("args %v: got %q", tt.args, got)
		}
	}
}
