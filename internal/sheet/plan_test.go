package sheet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func table() Snapshot {
	return Snapshot{Sheet: "Stock", X: 24, Y: 8,
		Inputs: [][]string{{" PRICE ", "Amount", "Item", "units"}, {"2.25", "", "Marker", "3"}, {"4.5", "", "Ink", "2"}, {"", "", "Total", ""}},
		Values: [][]any{{" PRICE ", "Amount", "Item", "units"}, {2.25, "", "Marker", 3.0}, {4.5, "", "Ink", 2.0}, {"", "", "Total", ""}},
	}
}

func apply(s Snapshot, e Edit) {
	s.Inputs[e.Row][e.Column] = e.Formula
	s.Values[e.Row][e.Column] = float64(e.Cents) / 100
}

func TestInventory(t *testing.T) {
	for _, total := range []bool{false, true} {
		s := table()
		p, err := prepare(table(), total)
		if err != nil {
			t.Fatal(err)
		}
		want := []Edit{{1, 1, "Z10", "=AB10*Y10", 675}, {2, 1, "Z11", "=AB11*Y11", 900}}
		if total {
			want = append(want, Edit{3, 1, "Z12", "=SUM(Z10:Z11)", 1575})
		}
		for _, e := range want {
			if len(p.edits) == 0 || p.edits[0] != e {
				t.Fatal(p.edits, e)
			}
			if err := p.check(s, false); err != nil {
				t.Fatal(err)
			}
			apply(s, e)
			if err := p.check(s, true); err != nil {
				t.Fatal(err)
			}
		}
		if len(p.edits) > 0 {
			t.Fatal(p.edits)
		}
		again, err := prepare(s, total)
		if err != nil || len(again.edits) > 0 {
			t.Fatal("duplicate assignment", err)
		}
	}
}

func TestPlanGuards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Snapshot)
	}{
		{"invalid extent", func(s *Snapshot) { s.X = 16381 }},
		{"invalid row", func(s *Snapshot) { s.Y = -1 }},
		{"ragged", func(s *Snapshot) { s.Values[0] = s.Values[0][:2] }},
		{"too many rows", func(s *Snapshot) { s.Inputs = make([][]string, 67) }},
		{"missing", func(s *Snapshot) { s.Inputs[0][0] = "Price2" }},
		{"duplicate", func(s *Snapshot) { s.Values[0][0] = "Amount"; s.Inputs[0][0] = "Amount" }},
		{"wrong item", func(s *Snapshot) { s.Values[1][2] = "Total"; s.Inputs[1][2] = "Total" }},
		{"source formula", func(s *Snapshot) { s.Inputs[1][3] = "=3" }},
		{"source text", func(s *Snapshot) { s.Values[2][3] = "2" }},
		{"fractional units", func(s *Snapshot) { s.Values[1][3] = 1.5; s.Inputs[1][3] = "1.5" }},
		{"fractional cents", func(s *Snapshot) { s.Values[1][0] = 0.019; s.Inputs[1][0] = "0.019" }},
		{"numeric mismatch", func(s *Snapshot) { s.Values[1][3] = 3.01 }},
		{"external", func(s *Snapshot) { s.Inputs[1][2] = "=X"; s.Values[1][2] = "=X" }},
		{"occupied total", func(s *Snapshot) { s.Inputs[3][1] = "1575" }},
		{"wrong formula", func(s *Snapshot) { s.Inputs[2][1] = "=9"; s.Values[2][1] = 9.0 }},
		{"unverified formula", func(s *Snapshot) { s.Inputs[2][1] = "=AB11*Y11"; s.Values[2][1] = 10.0 }},
		{"malformed value", func(s *Snapshot) { s.Values[2][2] = map[string]int{"x": 2} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := table()
			tc.change(&s)
			if _, err := prepare(s, true); err == nil {
				t.Fatal("accepted unsafe table")
			}
		})
	}
}

func TestChangedDuringReviewOrReadback(t *testing.T) {
	for _, name := range []string{"moved", "renamed", "collateral", "source", "formula", "blank", "number", "value only", "truncated"} {
		for _, after := range []bool{false, true} {
			s := table()
			p, err := prepare(table(), true)
			if err != nil {
				t.Fatal(err)
			}
			if after {
				apply(s, p.edits[0])
			}
			switch name {
			case "moved":
				s.Y++
			case "renamed":
				s.Sheet = "Other"
			case "collateral":
				s.Inputs[2][2] = "replaced"
			case "source":
				s.Values[1][0] = 5.0
			case "formula":
				s.Inputs[1][1] = "=6.75"
			case "blank":
				if !after {
					continue
				}
				s.Inputs[1][1] = ""
				s.Values[1][1] = ""
			case "number":
				s.Values[1][1] = 6.74
			case "value only":
				s.Inputs[1][1] = "6.75"
				s.Values[1][1] = 6.75
			case "truncated":
				s.Values = nil
			}
			if err := p.check(s, after); err == nil {
				t.Fatal(name, after)
			}
		}
	}
}

func TestProtocol(t *testing.T) {
	s := table()
	p, _ := prepare(table(), false)
	var input, output bytes.Buffer
	send := func(phase string) {
		if err := json.NewEncoder(&input).Encode(request{phase, s}); err != nil {
			t.Fatal(err)
		}
	}
	send("start")
	for _, e := range p.edits {
		send("approved")
		apply(s, e)
		send("applied")
	}
	if err := Serve(t.Context(), &input, &output, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "Marker") {
		t.Fatal("leaked cell text")
	}
	d := json.NewDecoder(&output)
	for _, stage := range []string{"review", "apply", "review", "apply", "verified"} {
		var r response
		if d.Decode(&r) != nil || r.Phase != stage {
			t.Fatal(stage, r)
		}
	}
	s = table()
	input.Reset()
	output.Reset()
	send("start")
	s.Inputs[1][2] = "changed"
	send("approved")
	if err := Serve(t.Context(), &input, &output, true); !errors.Is(err, errChanged) || strings.Contains(output.String(), `"apply"`) {
		t.Fatal(err, output.String())
	}
	for _, bad := range []string{"{}", `{"phase":"start","extra":"private"}`, strings.Repeat("x", 1<<20)} {
		output.Reset()
		if err := Serve(t.Context(), strings.NewReader(bad), &output, true); err == nil || strings.Contains(output.String(), "private") {
			t.Fatal("malformed stream", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Serve(ctx, &input, &output, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func BenchmarkPlanAndVerify(b *testing.B) {
	for b.Loop() {
		s := table()
		p, _ := prepare(table(), true)
		for len(p.edits) > 0 {
			if err := p.check(s, false); err != nil {
				b.Fatal(err)
			}
			apply(s, p.edits[0])
			if err := p.check(s, true); err != nil {
				b.Fatal(err)
			}
		}
	}
}
