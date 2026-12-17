package agent

import (
	"context"
	"errors"
	"image"
	"strings"
	"unicode"
)

// TextLine is an on-device OCR result in the immutable frame's pixel space.
// It is never serialized into a planner request, event, or action history.
type TextLine struct {
	Text string
	Box  image.Rectangle
}
type TextReader interface {
	ReadText(context.Context, *Frame) ([]TextLine, error)
}

var ErrTextUnavailable = errors.New("on-device text recognition is unavailable. Try a visual request in Guide")

type textCache struct {
	frame *Frame
	lines []TextLine
}

func (c *textCache) locate(ctx context.Context, t Target, f *Frame, label string, allowOCR bool) (Action, string, error) {
	a, err := clickLabel(ctx, t, f, label)
	if err == nil {
		return a, "accessibility", nil
	}
	if !allowOCR || !errors.Is(err, ErrLabelMissing) {
		return Action{}, "", err
	}
	// A lone dash can be a window decoration (including Minimize). Only
	// an exact accessibility match is sufficient for symbol-only labels.
	if strings.IndexFunc(label, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) < 0 {
		return Action{}, "", ErrSymbolLabel
	}
	reader, ok := t.(TextReader)
	if !ok {
		return Action{}, "", err
	}
	if c.frame != f {
		lines, e := reader.ReadText(ctx, f)
		if e != nil {
			return Action{}, "", e
		}
		if len(lines) > 1024 {
			return Action{}, "", ErrTextUnavailable
		}
		*c = textCache{frame: f, lines: lines}
	}
	if e := ctx.Err(); e != nil {
		return Action{}, "", e
	}
	var match image.Rectangle
	found := false
	pixels := f.Pixels().Bounds()
	for _, line := range c.lines {
		if !strings.EqualFold(strings.TrimSpace(line.Text), label) {
			continue
		}
		if found {
			return Action{}, "", ErrLabelAmbiguous
		}
		// An uncertain recognition may carry an empty rectangle. Still
		// count that line when checking uniqueness, in either order.
		found, match = true, line.Box
	}
	if match.Empty() || !match.In(pixels) {
		return Action{}, "", ErrLabelMissing
	}
	s := f.Screen
	left := match.Min.X * s.Dx() / pixels.Dx()
	top := match.Min.Y * s.Dy() / pixels.Dy()
	right := (match.Max.X*s.Dx() + pixels.Dx() - 1) / pixels.Dx()
	bottom := (match.Max.Y*s.Dy() + pixels.Dy() - 1) / pixels.Dy()
	a, err = clickRect(s, image.Rect(left, top, right, bottom).Add(s.Min))
	return a, "ocr", err
}
