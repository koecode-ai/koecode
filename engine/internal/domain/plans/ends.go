// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"sync"
)

// agentEnds counts the launched plan agents whose end (the runner's onExit)
// has not run yet. The engine's shutdown waits for them after it stopped
// the agents: an end still records the agent's usage in the plan's file,
// and nothing may write the engine's data once serve has returned.
type agentEnds struct {
	mu   sync.Mutex
	n    int
	idle chan struct{}
}

func (a *agentEnds) add() {
	a.mu.Lock()
	a.n++
	a.mu.Unlock()
}

func (a *agentEnds) done() {
	a.mu.Lock()
	a.n--
	if a.n == 0 && a.idle != nil {
		close(a.idle)
		a.idle = nil
	}
	a.mu.Unlock()
}

// wait returns when every end has run, or false when ctx ends first.
func (a *agentEnds) wait(ctx context.Context) bool {
	a.mu.Lock()
	if a.n == 0 {
		a.mu.Unlock()
		return true
	}
	if a.idle == nil {
		a.idle = make(chan struct{})
	}
	idle := a.idle
	a.mu.Unlock()
	select {
	case <-idle:
		return true
	case <-ctx.Done():
		return false
	}
}
