package native

import (
	"bytes"
	"context"
	"fmt"

	"glide/internal/agent"
)

// printHistory owns one full, unscaled Win32 bitmap for a single open
// window. It never aliases the OS surface or a published preview.
type printHistory []byte

// A successful PrintWindow can return only the background of the last
// child. Require two consecutive identical draws, including at least one
// fresh draw in this call. A change always needs two fresh matches.
// Any error discards the candidate, even after an earlier good capture.
func (h *printHistory) read(ctx context.Context, bits []byte, draw func() error) error {
	previous := *h
	*h = nil
	// A newly opened form may still be repainting. Only the initial
	// observation gets a second chance after a brief pause. A previously
	// approved surface never gets a longer validity window.
	first := len(previous) == 0
	for i := 0; i < 8; i++ {
		if i == 5 {
			if !first {
				break
			}
			if err := delay(ctx, 12); err != nil {
				return err
			}
			previous = previous[:0]
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		clear(bits)
		if err := draw(); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(previous) != 0 && bytes.Equal(previous, bits) {
			*h = previous
			return nil
		}
		previous = append(previous[:0], bits...)
	}
	return fmt.Errorf("the selected window did not finish redrawing: %w", agent.ErrStale)
}
