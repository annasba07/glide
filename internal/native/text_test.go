//go:build windows || darwin

package native

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"runtime"
	"strings"
	"testing"
	"time"

	"glide/internal/agent"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// No windows, credentials, network, TCC dialogs or input events. The
// recognition request sees only these synthetic pixels.
func TestNativeTextRecognition(t *testing.T) {
	faceData, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(faceData, &opentype.FaceOptions{Size: 54, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	im := image.NewRGBA(image.Rect(0, 0, 840, 340))
	draw.Draw(im, im.Rect, image.White, image.Point{}, draw.Src)
	d := font.Drawer{Dst: im, Src: image.Black, Face: face, Dot: fixed.P(80, 110)}
	d.DrawString("Window settings")
	f, err := agent.NewFrame(im, im.Rect)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	start := time.Now()
	lines, err := recognize(ctx, f)
	if runtime.GOOS == "windows" && errors.Is(err, agent.ErrTextUnavailable) {
		t.Skip("Windows OCR or a profile language pack is unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OCR: %s, %v", time.Since(start), lines)
	for _, line := range lines {
		if strings.EqualFold(line.Text, "Window settings") && image.Pt(220, 90).In(line.Box) && line.Box.In(im.Rect) {
			return
		}
	}
	t.Fatal("missing text or incorrect box in synthetic fixture")
}

func TestLookupCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := boundedLookup(ctx, time.Second, func(context.Context) (bool, error) {
		t.Error("started an already cancelled lookup")
		return true, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
