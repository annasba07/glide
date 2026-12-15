package model

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"glide/internal/agent"
)

func TestReadCommand(t *testing.T) {
	for name, tt := range map[string]struct{ kind, data, want string }{
		"openai split SSE": {"openai", `: keepalive

data: {"choices":[{"delta":{"role":"assistant"}}]}
data: {"choices":[{"delta":{"content":"click 51"}}]}
data: {"choices":[{"delta":{"content":"2 281\n"}}]}
data: {"choices":[{"delta":{"content":"click 900 800"}}]}
data: [DONE]
`, "click 512 281"},
		"done delimiter": {"compatible", `data: {"choices":[{"delta":{"content":"key tab"}}]}
data: [DONE]`, "key tab"},
		"compatible JSON": {"compatible", `{"choices":[{"message":{"content":"key tab"},"finish_reason":"stop"}]}`, "key tab"},
		"ollama thought": {"ollama", `{"message":{"thinking":"key delete"},"done":false}
{"message":{"content":"click 0 "},"done":false}
{"message":{"content":"0"},"done":true,"done_reason":"stop"}`, "click 0 0"},
		"anthropic stream": {"anthropic", `event: message_start
data: {"type":"message_start","message":{"content":[]}}
event: content_block_delta
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"done \"OK\""}}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}
data: {"type":"message_stop"}`, `done "OK"`},
		"truncated":       {"compatible", `data: {"choices":[{"delta":{"content":"click 1 2"}}]}`, ""},
		"over limit":      {"ollama", `{"message":{"content":"click 3 4"},"done":true,"done_reason":"length"}`, ""},
		"refused":         {"openai", `data: {"choices":[{"delta":{"content":"click 2 4"},"finish_reason":"content_filter"}]}`, ""},
		"malformed":       {"openai", `data: {unexpected}`, ""},
		"server error":    {"ollama", `{"error":"private contents","done":true}`, ""},
		"bad coordinates": {"ollama", `{"message":{"content":"click 2 2001"},"done":true}`, ""},
		"oversized":       {"openai", strings.Repeat("a", 140000), ""},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := readCommand(strings.NewReader(tt.data), tt.kind)
			if tt.want == "" {
				if err == nil || strings.Contains(err.Error(), "private contents") {
					t.Fatal("invalid response accepted or leaked")
				}
				return
			}
			if err != nil || a.String() != tt.want {
				t.Fatalf("%s %v, want %s", a, err, tt.want)
			}
		})
	}
}

func TestStreamDoesNotWaitForEOF(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	result := make(chan agent.Action, 1)
	go func() { a, _ := readCommand(r, "openai"); result <- a }()
	_, err := w.Write([]byte(`data: {"choices":[{"delta":{"content":"click 3 7\n"}}]}` + "\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case a := <-result:
		if a.Op != "click" {
			t.Fatal(a)
		}
	case <-time.After(time.Second):
		t.Fatal("first complete line blocked")
	}
}

func FuzzCommandStream(f *testing.F) {
	f.Add([]byte(`data: {"choices":[{"delta":{"content":"key tab\n"}}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, kind := range []string{"openai", "anthropic", "ollama"} {
			a, e := readCommand(bytes.NewReader(data), kind)
			if e == nil && a.Validate() != nil {
				t.Fatal("accepted invalid stream")
			}
		}
	})
}
