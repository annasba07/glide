package agent

import (
	"image"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	for _, line := range []string{
		"click 0 0", "click 1000 1000", "double 55 88", "right 30 80",
		"drag 1 2 3 4", "scroll 999 1 -12", "wait 2000", "key ctrl+shift+tab",
		`type "hello \"世界\" 🚀"`, `ask "Which folder?"`, `done "OK"`,
	} {
		a, err := Parse(line)
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		if got, e := Parse(a.String()); e != nil || got != a {
			t.Errorf("roundtrip: %s", line)
		}
	}
	for _, bad := range []string{
		"", "shell 1", "click 0", "click -1 100", "scroll 1 2 0", "scroll 1 2 -13",
		"click 1 1001", "click 1 2 3", "drag 2 3 2 3", "drag 0 0 1001 50", "wait 1", "wait 2001",
		"key alt+f4", "key mod+v", "key escape", "key tab enter", "key TAB", "key ", "type      ", "type null",
		"type no-quotes", `type "one" "two"`, `type "\u001b"`, `type "\u202Etest"`,
		"done \"\"", "click 1 2\nkey enter", `type "one\ntwo"`, "click 1.0 2", "type \"" + strings.Repeat("a", 513) + "\"",
		"click 123456789012345678901234567890 1", string([]byte{0xff, ' ', '1'}),
	} {
		if a, e := Parse(bad); e == nil {
			t.Errorf("accepted %q as %v", bad, a)
		}
	}
}

func TestInstant(t *testing.T) {
	for in, want := range map[string]string{
		"Please find my appointment": "", "Pack my camera": "", "next tab and save": "",
		"Press Enter": "key enter", "scroll Down.": "scroll 500 500 3", "Scroll up": "scroll 500 500 -3",
		"Page down": "key pagedown", "Next tab": "key ctrl+tab", "Previous tab": "key ctrl+shift+tab",
		"Zoom in": "key mod+plus", "zoom out": "key mod+minus", "reset zoom": "key mod+0",
		"Go to the end of the document": "key mod+end", "go to start of document": "key mod+home",
		"type Hello!": `type "Hello!"`, `type "Paris"`: `type "Paris"`, "/click 2 3": "click 2 3",
		`/type "Kyōto ABC"`: `type "Kyōto ABC"`,
	} {
		a, ok, e := Instant(in)
		if e != nil || ok != (want != "") || ok && a.String() != want {
			t.Errorf("%q: %+v %t %v", in, a, ok, e)
		}
	}
	for _, bad := range []string{"/exec something", "press alt+f4", "/click -5 30", `type "\u0000"`} {
		if _, local, err := Instant(bad); !local || err == nil {
			t.Errorf("invalid local command %q leaked", bad)
		}
	}
}

func TestPointAndFit(t *testing.T) {
	r := image.Rect(-1920, -100, 0, 980)
	for _, tt := range []struct {
		x, y int
		p    image.Point
	}{{0, 0, r.Min}, {1000, 1000, image.Pt(-1, 979)}, {500, 500, image.Pt(-960, 440)}} {
		if got := Point(r, tt.x, tt.y); got != tt.p {
			t.Errorf("%v want %v", got, tt.p)
		}
	}
	if w, h := Fit(3840, 2160, 1280); w != 1280 || h != 720 {
		t.Fatal(w, h)
	}
	if w, h := Fit(100, 200, 1280); w != 100 || h != 200 {
		t.Fatal(w, h)
	}
	if w, h := Fit(1, 8000, 640); w != 1 || h != 640 {
		t.Fatal(w, h)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"click 500 500", "drag -1 2 3 4", "key enter", "wait 300", `type "a"`, `done "☀"`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		a, err := Parse(line)
		if err != nil {
			return
		}
		if a.Validate() != nil {
			t.Fatal("invalid action accepted")
		}
		b, err := Parse(a.String())
		if err != nil || b != a {
			t.Fatalf("unstable round trip: %q -> %v", line, b)
		}
	})
}

func BenchmarkInstant(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = Instant("scroll down")
	}
}
func BenchmarkParse(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_, _ = Parse("click 500 500")
	}
}
