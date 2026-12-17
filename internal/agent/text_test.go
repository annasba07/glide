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
	clipped         bool
}

func (p *printed) FindLabel(ctx context.Context, f *Frame, label string) (image.Rectangle, error) {
	p.checks++
	if p.changeAfterRead && p.checks == 2 {
		p.version++
	}
	if p.findErr != nil {
		return image.Rectangle{}, p.findErr
	}
	if p.clipped {
		return image.Rect(-1, 1, 3, 3), ctx.Err()
	}
	return image.Rect(1, 1, 3, 3), ctx.Err()
}
func (p *printed) ReadText(ctx context.Context, f *Frame) ([]TextLine, error) {
	p.reads++
	return p.lines, ctx.Err()
}

func TestTextRecognitionBoundary(t *testing.T) {
	for _, scenario := range []string{"native", "text", "duplicate", "uncertain first", "uncertain last", "partial", "invalid", "ambiguous", "stale", "blocked", "clipped", "strict", "too many", "cancel"} {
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
			case "uncertain first", "uncertain last":
				d.lines = append(d.lines, match)
				idx := 0
				if scenario == "uncertain last" {
					idx = 1
				}
				d.lines[idx].Box = image.Rectangle{}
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
			case "clipped":
				d.findErr = nil
				d.clipped = true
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
	g, _ := NewFrame(image.NewRGBA(f.Pixels().Rect), origin)
	g.Pixels().Pix[0]++
	d.lines = nil
	if _, _, err := c.locate(t.Context(), d, g, "Search", true); !errors.Is(err, ErrLabelMissing) || d.reads != 2 {
		t.Fatal(err, d)
	}
}

func TestVisualFallbackIsGuideOnly(t *testing.T) {
	for _, scenario := range []string{"missing", "switch", "no OCR", "direct", "review", "ambiguous", "blocked", "cancel", "limit", "repeat"} {
		t.Run(scenario, func(t *testing.T) {
			options := Options{Mode: Guide, Replan: true}
			d := &printed{findErr: ErrLabelMissing}
			task := "Show me the calculator"
			proposal := Action{Op: "locate", Text: "Calculator"}
			var want error
			expected := 2
			switch scenario {
			case "switch":
				proposal, _ = States("+Calculator")
			case "no OCR":
				d.findErr = ErrAccessibilityUnavailable
			case "direct":
				task = `find "Calculator"`
				expected = 0
				want = ErrLabelMissing
			case "review":
				options.Mode = Review
				expected = 1
				want = ErrLabelMissing
			case "limit":
				options.Steps = 1
				expected = 1
				want = ErrLabelMissing
			case "ambiguous":
				d.findErr = ErrLabelAmbiguous
				expected = 1
				want = ErrLabelAmbiguous
			case "blocked":
				d.findErr = ErrLabelBlocked
				expected = 1
				want = ErrLabelBlocked
			case "cancel":
				d.findErr = context.Canceled
				expected = 1
				want = context.Canceled
			case "repeat":
				want = ErrInvalid
			}
			calls := 0
			p := next(func(_ context.Context, r Request) (Action, error) {
				calls++
				if r.VisualOnly != (calls == 2) || r.Task != task || len(r.History) > 0 {
					t.Fatal("invalid request", r)
				}
				if calls == 1 || scenario == "repeat" {
					return proposal, nil
				}
				return Action{Op: "click", X: 500, Y: 350}, nil
			})
			res, err := Run(t.Context(), d, p, task, options, Hooks{Confirm: yes})
			if !errors.Is(err, want) || d.applied != 0 || calls != expected || d.captures != 1 || err == nil && res.State != "suggested" {
				t.Fatal(res, err, calls)
			}
		})
	}
}
