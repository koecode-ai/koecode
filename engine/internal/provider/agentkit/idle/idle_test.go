// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package idle

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A wait whose other side keeps sending, for several times the limit,
// goes on; once it stops sending, the wait ends with ErrIdle.
func TestWithTimeout(t *testing.T) {
	const d = 100 * time.Millisecond
	var c Clock
	ctx, cancel := WithTimeout(context.Background(), &c, d)
	defer cancel()
	r := c.Reader(strings.NewReader(strings.Repeat("x", 20)))
	buf := make([]byte, 1)
	for range 20 {
		time.Sleep(d / 4)
		if _, err := r.Read(buf); err != nil {
			t.Fatal(err)
		}
		if ctx.Err() != nil {
			t.Fatalf("ended while the other side sends: %v", context.Cause(ctx))
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(10 * d):
		t.Fatal("not ended once the other side stopped")
	}
	if !Expired(ctx) || !errors.Is(context.Cause(ctx), ErrIdle) {
		t.Fatalf("cause %v", context.Cause(ctx))
	}
}

// A wait counts from its own start, not from the clock's last touch: a
// clock shared by a connection, quiet for long, does not end a new wait at
// once. Cancelled, or its parent cancelled, it did not expire.
func TestWithTimeoutStart(t *testing.T) {
	const d = 100 * time.Millisecond
	var c Clock
	c.Touch()
	time.Sleep(2 * d)
	ctx, cancel := WithTimeout(context.Background(), &c, d)
	time.Sleep(d / 2)
	if ctx.Err() != nil {
		t.Fatalf("ended before its limit: %v", context.Cause(ctx))
	}
	cancel()
	if Expired(ctx) {
		t.Fatal("cancelled reads as expired")
	}

	parent, stop := context.WithCancel(context.Background())
	ctx, cancel = WithTimeout(parent, &c, d)
	defer cancel()
	stop()
	<-ctx.Done()
	if Expired(ctx) || !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("parent cancelled: %v", context.Cause(ctx))
	}
}
