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
		{"ABACC", 'C', nil}, {"ABABAX", 0, errMissing},
		{"ABABAAA", 'A', nil}, {"ABABABCC", 'C', nil}, {"ABABABAB", 0, agent.ErrStale},
		{"ABX", 0, errMissing}, {"AC!", 0, context.Canceled},
	} {
		t.Run(tc.draws, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			buf := make([]byte, 4096)
			n := 0
			var h printHistory
			err := h.read(ctx, buf, func() error {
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

func TestPrintHistoryAlwaysChecksFreshPixels(t *testing.T) {
	var h printHistory
	bits := make([]byte, 1024)
	run := func(seq string, want error) {
		t.Helper()
		i := 0
		err := h.read(t.Context(), bits, func() error {
			if i == len(seq) || bits[100] != 0 {
				t.Fatal("unexpected read or residual data", seq, i)
			}
			bits[100] = seq[i]
			i++
			if bits[100] == '!' {
				return errMissing
			}
			return nil
		})
		if i != len(seq) || !errors.Is(err, want) || err != nil && h != nil {
			t.Fatal(seq, i, err, len(h))
		}
		clear(bits) // Releasing a surface must not mutate the prior frame.
	}
	run("AA", nil)
	run("A", nil)
	run("BB", nil)
	run("ABB", nil)
	run("ABABA", agent.ErrStale)
	run("AA", nil)
	run("!", errMissing)
	run("AA", nil)
	bits = make([]byte, 2048)
	run("AA", nil)
}
