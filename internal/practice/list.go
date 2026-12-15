// Package practice provides a real stateful in-memory window. It shares the
// capture, planning and dispatch path with a desktop run but has no OS handles.
package practice

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"

	"glide/internal/agent"
	"golang.org/x/image/draw"
)

const (
	width     = 1200
	height    = 720
	top       = 231
	rowHeight = 94
)

var names = [...]string{"Passport", "Headphones", "Camera", "Travel adapter", "Sunglasses"}
var categories = [...]string{"Documents", "Tech", "Tech", "Essentials", "Accessories"}

type List struct {
	mu     sync.Mutex
	packed [len(names)]bool
	frame  *agent.Frame
	edge   int
}

func New() *List {
	return &List{packed: [len(names)]bool{true, false, false, true, false}}
}

func (l *List) Capture(ctx context.Context, edge int) (*agent.Frame, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if l.frame != nil && l.edge == edge {
		return l.frame, nil
	}
	pixels := render(l.packed)
	area := pixels.Bounds()
	w, h := agent.Fit(width, height, edge)
	if w != width {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(img, img.Bounds(), pixels, area, draw.Src, nil)
		pixels = img
	}
	l.edge = edge
	f, err := agent.NewFrame(pixels, area)
	l.frame = f
	return f, err
}

func (l *List) FindLabel(ctx context.Context, f *agent.Frame, label string) (image.Rectangle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return image.Rectangle{}, err
	}
	if !l.frame.Equal(f) {
		return image.Rectangle{}, agent.ErrStale
	}
	for i, name := range names {
		if strings.EqualFold(name, label) {
			y := top + i*rowHeight + rowHeight/2
			return image.Rect(58, y-20, 98, y+20), nil
		}
	}
	return image.Rectangle{}, agent.ErrLabelMissing
}

func (l *List) Apply(ctx context.Context, f *agent.Frame, a agent.Action) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !l.frame.Equal(f) {
		return agent.ErrStale
	}
	p := agent.Point(f.Screen, a.X, a.Y)
	if a.Op != "click" || p.Y < top || p.Y >= top+len(names)*rowHeight || p.X < 30 || p.X >= width-30 {
		return errors.New("the practice list only accepts clicks on an item")
	}
	i := (p.Y - top) / rowHeight
	l.packed[i] = !l.packed[i]
	l.frame = nil
	return nil
}

// Next is the offline practice planner. It works against the current state
// instead of replaying a canned animation. A vision provider can replace it.
func (l *List) Next(ctx context.Context, r agent.Request) (agent.Action, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ctx.Err() != nil {
		return agent.Action{}, ctx.Err()
	}
	if !l.frame.Equal(r.Frame) {
		return agent.Action{}, agent.ErrStale
	}
	s := strings.ToLower(r.Task)
	remaining := []string{}
	for i, n := range names {
		if !l.packed[i] {
			remaining = append(remaining, n)
		}
	}
	if strings.Contains(s, "left") || strings.Contains(s, "missing") || strings.Contains(s, "what") {
		if len(remaining) == 0 {
			return answer("Everything is packed."), nil
		}
		return answer("Still to pack: " + strings.Join(remaining, ", ") + "."), nil
	}
	all := strings.Contains(s, "everything") || strings.Contains(s, "all") || strings.Contains(s, "finish")
	val := !(strings.Contains(s, "unpack") || strings.Contains(s, "uncheck") || strings.Contains(s, "clear"))
	match := false
	for i, n := range names {
		if all || strings.Contains(s, strings.ToLower(n)) || (i == 3 && strings.Contains(s, "adapter")) {
			match = true
			if l.packed[i] != val {
				return agent.Action{Op: "click", X: 65, Y: (top + i*rowHeight + rowHeight/2) * agent.Scale / height}, nil
			}
		}
	}
	if !match {
		return agent.Action{Op: "ask", Text: "Try “Pack the camera”, “Pack everything” or “What’s left?”"}, nil
	}
	if len(remaining) == 0 {
		return answer("All five items are packed for Kyoto."), nil
	}
	if len(remaining) == len(names) {
		return answer("Everything is unpacked."), nil
	}
	return answer(fmt.Sprintf("List updated. %d of %d packed.", len(names)-len(remaining), len(names))), nil
}

func answer(s string) agent.Action { return agent.Action{Op: "done", Text: s} }
