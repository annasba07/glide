//go:build darwin || windows

package main

import (
	"bytes"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"glide/internal/desktop"
)

func TestDesktopAssets(t *testing.T) {
	handler := application.BundledAssetFileServer(assets)
	for _, name := range []string{"/", "/app.js", "/settings.js", "/voice.js", "/recorder.js", "/bridge.js", "/wails/runtime.js", "/style.css", "/wing.svg", "/sky.svg", "/icons.svg"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", name, nil))
		if res.Code != 200 || res.Body.Len() == 0 {
			t.Errorf("%s: %d, %d bytes", name, res.Code, res.Body.Len())
		}
		if strings.HasSuffix(name, ".js") && !strings.Contains(res.Header().Get("Content-Type"), "javascript") {
			t.Errorf("wrong script type: %s", name)
		}
		if name == "/wails/runtime.js" && (bytes.Contains(res.Body.Bytes(), []byte("X-Practice")) || res.Body.Len() < 5000) {
			t.Fatal("missing production runtime")
		}
	}
}

func TestBindingContract(t *testing.T) {
	bridge, err := assets.ReadFile("ui/bridge.js")
	if err != nil {
		t.Fatal(err)
	}
	value := reflect.TypeOf(desktop.New(nil, nil))
	typ := value.Elem()
	if !strings.Contains(string(bridge), typ.PkgPath()+"."+typ.Name()+".") {
		t.Fatal("bridge service name disagrees with Go type")
	}
	expected := map[string]int{"Info": 0, "Preview": 2, "Models": 1, "Run": 1, "Check": 1, "Stop": 0, "StopRun": 1, "Windows": 0, "Decide": 3, "Transcribe": 2}
	for i := range value.NumMethod() {
		m := value.Method(i)
		n, ok := expected[m.Name]
		if !ok {
			t.Fatalf("unreviewed exported service method %s", m.Name)
		}
		count := m.Type.NumIn() - 1
		if count > 0 && m.Type.In(1).String() == "context.Context" {
			count--
		}
		if n != count {
			t.Errorf("%s takes %d parameters, expected %d", m.Name, count, n)
		}
		delete(expected, m.Name)
	}
	if len(expected) != 0 {
		t.Errorf("missing service methods %v", expected)
	}
}

func TestOneShotReviewFocus(t *testing.T) {
	var f reviewFocus
	f.replace("earlier")
	f.replace("current")
	if f.consume("earlier") || f.consume("") || !f.consume("current") || f.consume("current") {
		t.Fatal("repeated or superseded activation")
	}
	f.replace("closing")
	f.close()
	if f.consume("closing") || f.replace("late") || f.consume("late") {
		t.Fatal("late activation")
	}
}
