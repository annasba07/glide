package native

import (
	"bytes"
	"image"

	"glide/internal/agent"
)

// A per-window scratch bitmap can be reused only if it was never published.
// Once a changed view escapes to the agent, that buffer stays immutable.
// The capture worker serializes access. No cross-run pool retains user data.
type frameStore struct {
	last  *agent.Frame
	spare *image.RGBA
}

func (s *frameStore) acquire(width, height int) *image.RGBA {
	bounds := image.Rect(0, 0, width, height)
	pix := s.spare
	s.spare = nil
	if pix != nil && pix.Rect == bounds {
		return pix
	}
	return image.NewRGBA(bounds)
}
func (s *frameStore) publish(pix *image.RGBA, screen image.Rectangle) (*agent.Frame, error) {
	if s.last != nil && s.last.Screen == screen && s.last.Pixels().Rect == pix.Rect && bytes.Equal(s.last.Pixels().Pix, pix.Pix) {
		s.spare = pix
		return s.last, nil
	}
	f, err := agent.NewFrame(pix, screen)
	if err == nil {
		s.last = f
	}
	return f, err
}
