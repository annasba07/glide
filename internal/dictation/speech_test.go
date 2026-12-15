package dictation

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestCancelledAudio(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Recognize(ctx, make([]byte, 3200)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Recognize(t.Context(), nil); err == nil {
		t.Fatal("unexpected empty audio")
	}
}

// Opt-in Windows SAPI integration. The path must point to a synthetic,
// non-private 16 kHz PCM16 recording.
func TestInstalledRecognizer(t *testing.T) {
	path := os.Getenv("GLIDE_TEST_SPEECH_WAV")
	if path == "" {
		t.Skip("set GLIDE_TEST_SPEECH_WAV to a synthetic clip")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err = Wave(b)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Recognize(t.Context(), b[44:])
	if err != nil || result == "" {
		t.Fatal("no transcription", err)
	}
	t.Logf("system recognizer returned %q", result)
}
