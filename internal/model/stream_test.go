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
data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\n\"x\":51"}}]}
data: {"choices":[{"delta":{"content":"2,\"y\":281}\n"}}]}
data: [DONE]
`, "click 512 281"},
		"done delimiter": {"compatible", `data: {"choices":[{"delta":{"content":"{\"op\":\"key\",\"text\":\"tab\"}"}}]}
data: [DONE]`, "key tab"},
		"compatible JSON": {"compatible", `{"choices":[{"message":{"content":"{\"op\":\"key\",\"text\":\"tab\"}"},"finish_reason":"stop"}]}`, "key tab"},
		"ollama thought": {"ollama", `{"message":{"thinking":"key delete"},"done":false}
{"message":{"content":"{\"op\":\"click\",\"x\":0,\"y\":"},"done":false}
{"message":{"content":"0}"},"done":true,"done_reason":"stop"}`, "click 0 0"},
		"anthropic stream": {"anthropic", `event: message_start
data: {"type":"message_start","message":{"content":[]}}
event: content_block_delta
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"{\"op\":\"done\",\"text\":\"OK\"}"}}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}
data: {"type":"message_stop"}`, `done "OK"`},
		"goal":      {"ollama", `{"message":{"content":"{\"op\":\"set\",\"on\":[\"Camera\"],\"off\":[\"Passport\"],\"then\":\"stop\"}"},"done":true}`, `set ["+Camera","-Passport"]`},
		"truncated": {"compatible", `data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":1,\"y\":2}\n"}}]}`, ""},
		"multiple": {"openai", `data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":2,\"y\":4}\n"}}]}
data: {"choices":[{"delta":{"content":"{\"op\":\"key\",\"text\":\"enter\"}"},"finish_reason":"stop"}]}`, ""},
		"two choices":     {"openai", `data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":2,\"y\":4}"},"finish_reason":"stop"},{}]}`, ""},
		"over limit":      {"ollama", `{"message":{"content":"{\"op\":\"click\",\"x\":3,\"y\":4}"},"done":true,"done_reason":"length"}`, ""},
		"refused":         {"openai", `data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":2,\"y\":4}"},"finish_reason":"content_filter"}]}`, ""},
		"malformed":       {"openai", `data: {unexpected}`, ""},
		"server error":    {"ollama", `{"error":"private contents","done":true}`, ""},
		"bad coordinates": {"ollama", `{"message":{"content":"{\"op\":\"click\",\"x\":2,\"y\":2001}"},"done":true}`, ""},
		"plain command":   {"ollama", `{"message":{"content":"click 2 3\n"},"done":true}`, ""},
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
	_, err := w.Write([]byte(`data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":3,\"y\":7}\n"},"finish_reason":"stop"}]}` + "\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case a := <-result:
		if a.Op != "click" {
			t.Fatal(a)
		}
	case <-time.After(time.Second):
		t.Fatal("explicit stop blocked")
	}
}

func FuzzCommandStream(f *testing.F) {
	f.Add([]byte(`data: {"choices":[{"delta":{"content":"{\"op\":\"key\",\"text\":\"tab\"}"},"finish_reason":"stop"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, kind := range []string{"openai", "anthropic", "ollama"} {
			a, e := readCommand(bytes.NewReader(data), kind)
			if e == nil && a.Validate() != nil {
				t.Fatal("accepted invalid stream")
			}
		}
	})
}
