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
	Pixels  *image.RGBA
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
	return &Frame{Pixels: pixels, Screen: screen}, nil
}

// Fit caps the longer dimension, preserving aspect and never upscaling.
func Fit(width, height, edge int) (int, int) {
	d := max(width, height)
	if d <= edge {
		return width, height
	}
	return max(1, (width*edge+d/2)/d), max(1, (height*edge+d/2)/d)
}

// Equal compares the whole rendered view, including geometry. The byte
// comparison has SIMD implementations on supported Go architectures. No
// perceptual threshold can accidentally hide a small changed control here.
func (f *Frame) Equal(other *Frame) bool {
	return f != nil && other != nil && (f == other ||
		f.Screen == other.Screen && f.Pixels.Rect == other.Pixels.Rect && bytes.Equal(f.Pixels.Pix, other.Pixels.Pix))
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
		f.err = jpegn.Encode(&buf, f.Pixels, &jpegn.EncodeOptions{Quality: Quality})
		if f.err == nil {
			f.encoded, f.err = buf.finish()
		}
	})
	return f.encoded, f.err
}
