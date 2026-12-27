// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package printrun

import (
	"time"

	"koecode.ai/engine/internal/platform"
)

// netWatch is the system's network as one job saw it: the spans of awake
// time it was offline. Only the job's watch uses it, after its launch.
type netWatch struct {
	network platform.Network
	clock   platform.Clock
	// changed is closed at the network's next change.
	changed <-chan struct{}
	// offline: it is offline now; the last span is then still open.
	offline bool
	spans   []offlineSpan
}

// offlineSpan is a span of awake time with the network offline; to is
// meaningless while it is open.
type offlineSpan struct{ from, to time.Duration }

// newNetWatch reads the network at a job's launch.
func newNetWatch(network platform.Network, clock platform.Clock) *netWatch {
	w := &netWatch{network: network, clock: clock}
	w.read()
	return w
}

// read reads the network now: a change opens or closes a span.
func (w *netWatch) read() {
	state, changed := w.network.State()
	w.changed = changed
	offline, now := state == platform.NetOffline, w.clock.Awake()
	switch {
	case offline && !w.offline:
		w.spans = append(w.spans, offlineSpan{from: now})
	case !offline && w.offline:
		w.spans[len(w.spans)-1].to = now
	}
	w.offline = offline
}

// end is the end of span i: now while it is open.
func (w *netWatch) end(i int, now time.Duration) time.Duration {
	if w.offline && i == len(w.spans)-1 {
		return now
	}
	return w.spans[i].to
}

// silence is the awake time from since to now with the network not
// offline: the stall's silence, whose clock stops while it is. since only
// grows from one call to the next (an agent's last output), so the spans
// that ended before it are dropped.
func (w *netWatch) silence(since, now time.Duration) time.Duration {
	n := 0
	for i := range w.spans {
		if w.end(i, now) >= since {
			w.spans[n] = w.spans[i]
			n++
		}
	}
	w.spans = w.spans[:n]
	d := now - since
	for i, s := range w.spans {
		d -= w.end(i, now) - max(s.from, since)
	}
	return d
}

// fellSince says the network was offline at some time from since on.
func (w *netWatch) fellSince(since time.Duration) bool {
	if w.offline {
		return true
	}
	for _, s := range w.spans {
		if s.to >= since {
			return true
		}
	}
	return false
}
