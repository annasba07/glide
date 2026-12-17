package agent

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"io"
	"strings"
	"sync"

	"github.com/gen2brain/jpegn"
)

const DefaultEdge = 1280
const Quality = 76

// Frame owns immutable, tightly packed RGBA pixels. Only the two most recent
// observations are needed. Screen is in OS input units, including negative
// display origins. It is intentionally independent of the scaled pixel size.
type Frame struct {
	pixels  *image.RGBA
	drawing *drawing
	Screen  image.Rectangle
	once    sync.Once
	encoded string
	err     error
}

func NewFrame(pixels *image.RGBA, screen image.Rectangle) (*Frame, error) {
	if pixels == nil || pixels.Rect.Empty() || screen.Empty() || pixels.Rect.Min != (image.Point{}) ||
		pixels.Rect.Dx() > 4096 || pixels.Rect.Dy() > 4096 || pixels.Stride != pixels.Rect.Dx()*4 ||
		len(pixels.Pix) != pixels.Stride*pixels.Rect.Dy() {
		return nil, errors.New("invalid frame geometry")
	}
	return &Frame{pixels: pixels, Screen: screen}, nil
}

// A drawing is a pure image of a complete, immutable input, such as the
// practice checklist. It can wait for an actual viewer before allocating
// pixels. Native screenshots always use NewFrame and have no drawing.
type drawing struct {
	input  any
	render func() *image.RGBA
}

// NewDrawing is for deterministic art only. Pass a value containing all
// drawing parameters, including size. The concrete type identifies the artist.
// Equal values must always draw byte-identical images.
func NewDrawing[D interface {
	comparable
	Draw() *image.RGBA
}](screen image.Rectangle, input D) *Frame {
	return &Frame{Screen: screen, drawing: &drawing{input: input, render: sync.OnceValue(input.Draw)}}
}

func (f *Frame) Pixels() *image.RGBA {
	if f.drawing != nil {
		return f.drawing.render()
	}
	return f.pixels
}

// Fit caps the longer dimension, preserving aspect and never upscaling.
func Fit(width, height, edge int) (int, int) {
	d := max(width, height)
	if d <= edge {
		return width, height
	}
	return max(1, (width*edge+d/2)/d), max(1, (height*edge+d/2)/d)
}

// Equal compares every byte of a native capture, including geometry.
// Two drawings can compare their complete inputs without rendering them.
func (f *Frame) Equal(other *Frame) bool {
	if f == nil || other == nil || f.Screen != other.Screen {
		return false
	}
	if f == other {
		return true
	}
	if f.drawing != nil && other.drawing != nil {
		return f.drawing.input == other.drawing.input
	}
	a, b := f.Pixels(), other.Pixels()
	return a.Rect == b.Rect && bytes.Equal(a.Pix, b.Pix)
}

// The encoder owns its JPEG buffer. Stream that buffer straight into the
// final Base64 string, sizing from the actual compressed data. The streaming
// encoder also handles writers that split at an arbitrary byte boundary.
type jpegText struct {
	out     strings.Builder
	encoder io.WriteCloser
}

func (b *jpegText) Write(p []byte) (int, error) {
	if b.encoder == nil {
		b.out.Grow(base64.StdEncoding.EncodedLen(len(p)))
		b.encoder = base64.NewEncoder(base64.StdEncoding, &b.out)
	}
	return b.encoder.Write(p)
}

func (b *jpegText) finish() (string, error) {
	if b.encoder == nil {
		return "", errors.New("image encoder returned no data")
	}
	if err := b.encoder.Close(); err != nil {
		return "", err
	}
	return b.out.String(), nil
}

// Base64JPEG is shared by the UI and the selected model. Observation polling
// compares raw pixels and never pays this cost for discarded captures.
func (f *Frame) Base64JPEG() (string, error) {
	f.once.Do(func() {
		var buf jpegText
		f.err = jpegn.Encode(&buf, f.Pixels(), &jpegn.EncodeOptions{Quality: Quality})
		if f.err == nil {
			f.encoded, f.err = buf.finish()
		}
	})
	return f.encoded, f.err
}

// narrowChange identifies a small vertical band of changed pixels. A caret
// can have this shape, as can an actual edit. This distinction can request
// a new review or stop a loop. It never authorizes input or verifies a goal.
func (f *Frame) narrowChange(other *Frame) bool {
	if f == nil || other == nil || f == other || f.Screen != other.Screen ||
		f.Pixels().Rect != other.Pixels().Rect || f.Pixels().Rect.Dx() < 96 || f.Pixels().Rect.Dy() < 72 {
		return false
	}
	a, b := f.Pixels(), other.Pixels()
	left, right, first, rows := a.Rect.Dx(), -1, -1, 0
	for y := range a.Rect.Dy() {
		begin, end := y*a.Stride, (y+1)*a.Stride
		if bytes.Equal(a.Pix[begin:end], b.Pix[begin:end]) {
			continue
		}
		if first < 0 {
			first = y
		}
		if y-first >= 64 {
			return false
		}
		rows++
		for i := begin; i < end; i += 4 {
			if [4]byte(a.Pix[i:i+4]) == [4]byte(b.Pix[i:i+4]) {
				continue
			}
			x := (i - begin) / 4
			left, right = min(left, x), max(right, x)
			if right-left >= 3 {
				return false
			}
		}
	}
	return rows >= 8
}
