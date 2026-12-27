// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "time"

// Clock tells the time a machine was awake apart from the wall-clock time.
// The plan agents' limits are awake time: the hours a closed lid or a
// suspended box kept everything frozen do not count.
type Clock interface {
	// Awake is the awake time since an arbitrary origin fixed for the
	// clock's life: it does not advance while the machine sleeps.
	Awake() time.Duration
	// Wall is the wall-clock time, which keeps going during sleep.
	Wall() time.Time
}

// AwakeClock is the system's Clock. Go's monotonic clock is
// mach_absolute_time on macOS and CLOCK_MONOTONIC on Linux, and neither
// advances during sleep or suspend, so the monotonic reading of
// time.Since is awake time on both (and Go's timers run on it too).
var AwakeClock Clock = awakeClock{origin: time.Now()}

type awakeClock struct{ origin time.Time }

func (c awakeClock) Awake() time.Duration { return time.Since(c.origin) }
func (c awakeClock) Wall() time.Time      { return time.Now() }

// Asleep is how long the machine slept between two readings of c: the
// wall-clock time that passed beyond the awake time (zero when the wall
// clock went back).
func Asleep(awakeFrom, awakeTo time.Duration, wallFrom, wallTo time.Time) time.Duration {
	slept := wallTo.Round(0).Sub(wallFrom.Round(0)) - (awakeTo - awakeFrom)
	if slept < 0 {
		return 0
	}
	return slept
}
