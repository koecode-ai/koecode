// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import "time"

// WakeKind is what kind of event reached Koe, as the autonomy log keeps it
// (stored values: never rename one).
type WakeKind string

// The kinds of event.
const (
	// WakeTurnFinished: a session with Koe's footprint ended a turn.
	WakeTurnFinished WakeKind = "turnFinished"
	// WakeWaitingForUser: a session with Koe's footprint asks a question or
	// is blocked.
	WakeWaitingForUser WakeKind = "waitingForUser"
	// WakeSessionGiven: the user gave Koe a session to look after from a
	// client.
	WakeSessionGiven WakeKind = "sessionGiven"
)

// WakeEvent is one line of what reached Koe, in the autonomy log.
type WakeEvent struct {
	Kind WakeKind `json:"kind"`
	// Group is the heading its line goes under: the project's name, or ""
	// for sessions outside any project.
	Group string `json:"group"`
	// Key names the event: a session's attention event key, or a plan's.
	Key string `json:"key"`
	// SessionID is the session it is about, in lower case; "" for plans.
	SessionID string    `json:"session_id,omitempty"`
	Line      string    `json:"line"`
	At        time.Time `json:"at"`
}
