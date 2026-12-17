// Package sheet plans and checks a bounded inventory table. It has no
// access to files, desktop input, a workbook, a shell or a model.
package sheet

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// Snapshot covers only the user's rectangular selection. Compare both the
// input (including formula text) and the typed value, never just the display.
type Snapshot struct {
	Sheet  string     `json:"sheet"`
	X      int        `json:"x"`
	Y      int        `json:"y"`
	Inputs [][]string `json:"inputs"`
	Values [][]any    `json:"values"`
}

type Edit struct {
	Row     int    `json:"row"`
	Column  int    `json:"column"`
	Cell    string `json:"cell"`
	Formula string `json:"formula"`
	Cents   int64  `json:"cents"`
}

type plan struct {
	expected Snapshot
	edits    []Edit
}

var (
	errSelection = errors.New("select one table including its headers and Total row, with 1 to 64 items and 4 to 20 columns")
	errHeaders   = errors.New("expected exactly one Item, Units, Price and Amount column")
	errSource    = errors.New("use literal item names, whole units from 1 to 9999 and prices from 0 to 99999.99 with up to two decimal places")
	errOccupied  = errors.New("a destination is occupied or a formula differs from the expected calculation")
	errChanged   = errors.New("the selected range, a source or a previously verified value changed")
	errEffect    = errors.New("the new formula or its calculated value did not match")
)

func (s Snapshot) valid() bool {
	h := len(s.Inputs)
	if h < 3 || h > 66 || len(s.Values) != h || s.Sheet == "" || s.X < 0 || s.Y < 0 || s.Y > 1_048_576-h {
		return false
	}
	w := len(s.Inputs[0])
	if w < 4 || w > 20 || s.X > 16_384-w {
		return false
	}
	for y, row := range s.Inputs {
		if len(row) != w || len(s.Values[y]) != w {
			return false
		}
		for x, f := range row {
			if len(f) > 1024 {
				return false
			}
			switch a := s.Values[y][x].(type) {
			case float64:
				if math.IsNaN(a) || math.IsInf(a, 0) {
					return false
				}
			case string:
				if len(a) > 1024 {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

func (s Snapshot) ref(x, y int) string {
	col := ""
	for n := s.X + x + 1; n > 0; n = (n - 1) / 26 {
		col = string(rune('A'+(n-1)%26)) + col
	}
	return col + strconv.Itoa(s.Y+y+1)
}

func (s Snapshot) text(x, y int) string {
	v, ok := s.Values[y][x].(string)
	if !ok || s.Inputs[y][x] != v || strings.HasPrefix(v, "=") {
		return ""
	}
	return strings.TrimSpace(v)
}

func (s Snapshot) number(x, y int) (float64, bool) {
	v, ok := s.Values[y][x].(float64)
	raw, err := strconv.ParseFloat(s.Inputs[y][x], 64)
	return v, ok && err == nil && v == raw
}

func (e Edit) matches(s Snapshot) bool {
	v, numeric := s.Values[e.Row][e.Column].(float64)
	// Allow binary floating-point noise, never a different cent or a
	// hard-coded number with the same display.
	return numeric && s.Inputs[e.Row][e.Column] == e.Formula && math.Abs(v-float64(e.Cents)/100) < 0.0005
}

func prepare(s Snapshot, total bool) (*plan, error) {
	if !s.valid() {
		return nil, errSelection
	}
	columns := make(map[string]int)
	for x := range s.Inputs[0] {
		header := strings.ToLower(s.text(x, 0))
		switch header {
		case "item", "units", "price", "amount":
			if _, found := columns[header]; found {
				return nil, errHeaders
			}
			columns[header] = x
		}
	}
	if len(columns) != 4 {
		return nil, errHeaders
	}
	item, units, price, amount := columns["item"], columns["units"], columns["price"], columns["amount"]
	end := len(s.Inputs) - 1
	if !strings.EqualFold(s.text(item, end), "total") {
		return nil, errSelection
	}
	p := &plan{expected: s}
	add := func(y int, formula string, cents int64) error {
		e := Edit{Row: y, Column: amount, Cell: s.ref(amount, y), Formula: formula, Cents: cents}
		// Reopening a partially completed table is safe only if every
		// nonempty destination already has the exact formula and result.
		if e.matches(s) {
			return nil
		}
		if s.Inputs[y][amount] != "" || s.Values[y][amount] != "" {
			return errOccupied
		}
		p.edits = append(p.edits, e)
		return nil
	}
	var sum int64
	for y := 1; y < end; y++ {
		name := s.text(item, y)
		n, whole := s.number(units, y)
		v, literal := s.number(price, y)
		if name == "" || strings.EqualFold(name, "total") || !whole || n != math.Trunc(n) || n < 1 || n > 9999 ||
			!literal || v < 0 || v > 99999.99 || math.Abs(v*100-math.Round(v*100)) > 1e-7 {
			return nil, errSource
		}
		cents := int64(n) * int64(math.Round(v*100))
		sum += cents
		if err := add(y, "="+s.ref(units, y)+"*"+s.ref(price, y), cents); err != nil {
			return nil, err
		}
	}
	if total {
		formula := fmt.Sprintf("=SUM(%s:%s)", s.ref(amount, 1), s.ref(amount, end-1))
		if err := add(end, formula, sum); err != nil {
			return nil, err
		}
	} else if s.Inputs[end][amount] != "" || s.Values[end][amount] != "" {
		return nil, errOccupied
	}
	return p, nil
}

func (p *plan) check(got Snapshot, after bool) error {
	if !after {
		if !reflect.DeepEqual(p.expected, got) {
			return errChanged
		}
		return nil
	}
	if len(p.edits) == 0 || !got.valid() || got.X != p.expected.X || got.Y != p.expected.Y ||
		got.Sheet != p.expected.Sheet || len(got.Inputs) != len(p.expected.Inputs) || len(got.Inputs[0]) != len(p.expected.Inputs[0]) {
		return errChanged
	}
	e := p.edits[0]
	if !e.matches(got) {
		return errEffect
	}
	y, x := e.Row, e.Column
	p.expected.Inputs[y][x] = e.Formula
	p.expected.Values[y][x] = got.Values[y][x]
	if !reflect.DeepEqual(p.expected, got) {
		return errChanged
	}
	p.edits = p.edits[1:]
	return nil
}
