// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
)

// ReloadTimeout bounds telling one agent to reload its knowledge (typing
// waits for the CLI's raw mode up to 15 s).
const ReloadTimeout = 30 * time.Second

// ReloadKnowledge tells the running sessions that load the knowledge of
// projectID ("" for the global knowledge, which every session loads) that
// its procedures changed: each picks them up once it is idle (ready: no
// turn, permission or compaction going on), once however many changes come in
// the meantime. Sessions whose provider does not implement
// provider.KnowledgeReloader are left alone.
func (m *Manager) ReloadKnowledge(projectID string) {
	if m.cfg.KnowledgeDirs == nil {
		return
	}
	projectID = ids.Norm(projectID)
	m.mu.Lock()
	var targets []*liveSession
	for _, l := range m.live {
		if projectID == "" || l.knowledge == projectID {
			targets = append(targets, l)
		}
	}
	m.mu.Unlock()
	for _, l := range targets {
		l.mu.Lock()
		l.reloadPending = true
		l.mu.Unlock()
		l.flushReload()
	}
}

// flushReload tells the agent to reload its knowledge when a reload is
// pending and the session can take input (CanTakeInput); otherwise it
// stays pending until the input change signal calls it again
// (inputChanged).
func (l *liveSession) flushReload() {
	select {
	case <-l.ready:
	default:
		return // ps does not exist yet; the start's first events follow.
	}
	select {
	case <-l.stopped:
		return
	default:
	}
	if l.startErr != nil {
		return
	}
	l.mu.Lock()
	pending := l.reloadPending
	l.mu.Unlock()
	if !pending {
		return // the common case: nothing to ask the gate
	}
	r, ok := l.ps.(provider.KnowledgeReloader)
	// /reload-skills follows the rule of everything the engine sends on
	// its own (CanTakeInput); while it may not, the change signal brings
	// it back here.
	if ok && !l.m.CanTakeInput(l.id).OK() {
		return
	}
	l.mu.Lock()
	if !l.reloadPending {
		l.mu.Unlock()
		return // another signal took it meanwhile
	}
	l.reloadPending = false
	l.mu.Unlock()
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ReloadTimeout)
		defer cancel()
		go func() {
			select {
			case <-l.stopped:
				cancel()
			case <-ctx.Done():
			}
		}()
		l.discardLeftInBox()
		if err := r.ReloadKnowledge(ctx); err != nil {
			l.m.reportError(l.id, err)
		}
	}()
}
