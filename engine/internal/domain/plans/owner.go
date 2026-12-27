// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A launched plan has one owner (Run.Owner, PlanOwnerKind): a session of
// its project (Run.StartedBy), Koe or the user. A plan started from a
// client is the user's, one started by a session that session's, one
// started by Koe Koe's; a plan saved before Run.Owner existed is the
// session's of its StartedBy when there is one that is not Koe, else Koe's
// (migrateOwner). The owner can be reassigned (ReassignOwner) to any of the
// three; deleting the owner session hands its plans to Koe (OwnerGone).
// Every change is saved in the plan, so clients get it with plan.upsert,
// and told to OwnerChanged for the autonomy log.

// PlanOwner is the owner of a launched plan: its kind, and the session
// when it is a session.
type PlanOwner struct {
	Kind      koewire.PlanOwnerKind `json:"kind"`
	SessionID string                `json:"session_id,omitempty"`
}

// KoeOwner and UserOwner are the owners that are not sessions.
var (
	KoeOwner  = PlanOwner{Kind: koewire.PlanOwnerKindKoe}
	UserOwner = PlanOwner{Kind: koewire.PlanOwnerKindUser}
)

// SessionOwner is the session id as a plan's owner.
func SessionOwner(id string) PlanOwner {
	return PlanOwner{Kind: koewire.PlanOwnerKindSession, SessionID: ids.Norm(id)}
}

// Session is the owner session's id, "" when the owner is Koe or the user.
func (o PlanOwner) Session() string {
	if o.Kind != koewire.PlanOwnerKindSession {
		return ""
	}
	return o.SessionID
}

// String is the owner for the log: «koe», «user» or the session id.
func (o PlanOwner) String() string {
	if o.Kind == koewire.PlanOwnerKindSession {
		return o.SessionID
	}
	return string(o.Kind)
}

// setOwner saves owner o in the launched plan r: Run.Owner, and
// Run.StartedBy only for a session.
func setOwner(r *Record, o PlanOwner) {
	kind := o.Kind
	r.Plan.Run.Owner = &kind
	r.Plan.Run.StartedBy = nil
	if o.Kind == koewire.PlanOwnerKindSession {
		id := o.SessionID
		r.Plan.Run.StartedBy = &id
	}
}

// migrateOwner gives Run.Owner to a launched plan saved without it, from
// what it saved: a session when it has StartedBy, else Koe. Reports
// whether it changed r. A StartedBy that is Koe, or a session that no
// longer exists, is Koe's: OwnerGone("") saves it so at the start.
func migrateOwner(r *Record) bool {
	if r.Plan.Run == nil || r.Plan.Run.Owner != nil {
		return false
	}
	o := KoeOwner
	if r.Plan.Run.StartedBy != nil && ids.Norm(*r.Plan.Run.StartedBy) != "" {
		o = SessionOwner(*r.Plan.Run.StartedBy)
	}
	setOwner(r, o)
	return true
}

// OwnerCause is why a plan's owner changed.
type OwnerCause string

const (
	// OwnerReassigned: a client, Koe or the owner reassigned it.
	OwnerReassigned OwnerCause = "reassigned"
	// OwnerDeleted: the owner session was deleted, the plan went to Koe.
	OwnerDeleted OwnerCause = "owner_deleted"
)

// OwnerChange is a change of a plan's owner.
type OwnerChange struct {
	PlanID string
	Number int64
	Title  string
	From   PlanOwner
	To     PlanOwner
	// By is who changed it: for a deleted owner, the engine (Actor{}).
	By    Actor
	Cause OwnerCause
	At    time.Time
}

// errOwnerKept is OwnerGone's «nothing to change» inside Store.Update.
var errOwnerKept = errors.New("plans: the owner is kept")

// ownedPlan reports whether r is a launched plan that is not over: one
// whose owner still gets events.
func ownedPlan(r *Record) bool {
	if r.Plan.Run == nil {
		return false
	}
	switch r.Plan.Status {
	case koewire.PlanStatusMerged, koewire.PlanStatusAborted, koewire.PlanStatusArchived:
		return false
	}
	return true
}

// sessionProject is the project of the saved session id of this engine;
// ok false when there is no such session. Without SessionProject every
// session exists, in no project.
func (rs *RunService) sessionProject(id string) (string, bool) {
	if rs.cfg.SessionProject == nil {
		return "", true
	}
	return rs.cfg.SessionProject(id)
}

// isKoe reports whether the session id is Koe.
func (rs *RunService) isKoe(id string) bool {
	return rs.cfg.IsOrchestrator != nil && rs.cfg.IsOrchestrator(id)
}

// Owner is the plan's owner, the only reading of it: the user's when
// Run.Owner says so; a session's when it is a session (Run.StartedBy) that
// still exists and is not Koe; else Koe's (also a plan not launched yet).
func (rs *RunService) Owner(rec *Record) PlanOwner {
	run := rec.Plan.Run
	if run == nil {
		return KoeOwner
	}
	if run.Owner != nil && *run.Owner == koewire.PlanOwnerKindUser {
		return UserOwner
	}
	if run.Owner != nil && *run.Owner == koewire.PlanOwnerKindKoe || run.StartedBy == nil {
		return KoeOwner
	}
	id := ids.Norm(*run.StartedBy)
	if id == "" || rs.isKoe(id) {
		return KoeOwner
	}
	if _, ok := rs.sessionProject(id); !ok {
		return KoeOwner
	}
	return SessionOwner(id)
}

// ownerOf is who launched a plan, its first owner: the user from a client,
// Koe, or the session.
func (rs *RunService) ownerOf(actor Actor) PlanOwner {
	switch {
	case actor.Kind == ActorUser:
		return UserOwner
	case actor.Kind == ActorSession && actor.SessionID != "" && !rs.isKoe(actor.SessionID):
		return SessionOwner(actor.SessionID)
	}
	return KoeOwner
}

// Decider is who decided something of a plan, as its file keeps it: the
// user from a client, Koe or a session, and whether they were the plan's
// owner then. Nobody is taken for the owner for having decided.
type Decider struct {
	// Who is the user, Koe or a session (RunService.ownerOf).
	Who PlanOwner `json:"who"`
	// Owner: they were the plan's owner then.
	Owner bool `json:"owner,omitempty"`
}

// decider is actor as who decided something of the plan rec; nil when
// whoever called did not say who they are (an actor of no kind): nobody is
// made up for it.
func (rs *RunService) decider(rec *Record, actor Actor) *Decider {
	if actor.Kind == "" {
		return nil
	}
	who := rs.ownerOf(actor)
	return &Decider{Who: who, Owner: who == rs.Owner(rec)}
}

// sameDecider says a and b are the same, or both nobody known.
func sameDecider(a, b *Decider) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// subject is who d is, as the words that open a sentence about what they
// did: the plan's owner then, or who else it was.
func (d *Decider) subject() string {
	switch {
	case d.Owner:
		return "Its owner"
	case d.Who.Kind == koewire.PlanOwnerKindUser:
		return "The user"
	case d.Who.Kind == koewire.PlanOwnerKindSession:
		return "Another session (" + d.Who.SessionID + ")"
	}
	return "Koe"
}

// errPlanOver refuses to change the owner of a plan that is over.
func errPlanOver(r *Record) error {
	return rpc.New(koewire.RPCErrorCodeConflict, "the plan is over ("+string(r.Plan.Status)+"): its owner can no longer change")
}

// ReassignOwner makes to the owner of the launched plan planID (a session
// that is Koe: Koe), asked by actor: the user from a client, Koe, or the
// current owner session. The new owner must be Koe, the user or a session
// of the plan's project on this engine. The change is saved (plan.upsert
// tells the clients) and told to OwnerChanged; reassigning to the current
// owner changes nothing.
func (rs *RunService) ReassignOwner(planID string, to PlanOwner, actor Actor) (Record, error) {
	rec, err := rs.svc.store.Get(planID)
	if err != nil {
		return Record{}, err
	}
	if rec.Plan.Run == nil {
		return Record{}, rpc.New(koewire.RPCErrorCodeConflict, "the plan has not been started: it has no owner yet")
	}
	if !ownedPlan(&rec) {
		return Record{}, errPlanOver(&rec)
	}
	from := rs.Owner(&rec)
	if actor.Kind == ActorSession && !rs.isKoe(actor.SessionID) && ids.Norm(actor.SessionID) != from.Session() {
		return Record{}, rpc.New(koewire.RPCErrorCodeUnauthorized,
			"only the plan's owner, Koe or the user can change its owner, and this session is not its owner")
	}
	switch to.Kind {
	case koewire.PlanOwnerKindKoe, koewire.PlanOwnerKindUser:
		to.SessionID = ""
	case koewire.PlanOwnerKindSession:
		to.SessionID = ids.Norm(to.SessionID)
		if to.SessionID == "" {
			return Record{}, rpc.New(koewire.RPCErrorCodeInvalidParams, "an owner session needs its session id")
		}
		if rs.isKoe(to.SessionID) {
			to = KoeOwner
			break
		}
		project, ok := rs.sessionProject(to.SessionID)
		if !ok {
			return Record{}, rpc.New(koewire.RPCErrorCodeNotFound,
				"no session '"+to.SessionID+"' on this engine: the owner must be Koe, the user or a session of the plan's project on this engine")
		}
		if project != rec.Plan.ProjectID {
			return Record{}, rpc.New(koewire.RPCErrorCodeInvalidParams,
				"that session is in another project: the owner must be Koe, the user or a session of the plan's project ("+rs.svc.projectName(rec.Plan.ProjectID)+")")
		}
	default:
		return Record{}, rpc.New(koewire.RPCErrorCodeInvalidParams, "unknown owner '"+string(to.Kind)+"': koe, user or session")
	}
	if to == from {
		return rec, nil
	}
	saved, err := rs.svc.store.Update(planID, func(r *Record) error {
		if !ownedPlan(r) {
			return errPlanOver(r)
		}
		if rs.Owner(r) != from {
			return rpc.New(koewire.RPCErrorCodeConflict, "the plan's owner changed meanwhile: read the plan again")
		}
		setOwner(r, to)
		return nil
	})
	if err != nil {
		return Record{}, err
	}
	rs.log.Info("plan's owner reassigned", "plan", planID, "from", from.String(), "to", to.String())
	rs.handOver(planID, from, to)
	rs.ownerChanged(&saved, from, to, actor, OwnerReassigned)
	return saved, nil
}

// KoeOwned are the launched plans that are not over whose owner is Koe:
// started by Koe, handed to Koe, or whose owner session was deleted.
func (rs *RunService) KoeOwned() []Record {
	var out []Record
	for _, rec := range rs.svc.store.All() {
		if ownedPlan(&rec) && rs.Owner(&rec).Kind == koewire.PlanOwnerKindKoe {
			out = append(out, rec)
		}
	}
	return out
}

// OwnerGone hands to Koe every plan not over whose owner is the deleted
// session sessionID: saved, its messages moved as for any new owner
// (handOver) and told to OwnerChanged. With sessionID "" it
// checks every plan, and those whose owner session no longer exists
// (deleted while the engine was off) go to Koe the same way; a plan saved
// with Koe's own session as its owner session is saved as Koe's, quietly.
func (rs *RunService) OwnerGone(sessionID string) {
	sessionID = ids.Norm(sessionID)
	for _, rec := range rs.svc.store.All() {
		if !ownedPlan(&rec) || rec.Plan.Run.StartedBy == nil ||
			rec.Plan.Run.Owner != nil && *rec.Plan.Run.Owner != koewire.PlanOwnerKindSession {
			continue
		}
		id := ids.Norm(*rec.Plan.Run.StartedBy)
		if sessionID != "" && id != sessionID {
			continue
		}
		koe := rs.isKoe(id)
		if _, ok := rs.sessionProject(id); ok && sessionID == "" && !koe {
			continue
		}
		saved, err := rs.svc.store.Update(rec.Plan.ID, func(r *Record) error {
			if !ownedPlan(r) || r.Plan.Run.StartedBy == nil || ids.Norm(*r.Plan.Run.StartedBy) != id {
				return errOwnerKept
			}
			setOwner(r, KoeOwner)
			return nil
		})
		if err != nil {
			if !errors.Is(err, errOwnerKept) {
				rs.log.Error("plan not handed to Koe", "plan", rec.Plan.ID, "err", err)
			}
			continue
		}
		if koe {
			continue
		}
		rs.log.Info("the plan's owner was deleted: the plan is Koe's", "plan", saved.Plan.ID, "session", id)
		rs.handOver(saved.Plan.ID, SessionOwner(id), KoeOwner)
		rs.ownerChanged(&saved, SessionOwner(id), KoeOwner, Actor{}, OwnerDeleted)
	}
}

// ownerChanged tells OwnerChanged of a change saved in rec.
func (rs *RunService) ownerChanged(rec *Record, from, to PlanOwner, by Actor, cause OwnerCause) {
	if rs.cfg.OwnerChanged == nil {
		return
	}
	rs.cfg.OwnerChanged(OwnerChange{
		PlanID: rec.Plan.ID, Number: rec.Plan.Number, Title: rec.Plan.Title,
		From: from, To: to, By: by, Cause: cause, At: rs.cfg.Now(),
	})
}
