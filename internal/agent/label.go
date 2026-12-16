package agent

import (
	"context"
	"errors"
	"image"
)

// LabelFinder resolves an exact label within the selected window. It never
// gives a model access to accessibility data, element values or another app.
type LabelFinder interface {
	FindLabel(context.Context, *Frame, string) (image.Rectangle, error)
}

var (
	ErrAccessibilityUnavailable = errors.New("this app’s controls are unavailable through accessibility. Try a visual request in Guide")
	ErrLabelMissing             = errors.New("no visible control with that exact label. Check the label or try a visual request such as “Find the save button”")
	ErrLabelBlocked             = errors.New("the matching control is disabled, protected or not fully visible")
	ErrLabelAmbiguous           = errors.New("more than one control has this label. Use a more specific visual request")
)

func clickLabel(ctx context.Context, target Target, frame *Frame, label string) (Action, error) {
	finder, ok := target.(LabelFinder)
	if !ok {
		return Action{}, ErrLabelMissing
	}
	rect, err := finder.FindLabel(ctx, frame, label)
	if err != nil {
		return Action{}, err
	}
	// A known control with unusable bounds cannot be replaced by a text
	// match or a guessed location. Only absent labels allow a fallback.
	a, err := clickRect(frame.Screen, rect)
	if err != nil {
		return Action{}, ErrLabelBlocked
	}
	return a, nil
}

func clickRect(screen, rect image.Rectangle) (Action, error) {
	if rect.Empty() || !rect.In(screen) || screen.Dx() < 2 || screen.Dy() < 2 {
		return Action{}, ErrLabelMissing
	}
	centre := rect.Min.Add(rect.Size().Div(2))
	p := centre.Sub(screen.Min)
	x := (p.X*Scale + (screen.Dx()-1)/2) / (screen.Dx() - 1)
	y := (p.Y*Scale + (screen.Dy()-1)/2) / (screen.Dy() - 1)
	if !Point(screen, x, y).In(rect) {
		return Action{}, ErrLabelMissing
	}
	return Action{Op: "click", X: x, Y: y}, nil
}
