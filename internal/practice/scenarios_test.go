package practice

import (
	"context"
	"os"
	"testing"

	"glide/internal/agent"
	"glide/internal/model"
)

// TestChecklistEdits also runs unchanged against the v0.1.0 source tree.
// These fixed prompts and generated frames are the only data shared.
// The approval hook must never be used with native targets.
func TestChecklistEdits(t *testing.T) {
	name := os.Getenv("GLIDE_TEST_OLLAMA")
	if name == "" {
		t.Skip("set GLIDE_TEST_OLLAMA to an installed vision model")
	}
	p, err := model.New(model.Config{Kind: "ollama", Model: name})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range []struct {
		id, task string
		// Passport, Headphones, Camera, Travel adapter, Sunglasses.
		packed  [5]bool
		actions int
	}{
		{"L01", "Mark the headphones as packed, keeping other items as they are.", [5]bool{true, true, false, true, false}, 1},
		{"L02", "Pack the sunglasses. Leave every other box alone.", [5]bool{true, false, false, true, true}, 1},
		{"L03", "Unpack my passport and don't change anything else.", [5]bool{false, false, false, true, false}, 1},
		{"L04", "Remove the check mark from the travel adapter.", [5]bool{true, false, false, false, false}, 1},
		{"L05", "Make sure both items in the Tech category are packed. Keep all other items as they are.", [5]bool{true, true, true, true, false}, 2},
		{"L06", "Clear all the checks so nothing is packed.", [5]bool{false, false, false, false, false}, 2},
		{"L07", "I want only Camera checked in the end. Uncheck every other item.", [5]bool{false, false, true, false, false}, 3},
		{"L08", "Unpack the adapter and pack my headphones, leaving the rest the same.", [5]bool{true, true, false, false, false}, 2},
	} {
		t.Run(it.id, func(t *testing.T) {
			list := New()
			ref := &List{packed: it.packed}
			expected, err := ref.Capture(t.Context(), agent.DefaultEdge)
			if err != nil {
				t.Fatal(err)
			}
			res, err := agent.Run(t.Context(), list, p, it.task, agent.Options{Mode: agent.Review},
				agent.Hooks{Confirm: func(context.Context, agent.Event) bool { return true }})
			t.Logf("%d ms, %d model calls, %d inputs", res.Stats.ElapsedMS, res.Stats.Requests, res.Stats.Applied)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := list.Capture(t.Context(), agent.DefaultEdge)
			if err != nil {
				t.Fatal(err)
			}
			if res.State != "done" || !expected.Equal(actual) || it.actions != res.Stats.Applied {
				t.Fatalf("expected %d inputs and exact final state %v, got %d inputs and %v", it.actions, it.packed, res.Stats.Applied, list.packed)
			}
		})
	}
}
