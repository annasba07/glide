package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
)

type form struct {
	fake
	controls  []Field
	writes    []string
	inject    string
	readCount int
}

func digest(value string) [32]byte { return sha256.Sum256([]byte(value)) }

func newForm() *form {
	return &form{controls: []Field{
		{Label: "City", Identity: "f1", Bounds: image.Rect(0, 0, 7, 2), Digest: digest("old value")},
		{Label: "Name", Identity: "f2", Bounds: image.Rect(0, 2, 7, 4), Digest: digest("")},
		{Label: "Item", Identity: "f3", Bounds: image.Rect(0, 5, 7, 7), Digest: digest("Camera")},
	}}
}

func (d *form) Synchronous() bool { return true }
func (d *form) Fields(ctx context.Context, f *Frame, labels []string) ([]Field, error) {
	d.readCount++
	var result []Field
	for _, label := range labels {
		for _, field := range d.controls {
			if strings.EqualFold(label, field.Label) {
				result = append(result, field)
			}
		}
	}
	return result, ctx.Err()
}
func (d *form) ReplaceField(ctx context.Context, f *Frame, group []Field, index int, value string) error {
	var labels []string
	for _, field := range group {
		labels = append(labels, field.Label)
	}
	fresh, err := d.Fields(ctx, f, labels)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(group) || !slices.Equal(fresh, group) {
		return ErrStale
	}
	for i, el := range d.controls {
		if el != group[index] {
			continue
		}
		d.writes = append(d.writes, el.Label)
		d.version++
		d.controls[i].Digest = digest(value)
		switch d.inject {
		case "ignore":
			d.controls[i].Digest = el.Digest
		case "other":
			d.controls[1].Digest = digest("autofill")
		case "trim":
			d.controls[i].Digest = digest(strings.TrimSpace(value))
		case "swap":
			d.controls[i].Identity = "replaced"
		case "removed":
			d.controls = d.controls[:1]
		case "interrupted":
			return context.Canceled
		}
		return nil
	}
	return ErrStale
}

const formTask = `fill "City" with " 京都 " then fill "Name" with "New then later" then fill "Item" with "Camera"`

func TestNamedEditsLocalOnly(t *testing.T) {
	for _, mode := range []Mode{Assist, Review, Guide} {
		d := newForm()
		prompts := 0
		res, err := Run(t.Context(), d, next(func(context.Context, Request) (Action, error) {
			t.Fatal("field data sent to provider")
			return Action{}, ErrInvalid
		}), formTask, Options{Mode: mode}, Hooks{
			Confirm: func(_ context.Context, e Event) bool {
				prompts++
				if e.Step != prompts || e.Action == nil || e.Action.Op != "fill" || e.Label != e.Action.Field || e.Source != "field" || e.LocalSteps != 3 || e.Frame == nil {
					t.Fatalf("bad edit preview %+v", e)
				}
				return true
			},
			Notify: func(e Event) {
				data, _ := json.Marshal(e)
				if strings.Contains(string(data), "old value") || strings.Contains(string(data), "f1") {
					t.Fatal("exposed old value or identity")
				}
			},
		})
		if err != nil || res.Stats.Requests != 0 || d.applied != 0 {
			t.Fatal(res, err)
		}
		if mode == Guide {
			if res.State != "suggested" || prompts != 0 || len(d.writes) != 0 || res.Message != `fill "City" with " 京都 "` {
				t.Fatal(res, prompts, d.writes)
			}
			continue
		}
		if res.State != "done" || prompts != 2 || res.Stats.Verified != 2 || res.Stats.Applied != 2 || strings.Join(d.writes, ",") != "City,Name" ||
			d.controls[0].Digest != digest(" 京都 ") || d.controls[1].Digest != digest("New then later") || d.controls[2].Digest != digest("Camera") {
			t.Fatal(res, prompts, d.writes)
		}
		again, err := Run(t.Context(), d, nil, formTask, Options{Mode: mode}, Hooks{})
		if err != nil || again.State != "done" || again.Stats.Applied != 0 || len(d.writes) != 2 {
			t.Fatal(again, err)
		}
	}
}

func TestFieldGuards(t *testing.T) {
	for _, scenario := range []string{"missing", "duplicate", "hidden", "no identity", "clip", "overlap", "move", "identity", "alias", "concurrent", "screen", "unsupported", "denied", "stopped"} {
		t.Run(scenario, func(t *testing.T) {
			d := newForm()
			var target Target = d
			switch scenario {
			case "missing":
				d.controls = d.controls[:2]
			case "duplicate":
				d.controls = append(d.controls, d.controls[0])
			case "hidden":
				d.controls[0].Bounds = image.Rectangle{}
			case "no identity":
				d.controls[0].Identity = ""
			case "clip":
				d.controls[0].Bounds = image.Rect(0, 0, 9, 9)
			case "overlap":
				d.controls[1].Bounds = d.controls[0].Bounds
			case "alias":
				d.controls[1].Identity = d.controls[0].Identity
			case "unsupported":
				target = &d.fake
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			res, err := Run(ctx, target, nil, formTask, Options{Mode: Assist}, Hooks{Confirm: func(_ context.Context, e Event) bool {
				switch scenario {
				case "move":
					d.controls[1].Bounds = d.controls[1].Bounds.Add(image.Pt(1, 0))
				case "identity":
					d.controls[0].Identity = "other"
				case "screen":
					d.version++
				case "concurrent":
					d.controls[2].Digest = digest("changed while waiting")
				case "stopped":
					cancel()
				case "denied":
					return false
				default:
					t.Fatal("failed to preflight")
				}
				return true
			}})
			if err == nil || len(d.writes) != 0 || d.applied != 0 || res.State == "done" {
				t.Fatal(res, err, d.writes)
			}
		})
	}
}

func TestFieldGroupCheckedAtDispatch(t *testing.T) {
	// Simulate a field whose value changes invisibly after the last
	// capture. The already matching field must still veto a write.
	for _, change := range []bool{true, false} {
		d := newForm()
		res, err := Run(t.Context(), d, nil, formTask, Options{Mode: Review}, Hooks{
			Confirm: yes,
			Notify: func(e Event) {
				if e.Stage == "acting" && change {
					d.controls[2].Digest = digest("changed on activation")
				}
			},
		})
		if change {
			if !errors.Is(err, ErrStale) || len(d.writes) != 0 || res.Stats.Applied != 0 {
				t.Fatal("wrote despite a changed companion", err, d.writes, res)
			}
		} else if err != nil || d.readCount != 5 || res.Stats.Verified != 2 {
			t.Fatal("expected one preflight, two dispatch checks and two readbacks", d.readCount, res, err)
		}
	}
}

type redrawingForm struct {
	*form
	variant string
}

func (d *redrawingForm) Capture(ctx context.Context, edge int) (*Frame, error) {
	switch d.captures {
	case 1:
		d.version++
	case 2:
		switch d.variant {
		case "restored":
			d.version--
		case "unstable":
			d.version++
		case "concurrent":
			d.controls[0].Digest = digest("external edit")
		case "moved":
			d.controls[0].Bounds = d.controls[0].Bounds.Add(image.Pt(1, 0))
		}
	case 3:
		if d.variant == "again" {
			d.version++
		}
	}
	return d.form.Capture(ctx, edge)
}

func TestNamedFieldRedrawInvalidatesApproval(t *testing.T) {
	for _, variant := range []string{"stable", "restored", "decline", "again", "unstable", "concurrent", "moved", "disabled"} {
		t.Run(variant, func(t *testing.T) {
			d := &redrawingForm{form: newForm(), variant: variant}
			var previews []*Frame
			res, err := Run(t.Context(), d, nil, `fill "City" with "Valencia"`, Options{Mode: Review, Replan: variant != "disabled"}, Hooks{
				Confirm: func(_ context.Context, e Event) bool {
					if len(d.writes) != 0 || e.Action == nil || e.Action.Field != "City" || e.Action.Text != "Valencia" {
						t.Fatal("edit before confirmation or target changed")
					}
					previews = append(previews, e.Frame)
					return len(previews) == 1 || variant != "decline"
				},
			})
			confirmations, writes, want := 1, 0, ErrStale
			switch variant {
			case "stable", "restored":
				confirmations, writes, want = 2, 1, nil
			case "decline":
				confirmations, want = 2, ErrRejected
			case "again":
				confirmations = 2
			}
			if !errors.Is(err, want) || len(previews) != confirmations || res.Stats.Refreshes != confirmations-1 ||
				len(d.writes) != writes || res.Stats.Verified != writes || res.Stats.Applied != writes || res.Stats.Requests != 0 {
				t.Fatal(res, err, d.writes, len(previews))
			}
			if len(previews) == 2 && (previews[0].Equal(previews[1]) != (variant == "restored")) {
				t.Fatal("wrong refreshed preview")
			}
		})
	}
}

type laggingForm struct {
	*form
	remaining int
}

func (d *laggingForm) Synchronous() bool { return false }
func (d *laggingForm) Fields(ctx context.Context, f *Frame, labels []string) ([]Field, error) {
	got, err := d.form.Fields(ctx, f, labels)
	if err == nil && len(d.writes) != 0 && d.remaining > 0 {
		d.remaining--
		got[0].Digest = digest("old value")
	}
	return got, err
}

func TestFieldReadbackMayLagWithoutRepeatingTheEdit(t *testing.T) {
	for _, lag := range []int{0, 1, 2} {
		d := &laggingForm{form: newForm(), remaining: lag}
		r, err := Run(t.Context(), d, nil, `fill "City" with "Valencia"`, Options{Mode: Review}, Hooks{Confirm: yes})
		if err != nil || r.Stats.Verified != 1 || r.Stats.Applied != 1 || len(d.writes) != 1 || r.Stats.Captures != 3+lag {
			t.Fatal(lag, r.Stats, err, d.writes)
		}
	}
}

func TestFieldEffectsStopOnMismatch(t *testing.T) {
	for _, inject := range []string{"ignore", "other", "swap", "trim", "removed", "interrupted"} {
		t.Run(inject, func(t *testing.T) {
			d := newForm()
			d.inject = inject
			res, err := Run(t.Context(), d, nil, formTask, Options{Mode: Review, Replan: true}, Hooks{Confirm: yes})
			if err == nil || res.State == "done" || len(d.writes) != 1 || d.applied != 0 || res.Stats.Verified != 0 || res.Stats.Replans != 0 {
				t.Fatal(res, err, d.writes)
			}
		})
	}
}

func TestFillGrammar(t *testing.T) {
	if cmds, err := Commands("Fill the table using formulas.", Review); err != nil || cmds != nil {
		t.Fatal("natural request was shadowed", cmds, err)
	}
	for _, bad := range []string{"fill", `fill City with "secret"`, `fill "" with "new"`, `fill "name" with ""`, `fill "City" "Kyoto"`, `fill "A" with "one" then fill "a" with "two"`, `fill "A" with "one" then click OK`, `type "one" then fill "Test" with "two"`, `fill "A" with "x" and send`, `fill "a" with "a\n"`, `fill "one" with "bad\ud800"`, `fill "a" with "` + strings.Repeat("x", MaxText+1) + `"`} {
		if _, err := Commands(bad, Review); err == nil {
			t.Fatalf("did not fail locally %q", bad)
		}
	}
	d := newForm()
	a := Action{Op: "fill", Field: "City", Text: "x"}
	if _, err := Run(t.Context(), d, propose(a), "go", Options{Mode: Review}, Hooks{Confirm: yes}); !errors.Is(err, ErrInvalid) || len(d.writes) != 0 {
		t.Fatal("model field edit", err)
	}
	if _, err := ParseProposal(`{"op":"fill","field":"City","text":"x"}`); err == nil {
		t.Fatal("model field proposal allowed")
	}
	if _, err := json.Marshal(d.controls); err != nil {
		t.Fatal(err)
	}
	if data, _ := json.Marshal(d.controls[0]); string(data) != "{}" {
		t.Fatal("field data serialized")
	}
}

type alternateForm struct {
	fake
	view  FieldTarget
	err   error
	opens int
}

func (d *alternateForm) FieldView(ctx context.Context) (FieldTarget, error) {
	d.opens++
	return d.view, d.err
}

func TestFieldViewScope(t *testing.T) {
	const task = `fill "City" with "Kyoto"`
	v := newForm()
	d := &alternateForm{view: v}
	r, err := Run(t.Context(), d, nil, task, Options{Mode: Review}, Hooks{Confirm: yes})
	if err != nil || r.Stats.Verified != 1 || d.opens != 1 || d.captures != 0 || v.captures != 3 || len(v.writes) != 1 {
		t.Fatal("wrong field target", r, err, d.opens, d.captures, v.captures)
	}
	r, err = Run(t.Context(), d, nil, "scroll down", Options{Mode: Guide}, Hooks{})
	if err != nil || r.State != "suggested" || d.captures != 1 || d.opens != 1 || v.captures != 3 {
		t.Fatal("coordinate action reused the field view", r, err)
	}
	for _, want := range []error{ErrStale, ErrField} {
		d := &alternateForm{}
		if want == ErrStale {
			d.err = want
		}
		_, err := Run(t.Context(), d, nil, task, Options{Mode: Review}, Hooks{Confirm: yes})
		if !errors.Is(err, want) || d.captures != 0 || d.opens != 1 {
			t.Fatal("changed view fell back to the original window", err)
		}
	}
}

type unavailableAfterWrite struct{ *form }

func (d *unavailableAfterWrite) Capture(ctx context.Context, edge int) (*Frame, error) {
	if len(d.writes) != 0 {
		return nil, ErrStale
	}
	return d.form.Capture(ctx, edge)
}

func TestFieldVerificationBoundaryOnCaptureError(t *testing.T) {
	d := &unavailableAfterWrite{newForm()}
	var stages []string
	r, err := Run(t.Context(), d, nil, `fill "Name" with "Ada"`, Options{Mode: Review}, Hooks{
		Confirm: yes, Notify: func(e Event) {
			if e.Stats.Applied != 0 {
				stages = append(stages, e.Stage)
			}
		},
	})
	if !errors.Is(err, ErrStale) || r.Stats.Verified != 0 || len(d.writes) != 1 || strings.Join(stages, ",") != "applied,verifying,interrupted" {
		t.Fatal("missing focus restoration or extra write", stages, err, r)
	}
}
