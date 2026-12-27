// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's footprint on a session (Session.koe_footprint) says who looks after
// it: Koe (koewire.SessionKoeFootprintKoe), the user who took it from Koe
// (koewire.SessionKoeFootprintTakenByUser) or, absent, the user. It is a saved
// field of the session's record, so it survives restarts and goes with the
// session when it is deleted; nothing expires it. updateFootprint is the
// one place that changes it, in one write of the record that also reads
// what it was and whether the session is open; the rules that call it:
//   - Koe writes to the session, answers its question, creates, opens or
//     supervises it (PutKoeFootprint, which leaves a session the user took
//     as it is outside a turn the user opened), or the user gives it to
//     Koe from a client: koe;
//   - a prompt of the user's (FootprintUserOrigin) reaches the agent of a
//     session with Koe's footprint (promptAccepted), or the user takes it
//     from a client: taken_by_user;
//   - the session stops being open (setOpen false: the user or Koe stopped
//     or closed it, its agent ended or failed), or Koe releases it
//     (ReleaseFromKoe): absent.
//     A stop with the engine keeps it, as it keeps the session open.

// FootprintCause is why a session's footprint last changed: kept in its
// record (Record.KoeFootprintCause) and in the engine's log, never
// published.
type FootprintCause string

// The causes of a change of footprint.
const (
	// FootprintKoeWrote: Koe sent the session a message or answered its
	// question.
	FootprintKoeWrote FootprintCause = "koe_wrote"
	// FootprintKoeCreated: Koe created the session.
	FootprintKoeCreated FootprintCause = "koe_created"
	// FootprintKoeOpened: Koe opened (started) the session.
	FootprintKoeOpened FootprintCause = "koe_opened"
	// FootprintKoeSupervised: Koe put its footprint without a message.
	FootprintKoeSupervised FootprintCause = "koe_supervised"
	// FootprintKoeReleased: Koe let the session go.
	FootprintKoeReleased FootprintCause = "koe_released"
	// FootprintUserGave: the user gave the session to Koe from a client.
	FootprintUserGave FootprintCause = "user_gave"
	// FootprintUserTook: the user chose to look after it from a client.
	FootprintUserTook FootprintCause = "user_took"
	// FootprintUserWrote: a prompt of the user's reached its agent.
	FootprintUserWrote FootprintCause = "user_wrote"
	// FootprintClosed: the session is no longer open.
	FootprintClosed FootprintCause = "closed"
)

// The refusals of SetKoeFootprint, besides ErrNotFound.
var (
	// ErrFootprintKoe: Koe never carries its own footprint.
	ErrFootprintKoe = errors.New("session: Koe does not carry a footprint")
	// ErrFootprintStopped: a session that is not running carries none.
	ErrFootprintStopped = errors.New("session: a stopped session carries no footprint")
	// ErrFootprintTaken: the user took the session from Koe, and Koe's
	// turn was not one the user opened (PutKoeFootprint).
	ErrFootprintTaken = errors.New("session: the user took the session from Koe")
)

// FootprintUserOrigin reports whether a prompt of origin o counts as the
// user writing, for the footprint only: a device's prompt or a local one
// (the desktop app that talks to the engine as local on a system without
// delegated cgroups, so every client behaves the same). What gives
// authority (TurnOpening.ByUser) is still the device's alone. Koe and the
// sessions never deliver a prompt of origin local.
func FootprintUserOrigin(o provenance.Origin) bool {
	return o.Kind == provenance.KindDevice || o.Kind == provenance.KindLocal
}

// KoeFootprint is the session's footprint: nil when it has none or is
// unknown.
func (m *Manager) KoeFootprint(sessionID string) *koewire.SessionKoeFootprint {
	r, ok := m.store.Session(sessionID)
	if !ok {
		return nil
	}
	return clonePtr(r.Session.KoeFootprint)
}

// SetKoeFootprint makes f (nil: none) the session's footprint, for cause.
// Setting one (f not nil) is refused for Koe (ErrFootprintKoe), for a
// session that is not running (ErrFootprintStopped) and for an id that is
// not a session of this engine (ErrNotFound); clearing one only for the
// unknown id. It reports whether the footprint changed; a session.patch
// carries the change.
func (m *Manager) SetKoeFootprint(sessionID string, f *koewire.SessionKoeFootprint, cause FootprintCause) (bool, error) {
	if f != nil {
		if err := m.canCarryFootprint(sessionID); err != nil {
			return false, err
		}
	}
	return m.updateFootprint(sessionID, func(*koewire.SessionKoeFootprint) (*koewire.SessionKoeFootprint, error) { return f, nil }, cause)
}

// PutKoeFootprint is Koe's step putting its footprint on the session, for
// cause, after something of Koe's went to it or before it looks after it.
// A session the user took from Koe (taken_by_user) keeps that mark unless
// userTurn (TurnOpening.ByUserForFootprint of Koe's turn): ErrFootprintTaken.
// The footprint it finds is read in the same write that changes it, so a
// prompt of the user's that took the session while Koe's message went is
// never undone. The other refusals are SetKoeFootprint's.
func (m *Manager) PutKoeFootprint(sessionID string, cause FootprintCause, userTurn bool) (bool, error) {
	if err := m.canCarryFootprint(sessionID); err != nil {
		return false, err
	}
	return m.updateFootprint(sessionID, func(cur *koewire.SessionKoeFootprint) (*koewire.SessionKoeFootprint, error) {
		if cur != nil && *cur == koewire.SessionKoeFootprintTakenByUser && !userTurn {
			return nil, ErrFootprintTaken
		}
		koe := koewire.SessionKoeFootprintKoe
		return &koe, nil
	}, cause)
}

// canCarryFootprint is why the session cannot carry a footprint now: an
// unknown id (ErrNotFound), Koe (ErrFootprintKoe) or a session that is not
// running (ErrFootprintStopped). updateFootprint checks again, in its
// write, that the session is still open.
func (m *Manager) canCarryFootprint(sessionID string) error {
	r, ok := m.store.Session(sessionID)
	if !ok {
		return ErrNotFound
	}
	if r.Session.IsOrchestrator {
		return ErrFootprintKoe
	}
	m.mu.Lock()
	live := m.live[ids.Norm(sessionID)] != nil
	m.mu.Unlock()
	if !live && !r.Open {
		return ErrFootprintStopped
	}
	return nil
}

// GiveToKoe is the user giving session id to Koe from a client: it gets
// Koe's footprint (FootprintUserGave), and its open question, block or
// turn end goes to Koe when Koe is available (routeToKoe). It reports
// whether the footprint changed; the refusals are SetKoeFootprint's.
func (m *Manager) GiveToKoe(id string) (bool, error) {
	f := koewire.SessionKoeFootprintKoe
	changed, err := m.SetKoeFootprint(id, &f, FootprintUserGave)
	if err != nil {
		return false, err
	}
	m.routeToKoe(id)
	return changed, nil
}

// TakeFromKoe is the user taking session id from a client: it is
// taken_by_user (FootprintUserTook), which drops what Koe queued for it
// outside a turn the user opened and moves an event routed to Koe to the
// user (routeAttentionLocked). The refusals are SetKoeFootprint's.
func (m *Manager) TakeFromKoe(id string) (bool, error) {
	f := koewire.SessionKoeFootprintTakenByUser
	return m.SetKoeFootprint(id, &f, FootprintUserTook)
}

// ReleaseFromKoe is Koe letting session id go (release_session): Koe's
// footprint leaves it (FootprintKoeReleased); a session the user took, or
// one Koe does not look after, keeps what it has, read in the same write.
// Letting the session go is how Koe deals with the end of its turn, so
// that event, when Koe has it, is settled first (settleOnRelease); a
// question or a block still needs someone, and the footprint's loss moves
// it to the user (routeAttentionLocked). It reports whether the footprint
// changed; ErrNotFound for an id that is not a session of this engine.
func (m *Manager) ReleaseFromKoe(id string) (bool, error) {
	m.settleOnRelease(id)
	return m.updateFootprint(id, func(cur *koewire.SessionKoeFootprint) (*koewire.SessionKoeFootprint, error) {
		if cur == nil || *cur != koewire.SessionKoeFootprintKoe {
			return cur, nil
		}
		return nil, nil
	}, FootprintKoeReleased)
}

// updateFootprint applies next to the session's saved footprint, in one
// write of its record, and logs a change. next's error refuses the change.
// A footprint is never put on a session that is no longer open (setOpen
// false, which clears it in its own write): a stop at the same time as the
// change leaves none (ErrFootprintStopped).
func (m *Manager) updateFootprint(sessionID string, next func(*koewire.SessionKoeFootprint) (*koewire.SessionKoeFootprint, error), cause FootprintCause) (bool, error) {
	var was, is *koewire.SessionKoeFootprint
	var refused error
	changed, err := m.UpdateSaved(sessionID, func(r *Record) bool {
		was = r.Session.KoeFootprint
		f, err := next(was)
		if err != nil {
			refused = err
			return false
		}
		is = clonePtr(f)
		if footprintEqual(was, is) {
			return false
		}
		if is != nil && !r.Open {
			refused = ErrFootprintStopped
			return false
		}
		setFootprint(r, is, cause, m.cfg.Now())
		return true
	})
	if err == nil {
		err = refused
	}
	if err != nil || !changed {
		return false, err
	}
	m.cfg.Log.Info("koe footprint", "session", ids.Norm(sessionID), "from", footprintName(was), "to", footprintName(is), "cause", string(cause))
	return true, nil
}

// setFootprint writes f, its time and its cause into the record.
func setFootprint(r *Record, f *koewire.SessionKoeFootprint, cause FootprintCause, now time.Time) {
	r.Session.KoeFootprint = f
	r.Session.KoeFootprintAt = nil
	r.KoeFootprintCause = ""
	if f != nil {
		at := now.UnixMilli()
		r.Session.KoeFootprintAt = &at
		r.KoeFootprintCause = cause
	}
}

// userWrote is the footprint's rule for a prompt the agent accepted, of
// origin o: a prompt of the user's takes a session with Koe's footprint
// from Koe. A permission, Esc, a dialog or an answer is never a prompt, so
// it never comes here.
func (m *Manager) userWrote(sessionID string, o provenance.Origin) {
	if !FootprintUserOrigin(o) {
		return
	}
	if _, err := m.updateFootprint(sessionID, func(cur *koewire.SessionKoeFootprint) (*koewire.SessionKoeFootprint, error) {
		if cur == nil || *cur != koewire.SessionKoeFootprintKoe {
			return cur, nil
		}
		taken := koewire.SessionKoeFootprintTakenByUser
		return &taken, nil
	}, FootprintUserWrote); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrFootprintStopped) {
		m.reportError(sessionID, err)
	}
}

func footprintEqual(a, b *koewire.SessionKoeFootprint) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// footprintName is f for the log: "none" when absent.
func footprintName(f *koewire.SessionKoeFootprint) string {
	if f == nil {
		return "none"
	}
	return string(*f)
}
