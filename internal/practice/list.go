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

var start = [len(names)]bool{true, false, false, true, false}
var names = [...]string{"Passport", "Headphones", "Camera", "Travel adapter", "Sunglasses"}
var categories = [...]string{"Documents", "Tech", "Tech", "Essentials", "Accessories"}

type List struct {
	mu      sync.Mutex
	packed  [len(names)]bool
	frame   *agent.Frame
	initial *agent.Frame
	edge    int
}

func New() *List {
	return &List{packed: start}
}

// Reset restores the immutable starting image for this practice list.
// No user content or native screenshot can enter this cache.
func (l *List) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.packed, l.frame, l.edge = start, l.initial, agent.DefaultEdge
}

// Apply commits the entire change under the same lock as Capture.
func (l *List) Synchronous() bool { return true }

func (l *List) Capture(ctx context.Context, edge int) (*agent.Frame, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if l.frame != nil && l.edge == edge {
		return l.frame, nil
	}
	// Copy the entire state before releasing the lock. An intermediate
	// observation can be checked without rasterizing a 3.5 MB image.
	packed := l.packed
	area := image.Rect(0, 0, width, height)
	w, h := agent.Fit(width, height, edge)
	if w < 1 || h < 1 {
		return nil, agent.ErrInvalid
	}
	f := agent.NewDrawing(area, checklistArt{packed, w, h})
	l.edge = edge
	l.frame = f
	if l.initial == nil && edge == agent.DefaultEdge && l.packed == start {
		l.initial = f
	}
	return f, nil
}

type checklistArt struct {
	packed [len(names)]bool
	w, h   int
}

func (a checklistArt) Draw() *image.RGBA {
	pixels := render(a.packed)
	if a.w == width {
		return pixels
	}
	img := image.NewRGBA(image.Rect(0, 0, a.w, a.h))
	draw.ApproxBiLinear.Scale(img, img.Bounds(), pixels, pixels.Bounds(), draw.Src, nil)
	return img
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

// Switches exposes the same state that produced the visible practice pixels.
func (l *List) Switches(ctx context.Context, f *agent.Frame) ([]agent.Switch, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !l.frame.Equal(f) {
		return nil, agent.ErrStale
	}
	out := make([]agent.Switch, len(names))
	for i, name := range names {
		y := top + i*rowHeight + rowHeight/2
		out[i] = agent.Switch{Label: name, Identity: name, Bounds: image.Rect(58, y-20, 98, y+20), On: l.packed[i]}
	}
	return out, nil
}

func (l *List) Summary() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, on := range l.packed {
		if on {
			n++
		}
	}
	return fmt.Sprintf("%d of %d packed.", n, len(names))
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
	// Only the offline demo has this small vocabulary. Match the entire
	// request so qualifiers, negations and unrelated words never add items.
	s := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(r.Task)), "’", "'")
	s = strings.TrimSuffix(s, ".")
	switch strings.TrimSuffix(s, "?") {
	case "what's left to pack", "what is left to pack", "what's left", "what is left", "what's missing":
		var remaining []string
		for i, name := range names {
			if !l.packed[i] {
				remaining = append(remaining, name)
			}
		}
		if len(remaining) == 0 {
			return answer("Everything is packed."), nil
		}
		return answer("Still to pack: " + strings.Join(remaining, ", ") + "."), nil
	}
	if r.ReadOnly {
		return agent.Action{Op: "ask", Text: "Try asking “What’s left to pack?” in practice."}, nil
	}
	unknown := agent.Action{Op: "ask", Text: "Try “Pack the camera”, “Pack everything” or “What’s left?”"}
	verb, items, _ := strings.Cut(s, " ")
	sign := "+"
	switch verb {
	case "pack", "check":
	case "unpack", "uncheck":
		sign = "-"
	default:
		return unknown, nil
	}
	var states []string
	if items == "everything" || items == "all" {
		for _, name := range names {
			states = append(states, sign+name)
		}
	} else {
		for item := range strings.SplitSeq(items, " and ") {
			item = strings.TrimPrefix(strings.TrimPrefix(item, "my "), "the ")
			index := -1
			for i, name := range names {
				if strings.EqualFold(name, item) {
					index = i
					break
				}
			}
			if index < 0 {
				return unknown, nil
			}
			states = append(states, sign+names[index])
		}
	}
	return agent.States(states...)
}

func answer(s string) agent.Action { return agent.Action{Op: "done", Text: s} }
