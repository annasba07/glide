package sheet

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
)

type request struct {
	Phase string   `json:"phase"`
	Range Snapshot `json:"range"`
}
type response struct {
	Phase     string `json:"phase"`
	Edit      *Edit  `json:"edit,omitempty"`
	Verified  int    `json:"verified"`
	Remaining int    `json:"remaining,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

var errProtocol = errors.New("invalid or interrupted spreadsheet request")

// Serve is a single local pipe, opened by the optional Calc adapter. Only
// addresses, generated arithmetic and verification status leave this process.
// No write is authorized by the initial snapshot or by another cell's review.
func Serve(ctx context.Context, in io.Reader, out io.Writer, total bool) (err error) {
	dec, enc := bufio.NewScanner(in), json.NewEncoder(out)
	dec.Buffer(make([]byte, 8192), 1<<20)
	defer func() {
		if err != nil {
			_ = enc.Encode(response{Phase: "stopped", Reason: err.Error()})
		}
	}()
	read := func(phase string) (Snapshot, error) {
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		if !dec.Scan() {
			return Snapshot{}, errProtocol
		}
		var m request
		d := json.NewDecoder(bytes.NewReader(dec.Bytes()))
		d.DisallowUnknownFields()
		if d.Decode(&m) != nil || d.Decode(&struct{}{}) != io.EOF || m.Phase != phase {
			return Snapshot{}, errProtocol
		}
		return m.Range, ctx.Err()
	}
	base, err := read("start")
	if err != nil {
		return err
	}
	p, err := prepare(base, total)
	if err != nil {
		return err
	}
	n := 0
	for len(p.edits) > 0 {
		for _, stage := range []struct{ send, receive string }{{"review", "approved"}, {"apply", "applied"}} {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := enc.Encode(response{Phase: stage.send, Edit: &p.edits[0], Verified: n, Remaining: len(p.edits)}); err != nil {
				return errProtocol
			}
			s, err := read(stage.receive)
			if err != nil {
				return err
			}
			if err = p.check(s, stage.receive == "applied"); err != nil {
				return err
			}
		}
		n++
	}
	return enc.Encode(response{Phase: "verified", Verified: n})
}
