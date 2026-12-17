// Package agent contains the bounded, window-scoped computer-use loop.
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxText = 512
	MaxTask = 2000
	MaxLine = 4096
	Scale   = 1000
)

// All pointer coordinates are in [0,1000] on both axes. Keyboard actions use
// portable names. "mod" is Command on macOS and Control on Windows.
type Action struct {
	Op     string `json:"op"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	X2     int    `json:"x2,omitempty"`
	Y2     int    `json:"y2,omitempty"`
	Amount int    `json:"amount,omitempty"`
	Text   string `json:"text,omitempty"`
	Field  string `json:"field,omitempty"`
}

func (a Action) Pointer() bool {
	switch a.Op {
	case "click", "double", "right", "drag", "scroll":
		return true
	}
	return false
}

func Point(r image.Rectangle, x, y int) image.Point {
	// Endpoints are inclusive. Mapping 1000 never reaches the next window.
	return image.Pt(r.Min.X+(x*(r.Dx()-1)+500)/Scale, r.Min.Y+(y*(r.Dy()-1)+500)/Scale)
}

func (a Action) String() string {
	switch a.Op {
	case "click", "double", "right":
		return fmt.Sprintf("%s %d %d", a.Op, a.X, a.Y)
	case "scroll":
		return fmt.Sprintf("scroll %d %d %d", a.X, a.Y, a.Amount)
	case "drag":
		return fmt.Sprintf("drag %d %d %d %d", a.X, a.Y, a.X2, a.Y2)
	case "wait":
		return fmt.Sprintf("wait %d", a.Amount)
	case "key":
		return "key " + a.Text
	case "fill":
		label, _ := json.Marshal(a.Field)
		text, _ := json.Marshal(a.Text)
		return fmt.Sprintf("fill %s with %s", label, text)
	case "set", "adjust":
		return a.Op + " " + a.Text
	default:
		b, _ := json.Marshal(a.Text)
		return a.Op + " " + string(b)
	}
}

const Keys = "tab shift+tab enter space backspace delete left right up down home end pageup pagedown mod+a mod+c mod+f mod+z mod+home mod+end mod+plus mod+minus mod+0 ctrl+tab ctrl+shift+tab"

func CleanText(s string, limit int) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit {
		return false
	}
	for _, r := range s {
		// Exclude control sequences, invisible direction overrides and line separators.
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) || (unicode.In(r, unicode.Cf) && r != '\u200d') {
			return false
		}
	}
	return true
}

var ErrInvalid = errors.New("expected one valid command with in-range coordinates, an allowed key or quoted text")

func (a Action) Validate() error {
	if a.Op == "fill" {
		if validLabel(a.Field) && CleanText(a.Text, MaxText) && !strings.ContainsRune(a.Text, '\uFFFD') &&
			a.X == 0 && a.Y == 0 && a.X2 == 0 && a.Y2 == 0 && a.Amount == 0 {
			return nil
		}
		return ErrInvalid
	}
	if a.Field != "" {
		return ErrInvalid
	}
	if a.Pointer() && (a.X < 0 || a.Y < 0 || a.X > Scale || a.Y > Scale) {
		return ErrInvalid
	}
	switch a.Op {
	case "drag":
		if a.X2 >= 0 && a.Y2 >= 0 && a.X2 <= Scale && a.Y2 <= Scale && (a.X != a.X2 || a.Y != a.Y2) {
			return nil
		}
	case "scroll":
		if a.Amount != 0 && a.Amount >= -12 && a.Amount <= 12 {
			return nil
		}
	case "click", "double", "right":
		return nil
	case "set", "adjust":
		_, err := goals(a.Text)
		return err
	case "locate":
		if validLabel(a.Text) {
			return nil
		}
	case "type", "done", "ask":
		if CleanText(a.Text, MaxText) {
			return nil
		}
	case "wait":
		if a.Amount >= 50 && a.Amount <= 2000 {
			return nil
		}
	case "key":
		if a.Text != "" && !strings.Contains(a.Text, " ") && strings.Contains(" "+Keys+" ", " "+a.Text+" ") {
			return nil
		}
	}
	return ErrInvalid
}

// Parse accepts no executable code, nested commands, comments or arbitrary
// chords. It is also used for the deterministic local command path.
func Parse(line string) (Action, error) {
	if len(line) > MaxLine || strings.ContainsAny(line, "\n\r") || !utf8.ValidString(line) {
		return Action{}, ErrInvalid
	}
	op, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
	if !ok {
		return Action{}, ErrInvalid
	}
	a := Action{Op: op}
	rest = strings.TrimSpace(rest)
	switch op {
	case "type", "done", "ask":
		if !strings.HasPrefix(rest, "\"") || json.Unmarshal([]byte(rest), &a.Text) != nil {
			return Action{}, ErrInvalid
		}
	case "key":
		a.Text = rest
	default:
		args := strings.Fields(rest)
		var params []*int
		switch op {
		case "click", "double", "right":
			params = []*int{&a.X, &a.Y}
		case "drag":
			params = []*int{&a.X, &a.Y, &a.X2, &a.Y2}
		case "scroll":
			params = []*int{&a.X, &a.Y, &a.Amount}
		case "wait":
			params = []*int{&a.Amount}
		default:
			return Action{}, ErrInvalid
		}
		if len(args) != len(params) {
			return Action{}, ErrInvalid
		}
		for i, v := range args {
			n, err := strconv.Atoi(v)
			if err != nil {
				return Action{}, ErrInvalid
			}
			*params[i] = n
		}
	}
	if err := a.Validate(); err != nil {
		return Action{}, err
	}
	return a, nil
}

// Instant resolves only unambiguous requests. Anything that looks like an
// invalid explicit command is rejected locally, never forwarded as a prompt.
func Instant(task string) (a Action, local bool, err error) {
	task = strings.TrimSpace(task)
	// Slash commands already use the exact grammar. Preserve quoted content.
	if strings.HasPrefix(task, "/") {
		a, err = Parse(task[1:])
		return a, true, err
	}
	lower := strings.ToLower(task)
	// A fill is an explicit, local-only replacement. Never forward an
	// invalid quoted field command (which may contain private text) to a model.
	if lower == "fill" || strings.HasPrefix(lower, "fill ") && strings.Contains(task, "\"") {
		a, err = parseFill(task[4:])
		return a, true, err
	}
	// Only fully quoted commands opt into local state changes or OCR.
	// Keep free-form questions and instructions out of this grammar.
	if verb, tail, ok := strings.Cut(task, " "); ok && strings.HasPrefix(strings.TrimSpace(tail), "\"") {
		v := strings.ToLower(verb)
		if v == "check" || v == "uncheck" || v == "find" {
			var label string
			if json.Unmarshal([]byte(tail), &label) != nil || !validLabel(label) {
				return Action{}, true, ErrInvalid
			}
			if v == "find" {
				return Action{Op: "locate", Text: label}, true, nil
			}
			sign := "+"
			if v == "uncheck" {
				sign = "-"
			}
			a, err = States(sign + label)
			return a, true, err
		}
	}
	if strings.HasPrefix(lower, "type ") {
		txt := strings.TrimSpace(task[5:])
		if strings.HasPrefix(txt, "\"") {
			a, err = Parse("type " + txt)
		} else {
			a = Action{Op: "type", Text: txt}
			err = a.Validate()
		}
		return a, true, err
	}
	// A label comes only from the user. Resolve it against this window,
	// then validate and approve a plain click through the usual path.
	if strings.HasPrefix(lower, "click ") {
		_, label, _ := strings.Cut(task, " ")
		label = strings.TrimSpace(label)
		if strings.HasPrefix(strings.ToLower(label), "on ") {
			label = strings.TrimSpace(label[3:])
		}
		if strings.HasPrefix(label, "\"") {
			if json.Unmarshal([]byte(label), &label) != nil {
				return Action{}, true, ErrInvalid
			}
		} else {
			if strings.Contains(lower, " then ") || strings.Contains(lower, " and ") {
				return Action{}, false, nil
			}
			label = strings.TrimSuffix(label, ".")
		}
		if !CleanText(label, 120) {
			return Action{}, true, ErrInvalid
		}
		return Action{Op: "label", Text: label}, true, nil
	}
	lower = strings.TrimSuffix(lower, ".")
	switch lower {
	case "scroll down", "scroll up":
		n := 3
		if lower == "scroll up" {
			n = -n
		}
		return Action{Op: "scroll", X: 500, Y: 500, Amount: n}, true, nil
	case "next tab":
		lower = "key ctrl+tab"
	case "previous tab":
		lower = "key ctrl+shift+tab"
	case "zoom in":
		lower = "key mod+plus"
	case "zoom out":
		lower = "key mod+minus"
	case "reset zoom":
		lower = "key mod+0"
	case "go to start of document", "go to the start of the document":
		lower = "key mod+home"
	case "go to end of document", "go to the end of the document":
		lower = "key mod+end"
	case "page up":
		lower = "key pageup"
	case "page down":
		lower = "key pagedown"
	default:
		if strings.HasPrefix(lower, "press ") {
			lower = "key " + strings.ReplaceAll(strings.TrimSpace(lower[6:]), " ", "")
		} else if !strings.HasPrefix(lower, "key ") {
			return Action{}, false, nil
		}
	}
	a, err = Parse(lower)
	return a, true, err
}
