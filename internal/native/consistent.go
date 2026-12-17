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
	for i := 0; i < 5; i++ {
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
