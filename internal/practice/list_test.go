package practice_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"glide/internal/agent"
	"glide/internal/model"
	"glide/internal/practice"
)

func TestPractice(t *testing.T) {
	for _, tt := range []struct {
		task string
		n    int
	}{
		{"Pack the camera", 1}, {"Pack everything", 3}, {"What is left?", 0}, {"Unpack all", 2},
	} {
		t.Run(tt.task, func(t *testing.T) {
			list := practice.New()
			mode := agent.Review
			want := "done"
			if tt.task == "What is left?" {
				mode = agent.Ask
				want = "answer"
			}
			res, err := agent.Run(t.Context(), list, list, tt.task, agent.Options{Mode: mode},
				agent.Hooks{Confirm: func(context.Context, agent.Event) bool { return true }})
			if err != nil || res.State != want || res.Stats.Applied != tt.n {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
}

// This integration test is explicitly opt-in. Only the generated travel
// checklist goes to the model on this machine, never a desktop capture.
func TestLocalVision(t *testing.T) {
	verifyVision(t, "Check the box next to Camera. Do not change other items. When it is checked, report done.", "Pack camera", 1)
}

// A second observation must be interpreted as the result of earlier
// actions, otherwise a model may keep toggling a completed selection.
func TestLocalVisionSequence(t *testing.T) {
	verifyVision(t, "In the Kyoto packing list, check exactly two additional items: Headphones and Camera. Keep all other boxes exactly as they are. Report done only after both checkmarks are visible.", "Pack headphones and camera", 2)
}

func TestLocalVisionComplete(t *testing.T) {
	verifyVision(t, "Please finish packing for Kyoto. Check every box that is still empty. Stop as soon as all five boxes are checked.", "Pack everything", 3)
}

func verifyVision(t *testing.T, task, expected string, actions int) {
	t.Helper()
	name := os.Getenv("GLIDE_TEST_OLLAMA")
	if name == "" {
		t.Skip("set GLIDE_TEST_OLLAMA to an installed vision model")
	}
	p, err := model.New(model.Config{Kind: "ollama", Model: name})
	if err != nil {
		t.Fatal(err)
	}
	list := practice.New()
	start := time.Now()
	res, err := agent.Run(t.Context(), list, p, task, agent.Options{Mode: agent.Review, Steps: 4}, agent.Hooks{
		Notify:  func(e agent.Event) { t.Logf("%s %s %v", time.Since(start).Round(time.Millisecond), e.Stage, e.Action) },
		Confirm: func(context.Context, agent.Event) bool { return true },
	})
	t.Logf("%+v", res)
	if err != nil {
		t.Fatal(err)
	}
	ref := practice.New()
	_, err = agent.Run(t.Context(), ref, ref, expected, agent.Options{Mode: agent.Review}, agent.Hooks{Confirm: func(context.Context, agent.Event) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ref.Capture(t.Context(), agent.DefaultEdge)
	got, _ := list.Capture(t.Context(), agent.DefaultEdge)
	if res.State != "done" || !got.Equal(want) || res.Stats.Applied != actions {
		t.Fatal(fmt.Sprintf("incorrect final list or action count: %+v", res))
	}
}

func TestPracticeResetRetainsOnlyStartingFrame(t *testing.T) {
	l := practice.New()
	l.Reset()
	ctx := t.Context()
	first, err := l.Capture(ctx, agent.DefaultEdge)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Apply(ctx, first, agent.Action{Op: "click", X: 65, Y: 647}); err != nil {
		t.Fatal(err)
	}
	changed, err := l.Capture(ctx, agent.DefaultEdge)
	if err != nil || changed.Equal(first) {
		t.Fatal("missing change", err)
	}
	l.Reset()
	after, err := l.Capture(ctx, agent.DefaultEdge)
	if err != nil || after != first || after.Equal(changed) {
		t.Fatal("reset frame mismatch", err)
	}
	small, err := l.Capture(ctx, 640)
	if err != nil || small.Pixels().Bounds().Dx() != 640 || small.Equal(after) {
		t.Fatal("wrong edge", err)
	}
	l.Reset()
	after, err = l.Capture(ctx, agent.DefaultEdge)
	if err != nil || after != first {
		t.Fatal("reset reused resized preview", err)
	}
}
