// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ModeErrorKind is why SetPermissionMode refused a change.
type ModeErrorKind int

const (
	// ModeNotOffered: the session's agent does not offer the mode, or the
	// session is Koe's (invalid_params).
	ModeNotOffered ModeErrorKind = iota
	// ModeUnsupported: the session cannot change its mode while open
	// (unavailable).
	ModeUnsupported
	// ModeBusy: the session is in a turn or waits for the user
	// (conflict).
	ModeBusy
)

// ModeError is a change of permission mode SetPermissionMode refused, with
// nothing changed: why, and the text a person reads.
type ModeError struct {
	Kind   ModeErrorKind
	Detail koewire.Text
}

func (e *ModeError) Error() string {
	switch e.Kind {
	case ModeUnsupported:
		return "the session cannot change its permission mode while open"
	case ModeBusy:
		return "the session is busy: wait until it is idle to change its mode"
	}
	return "the session's agent does not offer that permission mode"
}

// ContinuePrompt is the engine's fixed prompt that follows a change of mode
// asked with continue: the user approved the plan, implement it. The chat
// shows it as the app's message, without provenance.AppMessageTag.
const ContinuePrompt = provenance.AppMessageTag + " The user approved your plan. Implement it now."

// SetPermissionMode is session.set_permission_mode: it makes mode the
// session's own (Record.PermissionMode, kept when it reopens) and, when the
// session runs, has its agent use it from its next turn on
// (provider.ModeSwitcher), keeping the conversation. With cont, once the
// mode changed in a running session, the session gets ContinuePrompt as
// the app's message: held in its record with the new mode, its queue sends
// it once the session can take input (held.go). Asking for the mode it has changes nothing (false).
// A session that is not running, or is still opening, only keeps the mode
// for its next start. Refused with a *ModeError and nothing changed: a mode
// its agent does not offer, Koe's session, a session that cannot change
// its mode while open (no permission_mode_switch, or a mode its open
// agent cannot reach), and one in a turn or waiting for the user.
func (m *Manager) SetPermissionMode(ctx context.Context, id string, mode koewire.PermissionMode, cont bool) (bool, error) {
	id = ids.Norm(id)
	rec, ok := m.store.Session(id)
	if !ok {
		return false, ErrNotFound
	}
	if IsKoe(rec.Session) {
		return false, &ModeError{Kind: ModeNotOffered, Detail: texts.SessionModeKoe()}
	}
	name := provider.AgentName(ctx, m.cfg.Agents, m.agentID(rec))
	if info, ok := provider.LookupAgent(ctx, m.cfg.Agents, m.agentID(rec)); ok && !slices.Contains(info.PermissionModes, mode) {
		return false, &ModeError{Kind: ModeNotOffered, Detail: texts.SessionModeNotOffered(name)}
	}
	if !slices.Contains(rec.Session.ProviderCapabilities, koewire.ProviderCapabilityPermissionModeSwitch) {
		return false, &ModeError{Kind: ModeUnsupported, Detail: texts.SessionModeUnsupported(name)}
	}
	if rec.Session.PermissionMode != nil && *rec.Session.PermissionMode == mode {
		return false, nil
	}

	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	running := false
	if l != nil {
		select {
		case <-l.ready:
			running = l.startErr == nil && l.ps != nil
		default:
		}
	}
	if !running {
		return true, m.saveMode(id, mode)
	}
	// One change or delivery at a time: nothing starts a turn meanwhile.
	l.deliverMu.Lock()
	snap, _ := m.Session(id)
	if snap.Status != koewire.SessionStatusRunning {
		l.deliverMu.Unlock()
		return true, m.saveMode(id, mode)
	}
	sw, ok := l.ps.(provider.ModeSwitcher)
	if !ok || !slices.Contains(sw.SwitchModes(), mode) {
		l.deliverMu.Unlock()
		return false, &ModeError{Kind: ModeUnsupported, Detail: texts.SessionModeUnsupported(name)}
	}
	// Working or waiting for the user refuses it; a voice exchange or a
	// person at the input box does not: the mode changes through the
	// agent's API, not its input.
	if m.CanTakeInput(id).Has(HoldsWork) {
		l.deliverMu.Unlock()
		return false, &ModeError{Kind: ModeBusy, Detail: texts.SessionModeBusy()}
	}
	if err := sw.SetPermissionMode(ctx, mode); err != nil {
		if partial, ok := errors.AsType[*provider.PartialModeChange](err); ok {
			saveErr := m.saveMode(id, partial.Effective)
			l.deliverMu.Unlock()
			return true, errors.Join(err, saveErr)
		}
		l.deliverMu.Unlock()
		return false, err
	}
	// The continuation is saved with the mode, held in the record until
	// the session's queue delivered it (held.go).
	err := m.saveModeThen(id, mode, cont)
	l.deliverMu.Unlock()
	if err != nil {
		return true, err
	}
	if cont {
		m.inputChanged(id)
	}
	return true, nil
}

// saveMode makes mode the session's own and publishes it.
func (m *Manager) saveMode(id string, mode koewire.PermissionMode) error {
	return m.saveModeThen(id, mode, false)
}

// saveModeThen is saveMode which, with cont, holds the continuation
// (Record.PendingContinuation) in the same write.
func (m *Manager) saveModeThen(id string, mode koewire.PermissionMode, cont bool) error {
	eff, saved := sessionMode(mode, mode)
	_, err := m.UpdateSaved(id, func(r *Record) bool {
		r.PermissionMode = mode
		r.Session.PermissionMode, r.Session.PermissionModeSaved = eff, saved
		if cont {
			r.PendingContinuation = true
		}
		return true
	})
	return err
}

// WithModeSwitch is caps announcing permission_mode_switch exactly when
// the open session ps can change its mode while open
// (provider.ModeSwitcher with SwitchModes). caps is not changed.
func WithModeSwitch(caps []koewire.ProviderCapability, ps provider.Session) []koewire.ProviderCapability {
	sw, ok := ps.(provider.ModeSwitcher)
	return withCap(caps, koewire.ProviderCapabilityPermissionModeSwitch, ok && len(sw.SwitchModes()) > 0)
}
