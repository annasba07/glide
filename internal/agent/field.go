package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"strings"
	"time"
)

// Field is an observation local to a single run. The previous value stays
// inside the accessibility adapter. Its fingerprint never goes to the UI,
// the model, the action history or a log.
type Field struct {
	Label    string            `json:"-"`
	Identity string            `json:"-"`
	Bounds   image.Rectangle   `json:"-"`
	Digest   [sha256.Size]byte `json:"-"`
}

// FieldTarget must read only the requested, unique, enabled non-password
// text fields, in request order. After activation ReplaceField must compare
// the entire ordered snapshot, including skipped fields, against fresh state.
// Only the indexed value may be assigned, once. No keyboard fallback.
type FieldTarget interface {
	Target
	Fields(context.Context, *Frame, []string) ([]Field, error)
	ReplaceField(context.Context, *Frame, []Field, int, string) error
}

// A platform can expose the content area of a native form as its own
// target. Only an all-field local run can select it, before the first image.
// The view shares the original window lifetime and can never plan clicks.
type fieldViewer interface {
	FieldView(context.Context) (FieldTarget, error)
}

var (
	ErrField      = errors.New("could not verify a unique, editable, non-password text field in this window")
	errFillSyntax = errors.New(`use fill "Field name" with "new text" for a local replacement`)
)

func parseFill(tail string) (Action, error) {
	a := Action{Op: "fill"}
	dec := json.NewDecoder(strings.NewReader(tail))
	if dec.Decode(&a.Field) != nil {
		return Action{}, errFillSyntax
	}
	keyword, rest, ok := strings.Cut(strings.TrimSpace(tail[dec.InputOffset():]), " ")
	if !ok || !strings.EqualFold(keyword, "with") ||
		json.Unmarshal([]byte(rest), &a.Text) != nil || a.Validate() != nil {
		return Action{}, errFillSyntax
	}
	return a, nil
}

type fieldPlan struct {
	labels []string
	expect []Field
	index  int
	digest [sha256.Size]byte
}

func (p *fieldPlan) snapshot(ctx context.Context, t Target, f *Frame) ([]Field, error) {
	reader, ok := t.(FieldTarget)
	if !ok {
		return nil, ErrField
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	actual, err := reader.Fields(ctx, f, slices.Clone(p.labels))
	if err != nil {
		return nil, err
	}
	if len(actual) != len(p.labels) {
		return nil, ErrField
	}
	for i, field := range actual {
		if !strings.EqualFold(field.Label, p.labels[i]) || field.Identity == "" ||
			field.Bounds.Empty() || !field.Bounds.In(f.Screen) || field.Digest == [sha256.Size]byte{} {
			return nil, ErrField
		}
		for _, prev := range actual[:i] {
			if prev.Identity == field.Identity || prev.Bounds.Overlaps(field.Bounds) {
				return nil, ErrLabelAmbiguous
			}
		}
	}
	return slices.Clone(actual), ctx.Err()
}

func (p *fieldPlan) check(ctx context.Context, t Target, f *Frame, after bool) error {
	actual, err := p.snapshot(ctx, t, f)
	if err != nil {
		return err
	}
	if slices.Equal(actual, p.expect) {
		if after {
			return errPending
		}
		return nil
	}
	if !after {
		return ErrStale
	}
	if actual[p.index].Digest != p.digest {
		return ErrEffect
	}
	actual[p.index].Digest = p.expect[p.index].Digest
	if !slices.Equal(actual, p.expect) {
		return ErrEffect
	}
	p.expect[p.index].Digest = p.digest
	return nil
}

// runFields preflights the whole batch before any change. Recheck every
// requested field after each write, including fields that already matched.
func (r *run) runFields(res *Result) error {
	p := &fieldPlan{}
	for _, a := range r.commands {
		if a.Op != "fill" || a.Validate() != nil {
			return ErrInvalid
		}
		p.labels = append(p.labels, a.Field)
	}
	r.fields = p
	r.source = "field"
	r.notify("locating", nil)
	start := time.Now()
	view, err := p.snapshot(r.ctx, r.target, r.frame)
	r.planningTime(start)
	if err != nil {
		return err
	}
	p.expect = view
	for i, a := range r.commands {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		p.index = i
		p.digest = sha256.Sum256([]byte(a.Text))
		if p.expect[i].Digest == p.digest {
			continue
		}
		r.step = i + 1
		r.label = a.Field
		if r.opts.Mode == Guide {
			r.notify("suggested", &a)
			res.State, res.Message = "suggested", a.String()
			return nil
		}
		if _, err := r.dispatch(a); err != nil {
			return err
		}
		if err := r.observe(a, false); err != nil {
			r.notify("interrupted", nil)
			return err
		}
		res.Stats.Verified++
	}
	r.notify("observed", nil)
	res.State, res.Message = "done", "Verified the requested field values."
	if res.Stats.Applied == 0 {
		res.Message = "The requested field values already match."
	}
	return nil
}
