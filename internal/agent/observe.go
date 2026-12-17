package agent

import (
	"context"
	"errors"
	"time"
)

type effectCheck interface {
	check(context.Context, Target, *Frame, bool) error
}

func (r *run) effect() effectCheck {
	if r.plan != nil {
		return r.plan
	}
	if r.fields != nil {
		return r.fields
	}
	return nil
}

// errPending is internal. Only an exact match to the pre-input state can
// ask the observer for another read. An input is never retried.
var errPending = errors.New("the original state is still visible")

func (r *run) observe(a Action, last bool) error {
	p := r.effect()
	before, prev := r.frame, r.frame
	s, ok := r.target.(SynchronousTarget)
	immediate := ok && s.Synchronous() || a.Op == "wait"
	start := time.Now()
	if p != nil && r.fields == nil {
		r.notify("verifying", &a)
	}
	// A responsive app can finish within one refresh. Plain, unverified
	// steps need a second identical changed frame before planning again.
	// Slow apps retain a bounded settling window, with cancellation.
	intervals := [...]int{0, 8, 16, 32, 64, 110, 195}
	polls := intervals[1:]
	if r.fields != nil {
		// Native field setters can return with the new value already
		// readable. Try once immediately, then retain the full settling
		// window for asynchronous controls. Never repeat the assignment.
		polls = intervals[:]
	}
	for i, ms := range polls {
		if !immediate && ms != 0 {
			if err := pause(r.ctx, time.Duration(ms)*time.Millisecond); err != nil {
				return err
			}
		}
		f, err := r.capture(prev)
		if i == 0 && r.fields != nil {
			// A field edit reads its values after the initial capture.
			// The desktop can restore review focus at this boundary.
			r.notify("verifying", &a)
		}
		if err != nil {
			return err
		}
		r.frame = f
		r.unchanged = f.Equal(before) || (p == nil && !last && f.narrowChange(before))
		if p != nil {
			t := time.Now()
			err = p.check(r.ctx, r.target, f, true)
			r.verifyTime += time.Since(t)
			r.stats.VerifyMS = r.verifyTime.Milliseconds()
			if err != errPending {
				if err != nil {
					return err
				}
				return r.ctx.Err()
			}
			if immediate || time.Since(start) >= 425*time.Millisecond {
				break
			}
		} else if immediate || last && (!r.unchanged || i >= 2) ||
			i > 0 && f == prev && !r.unchanged || time.Since(start) >= 425*time.Millisecond {
			return r.ctx.Err()
		}
		prev = f
	}
	if p != nil {
		return ErrEffect
	}
	return r.ctx.Err()
}
