package agent

import (
	"context"
	"errors"
	"image"
	"testing"
)

type printed struct {
	fake
	reads, checks   int
	lines           []TextLine
	findErr         error
	changeAfterRead bool
}

func (p *printed) FindLabel(ctx context.Context, f *Frame, label string) (image.Rectangle, error) {
	p.checks++
	if p.changeAfterRead && p.checks == 2 {
		p.version++
	}
	if p.findErr != nil {
		return image.Rectangle{}, p.findErr
	}
	return image.Rect(1, 1, 3, 3), ctx.Err()
}
func (p *printed) ReadText(ctx context.Context, f *Frame) ([]TextLine, error) {
	p.reads++
	return p.lines, ctx.Err()
}

func TestTextRecognitionBoundary(t *testing.T) {
	for _, scenario := range []string{"native", "text", "duplicate", "partial", "invalid", "ambiguous", "stale", "blocked", "strict", "too many", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			cmd := `find "Search"`
			match := TextLine{Text: "SEARCH", Box: image.Rect(3, 2, 7, 6)}
			d := &printed{findErr: ErrLabelMissing, lines: []TextLine{match}}
			var want error
			source := "ocr"
			reads := 1
			switch scenario {
			case "native":
				d.findErr = nil
				source = "accessibility"
				reads = 0
			case "duplicate":
				d.lines = append(d.lines, match)
				want = ErrLabelAmbiguous
			case "partial":
				d.lines[0].Text = "Search results"
				want = ErrLabelMissing
			case "invalid":
				d.lines[0].Box = image.Rect(-1, 2, 3, 5)
				want = ErrLabelMissing
			case "ambiguous":
				d.findErr = ErrLabelAmbiguous
				want = ErrLabelAmbiguous
				reads = 0
			case "stale":
				d.changeAfterRead = true
				want = ErrStale
			case "blocked":
				d.findErr = ErrLabelBlocked
				want = ErrLabelBlocked
				reads = 0
			case "strict":
				cmd = `click "Search"`
				want = ErrLabelMissing
				reads = 0
			case "too many":
				d.lines = make([]TextLine, 1025)
				want = ErrTextUnavailable
			case "cancel":
				d.findErr = context.Canceled
				want = context.Canceled
				reads = 0
			}
			r, err := Run(t.Context(), d, nil, cmd, Options{Mode: Assist, Replan: true}, Hooks{Confirm: func(_ context.Context, e Event) bool {
				if e.Source != source || e.Label != "Search" || e.Action == nil {
					t.Fatal(e)
				}
				return true
			}})
			if !errors.Is(err, want) || d.reads != reads || r.Stats.Requests != 0 || (want != nil && d.applied != 0) || (want == nil && d.applied != 1) {
				t.Fatal(r, d, err, want)
			}
		})
	}
}

func TestCachedTextUsesFreshScaledPixels(t *testing.T) {
	d := &printed{findErr: ErrLabelMissing, lines: []TextLine{{Text: "Search", Box: image.Rect(3, 1, 7, 5)}}}
	var c textCache
	origin := image.Rect(-1200, 80, -400, 480)
	f, _ := NewFrame(image.NewRGBA(image.Rect(0, 0, 400, 200)), origin)
	for i := 0; i < 2; i++ {
		a, source, err := c.locate(t.Context(), d, f, "Search", true)
		point := Point(origin, a.X, a.Y)
		if err != nil || source != "ocr" || !point.In(image.Rect(6, 2, 14, 10).Add(origin.Min)) || d.reads != 1 {
			t.Fatal(err, a, point, d)
		}
	}
	g, _ := NewFrame(image.NewRGBA(f.Pixels.Rect), origin)
	g.Pixels.Pix[0]++
	d.lines = nil
	if _, _, err := c.locate(t.Context(), d, g, "Search", true); !errors.Is(err, ErrLabelMissing) || d.reads != 2 {
		t.Fatal(err, d)
	}
}
