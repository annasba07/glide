package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestLocalCommands(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"Scroll down then click Search", []string{"scroll 500 500 3", `label "Search"`}},
		{"Click Camera, AND THEN click Headphones.", []string{`label "Camera"`, `label "Headphones"`}},
		{`click "Save and then return" then type "Print then go" then press enter`, []string{`label "Save and then return"`, `type "Print then go"`, "key enter"}},
		{`Click "Mix \"A\" then B" then click "then"`, []string{`label "Mix \"A\" then B"`, `label "then"`}},
		{`type "Kyōto" then press enter`, []string{`type "Kyōto"`, "key enter"}},
		{"Type this then delete it", []string{`type "this then delete it"`}},
		{"click Search then type Go then press Enter", []string{`label "Search"`, `type "Go then press Enter"`}},
		{`/type "scroll down then page up"`, []string{`type "scroll down then page up"`}},
		{"find my camera then explain the price", nil},
		{"click Search and open the first result", nil},
	} {
		steps, err := LocalCommands(tc.text)
		if err != nil {
			t.Errorf("%q: %v", tc.text, err)
			continue
		}
		var got []string
		for _, step := range steps {
			got = append(got, step.String())
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %q want %q", tc.text, got, tc.want)
		}
	}
}

func TestRejectBeforeFirstAction(t *testing.T) {
	for _, task := range []string{
		"Click Camera then", "scroll down then press alt+f4", "press enter then /click 1 2",
		`click "Search" then type "bad`, "zoom in then describe this", "click Search then click " + strings.Repeat("A", 121),
		strings.Repeat("scroll up then ", maxLocalSteps) + "zoom in",
		"press tab then scroll down then next tab",
	} {
		d := &fake{changed: true}
		_, err := Run(t.Context(), d, next(clickPlanner), task, Options{Mode: Assist, Steps: 2}, Hooks{Confirm: yes})
		if err == nil || d.captures != 0 || d.applied != 0 {
			t.Errorf("started partial task %q: %v %+v", task, err, d)
		}
	}
}

func TestLocalStepsAreIndependent(t *testing.T) {
	const task = "scroll down then page down"
	for _, tc := range []struct {
		name                             string
		mode                             Mode
		changed                          bool
		approve, applied, prompts, stale int
		want                             error
	}{
		{"guide", Guide, true, 2, 0, 0, 0, nil},
		{"assist still reviews", Assist, true, 2, 2, 2, 0, nil},
		{"review step declined", Review, true, 1, 1, 2, 0, ErrRejected},
		{"second confirmation stale", Review, true, 2, 1, 2, 5, ErrStale},
		{"first confirmation missing", Assist, true, 0, 0, 1, 0, ErrRejected},
		{"no change", Review, false, 2, 1, 1, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &fake{changed: tc.changed, staleAt: tc.stale}
			prompts := 0
			r, err := Run(t.Context(), d, next(clickPlanner), task, Options{Mode: tc.mode}, Hooks{
				Confirm: func(ctx context.Context, e Event) bool {
					prompts++
					if e.LocalSteps != 2 || e.Step != prompts || e.Frame.Pixels().Pix[0] != byte(prompts-1) {
						t.Error("wrong prompt or frame", e)
					}
					return prompts <= tc.approve
				},
			})
			if !tc.changed {
				if err == nil || !strings.Contains(err.Error(), "no visible change") {
					t.Error("continued after no change", err)
				}
			} else if !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
			if prompts != tc.prompts || d.applied != tc.applied || r.Stats.Requests != 0 || r.Stats.Applied != tc.applied {
				t.Fatal(r, err, prompts, d)
			}
		})
	}
}

func FuzzLocalCommands(f *testing.F) {
	for _, s := range []string{`click "Save then close" then click "OK"`, "Type this then scroll", "page up then scroll down", "zoom out, and THEN press enter", "click ☀ then"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !CleanText(s, MaxTask) {
			return
		}
		steps, err := LocalCommands(s)
		if len(steps) > maxLocalSteps || (err != nil && len(steps) > 0) {
			t.Fatalf("invalid sequence %q", s)
		}
		for _, a := range steps {
			if a.Op == "label" {
				if !CleanText(a.Text, 120) {
					t.Fatal("invalid label")
				}
			} else if a.Validate() != nil {
				t.Fatalf("invalid action %v", a)
			}
		}
	})
}
