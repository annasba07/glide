package native

import (
	"context"
	"errors"
	"testing"

	"glide/internal/agent"
)

func TestConsistentPrint(t *testing.T) {
	// Each letter stands for one draw. A one-byte difference is enough
	// to invalidate a candidate. The scratch bitmap is cleared every time.
	for _, tc := range []struct {
		draws string
		want  byte
		err   error
	}{
		{"AA", 'A', nil}, {"ABB", 'B', nil}, {"ABAA", 'A', nil},
		{"ABACC", 'C', nil}, {"ABABA", 0, agent.ErrStale},
		{"ABX", 0, errMissing}, {"AC!", 0, context.Canceled},
	} {
		t.Run(tc.draws, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			buf := make([]byte, 4096)
			n := 0
			err := consistentPrint(ctx, buf, func() error {
				if n >= len(tc.draws) || buf[4095] != 0 {
					t.Fatal("unexpected read or residual data")
				}
				v := tc.draws[n]
				n++
				if v == 'X' {
					return errMissing
				}
				if v == '!' {
					cancel()
				}
				buf[4095] = v
				return nil
			})
			if n != len(tc.draws) || !errors.Is(err, tc.err) || err == nil && buf[4095] != tc.want {
				t.Fatal(n, err, buf[4095])
			}
		})
	}
}
