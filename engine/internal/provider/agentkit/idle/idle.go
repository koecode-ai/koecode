// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package idle is the time limit of a wait on an agent's server that may
// last long but must not stall: an answer of any size, read while it comes,
// or the replay of a whole conversation before its answer. Such a wait
// fails only when the other side sends nothing for a while (WithTimeout) or
// when its context ends, never after a total time: a long history on a slow
// machine takes as long as it takes.
package idle

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"
)

// ErrIdle is the cause of a context of WithTimeout that ended because the
// other side sent nothing in time.
var ErrIdle = errors.New("the agent's server sent nothing in time")

// base is the origin of a Clock's times: a monotonic clock, so a change of
// the wall clock neither ends a wait nor stretches it.
var base = time.Now()

// Clock is when the other side last sent something. The zero Clock has
// never been touched; it may be shared by several waits.
type Clock struct {
	// last is when Touch was last called, as time since base; 0 for never.
	last atomic.Int64
}

// Touch records that the other side sent something now.
func (c *Clock) Touch() { c.last.Store(int64(time.Since(base))) }

// since is how long ago the clock was touched, or start was, whichever is
// later.
func (c *Clock) since(start time.Duration) time.Duration {
	return time.Since(base) - max(start, time.Duration(c.last.Load()))
}

// Reader is r touching c each time it reads something.
func (c *Clock) Reader(r io.Reader) io.Reader { return &reader{r: r, c: c} }

type reader struct {
	r io.Reader
	c *Clock
}

func (r *reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.c.Touch()
	}
	return n, err
}

// WithTimeout is parent ended, with cause ErrIdle, once d passes without c
// being touched, counted from the call. The CancelFunc releases it and
// must be called.
func WithTimeout(parent context.Context, c *Clock, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	start := time.Since(base)
	go func() {
		t := time.NewTimer(d)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if quiet := c.since(start); quiet < d {
					t.Reset(d - quiet)
					continue
				}
				cancel(ErrIdle)
				return
			}
		}
	}()
	return ctx, func() { cancel(context.Canceled) }
}

// Expired tells whether ctx, one of WithTimeout's or derived from it,
// ended because the other side sent nothing in time.
func Expired(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), ErrIdle)
}
