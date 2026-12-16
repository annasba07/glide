package model

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"glide/internal/agent"
)

// Cover the entire request path, including the final URL and authentication
// headers, with synthetic input. Tests in this package run serially.
type offlineTransport func(*http.Request) (*http.Response, error)

func (f offlineTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	return f(r)
}

func intercept(t *testing.T, check func(*http.Request) string) {
	t.Helper()
	original := client.Transport
	t.Cleanup(func() { client.Transport = original })
	client.Transport = offlineTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Scheme != "https" {
			t.Error("expected HTTPS POST")
		}
		body := check(r)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})
}

func TestHostedVision(t *testing.T) {
	for _, tc := range []struct{ kind, url, env string }{
		{"openai", "https://api.openai.com/v1/chat/completions", "OPENAI_API_KEY"},
		{"anthropic", "https://api.anthropic.com/v1/messages", "ANTHROPIC_API_KEY"},
		{"gemini", "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", "GEMINI_API_KEY"},
		{"openrouter", "https://openrouter.ai/api/v1/chat/completions", "OPENROUTER_API_KEY"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Setenv(tc.env, "")
			c := Config{Kind: tc.kind, Model: "vision-test", Base: "https://unused.invalid"}
			if _, err := New(c); err == nil {
				t.Fatal("hosted request allowed without a key")
			}
			t.Setenv(tc.env, "test-token")
			p, err := New(c)
			if err != nil {
				t.Fatal(err)
			}
			req := tiny(t)
			req.History = []agent.Action{{Op: "type", Text: "oldest-sensitive-item"}}
			for range 6 {
				req.History = append(req.History, agent.Action{Op: "key", Text: "tab"})
			}
			req.Unchanged = true
			jpeg, err := req.Frame.Base64JPEG()
			if err != nil {
				t.Fatal(err)
			}
			intercept(t, func(r *http.Request) string {
				if r.URL.String() != tc.url || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("incorrect vision endpoint or content type")
				}
				data, err := io.ReadAll(r.Body)
				if err != nil || bytes.Contains(data, []byte("test-token")) || bytes.Contains(data, []byte("oldest-sensitive-item")) {
					t.Fatal("unexpected request body")
				}
				var body struct {
					Model, System string
					Stream        bool
					Max           int `json:"max_tokens"`
					MaxCompletion int `json:"max_completion_tokens"`
					Messages      []struct {
						Role    string
						Content json.RawMessage
					}
				}
				if json.Unmarshal(data, &body) != nil || !body.Stream || body.Model != c.Model || len(body.Messages) == 0 {
					t.Fatal("invalid streaming request")
				}
				last := body.Messages[len(body.Messages)-1]
				var parts []struct {
					Type, Text string
					Image      struct{ URL string } `json:"image_url"`
					Source     struct {
						Type, Data string
						Mime       string `json:"media_type"`
					}
				}
				if last.Role != "user" || json.Unmarshal(last.Content, &parts) != nil || len(parts) != 2 {
					t.Fatal("expected one text and one image")
				}
				auth, key := r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
				var prompt, answer string
				if tc.kind == "anthropic" {
					if auth != "" || key != "test-token" || r.Header.Get("Anthropic-Version") != "2023-06-01" || len(body.Messages) != 1 || body.System != instructions || body.Max != 256 {
						t.Fatal("incorrect Anthropic envelope")
					}
					image := parts[0].Source
					if parts[0].Type != "image" || parts[1].Type != "text" || image.Type != "base64" || image.Mime != "image/jpeg" || image.Data != jpeg {
						t.Fatal("incorrect Anthropic image")
					}
					prompt = parts[1].Text
					answer = `event: content_block_delta
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"{\"op\":\"click\",\"x\":33,\"y\":"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"44}"}}

data: {"type":"message_stop"}
`
				} else {
					var system string
					if auth != "Bearer test-token" || key != "" || len(body.Messages) != 2 || body.Messages[0].Role != "system" || json.Unmarshal(body.Messages[0].Content, &system) != nil || system != instructions {
						t.Fatal("incorrect chat envelope")
					}
					if parts[0].Type != "text" || parts[1].Type != "image_url" || parts[1].Image.URL != "data:image/jpeg;base64,"+jpeg {
						t.Fatal("incorrect chat image")
					}
					if tc.kind == "openai" && (body.MaxCompletion != 1024 || body.Max != 0) || tc.kind != "openai" && (body.Max != 256 || body.MaxCompletion != 0) {
						t.Fatal("incorrect completion limit")
					}
					prompt = parts[0].Text
					answer = `data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":33,\"y\":"}}]}

data: {"choices":[{"delta":{"content":"44}"},"finish_reason":"stop"}]}

data: [DONE]
`
				}
				if strings.Count(prompt, "key tab") != 6 || !strings.Contains(prompt, req.Task) ||
					!strings.Contains(prompt, "No visible change") || !strings.Contains(prompt, "AFTER these steps") {
					t.Fatal("task or bounded history missing")
				}
				return answer
			})
			a, err := p.Next(t.Context(), req)
			if err != nil || a != (agent.Action{Op: "click", X: 33, Y: 44}) {
				t.Fatal(a, err)
			}
		})
	}
}

func TestHostedTranscription(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "unused-env-key")
	wav := audioFixture()
	intercept(t, func(r *http.Request) string {
		if r.URL.String() != "https://api.openai.com/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer session-key" {
			t.Fatal("incorrect speech destination or session key")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		defer r.MultipartForm.RemoveAll()
		if r.FormValue("model") != "gpt-4o-mini-transcribe" || r.FormValue("response_format") != "json" {
			t.Fatal("wrong speech model or response format")
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil || h.Filename != "request.wav" || !bytes.Equal(data, wav) {
			t.Fatal("wrong audio file")
		}
		return `{"text":"  Scroll\n up " }`
	})
	v := Voice{Kind: "openai", Key: "session-key", Base: "https://unused.invalid"}
	got, err := Transcribe(t.Context(), v, wav)
	if err != nil || got != "Scroll up" {
		t.Fatal(got, err)
	}
}
