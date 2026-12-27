// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import "time"

// Who changed a plan's owner (LogPlanOwnerChange.By).
const (
	PlanOwnerByUser    = "user"
	PlanOwnerByKoe     = "koe"
	PlanOwnerBySession = "session"
	// PlanOwnerByEngine: the engine, when the owner session was deleted.
	PlanOwnerByEngine = "engine"
)

// The kinds of a plan's owner (LogPlanOwnerChange.FromKind and ToKind).
const (
	PlanOwnerSession = "session"
	PlanOwnerKoe     = "koe"
	PlanOwnerUser    = "user"
)

// LogPlanOwnerChange is a change of a launched plan's owner: who changed
// it, from which owner to which and why. An owner is a session (its id
// and its name then), Koe or the user, as its kind says; an entry of an
// older engine has no kinds: a session when it has an id, else Koe.
type LogPlanOwnerChange struct {
	PlanID string `json:"plan_id"`
	// Plan is «<number> · <title>».
	Plan     string `json:"plan"`
	FromKind string `json:"from_kind,omitempty"`
	From     string `json:"from,omitempty"`
	FromName string `json:"from_name,omitempty"`
	ToKind   string `json:"to_kind,omitempty"`
	To       string `json:"to,omitempty"`
	ToName   string `json:"to_name,omitempty"`
	// By is PlanOwnerByUser, PlanOwnerByKoe, PlanOwnerBySession or
	// PlanOwnerByEngine; BySession and ByDevice name the session or the
	// user's device.
	By        string `json:"by"`
	BySession string `json:"by_session,omitempty"`
	ByDevice  string `json:"by_device,omitempty"`
	// Cause is «reassigned» or «owner_deleted».
	Cause string `json:"cause"`
}

// LogPlanOwnerChange writes the change of a plan's owner c in the
// autonomy log.
func (s *Store) LogPlanOwnerChange(at time.Time, c LogPlanOwnerChange) {
	s.appendLog([]LogEntry{{At: at, Kind: LogPlanOwner, PlanOwner: &c}})
}
