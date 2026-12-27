// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// Clock is an injected awake clock (platform.Clock): its awake time only
// moves when the test advances it, and the test can wait for it to be
// read, so a limit is reached without sleeping.
type Clock struct {
	mu    sync.Mutex
	cond  *sync.Cond
	awake time.Duration
	reads int
}

var _ platform.Clock = (*Clock)(nil)

// NewClock is a clock at awake time zero.
func NewClock() *Clock {
	c := &Clock{}
	c.cond = sync.NewCond(&c.mu)
	return c
}

// Awake is the awake time the test set; each call counts as a read.
func (c *Clock) Awake() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	c.cond.Broadcast()
	return c.awake
}

// Wall is the wall-clock time.
func (c *Clock) Wall() time.Time { return time.Now() }

// Advance moves the awake time by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.awake += d
	c.mu.Unlock()
}

// Reads is how many times the clock was read so far.
func (c *Clock) Reads() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads
}

// WaitReads waits until the clock was read n times in all (Reads).
func (c *Clock) WaitReads(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.reads < n {
		c.cond.Wait()
	}
}
