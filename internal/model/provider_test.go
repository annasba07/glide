package model

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"glide/internal/agent"
)

func TestEndpointRestrictions(t *testing.T) {
	for _, base := range []string{"http://example.com", "http://localhost:11434", "http://127.0.0.1.example.com:90",
		"http://127.0.0.1:90?next=bad", "http://user:password@127.0.0.1", "https://api.example/v1#s",
		"http://[::ffff:7f00:1]", "file:///secret", "//127.0.0.1", "http://127.0.0.1:80/../admin",
		"http://127.0.0.1/#", "https://not-local.example/v1"} {
		if _, err := endpoint(base, true); err == nil {
			t.Errorf("accepted %q", base)
		}
	}
	for _, v := range []string{"http://[::1]:80/v1", "http://127.0.0.1:18000", "https://127.0.0.1"} {
		if _, err := endpoint(v, true); err != nil {
			t.Error(err)
		}
	}
	if _, err := endpoint("http://remote.example/", false); err == nil {
		t.Fatal("accepted cleartext network")
	}
	if _, err := New(Config{Kind: "ollama", Model: "name:cloud"}); err == nil {
		t.Fatal("cloud model")
	}
	t.Setenv("OPENAI_API_KEY", "private-openai")
	t.Setenv("GLIDE_BASE_URL", "https://first.example/v1")
	t.Setenv("GLIDE_API_KEY", "private-compatible")
	p, err := New(Config{Kind: "openai", Model: "m", Base: "https://attacker.example"})
	if err != nil || p.Destination() != "https://api.openai.com/v1" || p.config.Key != "private-openai" {
		t.Fatal("invalid preset")
	}
	p, err = New(Config{Kind: "compatible", Model: "m", Base: "https://second.example/v1"})
	if err != nil || p.config.Key != "" {
		t.Fatal("cross-provider key reuse")
	}
}

func tiny(t *testing.T) agent.Request {
	t.Helper()
	r := image.Rect(0, 0, 20, 12)
	f, e := agent.NewFrame(image.NewRGBA(r), r)
	if e != nil {
		t.Fatal(e)
	}
	return agent.Request{Task: "Check the box", Frame: f}
}

func TestLocalHTTPAdapters(t *testing.T) {
	for _, kind := range []string{"compatible", "ollama"} {
		t.Run(kind, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model    string
					Messages []struct {
						Content json.RawMessage
						Images  []string
					}
					Stream bool
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "test" || len(req.Messages) != 2 || !req.Stream || r.Method != "POST" {
					t.Error("invalid payload")
					w.WriteHeader(400)
					return
				}
				msg := req.Messages[1]
				if !bytes.Contains(msg.Content, []byte("Check the box")) {
					t.Error("task missing")
				}
				if kind == "compatible" {
					if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer manual-key" || !bytes.Contains(msg.Content, []byte("data:image/jpeg;base64,/9j/")) {
						t.Error("wrong destination or image")
					}
					fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"{\"op\":\"click\",\"x\":500,\"y\":400}"},"finish_reason":"stop"}]}`)
				} else {
					if r.URL.Path != "/api/chat" || r.Header.Get("Authorization") != "" || len(msg.Images) != 1 || !strings.HasPrefix(msg.Images[0], "/9j/") {
						t.Error("invalid local request")
					}
					fmt.Fprintln(w, `{"message":{"content":"{\"op\":\"click\",\"x\":500,\"y\":400}"},"done":true}`)
				}
			}))
			defer server.Close()
			base := server.URL
			if kind == "compatible" {
				base += "/v1"
			}
			p, e := New(Config{Kind: kind, Base: base, Key: "manual-key", Model: "test"})
			if e != nil {
				t.Fatal(e)
			}
			a, e := p.Next(t.Context(), tiny(t))
			if e != nil || a.String() != "click 500 400" {
				t.Fatal(a, e)
			}
		})
	}
}

func TestRedirectAndResponsePrivacy(t *testing.T) {
	var called atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Store(true) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", other.URL)
		w.WriteHeader(307)
		fmt.Fprint(w, "private-key, private server data")
	}))
	defer srv.Close()
	p, _ := New(Config{Kind: "compatible", Model: "test", Key: "private-key", Base: srv.URL})
	_, err := p.Next(t.Context(), tiny(t))
	if err == nil || called.Load() || strings.Contains(err.Error(), "private") {
		t.Fatal("redirect or data leak")
	}
	_, err = Transcribe(t.Context(), Voice{Kind: "local", Base: srv.URL}, audioFixture())
	if err == nil || called.Load() {
		t.Fatal("speech redirect followed")
	}
}

func TestCancellationStopsRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			t.Error("server connection left open")
		}
	}))
	defer srv.Close()
	p, _ := New(Config{Kind: "ollama", Model: "test", Base: srv.URL})
	_, err := p.Next(ctx, tiny(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"z"},{"name":"a"},{"name":"b"},{"name":"c:cloud"},{"name":"remote","remote_host":"example.com"}]}`)
		case "/api/show":
			var req struct{ Model string }
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Model == "b" {
				fmt.Fprint(w, `{"capabilities":["completion"]}`)
				return
			}
			fmt.Fprint(w, `{"capabilities":["completion","vision"]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	names, e := Installed(t.Context(), srv.URL)
	if e != nil || !slices.Equal(names, []string{"a", "z"}) {
		t.Fatal(names, e)
	}
}

func audioFixture() []byte {
	b := make([]byte, 44+16000)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for i, v := range map[int]int{4: len(b) - 8, 16: 16, 24: 16000, 28: 32000, 40: len(b) - 44} {
		binary.LittleEndian.PutUint32(b[i:], uint32(v))
	}
	b[20], b[22], b[32], b[34] = 1, 1, 2, 16
	return b
}
func TestLocalSpeech(t *testing.T) {
	wav := audioFixture()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected speech request")
		}
		f, _, e := r.FormFile("file")
		if e != nil {
			t.Error(e)
			return
		}
		defer f.Close()
		got, _ := io.ReadAll(f)
		if !bytes.Equal(got, wav) {
			t.Error("audio changed in transit")
		}
		fmt.Fprint(w, `{"text":"  scroll \n down  "}`)
	}))
	defer srv.Close()
	v := Voice{Kind: "local", Base: srv.URL + "/v1", Key: "do-not-send"}
	text, err := Transcribe(t.Context(), v, wav)
	if err != nil || text != "scroll down" {
		t.Fatal(text, err)
	}
	for _, bad := range [][]byte{wav[:40], wav[:65], append(wav, 0, 0), make([]byte, MaxAudio+2)} {
		if _, err = Transcribe(t.Context(), v, bad); err == nil {
			t.Fatal("invalid WAV sent")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("wrong request count")
	}
}

func TestLocalStructuredRequests(t *testing.T) {
	for _, mode := range []string{"step", "ask", "follow-up", "replan", "visual", "check"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b struct {
					Format   json.RawMessage
					Messages []struct{ Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&b); err != nil || len(b.Messages) != 2 {
					t.Errorf("invalid request %v", err)
					w.WriteHeader(400)
					return
				}
				schema := string(b.Format)
				instruction := b.Messages[0].Content
				query := b.Messages[1].Content
				if !strings.Contains(schema, `"additionalProperties":false`) {
					t.Error("open schema")
				}
				switch mode {
				case "ask":
					if instruction != readOnlyInstructions || strings.Contains(schema, "click") || !strings.Contains(schema, `"done","ask"`) {
						t.Error("incorrect Ask schema")
					}
				case "check":
					if instruction != checkInstructions || strings.Contains(schema, `"click"`) || strings.Contains(schema, `"done"`) || !strings.Contains(schema, `"set"`) || !strings.Contains(schema, `"ask"`) || !strings.Contains(query, "Check the box") {
						t.Error("incorrect scope check")
					}
				case "visual":
					if instruction != visualInstructions || strings.Contains(schema, `"locate"`) || strings.Contains(schema, `"set"`) {
						t.Error("expected a read-only visual hint")
					}
				case "follow-up":
					if strings.Contains(schema, `"set"`) || !strings.Contains(query, "verified locally") {
						t.Error("missing follow-up constraint")
					}
				case "replan":
					if !strings.Contains(query, "discarded") {
						t.Error("missing replan notice")
					}
				default:
					if instruction != instructions || !strings.Contains(schema, `"properties":{"op":{"enum":["set"]`) || strings.Index(schema, `"off":`) < strings.Index(schema, `"on":`) {
						t.Error("the decoder needs op before state arrays and on before off")
					}
				}
				fmt.Fprintln(w, `{"message":{"content":"{\"op\":\"done\",\"text\":\"OK\"}"},"done":true}`)
			}))
			defer server.Close()
			p, err := New(Config{Kind: "ollama", Model: "test", Base: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			r := tiny(t)
			r.ReadOnly = mode == "ask"
			r.VisualOnly = mode == "visual"
			r.RecheckGoal = mode == "check"
			r.SwitchesVerified = mode == "follow-up"
			r.Replanned = mode == "replan"
			if a, err := p.Next(t.Context(), r); err != nil || a.Op != "done" {
				t.Fatal(a, err)
			}
		})
	}
}
