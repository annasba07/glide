package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestProposal(t *testing.T) {
	for raw, want := range map[string]string{
		`{"op":"click","y":0,"x":1000}`:                                   "click 1000 0",
		`{"op":"drag","x":1,"y":2,"x2":0,"y2":0}`:                         "drag 1 2 0 0",
		`{"op":"scroll","x":5,"y":9,"n":-2}`:                              "scroll 5 9 -2",
		`{"op":"wait","ms":2000}`:                                         "wait 2000",
		`{"op":"key","text":"mod+f"}`:                                     "key mod+f",
		`{"op":"type","text":"東京"}`:                                       `type "東京"`,
		`{"op":"locate","text":"Home city"}`:                              `locate "Home city"`,
		`{"op":"set","on":["Wi-Fi","Café"],"off":["Sync"],"then":"stop"}`: `set ["+Wi-Fi","+Café","-Sync"]`,
		`{"op":"set","on":[],"off":["Mail"],"then":"continue"}`:           `adjust ["-Mail"]`,
	} {
		got, err := ParseProposal(raw)
		if err != nil || got.String() != want {
			t.Errorf("%s: got %v %v", raw, got, err)
		}
	}
	for _, bad := range []string{
		"", "click 1 2", "null", `["click",1,2]`, `{"op":"click","x":0}`,
		`{"op":"click","x":0,"y":null}`, `{"op":"click","x":"1","y":4}`,
		`{"op":"click","x":5.0,"y":1}`, `{"op":"click","x":1e2,"y":2}`, `{"op":"click","x":1001,"y":2}`,
		`{"op":"click","x":0,"y":0,"next":"submit"}`, `{"op":"click","x":0,"y":0} {"op":"key","text":"enter"}`,
		`{"op":"click","X":0,"y":0}`, `{"op":"click","x":0,"x":4,"y":0}`,
		`{"op":"done","\u006fp":"key","text":"enter"}`, `{"op":"type","text":"a\nb"}`,
		`{"op":"key","text":"alt+f4"}`, `{"op":"locate","text":"\ud800"}`,
		`{"op":"set","on":["Camera"],"off":["CAMERA"],"then":"stop"}`,
		`{"op":"set","on":["Camera","camera"],"off":[],"then":"stop"}`,
		`{"op":"set","on":[],"off":[],"then":"stop"}`,
		`{"op":"set","on":["Camera"],"off":null,"then":"stop"}`,
		`{"op":"set","on":[null],"off":[],"then":"stop"}`,
		`{"op":"set","on":["Camera"],"off":[],"then":"save"}`,
		`{"op":"set","on":["Camera"],"off":[],"then":"stop","apply":true}`,
		`{"op":"label","text":"Save"}`, strings.Repeat(" ", MaxLine) + `{"op":"wait","ms":50}`,
	} {
		if got, err := ParseProposal(bad); err == nil {
			t.Errorf("accepted %q as %v", bad, got)
		}
	}
}

func FuzzProposal(f *testing.F) {
	f.Add(`{"op":"click","x":1,"y":2}`)
	f.Add(`{"op":"set","on":["Bluetooth"],"off":[],"then":"stop"}`)
	f.Add(`{"op":"done","text":"ok"}`)
	f.Fuzz(func(t *testing.T, raw string) {
		if a, err := ParseProposal(raw); err == nil && a.Validate() != nil {
			t.Fatalf("invalid proposal %+v", a)
		}
	})
}

func TestAskHasNoDispatchPath(t *testing.T) {
	goal, _ := States("+Camera")
	for _, a := range []Action{{Op: "click"}, {Op: "locate", Text: "Save"}, {Op: "wait", Amount: 100}, {Op: "key", Text: "enter"}, {Op: "type", Text: "typed"}, {Op: "scroll", Amount: 1}, goal} {
		for _, task := range []string{"Please list what's packed", "scroll down", "/click 1 2", `check "Camera"`, "type abc", "click a then click b"} {
			d := &fake{}
			planner := next(func(ctx context.Context, r Request) (Action, error) {
				if !r.ReadOnly || r.Task != task || len(r.History) != 0 {
					t.Fatalf("wrong request %+v", r)
				}
				return a, nil
			})
			res, err := Run(t.Context(), d, planner, task, Options{Mode: Ask, Replan: true}, Hooks{Confirm: func(context.Context, Event) bool { t.Fatal("approval requested in Ask"); return true }})
			if !errors.Is(err, ErrReadOnly) || d.applied != 0 || d.captures != 1 || res.Stats.Requests != 1 {
				t.Fatal(task, a, res, err)
			}
		}
	}
	if _, e := Run(t.Context(), &fake{}, nil, "scroll down", Options{Mode: Ask}, Hooks{}); !errors.Is(e, ErrNoPlanner) {
		t.Fatal(e)
	}
}

func TestAssistStillApprovesModelNavigation(t *testing.T) {
	d := &fake{}
	p := next(func(context.Context, Request) (Action, error) { return Action{Op: "scroll", Amount: 2}, nil })
	_, err := Run(t.Context(), d, p, "look for the next page", Options{Mode: Assist}, Hooks{})
	if !errors.Is(err, ErrRejected) || d.applied != 0 {
		t.Fatal(d, err)
	}
}

func TestStaleProposalReplannedOnce(t *testing.T) {
	for _, scenario := range []string{"accept", "decline", "stale twice", "limit"} {
		t.Run(scenario, func(t *testing.T) {
			d := &fake{staleAt: 2, changed: true}
			requests, approvals := 0, 0
			opts := Options{Mode: Review, Replan: true}
			if scenario == "limit" {
				opts.Steps = 1
			}
			p := next(func(_ context.Context, r Request) (Action, error) {
				requests++
				if requests == 1 {
					return Action{Op: "click", X: 10}, nil
				}
				if requests == 2 {
					if !r.Replanned || len(r.History) > 0 || r.Frame.Pixels().Pix[0] != 1 {
						t.Fatal("old action or preview reused")
					}
					return Action{Op: "click", X: 600}, nil
				}
				if r.Replanned || len(r.History) != 1 || r.History[0].X != 600 {
					t.Fatal("incorrect execution history")
				}
				return Action{Op: "done", Text: "ok"}, nil
			})
			res, err := Run(t.Context(), d, p, "perform task", opts, Hooks{Confirm: func(_ context.Context, ev Event) bool {
				approvals++
				if approvals == 2 && scenario == "stale twice" {
					d.version++
				}
				return approvals == 1 || scenario != "decline"
			}})
			if scenario == "limit" {
				if !errors.Is(err, ErrStale) || d.applied != 0 || res.Stats.Replans != 0 || approvals != 1 {
					t.Fatal(res, err)
				}
				return
			}
			if res.Stats.Replans != 1 || approvals != 2 {
				t.Fatal(res, err, approvals)
			}
			switch scenario {
			case "accept":
				if err != nil || d.applied != 1 || requests != 3 {
					t.Fatal(res, err)
				}
			case "decline":
				if !errors.Is(err, ErrRejected) || d.applied != 0 {
					t.Fatal(res, err)
				}
			default:
				if !errors.Is(err, ErrStale) || d.applied != 0 {
					t.Fatal(res, err)
				}
			}
		})
	}
}
