package dictation

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func syntheticWAV(extra bool) []byte {
	le := binary.LittleEndian
	w := []byte("RIFF0000WAVEfmt ")
	if extra {
		w = le.AppendUint32(w, 18)
	} else {
		w = le.AppendUint32(w, 16)
	}
	w = append(w, 1, 0, 1, 0, 128, 62, 0, 0, 0, 125, 0, 0, 2, 0, 16, 0)
	if extra {
		w = append(w, 0, 0)
		w = append(w, "LIST"...)
		w = le.AppendUint32(w, 5)
		w = append(w, "hello\x00"...)
	}
	w = append(w, "data"...)
	w = le.AppendUint32(w, 3200)
	w = append(w, make([]byte, 3200)...)
	le.PutUint32(w[4:], uint32(len(w)-8))
	return w
}
func TestWave(t *testing.T) {
	original := syntheticWAV(false)
	for _, b := range [][]byte{original, syntheticWAV(true)} {
		got, err := Wave(b)
		if err != nil || !bytes.Equal(got, original) || bytes.Contains(got, []byte("hello")) {
			t.Fatal("metadata not removed", err)
		}
	}
	for _, pos := range []int{0, 4, 8, 12, 16, 20, 22, 24, 28, 32, 34, 36, 40} {
		b := bytes.Clone(original)
		b[pos]++
		if _, err := Wave(b); err == nil {
			t.Fatal("accepted modified header", pos)
		}
	}
}
func FuzzWave(f *testing.F) {
	f.Add(syntheticWAV(true))
	f.Add(syntheticWAV(false))
	f.Add([]byte("RIFF"))
	f.Fuzz(func(t *testing.T, b []byte) {
		dst, err := Wave(b)
		if err != nil {
			return
		}
		clean, e := Wave(dst)
		if e != nil || len(dst) > maxPCM+44 || !bytes.Equal(dst, clean) {
			t.Fatal("unstable WAV")
		}
	})
}
