package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image/png"
	"testing"
)

func TestAssets(t *testing.T) {
	var info struct {
		Root xml.Name `xml:"plist"`
		Keys []string `xml:"dict>key"`
	}
	if err := xml.Unmarshal([]byte(fmt.Sprintf(plist, release)), &info); err != nil || len(info.Keys) < 10 {
		t.Fatal(err, info)
	}
	data, err := macIcon()
	if err != nil || string(data[:4]) != "icns" || int(binary.BigEndian.Uint32(data[4:])) != len(data) {
		t.Fatal("invalid icon", err)
	}
	data = data[8:]
	for size := 16; size <= 1024; size *= 2 {
		n := int(binary.BigEndian.Uint32(data[4:]))
		img, err := png.Decode(bytes.NewReader(data[8:n]))
		if err != nil || img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatal("invalid embedded PNG", err)
		}
		_, _, _, a := img.At(0, 0).RGBA()
		if a != 0 {
			t.Fatal("icon corner should be transparent")
		}
		_, _, _, a = img.At(size/2, size/2).RGBA()
		if a != 65535 {
			t.Fatal("icon center should be opaque")
		}
		data = data[n:]
	}
	if len(data) != 0 {
		t.Fatal("trailing bytes")
	}
}

func TestSourceAllowlist(t *testing.T) {
	for _, f := range []string{".env", ".tools/sdk.go", "my.wav", "dist/Glide.exe", "cmd/glide-desktop/rsrc_windows_amd64.syso", "output/keys.txt", "internal/agent/test.local", "internal/model/.env", "cmd/glide-desktop/ui/secret.json"} {
		if include(f, true) || include(f, false) {
			t.Fatalf("unwanted release file %s", f)
		}
	}
	for _, f := range []string{"cmd/glide/main.go", "cmd/glide-desktop/ui/app.js", "internal/desktop/testdata/runtime.js", "tools/compare.py", "tools/voice.test.mjs", "go.sum", "docs/benchmark.json", "docs/verification.json", "docs/practice.html", "tools/libreoffice/Glide.py", "tools/verify/calc.py", "tools/verify/pixels.py", "tools/verify/Dockerfile", "tools/verify/run.sh", "docs/calc.md", "docs/latency.md", "docs/sandbox-results.json"} {
		if !include(f, true) {
			t.Fatal("missing source", f)
		}
	}
}
