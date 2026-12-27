// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The blocks the engine keeps for a session, which the classifier reads
// besides its live state (Inputs.Saved, Inputs.PlanIDs):
//
//   - its block slot, one per session, saved in its Record so that it
//     survives a restart of the engine: a failed turn, the agent that ended,
//     a message not delivered, a denial of the automatic mode. A new block
//     replaces the one before. Each leaves only by a signal, never
//     by time: a block of a turn (not Block.Ended) when the agent takes a new
//     prompt or the user stops the session (Close); a block of the agent that
//     ended (Block.Ended) when the session starts again, is closed while
//     stopped, or is deleted;
//   - the plans it answers for that need something, and since when
//     (SetPlanNeeds), in memory only: the plans work them out again at every
//     start, with the same since.
//
// Every change projects the session again (reproject), so one
// session.patch brings it.

// keptBlocks is what the engine keeps of a session for the classifier.
type keptBlocks struct {
	Saved *Block
	planNeed
}

// planNeed is what SetPlanNeeds said of a session: its plans that need
// something and when the oldest need began (unix ms, 0: unknown).
type planNeed struct {
	PlanIDs   []string
	PlanSince int64
}

// keptOf is what the engine keeps of session id for the classifier: its
// saved block and the plans it owns that need something.
func (m *Manager) keptOf(id string) keptBlocks {
	id = ids.Norm(id)
	return keptBlocks{Saved: m.store.sessionBlock(id), planNeed: m.planNeedsOf(id)}
}

// planNeedsOf is what SetPlanNeeds said of session id, a copy.
func (m *Manager) planNeedsOf(id string) planNeed {
	m.planMu.Lock()
	defer m.planMu.Unlock()
	n := m.planNeeds[ids.Norm(id)]
	n.PlanIDs = slices.Clone(n.PlanIDs)
	return n
}

// sessionBlock is the block saved for session id (a copy), nil for none.
func (s *Store) sessionBlock(id string) *Block {
	var b *Block
	s.file.View(func(reg *Registry) {
		for _, r := range reg.Sessions {
			if sameID(r.ID(), id) {
				if r.Block != nil {
					c := *r.Block
					b = &c
				}
				return
			}
		}
	})
	return b
}

// setBlock makes b session id's block, replacing the one it had, and
// projects the session again. Since is now when b does not say.
func (m *Manager) setBlock(id string, b Block) error {
	if err := m.putBlock(id, b); err != nil {
		return err
	}
	m.reproject(id)
	return nil
}

// putBlock is setBlock without projecting the session: for a caller about
// to project it (under the live session's lock).
func (m *Manager) putBlock(id string, b Block) error {
	if b.Since == 0 {
		b.Since = m.cfg.Now().UnixMilli()
	}
	_, err := m.store.UpdateSession(id, func(r *Record) bool {
		if r.Block != nil && *r.Block == b {
			return false
		}
		r.Block = &b
		return true
	})
	return err
}

// failedBlock is the block a failed turn t leaves: the reason its
// structured cause gives (none when the agent's failure said none), when
// the agent can be used again, and where the provider learned of it.
func failedBlock(t Turn) Block {
	b := Block{Reason: t.Cause.BlockReason(), Signal: t.FailureSignal}
	if b.Reason != "" && !t.RetryAt.IsZero() {
		b.RetryAt = t.RetryAt.UnixMilli()
	}
	return b
}

// exitedBlock is the block of an agent that ended by itself, or never
// started: agent_exited, or the external cause its end gave.
func exitedBlock(cause provider.ExternalCause) Block {
	r := cause.BlockReason()
	if r == "" {
		r = koewire.SessionBlockReasonAgentExited
	}
	return Block{Reason: r, Ended: true}
}

// dropBlock drops session id's block when leaves says it leaves, without
// projecting the session: for a caller about to project it. It reports
// whether it dropped one.
func (m *Manager) dropBlock(id string, leaves func(Block) bool) bool {
	changed, _ := m.store.UpdateSession(id, func(r *Record) bool {
		if r.Block == nil || !leaves(*r.Block) {
			return false
		}
		r.Block = nil
		return true
	})
	return changed
}

// clearBlock is dropBlock, then the session projected again when it
// dropped one.
func (m *Manager) clearBlock(id string, leaves func(Block) bool) bool {
	if !m.dropBlock(id, leaves) {
		return false
	}
	m.reproject(id)
	return true
}

// The exit rules of a saved block.
var (
	// turnBlock: a block of a turn, which leaves when the agent takes a
	// new prompt.
	turnBlock = func(b Block) bool { return !b.Ended }
	// endedBlock: the agent that ended, which leaves when the session
	// starts again.
	endedBlock = func(b Block) bool { return b.Ended }
	// anyBlock: every block leaves when the user closes the session.
	anyBlock = func(Block) bool { return true }
)

// retryBlock is the block of the agent's own retry ev (EvRetrying): the
// reason its structured cause gives, when it tries again and where the
// provider learned of it. ok is false for a cause that is no block (none,
// or the credentials): the turn works on. since is the earlier retry's,
// kept when the turn retries again.
func retryBlock(ev provider.Event, since int64) (b Block, ok bool) {
	r := FailureReason(ev)
	switch r {
	case koewire.SessionBlockReasonUsageLimit, koewire.SessionBlockReasonService, koewire.SessionBlockReasonNetwork:
	default:
		return Block{}, false
	}
	b = Block{Reason: r, Since: since, Signal: signalOr(ev.Signal, provider.SignalProtocol)}
	if !ev.RetryAt.IsZero() {
		b.RetryAt = ev.RetryAt.UnixMilli()
	}
	return b, true
}

// endsRetry reports whether the FSM input in, accepted, is the turn's
// next activity after the agent's retry (the inputs that are the agent's
// evidence of its turn: a start, output, a tool, a request, a compaction),
// or its final failure: the retry is over. The turn's end and
// the session's clear it too (send).
func endsRetry(in Input) bool {
	switch in.Kind {
	case EvProcessingStarted, EvResponseReceived, EvToolStarted, EvToolFinished,
		EvPermissionRequested, EvCompactingStarted, EvSessionFailed:
		return true
	}
	return false
}

// takesPrompt reports whether the FSM input in, accepted, is the agent
// taking a new prompt: its report that it took one (EvPromptAccepted), or
// its own start of a turn (EvProcessingStarted, also a background one).
// The blocks of a turn leave with it.
func takesPrompt(in Input) bool {
	return in.Kind == EvPromptAccepted || in.Kind == EvProcessingStarted
}

// SetPlanNeeds says which plans that session sessionID answers for need
// something (none: planIDs empty), and since when (unix ms: when the oldest
// of their needs began, read from the plans' saved state, so a restart
// gives the same date and the block keeps its id). It lives in memory only
// (the plans work it out again at every start); the session is projected
// again, and blocked with plan_needs_attention, plan_ids in its
// waiting_for and since then, while it waits for nothing else. An unknown
// session is ignored.
func (m *Manager) SetPlanNeeds(sessionID string, planIDs []string, since int64) {
	id := ids.Norm(sessionID)
	if len(planIDs) == 0 {
		since = 0
	}
	m.planMu.Lock()
	if cur := m.planNeeds[id]; slices.Equal(cur.PlanIDs, planIDs) && cur.PlanSince == since {
		m.planMu.Unlock()
		return
	}
	if len(planIDs) == 0 {
		delete(m.planNeeds, id)
	} else {
		m.planNeeds[id] = planNeed{PlanIDs: slices.Clone(planIDs), PlanSince: since}
	}
	m.planMu.Unlock()
	m.reproject(id)
	if len(planIDs) > 0 {
		m.Wake(id)
	}
}

// forgetPlanNeeds drops what SetPlanNeeds said of a deleted session.
func (m *Manager) forgetPlanNeeds(id string) {
	m.planMu.Lock()
	delete(m.planNeeds, ids.Norm(id))
	m.planMu.Unlock()
}

// reproject writes session id's Session again after a change of what the
// engine keeps of it (keptOf): a running session from its live state, a
// stopped one as stopped. The live table's lock is held while a stopped
// one is projected, so no start slips in between and is then shown
// stopped.
func (m *Manager) reproject(id string) {
	id = ids.Norm(id)
	m.mu.Lock()
	l := m.live[id]
	if l == nil {
		defer m.mu.Unlock()
		k := m.keptOf(id)
		m.apply(id, func(s *koewire.Session) { projectStopped(s, k) })
		return
	}
	m.mu.Unlock()
	l.project()
}

// projectStopped writes the classified fields of a session that does not
// run: stopped, and blocked when the engine keeps a block for it.
func projectStopped(s *koewire.Session, k keptBlocks) {
	in := Inputs{Status: koewire.SessionStatusStopped, Activity: koewire.SessionActivityIdle, Saved: k.Saved, PlanIDs: k.PlanIDs, PlanSince: k.PlanSince}
	if s.Dormant != nil && *s.Dormant {
		in.Status = koewire.SessionStatusRunning
	}
	in.Project(s)
	s.TurnOrigin = nil
}

// project writes the running session's Session again from its live state.
func (l *liveSession) project() {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ctx := l.fsm.Snapshot()
	l.projectLocked(st, ctx)
}

// FailureReason is the block reason the failure ev of an agent's turn
// leaves (EvFailed, or the failed end of a turn): its cause's, none when
// it gives none. The providers' tests check their failures through it
// (providertest).
func FailureReason(ev provider.Event) koewire.SessionBlockReason {
	return ev.External.BlockReason()
}

// EndsOrderly reports whether ev is the agent's own orderly end (EvEnded
// that is no restart in place, as /exit's): after it, the agent's exit
// leaves no block.
func EndsOrderly(ev provider.Event) bool { return ev.Kind == provider.EvEnded && !ev.Restart }

// ExitReason is the block reason an agent that ended by itself leaves,
// given its session's events up to its end: agent_exited, or none when it
// ended orderly (EndsOrderly). The providers' tests check their exits
// through it (providertest).
func ExitReason(evs []provider.Event) koewire.SessionBlockReason {
	if slices.ContainsFunc(evs, EndsOrderly) {
		return ""
	}
	return exitedBlock("").Reason
}

// signalOr is s, or def when the provider said none.
func signalOr(s, def provider.WaitSignal) provider.WaitSignal {
	if s == provider.SignalNone {
		return def
	}
	return s
}

// isClosed reports whether the manager is shutting down (Shutdown): its
// stops are the engine's, never a block.
func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}
