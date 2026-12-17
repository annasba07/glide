//go:build darwin

package native

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

var loadVision = sync.OnceValue(func() error {
	if err := loadApple(); err != nil {
		return err
	}
	_, err := purego.Dlopen("/System/Library/Frameworks/Vision.framework/Vision", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	return err
})

// Vision reports normalized boxes from the bottom left. Work in the
// captured image's pixel coordinates, not points on a Retina display.
func visionBox(r cgRect, size image.Point) image.Rectangle {
	w, h := float64(size.X), float64(size.Y)
	if !(r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X+r.W <= 1 && r.Y+r.H <= 1) {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(r.X*w)), int(math.Floor((1-r.Y-r.H)*h)), int(math.Ceil((r.X+r.W)*w)), int(math.Ceil((1-r.Y)*h)))
}

// Recognize only the already-selected immutable in-memory image. Neither
// the framework nor the caller is given a screen capture API or a file.
func recognize(ctx context.Context, f *agent.Frame) ([]agent.TextLine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if loadVision() != nil {
		return nil, agent.ErrTextUnavailable
	}
	defer pool()()
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, f.Pixels()); err != nil {
		return nil, err
	}
	data := class("NSData").Send(sel("dataWithBytes:length:"), unsafe.Pointer(&buf.Bytes()[0]), uintptr(buf.Len()))
	runtime.KeepAlive(&buf)
	if data == 0 {
		return nil, agent.ErrTextUnavailable
	}
	handler := class("VNImageRequestHandler").Send(sel("alloc")).Send(sel("initWithData:options:"), data, class("NSDictionary").Send(sel("dictionary")))
	if handler == 0 {
		return nil, agent.ErrTextUnavailable
	}
	defer handler.Send(sel("release"))
	request := class("VNRecognizeTextRequest").Send(sel("new"))
	if request == 0 {
		return nil, agent.ErrTextUnavailable
	}
	defer request.Send(sel("release"))
	request.Send(sel("setUsesLanguageCorrection:"), false)
	requests := class("NSArray").Send(sel("arrayWithObject:"), request)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !objc.Send[bool](handler, sel("performRequests:error:"), requests, uintptr(0)) {
		return nil, agent.ErrTextUnavailable
	}
	results := request.Send(sel("results"))
	n := int(results.Send(sel("count")))
	if n < 0 || n > 1024 {
		return nil, agent.ErrTextUnavailable
	}
	lines := make([]agent.TextLine, 0, n)
	for i := range n {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item := results.Send(sel("objectAtIndex:"), i)
		candidate := item.Send(sel("topCandidates:"), 1).Send(sel("firstObject"))
		if candidate == 0 {
			continue
		}
		line := nsString(candidate.Send(sel("string")))
		box := visionBox(objc.Send[cgRect](item, sel("boundingBox")), f.Pixels().Rect.Size())
		// Keep low-confidence matches as unusable candidates. A second
		// uncertain reading of the same label must not remove ambiguity.
		if objc.Send[float32](candidate, sel("confidence")) < 0.65 {
			box = image.Rectangle{}
		}
		lines = append(lines, agent.TextLine{Text: line, Box: box})
	}
	return lines, ctx.Err()
}
