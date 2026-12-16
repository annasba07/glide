package agent

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// ParseProposal accepts one complete typed object. Unlike unmarshalling
// directly into a struct, reject duplicate keys, case aliases and fields
// from other operations. No omitted or null coordinate becomes a zero click.
func ParseProposal(line string) (Action, error) {
	if len(line) > MaxLine || !utf8.ValidString(line) || !json.Valid([]byte(line)) {
		return Action{}, ErrInvalid
	}
	d := json.NewDecoder(strings.NewReader(line))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return Action{}, ErrInvalid
	}
	var fields [5]string
	var raw [5]json.RawMessage
	n := 0
	for d.More() {
		if n == len(fields) {
			return Action{}, ErrInvalid
		}
		k, err := d.Token()
		key, ok := k.(string)
		if err != nil || !ok {
			return Action{}, ErrInvalid
		}
		for _, previous := range fields[:n] {
			if key == previous {
				return Action{}, ErrInvalid
			}
		}
		if d.Decode(&raw[n]) != nil || string(raw[n]) == "null" {
			return Action{}, ErrInvalid
		}
		fields[n] = key
		n++
	}
	get := func(name string, out any) bool {
		for i, k := range fields[:n] {
			if k == name {
				return json.Unmarshal(raw[i], out) == nil
			}
		}
		return false
	}
	var a Action
	if !get("op", &a.Op) {
		return Action{}, ErrInvalid
	}
	valid := false
	switch a.Op {
	case "set":
		var on, off []string
		var then string
		if n != 4 || !get("on", &on) || !get("off", &off) || !get("then", &then) || (then != "stop" && then != "continue") || len(on)+len(off) > maxGoals {
			return Action{}, ErrInvalid
		}
		for i := range on {
			on[i] = "+" + on[i]
		}
		for i := range off {
			off[i] = "-" + off[i]
		}
		goal, err := States(append(on, off...)...)
		if then == "continue" {
			goal.Op = "adjust"
		}
		return goal, err
	case "type", "locate", "key", "done", "ask":
		valid = n == 2 && get("text", &a.Text) && !strings.ContainsRune(a.Text, '\uFFFD')
	case "wait":
		valid = n == 2 && get("ms", &a.Amount)
	case "click", "double", "right", "drag", "scroll":
		valid = get("x", &a.X) && get("y", &a.Y)
		switch a.Op {
		case "drag":
			valid = valid && n == 5 && get("x2", &a.X2) && get("y2", &a.Y2)
		case "scroll":
			valid = valid && n == 4 && get("n", &a.Amount)
		default:
			valid = valid && n == 3
		}
	}
	if !valid || a.Validate() != nil {
		return Action{}, ErrInvalid
	}
	return a, nil
}
