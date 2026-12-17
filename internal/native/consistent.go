package native

import (
	"bytes"
	"context"
	"slices"

	"glide/internal/agent"
)

// consistentPrint acquires one observation of a classic Windows form.
// A successful PrintWindow can still return only the background of the
// last child. Require two consecutive identical, complete bitmap reads
// before publishing anything. Never merge regions, vote or mask pixels.
func consistentPrint(ctx context.Context, bits []byte, draw func() error) error {
	var previous []byte
	for i := 0; i < 5; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 {
			clear(bits)
		}
		if err := draw(); err != nil {
			return err
		}
		if i > 0 && bytes.Equal(previous, bits) {
			return ctx.Err()
		}
		if i == 0 {
			previous = slices.Clone(bits)
		} else {
			copy(previous, bits)
		}
	}
	return agent.ErrStale
}
